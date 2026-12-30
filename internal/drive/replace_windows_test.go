//go:build cmount

package drive

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// openShared opens a file the way Explorer and virus scanners do: others may
// write, rename and delete it meanwhile.
func openShared(t *testing.T, name string) *os.File {
	t.Helper()
	p, err := windows.UTF16PtrFromString(name)
	if err != nil {
		t.Fatal(err)
	}
	h, err := windows.CreateFile(p, windows.GENERIC_READ, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, nil, windows.OPEN_EXISTING, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	return os.NewFile(uintptr(h), name)
}

// TestReplace saves like most editors: a new file is renamed over the old
// one. The new content must arrive on the server, or the program must get an
// error, also when something still reads the old file.
func TestReplace(t *testing.T) {
	root := mountLocal(t)
	short, long := []byte("old content 12345"), bytes.Repeat([]byte("new content. "), 5000)
	type state struct {
		name   string
		before func(t *testing.T, name string) (after func())
	}
	none := func() {}
	states := []state{
		{"closed", func(*testing.T, string) func() { return none }},
		{"just read", func(t *testing.T, n string) func() {
			if _, err := os.ReadFile(n); err != nil {
				t.Fatal(err)
			}
			return none
		}},
		{"open, not read", func(t *testing.T, n string) func() {
			f := openShared(t, n)
			return func() { io.ReadAll(f); f.Close() }
		}},
		{"open, read", func(t *testing.T, n string) func() {
			f := openShared(t, n)
			io.ReadFull(f, make([]byte, 5))
			return func() { io.ReadAll(f); f.Close() }
		}},
		{"just saved", func(t *testing.T, n string) func() {
			if err := os.WriteFile(n, short, 0o666); err != nil {
				t.Fatal(err)
			}
			return none
		}},
	}
	type result struct {
		name string
		want []byte
	}
	var results []result
	// The ways in which programs put the new file in place.
	replaceFile := windows.NewLazySystemDLL("kernel32.dll").NewProc("ReplaceFileW")
	methods := []struct {
		name string
		do   func(from, to string) error
	}{
		{"rename", os.Rename},
		{"ReplaceFile", func(from, to string) error { // .NET, some editors
			f, _ := windows.UTF16PtrFromString(from)
			t, _ := windows.UTF16PtrFromString(to)
			if ok, _, err := replaceFile.Call(uintptr(unsafe.Pointer(t)), uintptr(unsafe.Pointer(f)), 0, 0, 0, 0); ok == 0 {
				return err
			}
			return nil
		}},
		{"swap", func(from, to string) error { // Word
			if err := os.Rename(to, to+".old"); err != nil {
				return err
			}
			if err := os.Rename(from, to); err != nil {
				return err
			}
			return os.Remove(to + ".old")
		}},
	}
	sizes := []struct {
		name     string
		old, new []byte
	}{{"longer", short, long}, {"shorter", long, short}}
	for _, size := range sizes { // on the server before the drive lists the folder
		for _, s := range states {
			for _, m := range methods {
				if err := os.WriteFile(filepath.Join(localOne, m.name+" "+size.name+" "+s.name+".txt"), size.old, 0o666); err != nil {
					t.Fatal(err)
				}
				if m.name == "rename" { // as Explorer or a virus scanner may do
					os.ReadDir(filepath.Join(root, "one"))
				}
			}
		}
	}
	lastMounted.mp.VFS.FlushDirCache()
	for _, method := range methods {
		for _, size := range sizes {
			for _, s := range states {
				n := method.name + " " + size.name + " " + s.name + ".txt"
				on := filepath.Join(root, "one", n)
				after := s.before(t, on)
				if err := os.WriteFile(on+".tmp", size.new, 0o666); err != nil {
					t.Fatal(err)
				}
				want := size.new
				if err := method.do(on+".tmp", on); err != nil {
					t.Logf("%s: the program gets an error: %v", n, err)
					want = nil
				}
				after()
				if got, err := os.ReadFile(on); want != nil && !bytes.Equal(got, want) {
					t.Errorf("%s: the drive has %d bytes (%v), want %d", n, len(got), err, len(want))
				}
				results = append(results, result{n, want})
			}
		}
	}
	m := lastMounted
	for end := time.Now().Add(40 * time.Second); uploads(m.mp.VFS, m.f) != (Uploads{}) && time.Now().Before(end); {
		time.Sleep(100 * time.Millisecond)
	}
	for _, r := range results {
		got, err := os.ReadFile(filepath.Join(localOne, r.name))
		if r.want != nil && !bytes.Equal(got, r.want) {
			t.Errorf("%s: the server has %d bytes (%v), want %d", r.name, len(got), err, len(r.want))
		}
	}
}
