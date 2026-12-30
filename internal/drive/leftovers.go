package drive

import (
	"path"
	"regexp"
	"strings"
	"sync"
	"time"

	rfs "github.com/rclone/rclone/fs"
	"github.com/rclone/rclone/vfs"
)

// leftovers are the files that macOS made on an NFS drive because a program
// deleted or replaced a file that was still open: macOS renames it to .nfs.*
// and deletes that after the last program closes it. Sometimes it never does
// (seen on macOS 26 when a program moves the old file away first), so
// DriveThru deletes the rest when the drive is gone and nobody can use them.
type leftovers struct {
	mu sync.Mutex
	m  map[string]bool
}

var nfsName = regexp.MustCompile(`^\.nfs\.[0-9a-f]+\.[0-9a-f]+$`)

func (l *leftovers) renamed(from, to string) {
	from, to = cleanName(from), cleanName(to)
	l.mu.Lock()
	defer l.mu.Unlock()
	if nfsName.MatchString(path.Base(to)) {
		if l.m == nil {
			l.m = map[string]bool{}
		}
		l.m[to] = true
	}
	delete(l.m, from)
	for n := range l.m { // in a folder that was renamed
		if rest, ok := strings.CutPrefix(n, from+"/"); ok {
			delete(l.m, n)
			l.m[to+"/"+rest] = true
		}
	}
}

func (l *leftovers) removed(name string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.m, cleanName(name))
}

// clean deletes what is left, for at most limit.
func (l *leftovers) clean(v *vfs.VFS, limit time.Duration) {
	l.mu.Lock()
	names := l.m
	l.m = nil
	l.mu.Unlock()
	if len(names) == 0 {
		return
	}
	done := make(chan struct{})
	end := time.Now().Add(limit)
	go func() {
		defer close(done)
		for n := range names {
			if time.Now().After(end) {
				return
			}
			if err := removeFile(v, n, func() error { return v.Remove(n) }); err != nil {
				rfs.Infof(n, "left by macOS and not deleted: %v", err)
			}
		}
	}()
	select {
	case <-done:
	case <-time.After(limit):
	}
}
