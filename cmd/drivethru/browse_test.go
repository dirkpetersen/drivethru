package main

import (
	"errors"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/dirkpetersen/drivethru/internal/drive"
)

type fakeHistory map[string][]drive.HistoryEntry

func (h fakeHistory) Base() string { return "/nfs/storage" }
func (h fakeHistory) Folder(dir string) ([]drive.HistoryEntry, int, error) {
	l, ok := h[dir]
	if !ok {
		return nil, 0, errors.New("listed a folder that is not there: " + dir)
	}
	return l, 2, nil
}

func testHistory() fakeHistory {
	v := []drive.Version{{Snapshot: "daily-2", Size: 5, Time: time.Unix(2e9, 0)}, {Snapshot: "daily-1", Size: 4, Time: time.Unix(1e9, 0)}}
	return fakeHistory{
		"":        {{Name: "lab", Dir: true}, {Name: "old", Dir: true, Deleted: true}, {Name: "top.txt", Versions: v}},
		"lab":     {{Name: "a b", Dir: true}},
		"lab/a b": {{Name: "Report.docx", Versions: v}, {Name: "gone\n.txt", Deleted: true, Versions: v[:1]}},
		"old":     {},
	}
}

func TestFindPath(t *testing.T) {
	point := "/home/me/drivethru"
	if runtime.GOOS == "windows" {
		point = "T:"
	}
	f := &finder{h: testHistory(), service: drive.Service{Name: "storage", Root: "/data"}, point: point}
	const doc = "lab/a b|Report.docx||"
	tests := map[string]string{
		"":                                  "|||",
		"lab":                               "lab|||",
		"/nfs/storage/lab/a b/Report.docx":  doc,
		"/data/lab/a b/Report.docx":         doc,
		" \"lab/a b/Report.docx\" ":         doc,
		"lab/a b/report.DOCX":               doc,
		"lab/.snap/daily-1/a b/Report.docx": doc,
		"/nfs/storage/.zfs/snapshot/x/lab/a b/Report.docx": doc,
		".snapshots/7/snapshot/lab/a b/Report.docx":        doc,
		"lab/.snapshot":        "lab|||",
		"lab/../lab/./a b/":    "lab/a b|||",
		"../../lab":            "lab|||",
		"lab/none.txt":         "lab||No earlier version of none.txt was found in this folder.|",
		"lab/none/deeper":      "lab||No earlier version of none was found in this folder.|",
		"top.txt/x":            "||top.txt is a file, not a folder.|",
		"/nfs/storage2/lab":    "|||this path is not in /nfs/storage, the folder of storage on the server",
		"/etc/passwd":          "|||this path is not in /nfs/storage, the folder of storage on the server",
		point + "/storage/lab": "lab|||",
		point:                  "|||",
		point + "/other/lab":   "|||this path is in other, and this window shows storage. Choose other in the menu, then Restore earlier version…",
	}
	if runtime.GOOS == "windows" {
		tests[`T:\storage\lab\a b\Report.docx`] = doc
		tests[`t:\Storage\lab\.snap\daily-2\a b\Report.docx`] = doc
		tests[drive.UNC+`\storage\lab\a b\Report.docx`] = doc
		tests[`C:\Users\me`] = "|||this path is not on the DriveThru drive"
		tests[`\\server\share`] = "|||this path is not on the DriveThru drive"
	}
	for text, want := range tests {
		dir, file, note, err := f.find(text)
		got := dir + "|"
		if file != nil {
			got += file.Name
		}
		got += "|" + note + "|"
		if err != nil {
			got += err.Error()
		}
		if got != want {
			t.Errorf("%q: %q, want %q", text, got, want)
		}
	}
}

func TestRestoreWindow(t *testing.T) {
	var did string
	w := &restoreWindow{
		finder: &finder{h: testHistory(), service: drive.Service{Name: "storage"}},
		may:    func(dir string, e drive.HistoryEntry, _ drive.Version) (bool, bool) { return !e.Deleted, true },
		restore: func(dir string, e drive.HistoryEntry, v drive.Version, how string) (string, error) {
			if did = dir + "|" + e.Name + "|" + v.Snapshot + "|" + how; how == "copy" {
				return "", errors.New("the disk\nis full")
			}
			return "Restored", nil
		},
	}
	show := strings.NewReplacer("\x1e", " / ", "\x1f", ",")
	for _, c := range [][2]string{
		{"folder 0", "folder / Choose a file, then one of its earlier versions. / D,1,lab / D,2,old   (deleted) / F,0,top.txt,2,"},
		{"folder 1", "folder / No file in this folder has an earlier version. / D,3,a b"},
		{"goto lab/a b/Report.docx", "goto /  / 1 / 1 / 3"},
		{"folder 3", "folder / Choose a file, then one of its earlier versions. / F,1,Report.docx,2, / F,2,gone?.txt,1,deleted"},
		{"goto lab/x", "goto / No earlier version of x was found in this folder. /  / 1"},
		{"restore 1 1 replace", "done / Restored"},
		{"restore 1 0 copy", "error / The disk?is full"},
		{"restore 1 2 copy", "error / Unknown version"},
		{"restore 9 0 copy", "error / Unknown file"},
		{"folder -1", "error / Unknown folder"},
		{"goto /etc", "error / This path is not in /nfs/storage, the folder of storage on the server"},
		{"what", "error / Unknown request"},
	} {
		if got := show.Replace(w.answer(c[0])); got != c[1] {
			t.Errorf("%s:\n got %s\nwant %s", c[0], got, c[1])
		}
		if c[0] == "restore 1 1 replace" && did != "lab/a b|Report.docx|daily-1|replace" {
			t.Errorf("restored %s", did)
		}
	}
	for id, want := range map[string]string{"1": "dcr", "2": "db"} {
		if r := strings.Split(w.answer("file "+id), "\x1e"); len(r) < 3 || !strings.HasPrefix(r[2], want+"\x1f") {
			t.Errorf("file %s: %q, want %s", id, r, want)
		}
	}
}
