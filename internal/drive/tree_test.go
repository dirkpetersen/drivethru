package drive

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/rclone/rclone/cmd/mountlib"
)

// asMounted is a drive that is not shown anywhere.
func asMounted(t *testing.T, server string) *Mounted {
	t.Helper()
	v, w := newTestDrive(t, server)
	return &Mounted{mp: &mountlib.MountPoint{VFS: v}, f: w}
}

func putFile(t *testing.T, name, text string, at time.Time) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(name, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(name, at, at); err != nil {
		t.Fatal(err)
	}
}

// TestRestoreTree restores a folder: to the drive, only what is missing, and
// to this computer.
func TestRestoreTree(t *testing.T) {
	server := t.TempDir()
	at := time.Date(2026, 12, 20, 12, 0, 0, 0, time.Local)
	in := func(n string) string { return filepath.Join(server, filepath.FromSlash(n)) }
	text := map[string]string{"a.txt": "old a", "gone.txt": "gone", "sub/deep/b.txt": strings.Repeat("b", 300_000), "sub/c.txt": "c", "empty.txt": ""}
	for n, s := range text {
		putFile(t, in("lab/.snap/daily-1/"+n), s, at)
	}
	if err := os.MkdirAll(in("lab/.snap/daily-1/none"), 0o755); err != nil {
		t.Fatal(err)
	}
	putFile(t, in("lab/a.txt"), "new a, much longer", at.AddDate(0, 0, 5))

	t.Setenv("DRIVETHRU_SFTP", "1")
	h, err := OpenHistory([]string{os.Args[0], "-test.run=^TestSFTPProcess$", "--"}, filepath.ToSlash(server))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(h.Close)
	_, snaps, err := h.Folder("lab")
	if err != nil || len(snaps) != 1 || snaps[0].Path != "lab/.snap/daily-1" {
		t.Fatalf("snapshots %+v, %v", snaps, err)
	}
	ctx := context.Background()
	tree, err := h.Tree(ctx, snaps[0])
	if err != nil {
		t.Fatal(err)
	}
	if len(tree.Files) != 5 || !slices.Equal(tree.Dirs, []string{"none", "sub", "sub/deep"}) || tree.Bytes != 300_010 || tree.Unread != 0 {
		t.Fatalf("tree: %+v", tree)
	}
	m := asMounted(t, server)
	yes := func() bool { return true }
	says := 0
	say := func(Restored) { says++ }

	// A copy next to it, twice: the second time all is there.
	r, err := h.RestoreTree(ctx, tree, m.Place("one/lab (old)", yes), say)
	if err != nil || r.Files != 5 || r.There != 0 || r.Failed != 0 || r.Bytes != tree.Bytes || says != 5 {
		t.Fatalf("a copy: %+v, %v, said %d", r, err, says)
	}
	if r, err = h.RestoreTree(ctx, tree, m.Place("one/lab (old)", yes), say); err != nil || r.Files != 0 || r.There != 5 {
		t.Errorf("again: %+v, %v", r, err)
	}
	// What is missing: the changed file stays.
	if r, err = h.RestoreTree(ctx, tree, m.Place("one/lab", yes), say); err != nil || r.Files != 4 || r.There != 1 || r.Failed != 0 {
		t.Errorf("the missing: %+v, %v", r, err)
	}
	// This computer.
	local := filepath.Join(t.TempDir(), "x", "lab")
	if r, err = h.RestoreTree(ctx, tree, LocalPlace{local, func(s string) string { return s }}, say); err != nil || r.Files != 5 {
		t.Errorf("local: %+v, %v", r, err)
	}
	waitUploads(m.mp.VFS, m.f)
	if g := m.f.g.Held(); g != nil {
		t.Errorf("the ransomware warning came: %v", g)
	}
	check := func(dir, name, want string, when time.Time) {
		t.Helper()
		p := filepath.Join(dir, filepath.FromSlash(name))
		b, err := os.ReadFile(p)
		if err != nil || !bytes.Equal(b, []byte(want)) {
			t.Errorf("%s: %d bytes, %v; want %d", p, len(b), err, len(want))
			return
		}
		if i, _ := os.Stat(p); i.ModTime().Sub(when).Abs() > 2*time.Second {
			t.Errorf("%s: time %v, want %v", p, i.ModTime(), when)
		}
	}
	for n, s := range text {
		check(in("lab (old)"), n, s, at)
		check(local, n, s, at)
		if n != "a.txt" {
			check(in("lab"), n, s, at)
		}
	}
	check(in("lab"), "a.txt", "new a, much longer", at.AddDate(0, 0, 5))
	for _, d := range []string{in("lab (old)/none"), in("lab/none"), filepath.Join(local, "none")} {
		if i, err := os.Stat(d); err != nil || !i.IsDir() {
			t.Errorf("an empty folder: %v", err)
		}
	}

	// Stopped, disconnected, held.
	stopped, stop := context.WithCancel(ctx)
	if r, err = h.RestoreTree(stopped, tree, m.Place("one/stopped", yes), func(Restored) { stop() }); !errors.Is(err, context.Canceled) || r.Failed != 0 {
		t.Errorf("stopped: %+v, %v", r, err)
	}
	if r, err = h.RestoreTree(ctx, tree, m.Place("one/off", func() bool { return false }), say); err == nil || r.Files != 0 || m.Exists("one/off") {
		t.Errorf("disconnected: %+v, %v", r, err)
	}
	m.f.g.held = []string{"x"}
	if r, err = h.RestoreTree(ctx, tree, m.Place("one/held", yes), say); err == nil || r.Files != 0 || m.Exists("one/held") {
		t.Errorf("held: %+v, %v", r, err)
	}
	m.f.g.held = nil
}

// TestClearCache: only what is on the server and not open goes.
func TestClearCache(t *testing.T) {
	server := t.TempDir()
	for _, n := range []string{"read", "open"} {
		os.WriteFile(filepath.Join(server, n), random(1<<20), 0o666)
	}
	m := asMounted(t, server)
	v := m.mp.VFS
	h, err := open(v, "one/read", os.O_RDONLY)
	if err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 1<<20)
	h.ReadAt(buf, 0)
	h.Close()
	o, err := open(v, "one/open", os.O_RDONLY)
	if err != nil {
		t.Fatal(err)
	}
	o.ReadAt(buf, 0)
	src := random(700_000)
	w, err := open(v, "one/new", os.O_WRONLY|os.O_CREATE)
	if err != nil {
		t.Fatal(err)
	}
	w.Write(src)
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	time.Sleep(200 * time.Millisecond) // the read-ahead
	freed, err := m.ClearCache()
	if err != nil || freed < 1<<20 {
		t.Errorf("freed %d, %v", freed, err)
	}
	c := cacheOf(v)
	if c.Exists("one/read") || !c.Exists("one/open") || !c.Exists("one/new") || c.DirtyItem("one/new") == nil {
		t.Errorf("left: read %v, open %v, new %v", c.Exists("one/read"), c.Exists("one/open"), c.Exists("one/new"))
	}
	o.Close()

	// The same files without a drive.
	if _, err = ClearCache(Drive{}); err != nil {
		t.Error(err)
	}
	if c.Exists("one/open") || !c.Exists("one/new") {
		t.Errorf("left without a drive: open %v, new %v", c.Exists("one/open"), c.Exists("one/new"))
	}
	waitUploads(v, m.f)
	sameOnServer(t, filepath.Join(server, "new"), src)
	b, err := v.ReadFile("one/read")
	if want, _ := os.ReadFile(filepath.Join(server, "read")); err != nil || !bytes.Equal(b, want) {
		t.Errorf("reading after that: %d bytes, %v", len(b), err)
	}
}

// TestQueue: a failed upload is listed with its reason and can be tried again
// at once.
func TestQueue(t *testing.T) {
	server := t.TempDir()
	dir := filepath.Join(server, "d")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	m := asMounted(t, server)
	if _, err := m.mp.VFS.Stat("one/d"); err != nil {
		t.Fatal(err)
	}
	w, err := open(m.mp.VFS, "one/d/f.txt", os.O_WRONLY|os.O_CREATE)
	if err != nil {
		t.Fatal(err)
	}
	w.Write([]byte("text"))
	w.Close()
	// A file in place of the folder: nothing can be stored in it.
	if err := os.Remove(dir); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dir, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if q := m.Queue(); len(q) != 1 || q[0].Name != "one/d/f.txt" || q[0].Failing || q[0].Size != 4 {
		t.Errorf("waiting: %+v", q)
	}
	if err := m.UploadNow(); err != nil {
		t.Fatal(err)
	}
	var q []Upload
	for end := time.Now().Add(20 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		if q = m.Queue(); len(q) == 1 && q[0].Failing {
			break
		}
	}
	if len(q) != 1 || !q[0].Failing || q[0].Error == "" {
		t.Fatalf("failed: %+v", q)
	}
	t.Logf("%+v", q[0])
	if err := os.Remove(dir); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	if err := m.UploadNow(); err != nil {
		t.Fatal(err)
	}
	waitUploads(m.mp.VFS, m.f)
	if d := time.Since(start); d > 4*time.Second {
		t.Errorf("tried again after %v", d)
	}
	sameOnServer(t, filepath.Join(dir, "f.txt"), []byte("text"))
}
