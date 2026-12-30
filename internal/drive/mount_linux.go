package drive

import (
	"context"
	"errors"
	"os"
	"path"
	"slices"
	"sync/atomic"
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
	snaps  *guardedFs // finds hidden snapshot folders
	server *fusefs.Server
	open   openFiles // for writing
	last   atomic.Uint64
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
	if d, ok := n.(*mount.File); ok {
		return linuxFile{d, f}
	}
	return n
}

// linuxFile is a file, a plain value like linuxDir.
type linuxFile struct {
	*mount.File
	fs *linuxFS
}

func (l linuxFile) Open(ctx context.Context, req *fuse.OpenRequest, resp *fuse.OpenResponse) (fusefs.Handle, error) {
	if !req.Flags.IsReadOnly() && l.fs.snaps.readOnly(l.VFS(), l.Path()) {
		return nil, errRefused
	}
	var h fusefs.Handle
	var err error
	opening(l.VFS(), l.Path(), int(req.Flags), func() { h, err = l.File.Open(ctx, req, resp) })
	if err != nil {
		return nil, err
	}
	return l.fs.handle(h, !req.Flags.IsReadOnly()), nil
}

func (l linuxFile) Setattr(ctx context.Context, req *fuse.SetattrRequest, resp *fuse.SetattrResponse) error {
	if l.fs.snaps.readOnly(l.VFS(), l.Path()) {
		return errRefused
	}
	if !req.Valid.Size() {
		return l.File.Setattr(ctx, req, resp)
	}
	var err error
	namesOf(l.VFS()).alone(func() { err = l.File.Setattr(ctx, req, resp) })
	return err
}

// linuxHandle is a file that is open for writing.
type linuxHandle struct {
	*mount.FileHandle
	fs *linuxFS
	id uint64
}

func (f *linuxFS) handle(h fusefs.Handle, write bool) fusefs.Handle {
	m, ok := h.(*mount.FileHandle)
	if !ok {
		return h
	}
	m = &mount.FileHandle{Handle: newHandle(m.Node().VFS(), m.Handle)}
	if !write {
		return m
	}
	id := f.last.Add(1)
	f.open.add(id, m.Node().Path())
	return &linuxHandle{m, f, id}
}

func (h *linuxHandle) Release(ctx context.Context, req *fuse.ReleaseRequest) error {
	err := h.FileHandle.Release(ctx, req)
	h.fs.open.remove(h.id)
	return err
}

func (d linuxDir) name(leaf string) string { return path.Join(d.Dir.Dir.Path(), leaf) }

func (d linuxDir) Lookup(ctx context.Context, req *fuse.LookupRequest, resp *fuse.LookupResponse) (fusefs.Node, error) {
	d.fs.snaps.findSnapshot(d.VFS(), d.name(req.Name))
	n, err := d.Dir.Lookup(ctx, req, resp)
	return d.fs.wrap(n), err
}

func (d linuxDir) ReadDirAll(ctx context.Context) ([]fuse.Dirent, error) {
	list, err := d.Dir.ReadDirAll(ctx)
	return slices.DeleteFunc(list, func(e fuse.Dirent) bool { return d.fs.snaps.hidden(d.Dir.Dir.Path(), e.Name) }), err
}

func (d linuxDir) Setattr(ctx context.Context, req *fuse.SetattrRequest, resp *fuse.SetattrResponse) error {
	if d.fs.snaps.readOnly(d.VFS(), d.Dir.Dir.Path()) {
		return errRefused
	}
	return d.Dir.Setattr(ctx, req, resp)
}

func (d linuxDir) Create(ctx context.Context, req *fuse.CreateRequest, resp *fuse.CreateResponse) (fusefs.Node, fusefs.Handle, error) {
	if d.fs.snaps.readOnly(d.VFS(), d.name(req.Name)) || !d.fs.r.create(d.name(req.Name)) {
		return nil, nil, errRefused
	}
	var n fusefs.Node
	var h fusefs.Handle
	var err error
	opening(d.VFS(), d.name(req.Name), os.O_CREATE, func() { n, h, err = d.Dir.Create(ctx, req, resp) })
	if err != nil {
		return n, h, err
	}
	return d.fs.wrap(n), d.fs.handle(h, true), nil
}

func (d linuxDir) Mknod(ctx context.Context, req *fuse.MknodRequest) (fusefs.Node, error) {
	if d.fs.snaps.readOnly(d.VFS(), d.name(req.Name)) || !d.fs.r.create(d.name(req.Name)) {
		return nil, errRefused
	}
	n, err := d.Dir.Mknod(ctx, req)
	return d.fs.wrap(n), err
}

func (d linuxDir) Symlink(ctx context.Context, req *fuse.SymlinkRequest) (fusefs.Node, error) {
	if d.fs.snaps.readOnly(d.VFS(), d.name(req.NewName)) || !d.fs.r.create(d.name(req.NewName)) {
		return nil, errRefused
	}
	n, err := d.Dir.Symlink(ctx, req)
	return d.fs.wrap(n), err
}

func (d linuxDir) Mkdir(ctx context.Context, req *fuse.MkdirRequest) (fusefs.Node, error) {
	if d.fs.snaps.readOnly(d.VFS(), d.name(req.Name)) || !d.fs.r.create(d.name(req.Name)) {
		return nil, errRefused
	}
	n, err := d.Dir.Mkdir(ctx, req)
	return d.fs.wrap(n), err
}

func (d linuxDir) Remove(ctx context.Context, req *fuse.RemoveRequest) error {
	if d.fs.snaps.readOnly(d.VFS(), d.name(req.Name)) {
		return errRefused
	}
	if req.Dir {
		d.fs.snaps.forgetSnapshots(d.VFS(), d.name(req.Name))
		return d.Dir.Remove(ctx, req)
	}
	d.fs.r.remove(d.name(req.Name))
	err := removeFile(d.VFS(), d.name(req.Name), func() error { return d.Dir.Remove(ctx, req) })
	if err != nil {
		return errno(err)
	}
	return nil
}

// Rename does what rclone's does, which knows only its own folders.
func (d linuxDir) Rename(_ context.Context, req *fuse.RenameRequest, newDir fusefs.Node) error {
	to, ok := newDir.(linuxDir)
	if !ok {
		return fuse.Errno(syscall.EIO)
	}
	if d.fs.snaps.apart(d.name(req.OldName), to.name(req.NewName)) {
		return fuse.Errno(syscall.EXDEV)
	}
	if d.fs.snaps.readOnly(d.VFS(), d.name(req.OldName), to.name(req.NewName)) || !d.fs.r.rename(d.name(req.OldName), to.name(req.NewName)) {
		return errRefused
	}
	if d.fs.open.below(d.name(req.OldName)) { // rclone would lose what is written there
		return fuse.Errno(syscall.EBUSY)
	}
	d.fs.snaps.forgetSnapshots(d.VFS(), d.name(req.OldName))
	err := renameFile(d.VFS(), d.name(req.OldName), to.name(req.NewName), func() error {
		return d.Dir.Dir.Rename(req.OldName, req.NewName, to.Dir.Dir)
	})
	if err != nil {
		return errno(err)
	}
	d.fs.open.rename(d.name(req.OldName), to.name(req.NewName))
	// In the background, or it deadlocks (rclone issue 4977).
	go d.fs.server.InvalidateEntry(to, req.NewName)
	return nil
}

// errno is the error for the program that called.
func errno(err error) error {
	if n, ok := err.(syscall.Errno); ok { // from renameFile
		return fuse.Errno(n)
	}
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
		f := &linuxFS{FS: mount.NewFS(v, opt), r: r, snaps: snapshotsOf(v), server: fusefs.New(c, nil)}
		f.open.use()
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
