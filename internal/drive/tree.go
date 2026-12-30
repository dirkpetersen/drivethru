package drive

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/rclone/rclone/fs/config"
	"github.com/rclone/rclone/lib/diskusage"
)

// Snapshot is a folder as it was at one time.
type Snapshot struct {
	Name string // of the snapshot
	Path string // of the folder in it, below the service's folder; "" when the drive cannot show it

	dir string // on the server
}

// Tree is all that is in a folder of a snapshot.
type Tree struct {
	Files  []TreeFile
	Dirs   []string // relative; each after the one it is in
	Bytes  int64
	Links  int   // links and the like, which are not restored
	Unread int   // folders that the user may not read
	Err    error // of the first of those
}

// TreeFile is a file of a Tree. Name is relative.
type TreeFile struct {
	Name string
	Version
}

// maxTree is how many files a Tree can have.
const maxTree = 200_000

// treeWorkers read from the server at the same time.
const treeWorkers = 8

// Tree reads which files s has.
func (h *History) Tree(ctx context.Context, s Snapshot) (*Tree, error) {
	if h.bucket != nil { // it has no snapshots: see bucketHistory
		return nil, errors.New("whole folders cannot be restored from a bucket")
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var (
		t      = &Tree{}
		mu     sync.Mutex
		wg     sync.WaitGroup
		limit  = make(chan struct{}, treeWorkers)
		failed error
		walk   func(rel string)
	)
	walk = func(rel string) {
		limit <- struct{}{}
		var list []fs.FileInfo
		err := ctx.Err()
		if err == nil {
			list, err = h.client.ReadDir(path.Join(s.dir, rel))
		}
		<-limit
		mu.Lock()
		defer mu.Unlock()
		if err != nil {
			if rel == "" {
				failed = err
			}
			t.Unread++
			if t.Err == nil {
				t.Err = err
			}
			return
		}
		for _, i := range list {
			n := path.Join(rel, i.Name())
			switch {
			case i.IsDir() && slices.Contains(hiddenNames, i.Name()):
			case i.IsDir():
				t.Dirs = append(t.Dirs, n)
				wg.Go(func() { walk(n) })
			case i.Mode().IsRegular():
				t.Files = append(t.Files, TreeFile{n, Version{Snapshot: s.Name, Size: i.Size(), Time: i.ModTime(), path: path.Join(s.dir, n)}})
				t.Bytes += i.Size()
			default:
				t.Links++
			}
		}
		if len(t.Files)+len(t.Dirs) > maxTree && failed == nil {
			failed = fmt.Errorf("this folder has more than %d files. Restore a smaller folder in it, or ask your IT support", maxTree)
			cancel()
		}
	}
	wg.Go(func() { walk("") })
	wg.Wait()
	if failed == nil {
		failed = ctx.Err()
	}
	if failed != nil {
		return nil, failed
	}
	slices.Sort(t.Dirs)
	slices.SortFunc(t.Files, func(a, b TreeFile) int { return cmp.Compare(a.Name, b.Name) })
	return t, nil
}

// Place is where a Tree goes to. Names are relative to it.
type Place interface {
	Ready() error            // not nil when nothing more can be stored
	Exists(name string) bool // files, folders and all else
	Mkdir(name string) error // name is "" for the place itself; fine when it is there
	Dir() string             // a folder on the disk that the files need space on
	Put(h *History, ctx context.Context, v Version, name string) error
}

// Restored says what became of a Tree.
type Restored struct {
	Files  int
	Bytes  int64
	There  int   // not touched, because something with that name is there
	Failed int   // could not be read or stored
	Err    error // of the first of those
}

// RestoreTree stores the files of t in p. It never replaces anything. say is
// called after each file. When ctx ends or p is not ready any more it stops
// and returns the error; what is restored stays.
func (h *History) RestoreTree(ctx context.Context, t *Tree, p Place, say func(Restored)) (r Restored, err error) {
	if err := p.Ready(); err != nil {
		return r, err
	}
	if err := enoughSpace(t, p.Dir()); err != nil {
		return r, err
	}
	fail := func(name string, err error) {
		r.Failed++
		if r.Err == nil {
			r.Err = fmt.Errorf("%s: %w", name, err)
		}
	}
	if err := p.Mkdir(""); err != nil {
		return r, err
	}
	for _, d := range t.Dirs {
		if err := ctx.Err(); err != nil {
			return r, err
		}
		if err := p.Mkdir(d); err != nil {
			fail(d, err)
		}
	}
	var (
		mu     sync.Mutex
		wg     sync.WaitGroup
		files  = make(chan TreeFile)
		stop   error
		names  = map[string]bool{}
		ignore = runtime.GOOS != "linux" // case
	)
	for range treeWorkers {
		wg.Go(func() {
			for f := range files {
				var err error
				there := p.Exists(f.Name)
				if !there {
					err = p.Put(h, ctx, f.Version, f.Name)
				}
				mu.Lock()
				switch {
				case there:
					r.There++
				case err != nil && ctx.Err() == nil:
					fail(f.Name, err)
				case err == nil:
					r.Files++
					r.Bytes += f.Size
				}
				say(r)
				mu.Unlock()
			}
		})
	}
	for _, f := range t.Files {
		if stop = ctx.Err(); stop == nil {
			stop = p.Ready()
		}
		if stop != nil {
			break
		}
		key := f.Name
		if ignore {
			key = strings.ToLower(key)
		}
		if names[key] { // the second would replace the first
			mu.Lock()
			fail(f.Name, errors.New("another file has the same name with other capital letters"))
			mu.Unlock()
			continue
		}
		names[key] = true
		files <- f
	}
	close(files)
	wg.Wait()
	if stop == nil {
		stop = ctx.Err()
	}
	return r, stop
}

// enoughSpace checks the disk of dir. Files for the drive wait in the cache
// until they are uploaded, and each is first fetched to a temporary file.
func enoughSpace(t *Tree, dir string) error {
	var sizes []int64
	for _, f := range t.Files {
		sizes = append(sizes, f.Size)
	}
	slices.Sort(sizes)
	need := t.Bytes + 2<<30
	for _, n := range sizes[max(0, len(sizes)-treeWorkers):] {
		need += n
	}
	d, err := diskusage.New(dir)
	if err != nil {
		return nil // unknown
	}
	if int64(d.Available) < need {
		return fmt.Errorf("this computer needs %.1f GiB of free disk space for this folder, and has %.1f GiB", float64(need)/(1<<30), float64(d.Available)/(1<<30))
	}
	return nil
}

// drivePlace is a folder on the drive.
type drivePlace struct {
	m     *Mounted
	name  string
	alive func() bool
}

// Place is the folder name (service/folder) of the drive. alive reports
// whether the drive is still the one that is connected.
func (m *Mounted) Place(name string, alive func() bool) Place { return drivePlace{m, name, alive} }

func (p drivePlace) Ready() error {
	switch {
	case !p.alive():
		return errors.New("the drive was disconnected")
	case p.m.f.g.Held() != nil:
		return errors.New("DriveThru holds back all changes, because files look encrypted. Answer that first: see the menu")
	}
	return nil
}

func (p drivePlace) Dir() string             { return config.GetCacheDir() }
func (p drivePlace) Exists(name string) bool { return p.m.Exists(path.Join(p.name, name)) }

func (p drivePlace) Mkdir(name string) error {
	name = path.Join(p.name, name)
	if p.m.Exists(name) {
		return nil
	}
	if !p.m.MayStore(name) {
		return errors.New("this folder cannot be made here. New files are not stored in home directories")
	}
	return p.m.mp.VFS.MkdirAll(name, 0o777)
}

func (p drivePlace) Put(h *History, ctx context.Context, v Version, name string) error {
	dir, err := os.MkdirTemp("", "drivethru-restore-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	file := filepath.Join(dir, "file")
	if err := h.Fetch(ctx, v, file); err != nil {
		return err
	}
	name = path.Join(p.name, name)
	if err := p.Ready(); err != nil {
		return err
	}
	if p.m.Exists(name) { // made meanwhile
		return errors.New("a file with this name was just made")
	}
	if err := p.m.Store(file, name); err != nil {
		return err
	}
	return p.m.mp.VFS.Chtimes(name, time.Now(), v.Time)
}

// LocalPlace is a folder on this computer. safe turns a name from the server
// into one that this computer allows.
type LocalPlace struct {
	Folder string
	Safe   func(string) string
}

func (p LocalPlace) path(name string) string {
	parts := []string{p.Folder}
	for _, n := range strings.Split(name, "/") {
		if n != "" {
			parts = append(parts, p.Safe(n))
		}
	}
	return filepath.Join(parts...)
}

func (p LocalPlace) Ready() error { return nil }
func (p LocalPlace) Dir() string  { return filepath.Dir(p.Folder) }

func (p LocalPlace) Exists(name string) bool {
	_, err := os.Lstat(p.path(name))
	return err == nil
}

func (p LocalPlace) Mkdir(name string) error { return os.MkdirAll(p.path(name), 0o755) }

func (p LocalPlace) Put(h *History, ctx context.Context, v Version, name string) error {
	return h.Fetch(ctx, v, p.path(name))
}
