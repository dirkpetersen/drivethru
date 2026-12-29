package drive

import (
	"context"
	"errors"
	"path"
	"syscall"
	"time"

	"bazil.org/fuse"
	fusefs "bazil.org/fuse/fs"
	"github.com/rclone/rclone/cmd/mount" // FUSE mount
	"github.com/rclone/rclone/cmd/mountlib"
	"github.com/rclone/rclone/vfs"
)

func init() { mountFn = linuxMount }

// linuxFS is rclone's file system with the home rule in front.
type linuxFS struct {
	*mount.FS
	r      *homeRule
	server *fusefs.Server
}

// linuxDir is a folder. The server compares nodes, so it is a plain value
// without a pointer of its own: the same folder is always the same node.
type linuxDir struct {
	*mount.Dir
	fs *linuxFS
}

var errRefused = fuse.Errno(syscall.EACCES)

func (f *linuxFS) Root() (fusefs.Node, error) {
	n, err := f.FS.Root()
	return f.wrap(n), err
}

func (f *linuxFS) wrap(n fusefs.Node) fusefs.Node {
	if d, ok := n.(*mount.Dir); ok {
		return linuxDir{d, f}
	}
	return n
}

func (d linuxDir) name(leaf string) string { return path.Join(d.Dir.Dir.Path(), leaf) }

func (d linuxDir) Lookup(ctx context.Context, req *fuse.LookupRequest, resp *fuse.LookupResponse) (fusefs.Node, error) {
	n, err := d.Dir.Lookup(ctx, req, resp)
	return d.fs.wrap(n), err
}

func (d linuxDir) Create(ctx context.Context, req *fuse.CreateRequest, resp *fuse.CreateResponse) (fusefs.Node, fusefs.Handle, error) {
	if !d.fs.r.create(d.name(req.Name)) {
		return nil, nil, errRefused
	}
	return d.Dir.Create(ctx, req, resp)
}

func (d linuxDir) Mknod(ctx context.Context, req *fuse.MknodRequest) (fusefs.Node, error) {
	if !d.fs.r.create(d.name(req.Name)) {
		return nil, errRefused
	}
	return d.Dir.Mknod(ctx, req)
}

func (d linuxDir) Symlink(ctx context.Context, req *fuse.SymlinkRequest) (fusefs.Node, error) {
	if !d.fs.r.create(d.name(req.NewName)) {
		return nil, errRefused
	}
	return d.Dir.Symlink(ctx, req)
}

func (d linuxDir) Mkdir(ctx context.Context, req *fuse.MkdirRequest) (fusefs.Node, error) {
	if !d.fs.r.create(d.name(req.Name)) {
		return nil, errRefused
	}
	n, err := d.Dir.Mkdir(ctx, req)
	return d.fs.wrap(n), err
}

func (d linuxDir) Remove(ctx context.Context, req *fuse.RemoveRequest) error {
	if !req.Dir {
		d.fs.r.remove(d.name(req.Name))
	}
	return d.Dir.Remove(ctx, req)
}

// Rename does what rclone's does, which knows only its own folders.
func (d linuxDir) Rename(_ context.Context, req *fuse.RenameRequest, newDir fusefs.Node) error {
	to, ok := newDir.(linuxDir)
	if !ok {
		return fuse.Errno(syscall.EIO)
	}
	if !d.fs.r.rename(d.name(req.OldName), to.name(req.NewName)) {
		return errRefused
	}
	if err := d.Dir.Dir.Rename(req.OldName, req.NewName, to.Dir.Dir); err != nil {
		return errno(err)
	}
	// In the background, or it deadlocks (rclone issue 4977).
	go d.fs.server.InvalidateEntry(to, req.NewName)
	return nil
}

// errno is the error for the program that called.
func errno(err error) error {
	for e, n := range map[error]syscall.Errno{
		vfs.ENOENT: syscall.ENOENT, vfs.EEXIST: syscall.EEXIST, vfs.EPERM: syscall.EPERM, vfs.EROFS: syscall.EROFS,
		vfs.ENOTEMPTY: syscall.ENOTEMPTY, vfs.ENOSYS: syscall.ENOSYS, vfs.EINVAL: syscall.EINVAL,
	} {
		if errors.Is(err, e) {
			return fuse.Errno(n)
		}
	}
	return err
}

// linuxMount mounts like rclone's mount, but with r.
func linuxMount(r *homeRule) mountlib.MountFn {
	return func(v *vfs.VFS, point string, opt *mountlib.Options) (<-chan error, func() error, string, error) {
		if err := mountlib.CheckOverlap(v.Fs(), point); err != nil {
			return nil, nil, "", err
		}
		if err := mountlib.CheckAllowNonEmpty(point, opt); err != nil {
			return nil, nil, "", err
		}
		options := []fuse.MountOption{fuse.MaxReadahead(uint32(opt.MaxReadAhead)), fuse.Subtype("rclone"), fuse.FSName(opt.DeviceName)}
		if opt.AsyncRead {
			options = append(options, fuse.AsyncRead())
		}
		if opt.DefaultPermissions {
			options = append(options, fuse.DefaultPermissions())
		}
		if opt.DaemonTimeout != 0 {
			options = append(options, fuse.DaemonTimeout(time.Duration(opt.DaemonTimeout).String()))
		}
		c, err := fuse.Mount(point, options...)
		if err != nil {
			return nil, nil, "", err
		}
		r.attach(v)
		f := &linuxFS{FS: mount.NewFS(v, opt), r: r, server: fusefs.New(c, nil)}
		ended := make(chan error, 1)
		go func() {
			err := f.server.Serve(f)
			if closeErr := c.Close(); err == nil {
				err = closeErr
			}
			ended <- err
		}()
		return ended, func() error { return fuse.Unmount(point) }, point, nil
	}
}
