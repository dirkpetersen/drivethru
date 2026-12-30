package drive

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/pkg/sftp"
	rfs "github.com/rclone/rclone/fs"
	"github.com/rclone/rclone/vfs"
)

// History finds earlier versions of files in the snapshots that the storage
// system of a service keeps, or in the versions that a bucket keeps. It only
// reads.
type History struct {
	client *sftp.Client
	stop   func()
	base   string // real path of the service's folder

	bucket *bucketHistory // in place of client for a bucket
}

// snapshotDirs are the folders where storage systems show snapshots. Ceph
// does not list its .snap in the folder, but it opens by name.
var snapshotDirs = []string{".snapshot", ".snap", ".zfs/snapshot", ".snapshots"}

// Version is one earlier version of a file.
type Version struct {
	Snapshot string // name of the snapshot; "" for a version that a bucket keeps
	Size     int64
	Time     time.Time // when the file was last changed

	path   string
	object rfs.Object // in a bucket
}

// HistoryEntry is a file or a folder.
type HistoryEntry struct {
	Name     string
	Dir      bool
	Deleted  bool      // no longer there
	Versions []Version // newest first; not the current one
	Same     int       // number of snapshots with the current version
}

// OpenHistory reads the snapshots of the service folder root. cmd reaches the
// server (see Mount).
func OpenHistory(cmd []string, root string) (*History, error) {
	c, stop, err := openSFTP(cmd)
	if err != nil {
		return nil, err
	}
	if root == "" {
		root = "."
	}
	base, err := c.RealPath(root)
	if err != nil {
		stop()
		return nil, fmt.Errorf("finding %s: %w", root, err)
	}
	return &History{client: c, stop: stop, base: base}, nil
}

// Base is the real path of the service's folder on the server.
func (h *History) Base() string { return h.base }

// Close ends the connection.
func (h *History) Close() { h.stop() }

// Folder lists dir, relative to the service's folder: its folders, the files
// that have an earlier version, also those that were deleted, and then the
// other files. snapshots are those that have this folder, the newest first.
func (h *History) Folder(dir string) (list []HistoryEntry, snapshots []Snapshot, err error) {
	if h.bucket != nil {
		list, err = h.bucket.folder(dir)
		return list, nil, err
	}
	p := path.Join(h.base, dir)
	asked := p
	if _, err := h.client.Stat(p); err == nil {
		if real, err := h.client.RealPath(p); err == nil {
			p = real // snapshots are where the files really are
		}
	}
	now, err := h.client.ReadDir(p)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, nil, err
	}
	found := map[string]*HistoryEntry{}
	current := map[string]fs.FileInfo{}
	for _, i := range now {
		link := i.Mode()&fs.ModeSymlink != 0
		if link {
			// The snapshots have only the link, so a linked file is not listed.
			t, err := h.client.Stat(path.Join(p, i.Name()))
			if err != nil {
				continue
			}
			i = renamed{t, i.Name()}
		}
		current[i.Name()] = i
		if i.IsDir() {
			found[i.Name()] = &HistoryEntry{Name: i.Name(), Dir: true}
		} else if !link && i.Mode().IsRegular() {
			found[i.Name()] = &HistoryEntry{Name: i.Name()}
		}
	}
	snaps := h.snapshots(p)
	for _, s := range snaps {
		c := Snapshot{Name: s.name, dir: s.dir}
		if rel, ok := strings.CutPrefix(s.dir, strings.TrimSuffix(p, "/")+"/"); ok {
			c.Path = path.Join(dir, rel) // also when dir is a link
		} else if rel, ok := strings.CutPrefix(s.dir, strings.TrimSuffix(h.base, "/")+"/"); ok && p == asked {
			c.Path = rel
		}
		snapshots = append(snapshots, c)
		for _, i := range s.files {
			n := i.Name()
			cur := current[n]
			if !i.IsDir() && !i.Mode().IsRegular() || cur != nil && cur.IsDir() != i.IsDir() {
				continue
			}
			if !i.IsDir() && cur != nil && cur.Size() == i.Size() && cur.ModTime().Equal(i.ModTime()) {
				if e := found[n]; e != nil {
					e.Same++
				}
				continue // the current version
			}
			e := found[n]
			if e == nil {
				e = &HistoryEntry{Name: n, Dir: i.IsDir(), Deleted: cur == nil}
				found[n] = e
			}
			if e.Dir || slices.ContainsFunc(e.Versions, func(v Version) bool { return v.Size == i.Size() && v.Time.Equal(i.ModTime()) }) {
				continue
			}
			e.Versions = append(e.Versions, Version{Snapshot: s.name, Size: i.Size(), Time: i.ModTime(), path: path.Join(s.dir, n)})
		}
	}
	for _, e := range found {
		if slices.Contains([]string{".snapshot", ".snap", ".zfs", ".snapshots"}, e.Name) {
			continue
		}
		slices.SortFunc(e.Versions, func(a, b Version) int { return b.Time.Compare(a.Time) })
		list = append(list, *e)
	}
	sortEntries(list)
	return list, snapshots, nil
}

// sortEntries puts folders first, then the files that have an earlier version.
func sortEntries(list []HistoryEntry) {
	slices.SortFunc(list, func(a, b HistoryEntry) int {
		if a.Dir != b.Dir {
			if a.Dir {
				return -1
			}
			return 1
		}
		if old := len(a.Versions) > 0; !a.Dir && old != (len(b.Versions) > 0) {
			if old {
				return -1
			}
			return 1
		}
		return cmp.Or(cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)), cmp.Compare(a.Name, b.Name))
	})
}

// renamed is the target of a link under the name of the link.
type renamed struct {
	fs.FileInfo
	name string
}

func (r renamed) Name() string { return r.name }

type snapshot struct {
	name  string
	dir   string // the folder in this snapshot
	files []fs.FileInfo
}

// snapshots finds the snapshots of the folder p. Some systems show them in
// every folder, others only at the top of a volume, so it goes up from p until
// there are some that contain p.
func (h *History) snapshots(p string) []snapshot {
	for at := p; ; at = path.Dir(at) {
		rel := strings.TrimPrefix(p, at)
		for _, d := range snapshotDirs {
			root := path.Join(at, d)
			names, err := h.client.ReadDir(root)
			if err != nil {
				continue
			}
			var (
				mu    sync.Mutex
				wg    sync.WaitGroup
				limit = make(chan struct{}, 8)
				list  []snapshot
			)
			for _, n := range names {
				if !n.IsDir() {
					continue
				}
				wg.Go(func() {
					limit <- struct{}{}
					defer func() { <-limit }()
					for _, sub := range []string{"", "snapshot"} { // the second is snapper's
						dir := path.Join(root, n.Name(), sub, rel)
						if files, err := h.client.ReadDir(dir); err == nil && !(sub == "" && rel == "" && isSnapper(files)) {
							mu.Lock()
							list = append(list, snapshot{n.Name(), dir, files})
							mu.Unlock()
							return
						}
					}
				})
			}
			wg.Wait()
			if len(list) > 0 {
				slices.SortFunc(list, func(a, b snapshot) int { return newerSnapshot(a.name, b.name) })
				return list
			}
		}
		if at == path.Dir(at) {
			return nil
		}
	}
}

// newerSnapshot sorts names of snapshots, the newest first: by what follows
// the first digit, so _daily-2026-12-27 is newer than _weekly-2026-12-20.
func newerSnapshot(a, b string) int {
	date := func(s string) string { return s[max(0, strings.IndexAny(s, "0123456789")):] }
	return cmp.Or(cmp.Compare(date(b), date(a)), cmp.Compare(b, a))
}

// isSnapper reports whether files are those of a folder that snapper keeps
// per snapshot: info.xml next to the folder snapshot.
func isSnapper(files []fs.FileInfo) bool {
	has := func(name string, dir bool) bool {
		return slices.ContainsFunc(files, func(i fs.FileInfo) bool { return i.Name() == name && i.IsDir() == dir })
	}
	return has("info.xml", false) && has("snapshot", true)
}

// whileOK reads from r until ctx ends.
type whileOK struct {
	ctx context.Context
	r   io.Reader
}

func (w whileOK) Read(p []byte) (int, error) {
	if err := w.ctx.Err(); err != nil {
		return 0, err
	}
	return w.r.Read(p)
}

// Fetch copies v to the new local file name.
func (h *History) Fetch(ctx context.Context, v Version, name string) error {
	var in io.ReadCloser
	var err error
	if v.object != nil {
		in, err = v.object.Open(ctx)
		err = s3Error(err)
	} else {
		in, err = h.client.Open(v.path)
	}
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	n, err := io.Copy(out, whileOK{ctx, in})
	if err == nil && n != v.Size {
		err = fmt.Errorf("got %d of %d bytes", n, v.Size)
	}
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(name)
		return err
	}
	return os.Chtimes(name, v.Time, v.Time)
}

// MayStore reports whether the drive takes a file called name
// (service/folder/file).
func (m *Mounted) MayStore(name string) bool { return m.f.g.Held() == nil && m.f.home.allows(name) }

// Exists reports whether name is on the drive.
func (m *Mounted) Exists(name string) bool {
	_, err := m.mp.VFS.Stat(name)
	return err == nil
}

// Store writes the local file from to the drive as name, in place of a file
// that is there. It goes through the cache and the guard like every change. It
// does not use the mount: a program can freeze on a drive it serves itself.
func (m *Mounted) Store(from, name string) error {
	if !m.MayStore(name) {
		return fmt.Errorf("%s cannot be stored now", name)
	}
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	const flags = os.O_WRONLY | os.O_CREATE | os.O_TRUNC
	out, err := openFile(m.mp.VFS, name, flags, func() (vfs.Handle, error) {
		return m.mp.VFS.OpenFile(name, flags, 0o666)
	})
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	return err
}
