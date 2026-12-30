package drive

import (
	"slices"
	"strings"
	"sync"
	"time"
)

// openFiles are the files that programs have open for writing, by handle.
// Only the file systems of mount_fuse.go keep it.
type openFiles struct {
	mu   sync.Mutex
	used bool // someone keeps it
	m    map[uint64]string
}

func (o *openFiles) use() {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.used, o.m = true, map[uint64]string{}
}

func (o *openFiles) add(fh uint64, name string) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.m[fh] = cleanName(name)
}

func (o *openFiles) remove(fh uint64) {
	o.mu.Lock()
	defer o.mu.Unlock()
	delete(o.m, fh)
}

func (o *openFiles) rename(from, to string) {
	o.mu.Lock()
	defer o.mu.Unlock()
	from, to = cleanName(from), cleanName(to)
	for fh, n := range o.m {
		if n == from {
			o.m[fh] = to
		}
	}
}

// below reports whether a file in the folder dir is open for writing. A
// program that just closed one gets a moment, because the system tells
// DriveThru later.
func (o *openFiles) below(dir string) bool {
	dir = cleanName(dir) + "/"
	for end := time.Now().Add(2 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		o.mu.Lock()
		found := false
		for _, n := range o.m {
			found = found || strings.HasPrefix(n, dir)
		}
		o.mu.Unlock()
		if !found || time.Now().After(end) {
			return found
		}
	}
}

// any reports whether a file is open for writing; known is false when
// nobody keeps the list.
func (o *openFiles) any() (open, known bool) {
	o.mu.Lock()
	defer o.mu.Unlock()
	return len(o.m) > 0, o.used
}

// names returns the files, sorted, without the temporary files of programs.
func (o *openFiles) names() []string {
	o.mu.Lock()
	defer o.mu.Unlock()
	var list []string
	for _, n := range o.m {
		if !isTemporary(n) {
			list = append(list, n)
		}
	}
	slices.Sort(list)
	return slices.Compact(list)
}

// Editing returns the files on the drive that a program has open for
// writing, for example in Word. It knows them on Windows and with macFUSE.
func (m *Mounted) Editing() []string { return m.f.open.names() }

const (
	uploadWait = time.Minute     // for saved files to reach the server
	closeWait  = 5 * time.Second // for programs to close files they wrote
	pausedWait = 300 * time.Millisecond
)

// settle waits until saved files are on the server, at most uploadWait.
// Files that are only open for reading do not matter: Explorer and virus
// scanners keep them open for a long time. (rclone's WaitForWriters waits
// for them.)
func (m *Mounted) settle() {
	start := time.Now()
	quiet := start // since when nothing waits for its upload
	for time.Since(start) < uploadWait {
		if m.f.g.UploadsPaused() {
			// The files that wait stay in the cache until the next connect.
			// Only what is on its way gets time to arrive whole, and a
			// moment between the content and the rename to its name.
			if m.f.underway.any() {
				quiet = time.Now()
			} else if time.Since(quiet) > pausedWait {
				return
			}
		} else if u := uploads(m.mp.VFS, m.f); u != (Uploads{}) {
			quiet = time.Now()
		} else {
			open, known := m.f.open.any()
			if !known {
				open = m.mp.VFS.Busy() // also counts reading
			}
			if !open || time.Since(quiet) > closeWait {
				return
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
}
