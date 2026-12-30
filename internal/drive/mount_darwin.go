package drive

import (
	"bytes"
	"context"
	"fmt"
	"net"
	"os"
	"os/exec"
	"sync/atomic"
	"time"

	"github.com/go-git/go-billy/v5"
	"github.com/rclone/rclone/cmd/mountlib"
	"github.com/rclone/rclone/cmd/serve/nfs"
	"github.com/rclone/rclone/vfs"
	gonfs "github.com/willscott/go-nfs"
)

func init() { mountFn = macMount }

// macFS is rclone's file system with the home rule in front.
type macFS struct {
	*nfs.FS
	r    *homeRule
	v    *vfs.VFS
	left *leftovers
}

func (f macFS) Create(name string) (billy.File, error) {
	if !f.r.create(name) {
		return nil, os.ErrPermission
	}
	return f.open(name, os.O_RDWR|os.O_CREATE|os.O_TRUNC, func() (billy.File, error) { return f.FS.Create(name) })
}

func (f macFS) OpenFile(name string, flag int, perm os.FileMode) (billy.File, error) {
	if flag&os.O_CREATE != 0 && !f.r.create(name) {
		return nil, os.ErrPermission
	}
	return f.open(name, flag, func() (billy.File, error) { return f.FS.OpenFile(name, flag, perm) })
}

func (f macFS) Open(name string) (billy.File, error) {
	return f.open(name, os.O_RDONLY, func() (billy.File, error) { return f.FS.Open(name) })
}

func (f macFS) open(name string, flags int, do func() (billy.File, error)) (billy.File, error) {
	return openFile(f.v, name, flags, func() (vfs.Handle, error) {
		b, err := do()
		if err != nil {
			return nil, err
		}
		h, ok := b.(vfs.Handle)
		if !ok {
			b.Close()
			return nil, os.ErrInvalid
		}
		return h, nil
	})
}

func (f macFS) MkdirAll(name string, perm os.FileMode) error {
	if !f.r.create(name) {
		return os.ErrPermission
	}
	return f.FS.MkdirAll(name, perm)
}

func (f macFS) Symlink(target, link string) error {
	if !f.r.create(link) {
		return os.ErrPermission
	}
	return f.FS.Symlink(target, link)
}

func (f macFS) Rename(from, to string) error {
	if !f.r.rename(from, to) {
		return os.ErrPermission
	}
	err := renameFile(f.v, from, to, func() error { return f.FS.Rename(from, to) })
	if err == nil {
		f.left.renamed(from, to)
	}
	return err
}

func (f macFS) Remove(name string) error {
	f.r.remove(name)
	err := removeFile(f.v, name, func() error { return f.FS.Remove(name) })
	if err == nil {
		f.left.removed(name)
	}
	return err
}

// macHandler gives the NFS server macFS where rclone's handler has its own
// file system.
type macHandler struct {
	gonfs.Handler
	r    *homeRule
	v    *vfs.VFS
	left *leftovers
}

func (h macHandler) wrap(f billy.Filesystem) billy.Filesystem {
	if n, ok := f.(*nfs.FS); ok {
		return macFS{n, h.r, h.v, h.left}
	}
	return f
}

func unwrap(f billy.Filesystem) billy.Filesystem {
	if m, ok := f.(macFS); ok {
		return m.FS
	}
	return f
}

func (h macHandler) Mount(ctx context.Context, c net.Conn, req gonfs.MountRequest) (gonfs.MountStatus, billy.Filesystem, []gonfs.AuthFlavor) {
	s, f, a := h.Handler.Mount(ctx, c, req)
	return s, h.wrap(f), a
}

func (h macHandler) Change(f billy.Filesystem) billy.Change { return h.Handler.Change(unwrap(f)) }

func (h macHandler) FSStat(ctx context.Context, f billy.Filesystem, s *gonfs.FSStat) error {
	return h.Handler.FSStat(ctx, unwrap(f), s)
}

func (h macHandler) ToHandle(f billy.Filesystem, p []string) []byte {
	return h.Handler.ToHandle(unwrap(f), p)
}

func (h macHandler) FromHandle(b []byte) (billy.Filesystem, []string, error) {
	f, p, err := h.Handler.FromHandle(b)
	return h.wrap(f), p, err
}

func (h macHandler) InvalidateHandle(f billy.Filesystem, b []byte) error {
	return h.Handler.InvalidateHandle(unwrap(f), b)
}

// macMount mounts like rclone's nfsmount, but with r.
func macMount(r *homeRule) mountlib.MountFn {
	return func(v *vfs.VFS, point string, opt *mountlib.Options) (<-chan error, func() error, string, error) {
		r.attach(v)
		h, err := nfs.NewHandler(context.Background(), v, &nfs.Opt)
		if err != nil {
			return nil, nil, "", err
		}
		l, err := net.Listen("tcp", "localhost:")
		if err != nil {
			return nil, nil, "", err
		}
		left := &leftovers{}
		ended := make(chan error, 2)
		go func() { ended <- gonfs.Serve(l, macHandler{h, r, v, left}) }()
		_, port, err := net.SplitHostPort(l.Addr().String())
		if err != nil {
			l.Close()
			return nil, nil, "", err
		}
		args := []string{"-o", "port=" + port, "-o", "mountport=" + port, "-o", "tcp"}
		for _, o := range opt.ExtraOptions {
			args = append(args, "-o", o)
		}
		if out, err := exec.Command("mount", append(args, "localhost:/", point)...).CombinedOutput(); err != nil {
			l.Close()
			return nil, nil, "", fmt.Errorf("%s: failed to mount NFS volume: %w", bytes.TrimSpace(out), err)
		}
		var outside atomic.Bool // unmounted by someone else, e.g. in Finder
		nfs.OnUnmountFunc = func() {
			outside.Store(true)
			select {
			case ended <- nil:
			default:
			}
		}
		unmount := func() error {
			if outside.Load() {
				left.clean(v, 10*time.Second)
				return nil
			}
			out, err := exec.Command("diskutil", "umount", "force", point).CombinedOutput()
			closeErr := l.Close()
			if err != nil {
				return fmt.Errorf("%s: failed to unmount the NFS volume: %w", bytes.TrimSpace(out), err)
			}
			left.clean(v, 10*time.Second)
			return closeErr
		}
		return ended, unmount, point, nil
	}
}
