//go:build cmount && (windows || (darwin && cgo))

package drive

import (
	"errors"
	"fmt"
	"sync"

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
	open  *openFiles
	ready chan struct{}
	gone  chan struct{}
	once  sync.Once
}

func (f *fuseFS) Init()    { f.FS.Init(); close(f.ready) }
func (f *fuseFS) Destroy() { f.FS.Destroy(); f.once.Do(func() { close(f.gone) }) }

func (f *fuseFS) CreateEx(name string, mode uint32, fi *fuse.FileInfo_t) int {
	if !f.r.create(name) {
		fi.Fh = ^uint64(0)
		return -fuse.EACCES
	}
	errc := f.FS.CreateEx(name, mode, fi)
	if errc == 0 {
		f.open.add(fi.Fh, name)
	}
	return errc
}

func (f *fuseFS) OpenEx(name string, fi *fuse.FileInfo_t) int {
	errc := f.FS.OpenEx(name, fi)
	if errc == 0 && fi.Flags&fuse.O_ACCMODE != fuse.O_RDONLY {
		f.open.add(fi.Fh, name)
	}
	return errc
}

func (f *fuseFS) Open(name string, flags int) (int, uint64) {
	fi := fuse.FileInfo_t{Flags: flags}
	return f.OpenEx(name, &fi), fi.Fh
}

func (f *fuseFS) Release(name string, fh uint64) int {
	errc := f.FS.Release(name, fh)
	f.open.remove(fh) // after it is in the upload queue
	return errc
}

func (f *fuseFS) Create(name string, flags int, mode uint32) (int, uint64) {
	fi := fuse.FileInfo_t{Flags: flags}
	return f.CreateEx(name, mode, &fi), fi.Fh
}

func (f *fuseFS) Mkdir(name string, mode uint32) int {
	if !f.r.create(name) {
		return -fuse.EACCES
	}
	return f.FS.Mkdir(name, mode)
}

func (f *fuseFS) Symlink(target, link string) int {
	if !f.r.create(link) {
		return -fuse.EACCES
	}
	return f.FS.Symlink(target, link)
}

func (f *fuseFS) Rename(from, to string) int {
	if !f.r.rename(from, to) {
		return -fuse.EACCES
	}
	errc := f.FS.Rename(from, to)
	if errc == 0 {
		f.open.rename(from, to)
	}
	return errc
}

func (f *fuseFS) Unlink(name string) int {
	f.r.remove(name)
	return f.FS.Unlink(name)
}

// newHost prepares v for mounting, like rclone's cmount, but with r.
func newHost(r *homeRule, v *vfs.VFS, opt *mountlib.Options) (*fuseFS, *fuse.FileSystemHost) {
	r.attach(v)
	open := &openFiles{}
	if g, ok := v.Fs().(*guardedFs); ok {
		open = &g.open
	}
	open.use()
	f := &fuseFS{FS: cmount.NewFS(v, opt), r: r, open: open, ready: make(chan struct{}), gone: make(chan struct{})}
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
