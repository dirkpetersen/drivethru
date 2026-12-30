package drive

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	rfs "github.com/rclone/rclone/fs"
)

// cephFs does not list .snap, and removes a folder although it has one.
type cephFs struct {
	rfs.Fs
	server string // the folder of the service one
}

func (c cephFs) List(ctx context.Context, dir string) (rfs.DirEntries, error) {
	e, err := c.Fs.List(ctx, dir)
	return slices.DeleteFunc(e, func(e rfs.DirEntry) bool { return path.Base(e.Remote()) == ".snap" }), err
}

// Features lets a folder be renamed as a whole, like on a real server.
func (c cephFs) Features() *rfs.Features {
	ft := *c.Fs.Features()
	move := ft.DirMove
	ft.DirMove = func(ctx context.Context, src rfs.Fs, from, to string) error {
		if s, ok := src.(cephFs); ok {
			src = s.Fs
		}
		return move(ctx, src, from, to)
	}
	return &ft
}

func (c cephFs) Rmdir(ctx context.Context, dir string) error {
	os.RemoveAll(filepath.Join(c.server, strings.TrimPrefix(dir, "one/"), ".snap"))
	return c.Fs.Rmdir(ctx, dir)
}

var snapshotFiles = map[string]string{
	"a.txt":                    "new",
	"sub/b.txt":                "new b",
	"empty/.snap/daily/c.txt":  "old c",
	".snap/daily/a.txt":        "old",
	".snap/daily/sub/b.txt":    "old b",
	"sub/.snap/daily/b.txt":    "old b",
	".snapshots/ordinary.txt":  "listed, so not a snapshot",
	"moved/.snap/daily/d.txt":  "old d",
	"moved/keep.txt":           "keep",
	"nothing/here/but/this.md": "x",
}

// TestSnapshotFolders: hidden snapshot folders open by name, are not listed
// and cannot be changed, on a real mount and as another program sees it.
func TestSnapshotFolders(t *testing.T) {
	server := t.TempDir()
	for name, text := range snapshotFiles {
		p := filepath.Join(server, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o777); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o666); err != nil {
			t.Fatal(err)
		}
	}
	root, unmount := mountSnapshots(t, server)
	c := exec.Command(os.Args[0], "-test.run=^TestSnapshotChild$", "-test.v")
	c.Env = append(os.Environ(), "DRIVETHRU_SNAPSHOTS="+filepath.Join(root, "one"))
	out, err := c.CombinedOutput()
	unmount()
	if err != nil {
		t.Errorf("%v\n%s", err, out)
	}
	for name, text := range snapshotFiles {
		if !strings.Contains(name, ".snap/") || strings.HasPrefix(name, "empty/") {
			continue
		}
		name = strings.Replace(name, "moved/", "renamed/", 1)
		if b, err := os.ReadFile(filepath.Join(server, filepath.FromSlash(name))); err != nil || string(b) != text {
			t.Errorf("%s on the server: %q, %v", name, b, err)
		}
	}
	for _, dir := range []string{".snap", ".snap/daily"} {
		e, _ := os.ReadDir(filepath.Join(server, filepath.FromSlash(dir)))
		if want := map[string]int{".snap": 1, ".snap/daily": 2}[dir]; len(e) != want {
			t.Errorf("%s on the server has %v", dir, e)
		}
	}
}

func TestSnapshotChild(t *testing.T) {
	root := os.Getenv("DRIVETHRU_SNAPSHOTS")
	if root == "" {
		t.Skip("run by TestSnapshotFolders")
	}
	p := func(name string) string { return filepath.Join(root, filepath.FromSlash(name)) }
	list := func(dir string) string {
		e, err := os.ReadDir(p(dir))
		if err != nil {
			t.Errorf("listing %s: %v", dir, err)
		}
		var n []string
		for _, e := range e {
			n = append(n, e.Name())
		}
		return strings.Join(n, " ")
	}
	const all = ".snapshots a.txt empty moved nothing sub"
	if got := list(""); got != all {
		t.Errorf("before: %s", got)
	}
	if got := list(".snap") + "/" + list(".snap/daily"); got != "daily/a.txt sub" {
		t.Errorf("in .snap: %s", got)
	}
	// Also when it is the first name that anyone asks for.
	for name, want := range snapshotFiles {
		if b, err := os.ReadFile(p(name)); err != nil || string(b) != want {
			t.Errorf("%s: %q, %v", name, b, err)
		}
	}
	if got := list(""); got != all {
		t.Errorf("listed after it was opened: %s", got)
	}
	if _, err := os.Stat(p("nothing/.snap")); !os.IsNotExist(err) {
		t.Errorf("a folder without snapshots: %v", err)
	}
	checkFind(t, p(".snap"))

	old := p(".snap/daily/a.txt")
	for what, do := range map[string]func() error{
		"overwrite":   func() error { return os.WriteFile(old, []byte("bad"), 0o666) },
		"open":        func() error { return openWrite(old, os.O_RDWR) },
		"append":      func() error { return openWrite(old, os.O_WRONLY|os.O_APPEND) },
		"truncate":    func() error { return os.Truncate(old, 0) },
		"new file":    func() error { return os.WriteFile(p(".snap/daily/new.txt"), []byte("bad"), 0o666) },
		"snapshot":    func() error { return os.Mkdir(p(".snap/mine"), 0o777) },
		"new folder":  func() error { return os.Mkdir(p(".snap/daily/mine"), 0o777) },
		"delete":      func() error { return os.Remove(old) },
		"rmdir":       func() error { return os.Remove(p(".snap/daily")) },
		"rmdir .snap": func() error { return os.Remove(p(".snap")) },
		"rename":      func() error { return os.Rename(old, p(".snap/daily/z.txt")) },
		"move out":    func() error { return os.Rename(old, p("z.txt")) },
		"move in":     func() error { return os.Rename(p("a.txt"), p(".snap/daily/z.txt")) },
		"time":        func() error { return os.Chtimes(old, time.Now(), time.Unix(1e9, 0)) },
	} {
		// Windows calls a refused delete a success. That the file stays is checked below.
		if err := do(); err == nil && !(what == "delete" && runtime.GOOS == "windows") {
			t.Errorf("%s is possible", what)
		}
	}
	if b, err := os.ReadFile(old); err != nil || string(b) != "old" {
		t.Errorf("after trying to change it: %q, %v", b, err)
	}
	// Ordinary folders still work, also those whose snapshots were opened.
	if err := os.WriteFile(p(".snapshots/new.txt"), []byte("x"), 0o666); err != nil {
		t.Errorf("a listed folder is read-only: %v", err)
	}
	if err := os.WriteFile(p("sub/new.txt"), []byte("x"), 0o666); err != nil {
		t.Error(err)
	}
	if err := os.Remove(p("empty")); err != nil {
		t.Errorf("deleting a folder with snapshots: %v", err)
	}
	if err := os.Rename(p("moved"), p("renamed")); err != nil {
		t.Errorf("renaming a folder with snapshots: %v", err)
	}
	if got := list("renamed"); got != "keep.txt" {
		t.Errorf("after the rename: %s", got)
	}
	if b, err := os.ReadFile(p("renamed/.snap/daily/d.txt")); err != nil || string(b) != "old d" {
		t.Errorf("snapshots after the rename: %q, %v", b, err)
	}
}

// openWrite writes to a file that exists. NFS clients open it without asking the
// server, so there only the write or the close fails.
func openWrite(name string, flags int) error {
	f, err := os.OpenFile(name, flags, 0)
	if err != nil {
		return err
	}
	_, err = f.Write([]byte("bad"))
	return errors.Join(err, f.Close())
}
