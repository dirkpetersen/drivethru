//go:build cmount

package drive

import (
	"errors"
	"fmt"
	"os"
	"sync"
	"time"

	"github.com/rclone/rclone/cmd/cmount" // WinFsp mount; needs -tags cmount
	"github.com/rclone/rclone/cmd/mountlib"
	"github.com/rclone/rclone/vfs"
	"github.com/winfsp/cgofuse/fuse"
)

func init() { mountFn = winMount }

// winFS is rclone's file system with the home rule in front.
type winFS struct {
	*cmount.FS
	r     *homeRule
	ready chan struct{}
	gone  chan struct{}
	once  sync.Once
}

func (f *winFS) Init()    { f.FS.Init(); close(f.ready) }
func (f *winFS) Destroy() { f.FS.Destroy(); f.once.Do(func() { close(f.gone) }) }

func (f *winFS) CreateEx(name string, mode uint32, fi *fuse.FileInfo_t) int {
	if !f.r.create(name) {
		fi.Fh = ^uint64(0)
		return -fuse.EACCES
	}
	return f.FS.CreateEx(name, mode, fi)
}

func (f *winFS) Create(name string, flags int, mode uint32) (int, uint64) {
	fi := fuse.FileInfo_t{Flags: flags}
	return f.CreateEx(name, mode, &fi), fi.Fh
}

func (f *winFS) Mkdir(name string, mode uint32) int {
	if !f.r.create(name) {
		return -fuse.EACCES
	}
	return f.FS.Mkdir(name, mode)
}

func (f *winFS) Rename(from, to string) int {
	if !f.r.rename(from, to) {
		return -fuse.EACCES
	}
	return f.FS.Rename(from, to)
}

func (f *winFS) Unlink(name string) int {
	f.r.remove(name)
	return f.FS.Unlink(name)
}

// winMount mounts like rclone's cmount, but with r, and it reports a drive
// that does not appear.
func winMount(r *homeRule) mountlib.MountFn {
	return func(v *vfs.VFS, point string, opt *mountlib.Options) (<-chan error, func() error, string, error) {
		if _, err := os.Stat(point + `\`); err == nil {
			return nil, nil, "", errors.New("the drive letter is in use")
		}
		r.attach(v)
		f := &winFS{FS: cmount.NewFS(v, opt), r: r, ready: make(chan struct{}), gone: make(chan struct{})}
		host := fuse.NewFileSystemHost(f)
		host.SetCapReaddirPlus(true)
		host.SetCapCaseInsensitive(v.Fs().Features().CaseInsensitive)
		if opt.CaseInsensitive.Valid {
			host.SetCapCaseInsensitive(opt.CaseInsensitive.Value)
		}
		args := []string{
			"-o", fmt.Sprintf("attr_timeout=%g", time.Duration(opt.AttrTimeout).Seconds()),
			"-o", "uid=-1", "-o", "gid=-1", "--FileSystemName=rclone",
			"--VolumePrefix=" + opt.VolumeName[1:], // WinFsp wants one backslash in front
		}
		for _, o := range opt.ExtraOptions {
			args = append(args, "-o", o)
		}
		ended := make(chan error, 1)
		go func() {
			defer func() {
				if p := recover(); p != nil { // cgofuse does so without WinFsp
					ended <- fmt.Errorf("mount failed: %v", p)
				}
			}()
			if !host.Mount(point, args) {
				ended <- errors.New("mount failed")
				return
			}
			ended <- nil
		}()
		unmount := func() error {
			select {
			case <-f.gone:
			default:
				if !host.Unmount() {
					return errors.New("host unmount failed")
				}
			}
			for range 1000 {
				if _, err := os.Stat(point + `\`); err != nil {
					break
				}
				time.Sleep(10 * time.Millisecond)
			}
			return nil
		}
		// Windows shows the drive slightly after Init, or it fails after it.
		for i, ready := 0, f.ready; ; {
			select {
			case err := <-ended:
				if err == nil {
					err = errors.New("the drive ended at once")
				}
				return nil, nil, "", err
			case <-ready:
				ready = nil
			case <-time.After(10 * time.Millisecond):
				if ready != nil {
					continue
				}
				if _, err := os.Stat(point + `\`); err == nil {
					return ended, unmount, point, nil
				}
				if i++; i == 1000 {
					unmount()
					return nil, nil, "", errors.New("the drive did not appear")
				}
			}
		}
	}
}
