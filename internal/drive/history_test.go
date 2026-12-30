package drive

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/pkg/sftp"
)

// TestSFTPProcess is the server of TestHistory, not a test.
func TestSFTPProcess(t *testing.T) {
	if os.Getenv("DRIVETHRU_SFTP") == "" {
		t.Skip("only for TestHistory")
	}
	s, err := sftp.NewServer(struct {
		io.Reader
		io.WriteCloser
	}{os.Stdin, os.Stdout})
	if err != nil {
		t.Fatal(err)
	}
	s.Serve()
	os.Exit(0)
}

func TestHistory(t *testing.T) {
	root := t.TempDir()
	day := time.Date(2026, 12, 20, 12, 0, 0, 0, time.Local)
	put := func(name, text string, days int) {
		t.Helper()
		p := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(p, day.AddDate(0, 0, days), day.AddDate(0, 0, days)); err != nil {
			t.Fatal(err)
		}
	}
	// Snapshots in every folder (Ceph, NetApp) ...
	put("ceph/a.txt", "three", 3)
	put("ceph/same.txt", "same", 0)
	put("ceph/new.txt", "new", 5)
	put("ceph/.snap/_daily-1_99/a.txt", "one", 1)
	put("ceph/.snap/_daily-1_99/same.txt", "same", 0)
	put("ceph/.snap/_daily-1_99/gone.txt", "gone", 0)
	put("ceph/.snap/_daily-2_99/a.txt", "two", 2)
	put("ceph/.snap/_daily-3_99/a.txt", "two", 2)
	// ... or only at the top of a volume (ZFS, snapper).
	put("zfs/lab/x/b.txt", "new", 5)
	put("zfs/.zfs/snapshot/auto-1/lab/x/b.txt", "old", 1)
	put("zfs/.zfs/snapshot/auto-1/lab/dropped/c.txt", "c", 1)
	put("snapper/d.txt", "new", 5)
	put("snapper/.snapshots/7/info.xml", "<x/>", 1)
	put("snapper/.snapshots/7/snapshot/d.txt", "old", 1)
	put("none/e.txt", "e", 1)

	t.Setenv("DRIVETHRU_SFTP", "1")
	open := func(dir string) *History {
		t.Helper()
		// "-s sftp" comes after "--": the test program must not read it.
		h, err := OpenHistory([]string{os.Args[0], "-test.run=^TestSFTPProcess$", "--"}, filepath.ToSlash(filepath.Join(root, dir)))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(h.Close)
		return h
	}
	show := func(h *History, dir string) string {
		t.Helper()
		list, _, err := h.Folder(dir)
		if err != nil {
			t.Fatal(err)
		}
		var b strings.Builder
		for _, e := range list {
			b.WriteString(e.Name)
			if e.Dir {
				b.WriteString("/")
			}
			if e.Deleted {
				b.WriteString("(deleted)")
			}
			for _, v := range e.Versions {
				b.WriteString(" " + v.Snapshot)
			}
			if e.Same > 0 {
				b.WriteString(" =" + strconv.Itoa(e.Same))
			}
			b.WriteString(";")
		}
		return b.String()
	}
	ceph := open("ceph")
	if got := show(ceph, ""); got != "a.txt _daily-3_99 _daily-1_99;gone.txt(deleted) _daily-1_99;new.txt;same.txt =1;" {
		t.Errorf("ceph: %s", got)
	}
	zfs := open("zfs/lab")
	if got := show(zfs, ""); got != "dropped/(deleted);x/;" {
		t.Errorf("zfs: %s", got)
	}
	if got := show(zfs, "x"); got != "b.txt auto-1;" {
		t.Errorf("zfs/x: %s", got)
	}
	if got := show(zfs, "dropped"); got != "c.txt(deleted) auto-1;" {
		t.Errorf("a deleted folder: %s", got)
	}
	if got := show(open("snapper"), ""); got != "d.txt 7;" {
		t.Errorf("snapper: %s", got)
	}
	if list, n, err := open("none").Folder(""); err != nil || len(n) != 0 || len(list) != 1 {
		t.Errorf("without snapshots: %v, %v, %v", list, n, err)
	}

	list, n, err := ceph.Folder("")
	var names []string
	for _, s := range n {
		names = append(names, s.Name+" "+s.Path)
	}
	if err != nil || !slices.Equal(names, []string{"_daily-3_99 .snap/_daily-3_99", "_daily-2_99 .snap/_daily-2_99", "_daily-1_99 .snap/_daily-1_99"}) {
		t.Fatalf("snapshots %v, %v", n, err)
	}
	to := filepath.Join(t.TempDir(), "a.txt")
	old := list[0].Versions[1]
	if err := ceph.Fetch(context.Background(), old, to); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(to)
	i, err := os.Stat(to)
	if err != nil || string(b) != "one" || !i.ModTime().Equal(old.Time) {
		t.Errorf("got %q, %v", b, err)
	}
	if ceph.Fetch(context.Background(), old, to) == nil {
		t.Error("overwrote a file")
	}
}

func TestNewerSnapshot(t *testing.T) {
	l := []string{"_daily-2026-12-24.00:00:08_1", "_weekly-2026-12-20.00:00:08_1", "_weekly-2026-12-27.00:00:08_1", "_daily-2026-12-27.00:00:08_1", "manual"}
	slices.SortFunc(l, newerSnapshot)
	want := []string{"manual", "_weekly-2026-12-27.00:00:08_1", "_daily-2026-12-27.00:00:08_1", "_daily-2026-12-24.00:00:08_1", "_weekly-2026-12-20.00:00:08_1"}
	if !slices.Equal(l, want) {
		t.Errorf("got %q", l)
	}
}
