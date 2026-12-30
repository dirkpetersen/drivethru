package drive

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"sync"
	"time"

	rfs "github.com/rclone/rclone/fs"
	"github.com/rclone/rclone/fs/rc"
	"github.com/rclone/rclone/vfs"
	"github.com/rclone/rclone/vfs/vfscache/writeback"
)

// Upload is a saved file that is not on the server yet.
type Upload struct {
	Name    string // service/folder/file
	Size    int64
	Active  bool          // uploading now
	Paused  bool          // waits until the user resumes the uploads
	Failing bool          // the last try failed
	Next    time.Duration // until the next try, when it is not active
	Error   string        // why the last try failed, if known
}

// uploadFails: each failure doubles the delay; a canceled upload (the file
// was saved again) resets it.
func uploadFails(v *vfs.VFS, q writeback.QueueInfo) bool {
	return q.Delay > time.Duration(v.Opt.WriteBack).Seconds()*1.5
}

// Queue lists the files that wait for their upload: those that fail, then
// those that are uploading, then the others.
func (m *Mounted) Queue() []Upload { return queueOf(m.mp.VFS, m.f) }

func queueOf(v *vfs.VFS, f *guardedFs) []Upload {
	var l []Upload
	paused := f.g.UploadsPaused()
	for _, q := range uploadQueue(v, f) {
		u := Upload{Name: q.Name, Size: q.Size, Active: q.Uploading, Failing: uploadFails(v, q), Next: max(0, time.Duration(q.Expiry*float64(time.Second)))}
		if paused && !f.underway.has(q.Name) { // nothing is tried, so nothing fails
			u.Active, u.Failing, u.Paused = false, false, true
		}
		if u.Failing {
			u.Error = f.why.of(q.Name)
		}
		l = append(l, u)
	}
	rank := func(u Upload) int {
		switch {
		case u.Failing:
			return 0
		case u.Active:
			return 1
		}
		return 2
	}
	slices.SortFunc(l, func(a, b Upload) int { return cmp.Or(cmp.Compare(rank(a), rank(b)), cmp.Compare(a.Name, b.Name)) })
	return l
}

// UploadNow starts the uploads that wait, without the pause after a failure.
func (m *Mounted) UploadNow() error { return uploadNow(m.mp.VFS, m.f) }

func uploadNow(v *vfs.VFS, f *guardedFs) error {
	call := rc.Calls.Get("vfs/queue-set-expiry")
	if call == nil {
		return errors.New("this rclone cannot do that")
	}
	var last error
	for _, q := range uploadQueue(v, f) {
		if q.Uploading {
			continue
		}
		_, err := call.Fn(context.Background(), rc.Params{"fs": rfs.ConfigString(f), "id": int64(q.ID), "expiry": -1e9})
		if err != nil && !errors.Is(err, writeback.ErrorIDNotFound) { // just uploaded
			last = err
		}
	}
	return last
}

// reasons has the errors of failed uploads by file name. rclone only logs
// them.
type reasons struct {
	mu   sync.Mutex
	m    map[string]string
	tell func(name string, err error) string // says more than the error, or ""
}

func (r *reasons) note(name string, err error) {
	name = partial.ReplaceAllString(name, "")
	r.mu.Lock()
	defer r.mu.Unlock()
	if err == nil || errors.Is(err, errAside) || errors.Is(err, context.Canceled) {
		delete(r.m, name)
		return
	}
	if r.m == nil || len(r.m) > 1000 {
		r.m = map[string]string{}
	}
	if r.m[name] = err.Error(); r.tell != nil {
		if t := r.tell(name, err); t != "" {
			r.m[name] = t
		}
	}
}

func (r *reasons) of(name string) string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.m[name]
}
