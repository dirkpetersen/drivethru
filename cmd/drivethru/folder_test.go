package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/dirkpetersen/drivethru/internal/drive"
)

func TestFolderTexts(t *testing.T) {
	if n := folderName("lab/data", "_daily-2026-12-24.00:00:08_1099526872417"); n != "lab/data (2026-12-24)" {
		t.Error(n)
	}
	if n := folderName("lab", "auto:1/x"); n != "lab (auto_1_x)" {
		t.Error(n)
	}
	tree := &drive.Tree{Files: make([]drive.TreeFile, 3), Bytes: 2048, Links: 1, Unread: 2}
	if s := treeText(tree, "daily", "storage/lab", folderMissing); !strings.Contains(s, "3 files") || !strings.Contains(s, "2 folders") || !strings.Contains(s, "1 link") || !strings.Contains(s, "stay as they are") {
		t.Error(s)
	}
	r := drive.Restored{Files: 2, Bytes: 10, There: 1, Failed: 1, Err: errors.New("no")}
	if s := restoredText(r, "x", folderCopy, context.Canceled); !strings.HasPrefix(s, "Stopped. Restored 2 files") || !strings.Contains(s, "1 file already there") || !strings.Contains(s, "Not restored: 1. The first problem: no.") {
		t.Error(s)
	}
}

func TestProgramsAreNotOpened(t *testing.T) {
	for _, n := range []string{"a.exe", "a (2026-12-24 10.00).EXE", "x.ps1", "x.lnk", "run.sh", "a.docx.js", "x.desktop"} {
		if !programs.MatchString(n) {
			t.Errorf("%s would run", n)
		}
	}
	for _, n := range []string{"a.docx", "data.csv", "exe", "x.pdf", "notes.txt", ".bashrc"} {
		if programs.MatchString(n) {
			t.Errorf("%s is no program", n)
		}
	}
}

func TestWindowsNames(t *testing.T) {
	const name = ".snap/_daily-2026-12-24.00:00:08_1/what?.txt"
	w := toWindows(name)
	if strings.ContainsAny(w, `:?`) || fromWindows(w) != name || toWindows("plain/ü.txt") != "plain/ü.txt" {
		t.Errorf("%q", w)
	}
	if runtime.GOOS != "windows" {
		return
	}
	if p := onDrive("R:", "storage/a:b/c"); p != "R:\\storage\\a\uf03ab\\c" {
		t.Errorf("%q", p)
	}
	f := &finder{h: testHistory(), service: drive.Service{Name: "storage"}, point: "R:"}
	if s, err := f.relative("R:\\storage\\a\uf03ab.txt"); err != nil || s != "a:b.txt" {
		t.Errorf("%q, %v", s, err)
	}
}

func TestServiceOf(t *testing.T) {
	point := "/home/me/drivethru"
	if runtime.GOOS == "windows" {
		point = "R:"
	}
	for name, want := range map[string]string{point + "/storage/a/b": "storage", point + "/storage": "storage", point: "", "/elsewhere/x": "-", point + "x/storage": "-"} {
		s, ok := serviceOf(point, filepath.FromSlash(name))
		if !ok {
			s = "-"
		}
		if s != want {
			t.Errorf("%s: %q, want %q", name, s, want)
		}
	}
}

func TestHandOver(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	f, err := restoreRequest()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(f), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := handOver(f, "x", 300*time.Millisecond); err == nil {
		t.Error("handed over to nobody")
	}
	if _, err := os.Stat(f); err == nil {
		t.Error("the request is still there")
	}
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	got := make(chan string, 2)
	go watchRestore(ctx, func(s string) { got <- s })
	time.Sleep(100 * time.Millisecond)
	want := filepath.Join(home, "lab ü", "a.txt")
	if err := handOver(f, want, 5*time.Second); err != nil {
		t.Fatal(err)
	}
	if s := <-got; s != want {
		t.Errorf("got %q", s)
	}
}

func TestQueueTexts(t *testing.T) {
	bad := drive.Upload{Name: "s/a", Failing: true, Next: 9 * time.Second, Error: "disk\nfull"}
	for want, got := range map[string]string{
		"Failed, next try in 9s: disk?full":  uploadState(bad, false),
		"Held back":                          uploadState(bad, true),
		"Uploading":                          uploadState(drive.Upload{Active: true}, false),
		"Waiting":                            uploadState(drive.Upload{Next: time.Second}, false),
		"All saved files are on the server.": queueNote(nil, false, false),
		"Paused":                             uploadState(drive.Upload{Paused: true}, false),
		"Uploads are paused. All saved files are on the server.": queueNote(nil, false, true),
		"Uploads are paused. 2 saved files not on the server yet. A copy of each is safe on this computer. Choose \"Resume uploads\" in the menu to upload them.": queueNote([]drive.Upload{{Paused: true}, {Paused: true}}, false, true),
		"2 saved files not on the server yet, 1 failed. A copy of each is safe on this computer, and DriveThru keeps trying.":                                     queueNote([]drive.Upload{bad, {}}, false, false),
	} {
		if got != want {
			t.Errorf("%q, want %q", got, want)
		}
	}
}
