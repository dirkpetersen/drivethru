package drive

import (
	"sync"
	"sync/atomic"
	"time"

	rfs "github.com/rclone/rclone/fs"
)

// fresh keeps the drive from showing the old state of a file after its
// upload. rclone's VFS tells only the folder that the file was opened in about
// the new file on the server. But it forgets folders that nobody looked at for
// a while (Dir.cacheCleanup), also with a file in them that is open and not
// written yet, and reads them anew: the upload then updates the forgotten
// folder, and the new one keeps what the server listed before the upload. The
// file has its old size until the folder is read again, the cache drops its
// good copy as outdated, and a program gets a cut or wrong copy, which its
// next save puts on the server (TestUploadAfterFolderForgotten). The same
// happens when the server answers a listing while an upload ends.
//
// So every object from the server knows when it was asked for, and stands for
// the result of an upload to its name that ended later.
type fresh struct {
	seq    atomic.Uint64 // counts the uploads that ended
	mu     sync.RWMutex
	latest map[string]uploaded
}

type uploaded struct {
	obj rfs.Object
	seq uint64
	at  time.Time
}

// freshFor is how long an upload is remembered. The VFS reads a folder again
// after dir_cache_time (1 min), so no object is in use for that long.
const freshFor = time.Hour

// now is what a request to the server that starts now must remember.
func (r *fresh) now() uint64 { return r.seq.Load() }

// ended notes that an upload has put o on the server as name.
func (r *fresh) ended(name string, o rfs.Object) {
	if o == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.latest == nil {
		r.latest = map[string]uploaded{}
	}
	now := time.Now()
	if len(r.latest) >= 1000 && len(r.latest)%1000 == 0 {
		for n, u := range r.latest {
			if now.Sub(u.at) > freshFor {
				delete(r.latest, n)
			}
		}
	}
	seq := r.seq.Load() + 1
	r.latest[name] = uploaded{o, seq, now}
	r.seq.Store(seq) // last: who sees the number finds the upload
}

// since returns the file that an upload put on the server as name after seq.
func (r *fresh) since(name string, seq uint64) rfs.Object {
	if r.seq.Load() == seq { // no upload at all, which is the usual case
		return nil
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	if u, ok := r.latest[name]; ok && u.seq > seq {
		return u.obj
	}
	return nil
}

// cur is the file on the server as far as DriveThru knows.
func (o *guardedObject) cur() rfs.Object {
	if n := o.f.fresh.since(o.Object.Remote(), o.seq); n != nil {
		return n
	}
	return o.Object
}
