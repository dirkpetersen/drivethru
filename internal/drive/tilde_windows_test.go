//go:build cmount

package drive

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"golang.org/x/sys/windows"
)

func TestTildeFilesHidden(t *testing.T) {
	one := filepath.Join(mountLocal(t), "one")
	hidden := func(name string, want bool) {
		t.Helper()
		all, err := os.ReadDir(one)
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range all {
			if e.Name() != name {
				continue
			}
			i, err := e.Info()
			if err != nil {
				t.Fatal(err)
			}
			if a := i.Sys().(*syscall.Win32FileAttributeData).FileAttributes; (a&windows.FILE_ATTRIBUTE_HIDDEN != 0) != want {
				t.Errorf("%s: attributes %#x, want hidden %v", name, a, want)
			}
			return
		}
		t.Errorf("%s is not listed", name)
	}
	write(t, "owner", one, "~$report.docx")
	write(t, "x", one, "~temp.tmp")
	write(t, "x", one, "a~b.txt")
	if err := os.Mkdir(filepath.Join(one, "~folder"), 0o700); err != nil {
		t.Fatal(err)
	}
	hidden("~$report.docx", true)
	hidden("~temp.tmp", true)
	hidden("a~b.txt", false)
	hidden("~folder", false)

	// Programs must still be able to open such a file in every way. For Office's
	// own they ask with the mark, as on any disk.
	for name, mark := range map[string]uint32{"~temp.tmp": windows.FILE_ATTRIBUTE_NORMAL, "~$report.docx": windows.FILE_ATTRIBUTE_HIDDEN} {
		for _, how := range []uint32{windows.OPEN_ALWAYS, windows.TRUNCATE_EXISTING, windows.CREATE_ALWAYS} {
			w, _ := windows.UTF16PtrFromString(filepath.Join(one, name))
			h, err := windows.CreateFile(w, windows.GENERIC_READ|windows.GENERIC_WRITE, 0, nil, how, mark, 0)
			if err != nil {
				t.Errorf("open %s with %d: %v", name, how, err)
				continue
			}
			windows.CloseHandle(h)
		}
		write(t, "again", one, name)
		holds(t, "again", one, name)
	}
	// Office saves to a ~ file and renames it: the document must be visible.
	write(t, "new", one, "~WRD0001.tmp")
	if err := os.Rename(filepath.Join(one, "~WRD0001.tmp"), filepath.Join(one, "report.docx")); err != nil {
		t.Fatal(err)
	}
	hidden("report.docx", false)
	holds(t, "new", one, "report.docx")
	if err := os.Remove(filepath.Join(one, "~$report.docx")); err != nil {
		t.Error(err)
	}
}
