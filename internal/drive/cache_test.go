package drive

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/rclone/rclone/fs/config/configstruct"
	"github.com/rclone/rclone/lib/diskusage"
	"github.com/rclone/rclone/vfs/vfscache/writeback"
	"github.com/rclone/rclone/vfs/vfscommon"
)

func TestCacheLimits(t *testing.T) {
	for _, bad := range []CacheLimits{{MaxSize: "10"}, {MaxSize: "-5G"}, {MaxSize: "big"}, {MaxAge: "24"}, {MaxAge: "x"}, {MinFree: "2"}, {MinFree: "5h"}} {
		if err := bad.Clean(); err == nil {
			t.Errorf("%+v accepted", bad)
		}
	}
	n := CacheLimits{MaxSize: " 20G ", MaxAge: "7d", MinFree: "5Gi"}
	if err := n.Clean(); err != nil {
		t.Fatal(err)
	}
	var c CacheLimits
	c.Update(n)
	c.Update(CacheLimits{MaxAge: "12h"}) // the others stay
	read := func(c CacheLimits) (o vfscommon.Options) {
		t.Helper()
		if err := configstruct.Set(defaults(vfscommon.OptionsInfo, c.settings()), &o); err != nil {
			t.Fatal(err)
		}
		return o
	}
	if o := read(c); o.CacheMaxSize != 20<<30 || time.Duration(o.CacheMaxAge) != 12*time.Hour || o.CacheMinFreeSpace != 5<<30 {
		t.Errorf("set: %v %v %v", o.CacheMaxSize, o.CacheMaxAge, o.CacheMinFreeSpace)
	}
	c.Update(CacheLimits{MaxSize: "auto", MaxAge: "auto", MinFree: "auto"})
	if c != (CacheLimits{}) {
		t.Errorf("auto: %+v", c)
	}
	o := read(c)
	if time.Duration(o.CacheMaxAge) != 24*time.Hour || o.CacheMinFreeSpace != 2<<30 || o.CacheMaxSize < minCacheSize {
		t.Errorf("defaults: %v %v %v", o.CacheMaxSize, o.CacheMaxAge, o.CacheMinFreeSpace)
	}
}

// The cache may use half of the free space, and what is in it already counts
// as free.
func TestAutoCacheSize(t *testing.T) {
	dir := t.TempDir()
	d, err := diskusage.New(dir)
	if err != nil {
		t.Skip(err)
	}
	near := func(what string, got, want int64) {
		t.Helper()
		if want = max(want, minCacheSize); got < want-1<<30 || got > want+1<<30 { // other programs use the disk too
			t.Errorf("%s: %d, want about %d", what, got, want)
		}
	}
	got, err := autoCacheSize(dir)
	if err != nil {
		t.Fatal(err)
	}
	near("empty", got, int64(d.Available)/2)
	meta := filepath.Join(dir, "vfsMeta", "services", "one")
	if err := os.MkdirAll(meta, 0o700); err != nil {
		t.Fatal(err)
	}
	for name, s := range map[string]string{"a": `{"Size":9,"Rs":[{"Pos":0,"Size":30000000000},{"Pos":40000000000,"Size":10000000000}]}`, "b": "damaged"} {
		if err := os.WriteFile(filepath.Join(meta, name), []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if got, err = autoCacheSize(dir); err != nil {
		t.Fatal(err)
	}
	near("40 GB cached", got, int64(d.Available)/2+20e9)
}

func TestProgress(t *testing.T) {
	var p progress
	start := time.Now()
	q := func(id int, size int64, uploading bool) writeback.QueueInfo {
		return writeback.QueueInfo{ID: writeback.Handle(id), Name: string(rune('a' + id)), Size: size, Uploading: uploading}
	}
	type m = map[string]int64
	const mb = 1 << 20
	for i, s := range []struct {
		sec     float64
		queue   []writeback.QueueInfo
		sent    m
		total   int64
		percent int
		speed   float64
	}{
		{0, []writeback.QueueInfo{q(0, 60*mb, false), q(1, 40*mb, false)}, nil, 7 * mb, 0, 0},
		{0.5, []writeback.QueueInfo{q(0, 60*mb, true), q(1, 40*mb, false)}, m{"a": 5 * mb}, 12 * mb, 5, 0}, // too early for a speed
		{2, []writeback.QueueInfo{q(0, 60*mb, true), q(1, 40*mb, false)}, m{"a": 20 * mb}, 27 * mb, 20, 10 * mb},
		{3, []writeback.QueueInfo{q(1, 40*mb, true)}, m{"b": 10 * mb}, 77 * mb, 70, 70.0 / 3 * mb}, // a is done and still counts
		{4, []writeback.QueueInfo{q(1, 40*mb, true)}, nil, 77 * mb, 70, 17.5 * mb},                 // b is being renamed
		{5, []writeback.QueueInfo{q(1, 40*mb, false)}, nil, 77 * mb, 60, 14 * mb},                  // b failed
		{20, []writeback.QueueInfo{q(1, 40*mb, true)}, m{"b": 99 * mb}, 77 * mb, 100, 0},
		{21, nil, nil, 77 * mb, 0, 0},
		{22, []writeback.QueueInfo{q(2, 10*mb, true)}, m{"c": 5 * mb}, 82 * mb, 50, 0}, // starts again
	} {
		percent, speed := p.update(s.queue, s.sent, s.total, start.Add(time.Duration(s.sec*float64(time.Second))))
		if percent != s.percent || speed < s.speed-1 || speed > s.speed+1 {
			t.Errorf("step %d: %d%%, %.1f; want %d%%, %.1f", i, percent, speed/mb, s.percent, s.speed/mb)
		}
	}
}
