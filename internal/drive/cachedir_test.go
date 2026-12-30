package drive

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/rclone/rclone/fs/config"
)

// The cache folder changes only when everything is on the server. A file that
// is saved while it changes still arrives, and a hold stays.
func TestMoveCacheWaiting(t *testing.T) {
	x := newGuarded(t, alarmFiles)
	home := cacheHome
	to := filepath.Join(t.TempDir(), "new", "cache")
	for i := range alarmFiles {
		x.write(x.name(i), random(3000))
	}
	x.waitAlarm()
	x.disconnect()

	var d Drive
	_, err := d.MoveCache(to)
	if err == nil || !strings.Contains(err.Error(), "not on the server yet, for example one/f") || d.CacheDir != "" || d.OldCacheDir != "" {
		t.Fatalf("moved with waiting files: %v, %+v", err, d)
	}
	if _, err := os.Stat(to); err == nil {
		t.Error("made the folder")
	}

	// As when they were saved right after the check.
	d = Drive{CacheDir: to, OldCacheDir: home}
	if err := useCache(d); err != nil || config.GetCacheDir() != home {
		t.Fatalf("uses %s: %v", config.GetCacheDir(), err)
	}
	x.connect()
	if x.g.Held() == nil {
		t.Fatal("the hold is gone")
	}
	if err := x.g.Resume(true); err != nil {
		t.Fatal(err)
	}
	x.eventually("uploads from the old folder", func() bool { return x.intact(alarmFiles) == 0 })
	x.eventually("nothing waits", func() bool { f, err := waiting(home); return err == nil && len(f) == 0 })
	x.disconnect()

	if err := useCache(d); err != nil || config.GetCacheDir() != to {
		t.Fatalf("then uses %s: %v", config.GetCacheDir(), err)
	}
	x.connect()
	x.write("new.txt", original(1))
	x.eventually("upload from the new folder", func() bool { _, err := os.Stat(filepath.Join(x.dir, "new.txt")); return err == nil })
	if _, err := os.Stat(filepath.Join(to, "vfs", "services", "one", "new.txt")); err != nil {
		t.Error(err)
	}
	if !strings.HasPrefix(holdFile(), home) {
		t.Error("the hold moved")
	}
	x.disconnect()

	note, err := d.MoveCache(auto)
	if err != nil || d.CacheDir != "" || d.OldCacheDir != to || !strings.Contains(note, "vfsMeta in "+to) {
		t.Errorf("auto: %v, %+v, %s", err, d, note)
	}
	if err := useCache(d); err != nil || config.GetCacheDir() != home {
		t.Errorf("auto uses %s: %v", config.GetCacheDir(), err)
	}
}

// Without a drive, "Clear cache" looks at the folder that the next connect
// uses, whatever rclone's setting is, and removes nothing but copies of files
// that are on the server.
func TestClearCacheDir(t *testing.T) {
	if err := initRclone(); err != nil {
		t.Fatal(err)
	}
	old := cacheHome
	cacheHome = t.TempDir()
	config.SetCacheDir(cacheHome) // as before the first connect
	t.Cleanup(func() { cacheHome = old; config.SetCacheDir(old) })
	home, to := cacheHome, filepath.Join(t.TempDir(), "chosen")

	const clean, dirty = `{"Dirty":false,"Rs":[{"Pos":0,"Size":100}]}`, `{"Dirty":true,"Rs":[{"Pos":0,"Size":10}]}`
	put := func(dir, name, text string) {
		t.Helper()
		putFile(t, filepath.Join(dir, filepath.FromSlash(name)), text, time.Now())
	}
	cached := func(dir, name, info string) {
		t.Helper()
		put(dir, "vfs/"+name, "data")
		put(dir, "vfsMeta/"+name, info)
	}
	there := func(dir string, want bool, names ...string) {
		t.Helper()
		for _, n := range names {
			for _, sub := range []string{"vfs", "vfsMeta"} {
				if _, err := os.Stat(filepath.Join(dir, sub, filepath.FromSlash(n))); (err == nil) != want {
					t.Errorf("%s of %s in %s: %v, want it there: %v", sub, n, dir, err, want)
				}
			}
		}
	}
	clear := func(d Drive, want int64) {
		t.Helper()
		before := config.GetCacheDir()
		if _, err := ClearCache(d); err != nil {
			t.Error(err)
		}
		if n, err := CacheUsed(d); err != nil || n != want {
			t.Errorf("%d bytes left, %v, want %d", n, err, want)
		}
		if config.GetCacheDir() != before {
			t.Error("rclone's cache folder changed")
		}
	}

	// The folder is not there, for example on a disk that is not connected.
	d := Drive{CacheDir: to, OldCacheDir: home}
	clear(d, 0)
	if _, err := os.Stat(to); err == nil {
		t.Error("made the folder")
	}

	cached(home, "services/one/a", clean)
	cached(to, "services/one/b", clean)
	cached(to, "services/one/sub/wait", dirty)
	cached(to, "services/one/unknown", `{"Rs":[]}`)
	cached(to, "services/one/damaged", "x")
	cached(to, "other/c", clean) // another rclone's
	mine := []string{"thesis.docx", "vfs/notes.txt", "vfs/services/one/nometa", "set-aside/2026/vfs/services/one/b", "set-aside/2026/vfsMeta/services/one/b"}
	for _, n := range mine {
		put(to, n, clean)
	}
	if n, err := CacheUsed(d); err != nil || n != 110 {
		t.Errorf("%d bytes used, %v", n, err)
	}
	clear(d, 10)
	there(home, true, "services/one/a")
	there(to, false, "services/one/b")
	there(to, true, "services/one/sub/wait", "services/one/unknown", "services/one/damaged", "other/c")
	for _, n := range mine {
		if _, err := os.Stat(filepath.Join(to, filepath.FromSlash(n))); err != nil {
			t.Error(err)
		}
	}

	// Something still waits in the folder before, so the next connect uses it.
	cached(to, "services/one/b", clean)
	cached(home, "services/one/late", dirty)
	clear(d, 10)
	there(home, false, "services/one/a")
	there(home, true, "services/one/late")
	there(to, true, "services/one/b", "services/one/sub/wait")

	// The normal folder again, while rclone still has the other one.
	config.SetCacheDir(to)
	cached(home, "services/one/a", clean)
	clear(Drive{}, 10)
	there(home, false, "services/one/a")
	there(home, true, "services/one/late")
	there(to, true, "services/one/b", "services/one/sub/wait")
}

func TestMoveCacheRefused(t *testing.T) {
	if err := initRclone(); err != nil {
		t.Fatal(err)
	}
	old := cacheHome
	cacheHome = filepath.Join(t.TempDir(), "DriveThru")
	t.Cleanup(func() { cacheHome = old; config.SetCacheDir(old) })
	for _, bad := range []string{"cache", "./cache", "~/cache"} {
		if _, err := CleanCacheDir(bad); err == nil {
			t.Errorf("%s accepted", bad)
		}
	}
	full, dir := filepath.Join(t.TempDir(), "full"), filepath.Join(t.TempDir(), "x")
	if err := makePrivate(full); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(full, "thesis.docx")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	d := Drive{Letter: "Q"}
	point, err := d.MountPoint()
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS == "windows" {
		point += `\`
	}
	for _, c := range [][2]string{
		{full, "other files"}, {file, "cannot be used"}, {filepath.Join(cacheHome, "vfs", "x"), "inside the other"},
		{filepath.Dir(cacheHome), "inside the other"}, {filepath.Join(point, "hpc", "cache"), "on the DriveThru drive"},
	} {
		if _, err := d.MoveCache(c[0]); err == nil || !strings.Contains(err.Error(), c[1]) || d.CacheDir != "" || d.OldCacheDir != "" {
			t.Errorf("%s: %v, %+v", c[0], err, d)
		}
	}
	for _, same := range []string{"", auto, cacheHome} {
		if note, err := d.MoveCache(same); err != nil || note != "" || d.CacheDir != "" {
			t.Errorf("%q: %q, %v, %+v", same, note, err, d)
		}
	}
	if note, err := d.MoveCache(dir); err != nil || d.CacheDir != dir || note != "The cache is now in "+dir+"." {
		t.Errorf("%q, %v, %+v", note, err, d)
	}
	in := func(root, p string) bool { return below(filepath.FromSlash(root), filepath.FromSlash(p)) }
	if !in("/a/b", "/a/b") || !in("/a/b/", "/a/b/c") || in("/a/b", "/a/bc") || in("/a/b", "/a") {
		t.Error("below")
	}
}
