package drive

import (
	"errors"
	"io"
	"os"
	"sync/atomic"

	rfs "github.com/rclone/rclone/fs"
	"github.com/rclone/rclone/lib/ranges"
	"github.com/rclone/rclone/vfs"
	"github.com/rclone/rclone/vfs/vfscache"
)

// rclone opens a file in its cache at the first read or write, and then cuts
// it to the size it had a moment before. What another program writes in that
// moment is lost, and zeros are uploaded in its place (rclone issue 10698).
// Virus scanners and Explorer open files while they are written, so nothing
// may be written during a first read or write.

// access is what one handle does with its file.
type access struct {
	n      *names
	c      *vfscache.Cache
	file   *vfs.File
	opened atomic.Bool // in the cache
}

func newAccess(v *vfs.VFS, node vfs.Node) *access {
	f, _ := node.(*vfs.File)
	return &access{n: namesOf(v), c: cacheOf(v), file: f}
}

// read runs do, which reads. first must read zero bytes at the start, and
// reports whether that worked: it does not while the file is empty.
func (a *access) read(first func() bool, do func()) {
	if !a.opened.Load() {
		a.n.data.Lock()
		if !first() {
			defer a.n.data.Unlock()
			do()
			return
		}
		a.opened.Store(true)
		a.n.data.Unlock()
	}
	do() // may download for a long time
}

var errNotKept = errors.New("the cache did not keep what was written")

// write runs do, which writes size bytes at off; nothing must write zero
// bytes. It checks that the cache still has the file: rclone removes it when
// the file changed on the server, also while it is open, and then loses what
// is written without an error (rclone issue 10186).
func (a *access) write(off func() int64, size int, nothing, do func() error) error {
	if a.c == nil || a.file == nil || a.n.isGone(a.file) {
		a.n.data.Lock()
		defer a.n.data.Unlock()
		return do()
	}
	if err := a.prepare(nothing); err != nil {
		return err
	}
	if err := a.download(off(), size); err != nil {
		return err
	}
	a.n.data.RLock()
	defer a.n.data.RUnlock()
	if err := do(); err != nil {
		return err
	}
	if !a.c.Exists(a.file.CachePath()) && !a.n.isGone(a.file) {
		rfs.Errorf(a.file.Path(), "%v", errNotKept)
		return errNotKept
	}
	return nil
}

// prepare opens the file in the cache and marks it as changed. Until rclone
// knows that, a read cuts it to the size on the server, also in the middle
// of a write.
func (a *access) prepare(nothing func() error) error {
	if a.opened.Load() && a.c.DirtyItem(a.file.CachePath()) != nil {
		return nil
	}
	a.n.data.Lock()
	defer a.n.data.Unlock()
	if err := nothing(); err != nil {
		return err
	}
	a.opened.Store(true)
	a.c.Item(a.file.CachePath()).Dirty()
	return nil
}

// download waits until the cache has the part of the file that is about to
// be overwritten. Otherwise rclone, when it is downloading that part for
// another program, can put the old content over the new.
func (a *access) download(off int64, size int) error {
	item := a.c.Item(a.file.CachePath())
	end, err := item.GetSize()
	if err != nil {
		return err
	}
	part := ranges.Range{Pos: off, Size: min(int64(size), end-off)}
	if part.Size <= 0 || item.HasRange(part) {
		return nil
	}
	_, err = item.ReadAt(make([]byte, part.Size), off)
	if err == io.EOF {
		return nil
	}
	return err
}

// alone runs do while nothing is written on the drive.
func (n *names) alone(do func()) {
	n.data.Lock()
	defer n.data.Unlock()
	do()
}

// handle is a vfs.Handle that follows the rules of access.
type handle struct {
	vfs.Handle
	*access
}

func newHandle(v *vfs.VFS, h vfs.Handle) vfs.Handle {
	return &handle{h, newAccess(v, h.Node())}
}

func (h *handle) first() bool {
	_, err := h.Handle.ReadAt(nil, 0)
	return err == nil
}

func (h *handle) nothing() error {
	_, err := h.Handle.WriteAt(nil, 0)
	return err
}

func (h *handle) offset() int64 {
	off, err := h.Handle.Seek(0, io.SeekCurrent)
	if err != nil {
		return 0
	}
	return off
}

func (h *handle) Read(b []byte) (n int, err error) {
	h.read(h.first, func() { n, err = h.Handle.Read(b) })
	return n, err
}

func (h *handle) ReadAt(b []byte, off int64) (n int, err error) {
	h.read(h.first, func() { n, err = h.Handle.ReadAt(b, off) })
	return n, err
}

func (h *handle) Write(b []byte) (n int, err error) {
	err = h.write(h.offset, len(b), h.nothing, func() error { n, err = h.Handle.Write(b); return err })
	return n, err
}

func (h *handle) WriteAt(b []byte, off int64) (n int, err error) {
	err = h.write(func() int64 { return off }, len(b), h.nothing, func() error { n, err = h.Handle.WriteAt(b, off); return err })
	return n, err
}

func (h *handle) WriteString(s string) (int, error) { return h.Write([]byte(s)) }

func (h *handle) Truncate(size int64) (err error) {
	h.n.alone(func() { err = h.Handle.Truncate(size) })
	return err
}

var _ io.ReaderAt = (*handle)(nil)

// openFile opens a file of v for DriveThru's file systems.
func openFile(v *vfs.VFS, name string, flags int, open func() (vfs.Handle, error)) (h vfs.Handle, err error) {
	opening(v, name, flags, func() { h, err = open() })
	if err != nil || h.Node() == nil || h.Node().IsDir() {
		return h, err
	}
	return newHandle(v, h), nil
}

// opening runs do, which opens the file name, but not halfway through a
// rename, and alone when that cuts the file.
func opening(v *vfs.VFS, name string, flags int, do func()) {
	v.Stat(cleanName(name)) // may ask the server, so before the locks
	n := namesOf(v)
	n.mu.RLock()
	defer n.mu.RUnlock()
	if flags&(os.O_TRUNC|os.O_CREATE) != 0 {
		n.alone(do)
		return
	}
	do()
}
