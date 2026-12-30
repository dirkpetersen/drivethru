package drive

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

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
