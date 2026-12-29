package drive

import (
	"io"
	"sync"
	"sync/atomic"
	"time"

	"github.com/rclone/rclone/fs/accounting"
	"github.com/rclone/rclone/fs/rc"
	"github.com/rclone/rclone/vfs/vfscache/writeback"
)

// speedWindow is the time the upload speed is averaged over.
const speedWindow = 5 * time.Second

// progress follows the upload queue from the moment it fills until it is
// empty. rclone only knows the files that are in it now.
type progress struct {
	mu       sync.Mutex
	files    map[writeback.Handle]*sending
	finished int64 // bytes of the files that left the queue
	samples  []sample
}

type sending struct{ size, sent int64 }

type sample struct {
	at    time.Time
	total int64
}

// update returns how much of the queue's bytes, with those that were already
// uploaded, are on the servers, and the speed in bytes per second (0 while
// unknown). sent has the bytes of each running upload by file name, total
// those of all uploads ever.
func (p *progress) update(queue []writeback.QueueInfo, sent map[string]int64, total int64, now time.Time) (percent int, speed float64) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(queue) == 0 {
		p.files, p.finished, p.samples = nil, 0, nil
		return 0, 0
	}
	files := map[writeback.Handle]*sending{}
	var size, done int64
	for _, q := range queue {
		f := p.files[q.ID]
		if f == nil {
			f = &sending{}
		}
		delete(p.files, q.ID)
		f.size = q.Size
		if n, ok := sent[q.Name]; ok {
			f.sent = n
		} else if !q.Uploading { // not started, or it failed and starts again
			f.sent = 0
		}
		f.sent = min(f.sent, f.size)
		files[q.ID] = f
		size += f.size
		done += f.sent
	}
	for _, f := range p.files {
		p.finished += f.size
	}
	p.files = files
	if size += p.finished; size > 0 {
		percent = int(100 * float64(done+p.finished) / float64(size))
	}

	p.samples = append(p.samples, sample{now, total})
	for len(p.samples) > 2 && now.Sub(p.samples[1].at) >= speedWindow {
		p.samples = p.samples[1:]
	}
	first := p.samples[0]
	if d := now.Sub(first.at); d >= time.Second {
		speed = float64(total-first.total) / d.Seconds()
	}
	return percent, speed
}

// sentBytes returns the bytes of each running upload by file name.
func sentBytes() map[string]int64 {
	m := map[string]int64{}
	out, err := accounting.GlobalStats().RemoteStats(false)
	if err != nil {
		return m
	}
	list, _ := out["transferring"].([]rc.Params)
	for _, t := range list {
		name, _ := t["name"].(string)
		n, ok := t["bytes"].(int64)
		if _, upload := t["dstFs"]; ok && upload { // downloads have no dstFs
			m[name] = n
		}
	}
	return m
}

// counter counts what is read from r.
type counter struct {
	r io.Reader
	n *atomic.Int64
}

func (c counter) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.n.Add(int64(n))
	return n, err
}
