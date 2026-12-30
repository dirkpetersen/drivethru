package drive

import (
	"context"
	"fmt"
	"sync"

	"github.com/rclone/rclone/vfs"
	"github.com/rclone/rclone/vfs/vfscache/writeback"
)

// pause is the user's wish that nothing is uploaded for now, for example on
// a slow connection. It is only in memory, so it ends when DriveThru quits:
// the files that wait are never forgotten.
//
// rclone's upload queue cannot pause. So an upload starts as always and then
// waits in guardedFs.wait, before it reads the file. For rclone it is under
// way, not failed: it does not try again, and the delays do not grow. rclone
// cancels it there when the file changes or the drive is disconnected.
type pause struct {
	mu      sync.Mutex
	on      bool
	resumed chan struct{} // closed when the pause ends
}

func (p *pause) state() (on bool, resumed <-chan struct{}) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.on, p.resumed
}

// PauseUploads stops new uploads (on) or lets them go again. An upload that
// is already running finishes. Saved files wait in the cache meanwhile.
func (g *Guard) PauseUploads(on bool) {
	p := &g.pause
	p.mu.Lock()
	defer p.mu.Unlock()
	if on == p.on {
		return
	}
	if p.on = on; on {
		p.resumed = make(chan struct{})
	} else {
		close(p.resumed)
	}
}

// UploadsPaused reports whether the user paused the uploads.
func (g *Guard) UploadsPaused() bool {
	on, _ := g.pause.state()
	return on
}

// errPaused ends an upload that waits when the drive is disconnected. For
// rclone it is canceled, not failed.
var errPaused = fmt.Errorf("uploads are paused: %w", context.Canceled)

// underway has the files whose content goes to a server right now, by name.
// During a pause rclone calls the uploads that wait "uploading" too.
type underway struct {
	mu sync.Mutex
	m  map[string]int
}

// add notes the upload of name; call the result when it ends.
func (s *underway) add(name string) (done func()) {
	name = partial.ReplaceAllString(name, "")
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.m == nil {
		s.m = map[string]int{}
	}
	s.m[name]++
	return sync.OnceFunc(func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.m[name]--; s.m[name] <= 0 {
			delete(s.m, name)
		}
	})
}

func (s *underway) has(name string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.m[name] > 0
}

func (s *underway) any() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.m) > 0
}

// pausedUploads counts the queue during a pause: only the uploads that were
// running when it began are active, all others wait, also those that failed
// before. Nothing is tried, so nothing fails.
func pausedUploads(queue []writeback.QueueInfo, s *underway) (u Uploads) {
	for _, q := range queue {
		if s.has(q.Name) {
			u.Active++
		} else {
			u.Waiting++
		}
	}
	return u
}

// counted is uploads, as the user sees them during a pause.
func counted(v *vfs.VFS, f *guardedFs, queue []writeback.QueueInfo) Uploads {
	if f.g.UploadsPaused() {
		return pausedUploads(queue, &f.underway)
	}
	return countUploads(v, queue)
}
