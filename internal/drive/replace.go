package drive

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"syscall"
	"time"

	rfs "github.com/rclone/rclone/fs"
	"github.com/rclone/rclone/vfs"
	"github.com/rclone/rclone/vfs/vfscache"
)

// Programs save by writing a new file and renaming it over the old one, or
// by deleting the old one first. In rclone 1.76.1 that can lose the new
// content without an error, when the old file is still open: both files then
// have the same name in rclone's cache, and what happens to the old one
// (cut to its size, closed, uploaded) happens to the new one. On Windows the
// cache cannot even rename over an open file. rclone only logs that.
//
// So before a name goes to another file or away, the old file gets another
// name in the cache (names.detach). Nothing is renamed on the server for this.

// names guards which file has which name on a drive.
type names struct {
	mu   sync.RWMutex // held for reading while a file is opened
	data sync.RWMutex // held for reading while a file is written; see access

	asideMu sync.Mutex
	aside   map[string]bool    // names of detached files; they are never uploaded
	gone    map[*vfs.File]bool // deleted or replaced, but still open
	closed  bool
}

// asideMark is in the cache names of detached files. After a crash such a
// file is uploaded under this name if it was still waiting for that.
const asideMark = ".replaced-"

func (n *names) isAside(name string) bool {
	if !strings.Contains(name, asideMark) {
		return false
	}
	n.asideMu.Lock()
	defer n.asideMu.Unlock()
	for a := range n.aside {
		if strings.HasPrefix(name, a) { // rclone adds .partial
			return true
		}
	}
	return false
}

func (n *names) set(aside string, on bool) {
	n.asideMu.Lock()
	defer n.asideMu.Unlock()
	if n.aside == nil {
		n.aside = map[string]bool{}
	}
	if on {
		n.aside[aside] = true
	} else {
		delete(n.aside, aside)
	}
}

func (n *names) setGone(f *vfs.File, on bool) {
	n.asideMu.Lock()
	defer n.asideMu.Unlock()
	if n.gone == nil {
		n.gone = map[*vfs.File]bool{}
	}
	if on {
		n.gone[f] = true
	} else {
		delete(n.gone, f)
	}
}

func (n *names) isGone(f *vfs.File) bool {
	n.asideMu.Lock()
	defer n.asideMu.Unlock()
	return n.gone[f]
}

func (n *names) close() {
	n.asideMu.Lock()
	defer n.asideMu.Unlock()
	n.closed = true
}

func (n *names) isClosed() bool {
	n.asideMu.Lock()
	defer n.asideMu.Unlock()
	return n.closed
}

func namesOf(v *vfs.VFS) *names {
	if g, ok := v.Fs().(*guardedFs); ok {
		return &g.names
	}
	return &names{} // Mount always has a guard
}

// cacheOf returns the file cache of v, which rclone does not export. It is
// nil when there is none. TestReplaceOpenFile fails when rclone renames it.
func cacheOf(v *vfs.VFS) *vfscache.Cache {
	f := reflect.ValueOf(v).Elem().FieldByName("cache")
	if !f.IsValid() || f.Type() != reflect.TypeFor[*vfscache.Cache]() {
		return nil
	}
	return (*vfscache.Cache)(f.UnsafePointer())
}

// writers is how many handles of f are open for writing. rclone does not
// export this either; -1 means that it cannot be found.
func writers(f *vfs.File) int {
	n := reflect.ValueOf(f).Elem().FieldByName("nwriters")
	if !n.IsValid() || n.Kind() != reflect.Struct {
		return -1
	}
	if n = n.FieldByName("v"); !n.IsValid() || !n.CanInt() {
		return -1
	}
	return int(n.Int())
}

// placeOf returns a function that puts f back where it is now. When a rename
// fails, rclone leaves f with its new name (rclone issue 10059), and what is
// saved then goes to the wrong file.
func placeOf(f *vfs.File) (restore func()) {
	field := func(name string) reflect.Value {
		v := reflect.ValueOf(f).Elem().FieldByName(name)
		if !v.IsValid() {
			return v
		}
		return reflect.NewAt(v.Type(), v.Addr().UnsafePointer()).Elem()
	}
	mu := field("mu")
	if !mu.IsValid() || mu.Type() != reflect.TypeFor[sync.RWMutex]() {
		return func() {}
	}
	lock := mu.Addr().Interface().(*sync.RWMutex)
	names := []string{"d", "dPath", "leaf"}
	old := make([]reflect.Value, len(names))
	lock.RLock()
	defer lock.RUnlock()
	for i, n := range names {
		v := field(n)
		if !v.IsValid() {
			return func() {}
		}
		old[i] = reflect.New(v.Type()).Elem()
		old[i].Set(v)
	}
	return func() {
		lock.Lock()
		defer lock.Unlock()
		for i, n := range names {
			field(n).Set(old[i])
		}
	}
}

// detach takes f off its name in the cache. Call done with whether the name
// now belongs to another file or to none; if not, f gets it back.
func (n *names) detach(c *vfscache.Cache, f *vfs.File) (done func(gone bool), err error) {
	name := f.CachePath()
	aside := fmt.Sprintf("%s%s%x", name, asideMark, time.Now().UnixNano())
	obj, _ := f.DirEntry().(rfs.Object)
	n.set(aside, true)
	if err := c.Rename(name, aside, obj); err != nil {
		if err := c.Rename(aside, name, obj); err != nil {
			rfs.Errorf(name, "could not undo: %v", err)
		}
		n.set(aside, false)
		return nil, err
	}
	return func(gone bool) {
		if !gone {
			if err := c.Rename(aside, name, obj); err != nil {
				rfs.Errorf(name, "could not undo: %v", err)
			}
			n.set(aside, false)
			return
		}
		n.setGone(f, true)
		if n.drop(c, f, aside) {
			return
		}
		go func() { // some program still has it open
			for !n.isClosed() && !n.drop(c, f, aside) {
				time.Sleep(200 * time.Millisecond)
			}
		}()
	}, nil
}

// drop removes a detached file from the cache when no program needs it. What
// a program still writes to a file that is gone is gone too, as on any disk.
func (n *names) drop(c *vfscache.Cache, f *vfs.File, aside string) bool {
	if writers(f) > 0 || (c.InUse(aside) && c.DirtyItem(aside) == nil) {
		return false
	}
	c.Remove(aside)
	n.set(aside, false)
	n.setGone(f, false)
	return true
}

// renameFile runs do, which renames from to to on v.
func renameFile(v *vfs.VFS, from, to string, do func() error) error {
	from, to = cleanName(from), cleanName(to)
	n, c := namesOf(v), cacheOf(v)
	n.mu.Lock()
	defer n.mu.Unlock()
	src, err := v.Stat(from)
	if c == nil || err != nil {
		return do()
	}
	oldPath := src.Path()
	file, ok := src.(*vfs.File)
	if !ok {
		// rclone skips files that are open but not yet in the cache, when
		// the cache has no such folder.
		for _, field := range []string{"root", "metaRoot"} {
			if r := reflect.ValueOf(c).Elem().FieldByName(field); r.IsValid() && r.Kind() == reflect.String && r.String() != "" {
				os.MkdirAll(filepath.Join(r.String(), filepath.FromSlash(oldPath)), 0o700)
			}
		}
		return do()
	}
	done := func(bool) {}
	if t, err := v.Stat(to); err == nil && t != src {
		if old, ok := t.(*vfs.File); ok {
			if done, err = n.detach(c, old); err != nil {
				rfs.Errorf(to, "not replaced: %v", err)
				return syscall.EIO
			}
		}
	}
	oldPath = file.CachePath()
	restore := placeOf(file)
	saved := c.Exists(oldPath)
	if err := do(); err != nil {
		done(false)
		restore()
		return err
	}
	switch now := file.CachePath(); {
	case now == oldPath:
	case !saved: // rclone skips this one too
		obj, _ := file.DirEntry().(rfs.Object)
		err = c.Rename(oldPath, now, obj)
	case !c.Exists(now):
		err = syscall.EIO // rclone has logged why
	}
	done(true)
	if err != nil {
		rfs.Errorf(to, "the new content did not get its name in the cache: %v", err)
		return syscall.EIO
	}
	return nil
}

// removeFile runs do, which deletes the file name on v.
func removeFile(v *vfs.VFS, name string, do func() error) error {
	n, c := namesOf(v), cacheOf(v)
	n.mu.Lock()
	defer n.mu.Unlock()
	node, err := v.Stat(cleanName(name))
	f, ok := node.(*vfs.File)
	if c == nil || err != nil || !ok {
		return do()
	}
	done, err := n.detach(c, f)
	if err != nil {
		rfs.Errorf(name, "not deleted: %v", err)
		return syscall.EIO
	}
	err = do()
	done(err == nil)
	return err
}
