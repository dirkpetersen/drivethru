package drive

import (
	"context"
	"errors"
	"os"
	"path"
	"slices"
	"strings"
	"sync"
	"time"

	rfs "github.com/rclone/rclone/fs"
	"github.com/rclone/rclone/vfs"
)

// hiddenNames are the snapshot folders that storage systems open by name but
// need not list. See snapshotDirs.
var hiddenNames = []string{".snap", ".snapshot", ".snapshots", ".zfs"}

// snapshots opens the snapshot folders that a server does not list. rclone
// takes every name from a listing, so it would say that they do not exist.
// The mounts call find before they look up a name. A folder that find has
// found is added to the listing of its parent that rclone gets, but not to
// what programs see: copying or deleting a folder must not include all its
// snapshots. Nothing in it can be changed: on Ceph, a new folder in .snap
// makes a snapshot, and removing one deletes it.
//
// A folder with such a name that the server does list is an ordinary one.
type snapshots struct {
	finding sync.Mutex // held by find, also while it asks the server

	mu      sync.Mutex
	found   map[string]bool      // paths on the drive
	missing map[string]time.Time // when the server said that there is none
}

const missingTime = time.Minute

// snapshotsOf returns those of the drive v, or nil.
func snapshotsOf(v *vfs.VFS) *guardedFs {
	f, _ := v.Fs().(*guardedFs)
	return f
}

// findSnapshot makes a hidden snapshot folder in the path name known to v.
func (f *guardedFs) findSnapshot(v *vfs.VFS, name string) {
	if f == nil || !strings.Contains(name, "/.") || f.inS3(name) {
		return
	}
	name = cleanName(name)
	parts := strings.Split(name, "/")
	i := slices.IndexFunc(parts, func(p string) bool { return slices.Contains(hiddenNames, p) })
	if i < 1 { // the first is the service
		return
	}
	s := &f.snaps
	if s.inside(name) {
		return
	}
	s.finding.Lock()
	defer s.finding.Unlock()
	if s.inside(name) {
		return
	}
	for ; i < len(parts); i++ {
		if !slices.Contains(hiddenNames, parts[i]) {
			continue
		}
		dir := strings.Join(parts[:i+1], "/")
		s.mu.Lock()
		t, ok := s.missing[dir]
		s.mu.Unlock()
		if ok && time.Since(t) < missingTime {
			continue
		}
		n, err := v.Stat(path.Dir(dir))
		if err != nil {
			return
		}
		parent, ok := n.(*vfs.Dir)
		if !ok {
			return
		}
		if _, err := parent.Stat(parts[i]); err == nil {
			continue // listed
		}
		_, err = f.Fs.List(context.Background(), dir)
		s.mu.Lock()
		switch {
		case err == nil:
			if s.found == nil {
				s.found = map[string]bool{}
			}
			s.found[dir] = true
		case errors.Is(err, rfs.ErrorDirNotFound) || errors.Is(err, os.ErrPermission):
			if s.missing == nil || len(s.missing) > 1000 {
				s.missing = map[string]time.Time{}
			}
			s.missing[dir] = time.Now()
		}
		s.mu.Unlock()
		if err == nil {
			parent.AddVirtual(parts[i], 0, true)
			return
		}
	}
}

// readOnly reports whether one of names is in a hidden snapshot folder, or is
// one.
func (f *guardedFs) readOnly(v *vfs.VFS, names ...string) bool {
	if f == nil {
		return false
	}
	for _, n := range names {
		f.findSnapshot(v, n)
		if f.snaps.inside(cleanName(n)) {
			return true
		}
	}
	return false
}

// hidden reports whether the folder dir must not show its entry name.
func (f *guardedFs) hidden(dir, name string) bool {
	if f == nil || !slices.Contains(hiddenNames, name) {
		return false
	}
	f.snaps.mu.Lock()
	defer f.snaps.mu.Unlock()
	return f.snaps.found[cleanName(dir+"/"+name)]
}

// inside reports whether the clean path name is a found folder or below one.
func (s *snapshots) inside(name string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.found) == 0 {
		return false
	}
	for ; name != "." && name != "" && name != "/"; name = path.Dir(name) {
		if s.found[name] {
			return true
		}
	}
	return false
}

// forgetSnapshots forgets what was found in dir, which is about to be renamed
// or removed. rclone would not remove a folder that has something in it.
func (f *guardedFs) forgetSnapshots(v *vfs.VFS, dir string) {
	if f == nil {
		return
	}
	dir = cleanName(dir)
	var gone []string
	f.snaps.mu.Lock()
	for n := range f.snaps.found {
		if strings.HasPrefix(n, dir+"/") {
			gone = append(gone, n)
			delete(f.snaps.found, n)
		}
	}
	f.snaps.mu.Unlock()
	for _, name := range gone {
		if n, err := v.Stat(path.Dir(name)); err == nil {
			if p, ok := n.(*vfs.Dir); ok {
				p.DelVirtual(path.Base(name))
			}
		}
	}
}

// add puts the found folders in dir into its listing.
func (s *snapshots) add(dir string, entries rfs.DirEntries) rfs.DirEntries {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.found) == 0 {
		return entries
	}
	for _, h := range hiddenNames {
		n := path.Join(dir, h)
		if !s.found[n] {
			continue
		}
		if slices.ContainsFunc(entries, func(e rfs.DirEntry) bool { return e.Remote() == n }) {
			delete(s.found, n) // the server lists it now
			continue
		}
		entries = append(entries, rfs.NewDir(n, time.Time{}))
	}
	return entries
}
