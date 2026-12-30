package drive

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/rclone/rclone/fs/config/configstruct"
	"github.com/rclone/rclone/vfs"
	"github.com/rclone/rclone/vfs/vfscommon"
)

// TestReplaceOpenFile renames a new file over one that is still open in the
// cache: read by another program, or being uploaded. macOS and Linux allow
// that. Nothing may be lost without an error.
func TestReplaceOpenFile(t *testing.T) {
	for _, v := range []string{"LocalAppData", "XDG_CACHE_HOME", "HOME"} { // not the user's own cache
		t.Setenv(v, t.TempDir())
	}
	if err := initRclone(); err != nil {
		t.Fatal(err)
	}
	server := t.TempDir()
	short, long := []byte("old content 12345"), bytes.Repeat([]byte("new content. "), 5000)
	past := time.Now().Add(-48 * time.Hour)
	names := []string{"closed", "unread", "read", "uploading"}
	for _, n := range names {
		for _, s := range []string{"longer", "shorter"} {
			b := short
			if s == "shorter" {
				b = long
			}
			if err := os.WriteFile(filepath.Join(server, n+" "+s), b, 0o666); err != nil {
				t.Fatal(err)
			}
			if err := os.Chtimes(filepath.Join(server, n+" "+s), past, past); err != nil {
				t.Fatal(err)
			}
		}
	}
	f, err := combined(context.Background(), map[string]string{"one": server})
	if err != nil {
		t.Fatal(err)
	}
	g, err := NewGuard(nil)
	if err != nil {
		t.Fatal(err)
	}
	var opt vfscommon.Options
	if err := configstruct.Set(defaults(vfscommon.OptionsInfo, CacheLimits{}.settings()), &opt); err != nil {
		t.Fatal(err)
	}
	w := g.wrap(f)
	v := vfs.New(context.Background(), w, &opt)
	if cacheOf(v) == nil {
		t.Fatal("rclone's cache is not where cacheOf looks: files can get lost")
	}
	defer v.Shutdown()
	write := func(name string, b []byte) {
		t.Helper()
		h, err := open(v, name, os.O_WRONLY|os.O_CREATE|os.O_TRUNC)
		if err == nil {
			_, err = h.Write(b)
			if cerr := h.Close(); err == nil {
				err = cerr
			}
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	idle := func() {
		for end := time.Now().Add(40 * time.Second); uploads(v, w) != (Uploads{}) && time.Now().Before(end); {
			time.Sleep(50 * time.Millisecond)
		}
	}
	want := map[string][]byte{}
	for _, n := range names {
		for _, s := range []string{"longer", "shorter"} {
			name, now := n+" "+s, long
			if s == "shorter" {
				now = short
			}
			on := "one/" + name
			var h vfs.Handle
			switch n {
			case "closed":
				if _, err := v.ReadFile(on); err != nil {
					t.Fatal(err)
				}
			case "uploading":
				write(on, []byte("in between"))
				g.mu.Lock() // the upload stops half way, with the file open
				g.held, g.freed = []string{"x"}, make(chan struct{})
				g.mu.Unlock()
				for end := time.Now().Add(20 * time.Second); uploads(v, w).Active == 0 && time.Now().Before(end); {
					time.Sleep(20 * time.Millisecond)
				}
			default:
				if h, err = open(v, on, os.O_RDONLY); err != nil {
					t.Fatal(err)
				}
				if n == "read" {
					io.ReadFull(h, make([]byte, 5))
				}
			}
			write(on+".tmp", now)
			err := renameFile(v, on+".tmp", on, func() error { return v.Rename(on+".tmp", on) })
			if h != nil {
				io.ReadAll(h)
				h.Close()
			}
			g.Resume(false)
			if err != nil {
				t.Logf("%s: the program gets an error: %v", name, err)
				continue
			}
			want[name] = now
			if got, err := v.ReadFile(on); err != nil || !bytes.Equal(got, now) {
				t.Errorf("%s: the drive has %d bytes (%v), want %d", name, len(got), err, len(now))
			}
		}
	}
	// A program that still writes to the old file writes to a file that is
	// gone, as on any disk.
	h, err := open(v, "one/busy", os.O_WRONLY|os.O_CREATE)
	if err != nil {
		t.Fatal(err)
	}
	h.Write(short)
	if n := writers(h.Node().(*vfs.File)); n != 1 {
		t.Errorf("%d writers: rclone's counter is not where writers looks", n)
	}
	write("one/busy.tmp", long)
	if err := renameFile(v, "one/busy.tmp", "one/busy", func() error { return v.Rename("one/busy.tmp", "one/busy") }); err != nil {
		t.Error(err)
	}
	h.Write(short)
	h.Close()
	want["busy"] = long
	idle()
	for name, b := range want {
		if got, err := os.ReadFile(filepath.Join(server, name)); err != nil || !bytes.Equal(got, b) {
			t.Errorf("%s: the server has %d bytes (%v), want %d", name, len(got), err, len(b))
		}
		if i, err := os.Stat(filepath.Join(server, name)); err != nil || time.Since(i.ModTime()) > time.Hour {
			t.Errorf("%s: the server has the old date, so a backup can miss the change", name)
		}
		if i, err := v.Stat("one/" + name); err != nil || time.Since(i.ModTime()) > time.Hour {
			t.Errorf("%s: the drive shows the old date", name)
		}
	}
}

// TestReplaceMore: the old file is still open while its name goes to a new
// one in other ways: deleted and made again, or replaced while it waits for
// its upload, or with its folder renamed.
func TestReplaceMore(t *testing.T) {
	for _, v := range []string{"LocalAppData", "XDG_CACHE_HOME", "HOME"} {
		t.Setenv(v, t.TempDir())
	}
	if err := initRclone(); err != nil {
		t.Fatal(err)
	}
	server := t.TempDir()
	old, now := []byte("old content 12345"), bytes.Repeat([]byte("new content. "), 5000)
	hows := []string{"delete", "delete-waiting", "replace-waiting"}
	for _, how := range hows {
		for _, read := range []string{"unread", "read"} {
			if err := os.WriteFile(filepath.Join(server, how+"-"+read), old, 0o666); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := os.Mkdir(filepath.Join(server, "folder"), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(server, "folder", "f"), old, 0o666); err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"keep", "target"} {
		if err := os.WriteFile(filepath.Join(server, "folder", n), []byte(n), 0o666); err != nil {
			t.Fatal(err)
		}
	}
	f, err := combined(context.Background(), map[string]string{"one": server})
	if err != nil {
		t.Fatal(err)
	}
	g, err := NewGuard(nil)
	if err != nil {
		t.Fatal(err)
	}
	var opt vfscommon.Options
	if err := configstruct.Set(defaults(vfscommon.OptionsInfo, CacheLimits{}.settings()), &opt); err != nil {
		t.Fatal(err)
	}
	w := g.wrap(f)
	v := vfs.New(context.Background(), w, &opt)
	defer v.Shutdown()
	write := func(name string, b []byte) {
		t.Helper()
		if err := v.WriteFile(name, b, 0o666); err != nil {
			t.Fatal(err)
		}
	}
	for _, how := range hows {
		for _, read := range []string{"unread", "read"} {
			on := "one/" + how + "-" + read
			if how != "delete" {
				write(on, []byte("in between"))
			}
			h, err := open(v, on, os.O_RDONLY)
			if err != nil {
				t.Fatal(err)
			}
			if read == "read" {
				io.ReadFull(h, make([]byte, 5))
			}
			if how == "replace-waiting" {
				write(on+".tmp", now)
				err = renameFile(v, on+".tmp", on, func() error { return v.Rename(on+".tmp", on) })
			} else {
				if err = removeFile(v, on, func() error { return v.Remove(on) }); err == nil {
					write(on, now)
				}
			}
			if err != nil {
				t.Fatalf("%s: %v", on, err)
			}
			io.ReadAll(h)
			h.Close()
			if got, err := v.ReadFile(on); err != nil || !bytes.Equal(got, now) {
				t.Errorf("%s: the drive has %d bytes (%v), want %d", on, len(got), err, len(now))
			}
		}
	}
	// Read after the folder got another name, and then a new one with the old
	// name. (While a file in it is open for writing, the mounts refuse.)
	h, err := open(v, "one/folder/f", os.O_RDONLY)
	if err != nil {
		t.Fatal(err)
	}
	if err := renameFile(v, "one/folder", "one/other", func() error { return v.Rename("one/folder", "one/other") }); err != nil {
		t.Fatal(err)
	}
	if err := v.Mkdir("one/folder", 0o777); err != nil {
		t.Fatal(err)
	}
	write("one/folder/f", now)
	io.ReadAll(h)
	h.Close()
	// The same with a file that waits for its upload.
	write("one/other/g", old)
	if err := renameFile(v, "one/other", "one/third", func() error { return v.Rename("one/other", "one/third") }); err != nil {
		t.Fatal(err)
	}
	// A refused rename changes nothing, and the file can still be saved.
	g.mu.Lock()
	g.held, g.freed = []string{"x"}, make(chan struct{})
	g.mu.Unlock()
	if err := renameFile(v, "one/third/keep", "one/third/target", func() error { return v.Rename("one/third/keep", "one/third/target") }); err == nil {
		t.Error("renamed during a ransomware hold")
	}
	g.Resume(false)
	for _, n := range []string{"keep", "target"} {
		if got, err := v.ReadFile("one/third/" + n); err != nil || string(got) != n {
			t.Errorf("%s after a refused rename: %q, %v", n, got, err)
		}
	}
	write("one/third/keep", now)

	for end := time.Now().Add(40 * time.Second); uploads(v, w) != (Uploads{}) && time.Now().Before(end); {
		time.Sleep(50 * time.Millisecond)
	}
	want := map[string][]byte{
		"folder/f": now, "third/f": old, "third/g": old, "third/keep": now, "third/target": []byte("target"),
	}
	for _, how := range hows {
		want[how+"-unread"], want[how+"-read"] = now, now
	}
	filepath.WalkDir(server, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		name, _ := filepath.Rel(server, p)
		name = filepath.ToSlash(name)
		if got, err := os.ReadFile(p); err != nil || want[name] == nil || !bytes.Equal(got, want[name]) {
			t.Errorf("%s: the server has %d bytes (%v), want %d", name, len(got), err, len(want[name]))
		}
		delete(want, name)
		return nil
	})
	for name := range want {
		t.Errorf("%s is not on the server", name)
	}
}

func TestOpenBelow(t *testing.T) {
	var o openFiles
	o.use()
	o.add(1, "/one/a/b.txt")
	if !o.below("/one/a") || o.below("/one/a/b") || o.below("one/b") {
		t.Error("wrong folder")
	}
	time.AfterFunc(100*time.Millisecond, func() { o.remove(1) })
	if o.below("one") {
		t.Error("did not wait for a file that is being closed")
	}
}
