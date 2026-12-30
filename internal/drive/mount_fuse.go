//go:build cmount && (windows || (darwin && cgo))

package drive

import (
	"errors"
	"fmt"
	"os"
	"runtime"
	"strings"
	"sync"
	"syscall"

	"github.com/rclone/rclone/cmd/cmount" // needs -tags cmount
	"github.com/rclone/rclone/cmd/mountlib"
	"github.com/rclone/rclone/vfs"
	"github.com/winfsp/cgofuse/fuse"
)

// fuseFS is rclone's file system for WinFsp and macFUSE with the home rule
// in front.
type fuseFS struct {
	*cmount.FS
	r     *homeRule
	snaps *guardedFs // finds hidden snapshot folders; may be nil
	open  *openFiles
	using sync.Map // *access by handle
	ready chan struct{}
	gone  chan struct{}
	once  sync.Once
}

func (f *fuseFS) Init()    { f.FS.Init(); close(f.ready) }
func (f *fuseFS) Destroy() { f.FS.Destroy(); f.once.Do(func() { close(f.gone) }) }

func (f *fuseFS) Getattr(name string, stat *fuse.Stat_t, fh uint64) int {
	if b := f.iconFile(name); b != nil {
		iniStat(stat, len(b))
		return 0
	}
	f.snaps.findSnapshot(f.VFS, name)
	errc := f.FS.Getattr(name, stat, fh)
	if errc == 0 {
		f.iconStat(name, stat)
		hideTilde(name, "~$", stat)
	}
	return errc
}

// hideTilde hides files that start with prefix: "~" in listings, for the files
// that programs make next to an open one. Windows refuses CREATE_ALWAYS for a
// hidden file, so a program could not write such a file again: when it asks
// for the file itself, only "~$" is hidden, which Office hides on every disk.
// Dot files are hidden by WinFsp (security_windows.go).
func hideTilde(name, prefix string, stat *fuse.Stat_t) {
	if runtime.GOOS == "windows" && stat != nil && stat.Mode&fuse.S_IFMT == fuse.S_IFREG && strings.HasPrefix(name[strings.LastIndex(name, "/")+1:], prefix) {
		stat.Flags |= fuse.UF_HIDDEN
	}
}

func (f *fuseFS) Opendir(name string) (int, uint64) {
	f.snaps.findSnapshot(f.VFS, name)
	return f.FS.Opendir(name)
}

func (f *fuseFS) Readdir(dir string, fill func(name string, stat *fuse.Stat_t, ofst int64) bool, ofst int64, fh uint64) int {
	return f.FS.Readdir(dir, func(name string, stat *fuse.Stat_t, ofst int64) bool {
		if dir == "/" {
			f.iconStat(name, stat)
		}
		hideTilde(name, "~", stat)
		return f.snaps.hidden(dir, name) || fill(name, stat, ofst)
	}, ofst, fh)
}

func (f *fuseFS) Rmdir(name string) int {
	if f.snaps.readOnly(f.VFS, name) {
		return -fuse.EACCES
	}
	f.snaps.forgetSnapshots(f.VFS, name)
	return f.FS.Rmdir(name)
}

func (f *fuseFS) Utimens(name string, tmsp []fuse.Timespec) int {
	if f.snaps.readOnly(f.VFS, name) {
		return -fuse.EACCES
	}
	return f.FS.Utimens(name, tmsp)
}

func (f *fuseFS) CreateEx(name string, mode uint32, fi *fuse.FileInfo_t) int {
	if f.snaps.readOnly(f.VFS, name) || !f.r.create(name) {
		fi.Fh = ^uint64(0)
		return -fuse.EACCES
	}
	return f.opened(name, fi, os.O_CREATE, func() int { return f.FS.CreateEx(name, mode, fi) })
}

func (f *fuseFS) OpenEx(name string, fi *fuse.FileInfo_t) int {
	if f.iconFile(name) != nil {
		if fi.Flags&(fuse.O_ACCMODE|fuse.O_TRUNC) != fuse.O_RDONLY {
			fi.Fh = ^uint64(0)
			return -fuse.EACCES
		}
		fi.Fh = iniHandle
		return 0
	}
	if fi.Flags&(fuse.O_ACCMODE|fuse.O_TRUNC) != fuse.O_RDONLY && f.snaps.readOnly(f.VFS, name) {
		fi.Fh = ^uint64(0)
		return -fuse.EACCES
	}
	flags := 0
	if fi.Flags&fuse.O_TRUNC != 0 {
		flags = os.O_TRUNC
	}
	return f.opened(name, fi, flags, func() int { return f.FS.OpenEx(name, fi) })
}

func (f *fuseFS) opened(name string, fi *fuse.FileInfo_t, flags int, do func() int) (errc int) {
	opening(f.VFS, name, flags, func() {
		if errc = do(); errc != 0 {
			return
		}
		if n, err := f.VFS.Stat(cleanName(name)); err == nil {
			f.using.Store(fi.Fh, newAccess(f.VFS, n))
		}
		if flags&os.O_CREATE != 0 || fi.Flags&fuse.O_ACCMODE != fuse.O_RDONLY {
			f.open.add(fi.Fh, name)
		}
	})
	return errc
}

func (f *fuseFS) access(fh uint64) *access {
	if a, ok := f.using.Load(fh); ok {
		return a.(*access)
	}
	return newAccess(f.VFS, nil)
}

func (f *fuseFS) Read(name string, b []byte, off int64, fh uint64) (n int) {
	if fh == iniHandle {
		text := f.iconFile(name)
		if off >= int64(len(text)) {
			return 0
		}
		return copy(b, text[off:])
	}
	f.access(fh).read(func() bool {
		// An empty file has nothing to open, and rclone returns 0 for its end.
		node, err := f.VFS.Stat(cleanName(name))
		return err == nil && node.Size() > 0 && f.FS.Read(name, nil, 0, fh) == 0
	}, func() { n = f.FS.Read(name, b, off, fh) })
	return n
}

func (f *fuseFS) Write(name string, b []byte, off int64, fh uint64) (n int) {
	write := func(b []byte) func() error {
		return func() error {
			if n = f.FS.Write(name, b, off, fh); n < 0 {
				return syscall.EIO // n says more
			}
			return nil
		}
	}
	err := f.access(fh).write(func() int64 { return off }, len(b), write(nil), write(b))
	if n >= 0 && err != nil {
		return -fuse.EIO
	}
	return n
}

func (f *fuseFS) Truncate(name string, size int64, fh uint64) (errc int) {
	if f.snaps.readOnly(f.VFS, name) {
		return -fuse.EACCES
	}
	namesOf(f.VFS).alone(func() { errc = f.FS.Truncate(name, size, fh) })
	return errc
}

func (f *fuseFS) Open(name string, flags int) (int, uint64) {
	fi := fuse.FileInfo_t{Flags: flags}
	return f.OpenEx(name, &fi), fi.Fh
}

func (f *fuseFS) Release(name string, fh uint64) int {
	if fh == iniHandle {
		return 0
	}
	f.using.Delete(fh)
	errc := f.FS.Release(name, fh)
	f.open.remove(fh) // after it is in the upload queue
	return errc
}

func (f *fuseFS) Create(name string, flags int, mode uint32) (int, uint64) {
	fi := fuse.FileInfo_t{Flags: flags}
	return f.CreateEx(name, mode, &fi), fi.Fh
}

func (f *fuseFS) Mkdir(name string, mode uint32) int {
	if f.snaps.readOnly(f.VFS, name) || !f.r.create(name) {
		return -fuse.EACCES
	}
	return f.FS.Mkdir(name, mode)
}

func (f *fuseFS) Symlink(target, link string) int {
	if f.snaps.readOnly(f.VFS, link) || !f.r.create(link) {
		return -fuse.EACCES
	}
	return f.FS.Symlink(target, link)
}

func (f *fuseFS) Rename(from, to string) int {
	if f.snaps.apart(from, to) {
		return -fuse.EXDEV
	}
	if f.snaps.readOnly(f.VFS, from, to) || !f.r.rename(from, to) {
		return -fuse.EACCES
	}
	if f.open.below(from) { // rclone would lose what is written there
		return -fuse.EBUSY
	}
	f.snaps.forgetSnapshots(f.VFS, from)
	errc := result(func(do func() error) error { return renameFile(f.VFS, from, to, do) },
		func() int { return f.FS.Rename(from, to) })
	if errc == 0 {
		f.open.rename(from, to)
	}
	return errc
}

func (f *fuseFS) Unlink(name string) int {
	if f.snaps.readOnly(f.VFS, name) {
		return -fuse.EACCES
	}
	f.r.remove(name)
	return result(func(do func() error) error { return removeFile(f.VFS, name, do) },
		func() int { return f.FS.Unlink(name) })
}

// result runs do inside around and returns the error number of either.
func result(around func(func() error) error, do func() int) int {
	errc := 0
	err := around(func() error {
		if errc = do(); errc != 0 {
			return syscall.EIO // errc says more
		}
		return nil
	})
	if errc == 0 && err != nil {
		return -fuse.EIO
	}
	return errc
}

// newHost prepares v for mounting, like rclone's cmount, but with r.
func newHost(r *homeRule, v *vfs.VFS, opt *mountlib.Options) (*fuseFS, *fuse.FileSystemHost) {
	r.attach(v)
	open := &openFiles{}
	if g, ok := v.Fs().(*guardedFs); ok {
		open = &g.open
	}
	open.use()
	f := &fuseFS{FS: cmount.NewFS(v, opt), r: r, snaps: snapshotsOf(v), open: open, ready: make(chan struct{}), gone: make(chan struct{})}
	host := fuse.NewFileSystemHost(f)
	host.SetCapReaddirPlus(true) // WinFsp only
	host.SetCapCaseInsensitive(v.Fs().Features().CaseInsensitive)
	if opt.CaseInsensitive.Valid {
		host.SetCapCaseInsensitive(opt.CaseInsensitive.Value)
	}
	return f, host
}

// serve shows host at point. The channel gets one value when the drive ends.
func serve(host *fuse.FileSystemHost, point string, args []string, opt *mountlib.Options) <-chan error {
	for _, o := range opt.ExtraOptions {
		args = append(args, "-o", o)
	}
	ended := make(chan error, 1)
	go func() {
		defer func() {
			if p := recover(); p != nil { // cgofuse does so without WinFsp or macFUSE
				ended <- fmt.Errorf("mount failed: %v", p)
			}
		}()
		if !host.Mount(point, args) {
			ended <- errors.New("mount failed")
			return
		}
		ended <- nil
	}()
	return ended
}
