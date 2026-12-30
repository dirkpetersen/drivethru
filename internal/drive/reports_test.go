package drive

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/rclone/rclone/fs/config/configstruct"
	"github.com/rclone/rclone/vfs"
	"github.com/rclone/rclone/vfs/vfscommon"
)

// newTestDrive is a drive without a mount for the folder server, with
// DriveThru's settings.
func newTestDrive(t *testing.T, server string) (*vfs.VFS, *guardedFs) {
	t.Helper()
	if err := initRclone(); err != nil {
		t.Fatal(err)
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
	for try := 0; v.Opt.CacheMode == vfscommon.CacheModeOff && try < cacheTries; try++ { // as mountCached
		v.Shutdown()
		time.Sleep(cachePause)
		v = vfs.New(context.Background(), w, &opt)
	}
	t.Cleanup(v.Shutdown)
	return v, w
}

func waitUploads(v *vfs.VFS, w *guardedFs) {
	for end := time.Now().Add(40 * time.Second); uploads(v, w) != (Uploads{}) && time.Now().Before(end); {
		time.Sleep(50 * time.Millisecond)
	}
}

func sameOnServer(t *testing.T, file string, want []byte) {
	t.Helper()
	got, err := os.ReadFile(file)
	if err != nil || !bytes.Equal(got, want) {
		at := 0
		for at < len(got) && at < len(want) && got[at] == want[at] {
			at++
		}
		t.Errorf("%s: the server has %d bytes (%v), want %d; different from byte %d", filepath.Base(file), len(got), err, len(want), at)
	}
}

// The reports of lost data in rclone's issue list that can concern DriveThru.

// Another program (virus scanner, Explorer) opens a file while it is written.
func TestReport10698(t *testing.T) {
	server := t.TempDir()
	os.WriteFile(filepath.Join(server, "there"), random(1<<20), 0o666)
	v, w := newTestDrive(t, server)
	src := random(48 << 20)
	for _, name := range []string{"new", "there"} {
		h, err := open(v, "one/"+name, os.O_RDWR|os.O_CREATE)
		if err != nil {
			t.Fatal(err)
		}
		stop := make(chan struct{})
		var wg sync.WaitGroup
		for range 2 {
			wg.Go(func() {
				for {
					select {
					case <-stop:
						return
					default:
					}
					if r, err := open(v, "one/"+name, os.O_RDONLY); err == nil {
						r.ReadAt(make([]byte, 1), 0)
						r.Close()
					}
				}
			})
		}
		const block = 128 << 10
		for at := 0; at < len(src); at += block {
			if _, err := h.WriteAt(src[at:at+block], int64(at)); err != nil {
				t.Fatal(err)
			}
		}
		close(stop)
		wg.Wait()
		if err := h.Close(); err != nil {
			t.Error(err)
		}
	}
	waitUploads(v, w)
	sameOnServer(t, filepath.Join(server, "new"), src)
	sameOnServer(t, filepath.Join(server, "there"), src)
}

// The same, many times and over the whole of an old file that is still being
// downloaded: rclone can put old content over new.
func TestOverwriteWhileRead(t *testing.T) {
	server := t.TempDir()
	const size, files = 2 << 20, 24
	for i := range files {
		os.WriteFile(filepath.Join(server, fmt.Sprint(i)), random(size), 0o666)
	}
	v, w := newTestDrive(t, server)
	src := random(size)
	for i := range files {
		name := fmt.Sprintf("one/%d", i)
		h, err := open(v, name, os.O_RDWR)
		if err != nil {
			t.Fatal(err)
		}
		var wg sync.WaitGroup
		for r := range 3 {
			wg.Go(func() {
				f, err := open(v, name, os.O_RDONLY)
				if err != nil {
					t.Error(err)
					return
				}
				defer f.Close()
				b := make([]byte, 32<<10)
				for at := r * 7000; at < size; at += len(b) {
					f.ReadAt(b, int64(at))
				}
			})
		}
		const block = 64 << 10
		for at := 0; at < size; at += block {
			if _, err := h.WriteAt(src[at:at+block], int64(at)); err != nil {
				t.Fatal(err)
			}
		}
		wg.Wait()
		if err := h.Close(); err != nil {
			t.Error(err)
		}
	}
	waitUploads(v, w)
	for i := range files {
		sameOnServer(t, filepath.Join(server, fmt.Sprint(i)), src)
	}
}

// The file changes on the server while a program has it open.
func TestReport10186(t *testing.T) {
	server := t.TempDir()
	file := filepath.Join(server, "f")
	os.WriteFile(file, bytes.Repeat([]byte("A"), 100), 0o666)
	v, w := newTestDrive(t, server)
	a, err := open(v, "one/f", os.O_RDWR)
	if err != nil {
		t.Fatal(err)
	}
	a.ReadAt(make([]byte, 100), 0)
	os.Chtimes(file, time.Now().Add(-time.Hour), time.Now().Add(-time.Hour))
	v.FlushDirCache()
	b, err := open(v, "one/f", os.O_RDONLY)
	if err != nil {
		t.Fatal(err)
	}
	b.ReadAt(make([]byte, 1), 0)
	_, werr := a.WriteAt([]byte("WRITE"), 0)
	cerr := a.Close()
	b.Close()
	waitUploads(v, w)
	if werr == nil && cerr == nil {
		sameOnServer(t, file, append([]byte("WRITE"), bytes.Repeat([]byte("A"), 95)...))
	} else {
		t.Log("the program gets an error: ", werr, cerr)
	}
}

// The folder is listed while a file in it is uploaded, then the file grows.
func TestReport10231(t *testing.T) {
	server := t.TempDir()
	os.WriteFile(filepath.Join(server, "f"), []byte("start\n"), 0o666)
	v, w := newTestDrive(t, server)
	want := []byte("start\n")
	stop := make(chan struct{})
	var wg sync.WaitGroup
	wg.Go(func() {
		for {
			select {
			case <-stop:
				return
			default:
				v.FlushDirCache()
				v.ReadDir("one")
			}
		}
	})
	for i := range 4 {
		line := bytes.Repeat([]byte{byte('a' + i)}, 5000)
		h, err := open(v, "one/f", os.O_WRONLY|os.O_APPEND)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := h.Write(line); err != nil {
			t.Fatal(err)
		}
		if err := h.Close(); err != nil {
			t.Fatal(err)
		}
		want = append(want, line...)
		waitUploads(v, w)
	}
	close(stop)
	wg.Wait()
	sameOnServer(t, filepath.Join(server, "f"), want)
}

// A file is cut by its name while it waits for its upload.
func TestReport10308(t *testing.T) {
	server := t.TempDir()
	v, w := newTestDrive(t, server)
	if err := v.WriteFile("one/f", []byte("hello"), 0o666); err != nil {
		t.Fatal(err)
	}
	n, err := v.Stat("one/f")
	if err != nil {
		t.Fatal(err)
	}
	if err := n.Truncate(2); err != nil {
		t.Logf("the program gets an error: %v", err)
		waitUploads(v, w)
		sameOnServer(t, filepath.Join(server, "f"), []byte("hello"))
		return
	}
	waitUploads(v, w)
	sameOnServer(t, filepath.Join(server, "f"), []byte("he"))
}

// DriveThru stops while a file that replaced another waits for its upload.
func TestReplaceRestart(t *testing.T) {
	server := t.TempDir()
	os.WriteFile(filepath.Join(server, "f"), []byte("old content"), 0o666)
	v, _ := newTestDrive(t, server)
	h, err := open(v, "one/f", os.O_RDONLY)
	if err != nil {
		t.Fatal(err)
	}
	h.ReadAt(make([]byte, 3), 0)
	now := random(70000)
	if err := v.WriteFile("one/f.tmp", now, 0o666); err != nil {
		t.Fatal(err)
	}
	if err := renameFile(v, "one/f.tmp", "one/f", func() error { return v.Rename("one/f.tmp", "one/f") }); err != nil {
		t.Fatal(err)
	}
	io.ReadAll(h)
	h.Close()
	v.Shutdown()
	v, w := newTestDrive(t, server)
	v.ReadDir("one")
	waitUploads(v, w)
	sameOnServer(t, filepath.Join(server, "f"), now)
}

func open(v *vfs.VFS, name string, flags int) (vfs.Handle, error) {
	return openFile(v, name, flags, func() (vfs.Handle, error) { return v.OpenFile(name, flags, 0o666) })
}
