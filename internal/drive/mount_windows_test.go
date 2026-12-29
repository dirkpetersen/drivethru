//go:build cmount

package drive

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/rclone/rclone/cmd/mountlib"
	"github.com/rclone/rclone/vfs"
	"golang.org/x/sys/windows"

	"github.com/dirkpetersen/drivethru/internal/winfsp"
)

var (
	lastMounted *Mounted // by mountLocal
	localOne    string   // the local folder of its service one
	macMount    string   // the setting mountLocal uses
)

// mountLocal shows two temporary local folders as the services one and two,
// with DriveThru's own mount settings, and returns the drive's root, e.g. Z:\.
func mountLocal(t *testing.T) string { return mountRule(t, nil) }

func mountRule(t *testing.T, r *homeRule) string {
	t.Helper()
	if !winfsp.Installed() {
		t.Skip("WinFsp is not installed")
	}
	t.Setenv("LocalAppData", t.TempDir()) // the VFS cache; not the user's own
	share = `\\sshfs\DriveThruTest`
	if err := initRclone(); err != nil {
		t.Fatal(err)
	}
	used, err := windows.GetLogicalDrives()
	if err != nil {
		t.Fatal(err)
	}
	letter := ""
	for l := 'Z'; l >= 'D' && letter == ""; l-- {
		if used&(1<<(l-'A')) == 0 {
			letter = string(l)
		}
	}
	if letter == "" {
		t.Skip("no free drive letter")
	}
	localOne = t.TempDir()
	f, err := combined(context.Background(), map[string]string{"one": localOne, "two": t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	g, err := NewGuard(nil)
	if err != nil {
		t.Fatal(err)
	}
	w := g.wrap(f)
	w.home = r
	m, err := mountFs(Drive{Letter: letter, MacMount: macMount}, w)
	if err != nil {
		t.Fatal(err)
	}
	lastMounted = m
	t.Cleanup(func() {
		if m != lastMounted {
			return // the test ended it
		}
		if err := m.Unmount(); err != nil {
			t.Error(err)
		}
	})
	return letter + `:\`
}

// TestUserHasFullAccess: programs such as Word open files with rights beyond
// read and write, and fall back to read-only when one of them is refused.
func TestUserHasFullAccess(t *testing.T) {
	root := mountLocal(t)
	if e, err := os.ReadDir(root); err != nil || len(e) != 2 || e[0].Name() != "one" || e[1].Name() != "two" {
		t.Fatalf("services on the drive: %v, %v", e, err)
	}
	dir := filepath.Join(root, "two", "sub")
	if err := os.Mkdir(dir, 0o777); err != nil {
		t.Fatal(err)
	}
	doc := filepath.Join(dir, "a.docx")
	if err := os.WriteFile(doc, []byte("one"), 0o666); err != nil {
		t.Fatal(err)
	}
	const fileAllAccess = windows.STANDARD_RIGHTS_REQUIRED | windows.SYNCHRONIZE | 0x1ff
	for _, p := range []string{root, dir, doc} {
		n, err := windows.UTF16PtrFromString(p)
		if err != nil {
			t.Fatal(err)
		}
		h, err := windows.CreateFile(n, fileAllAccess, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
			nil, windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS, 0)
		if err != nil {
			t.Errorf("full access to %s: %v", p, err)
			continue
		}
		windows.CloseHandle(h)
	}
	// Save over the same name, in place and through a rename.
	if err := os.WriteFile(doc, []byte("two"), 0o666); err != nil {
		t.Error(err)
	}
	tmp := filepath.Join(dir, "~WRD0001.tmp")
	if err := os.WriteFile(tmp, []byte("three"), 0o666); err != nil {
		t.Fatal(err)
	}
	if err := rename(tmp, doc); err != nil {
		t.Error(err)
	}
	if b, err := os.ReadFile(doc); err != nil || string(b) != "three" {
		t.Errorf("after saving: %q, %v", b, err)
	}
}

// TestMountWhileNameTaken: Windows can keep the share name of the last drive
// for a while. The next mount must wait for it, not leave the user with a
// drive that is not there.
func TestMountWhileNameTaken(t *testing.T) {
	mountLocal(t)
	last, done := lastMounted, make(chan error, 1)
	time.AfterFunc(3*time.Second, func() { done <- last.Unmount() })
	start := time.Now()
	root := mountLocal(t)
	if d := time.Since(start); d < 3*time.Second {
		t.Errorf("mounted after %v, while the name was taken", d)
	}
	if e, err := os.ReadDir(root); err != nil || len(e) != 2 {
		t.Errorf("services on the drive: %v, %v", e, err)
	}
	if err := <-done; err != nil {
		t.Error(err)
	}
}

// TestDotFilesHidden: names with a dot in front are hidden, and programs can
// still save them.
func TestDotFilesHidden(t *testing.T) {
	root := mountLocal(t)
	dir := filepath.Join(root, "one")
	if err := os.Mkdir(filepath.Join(dir, ".config"), 0o777); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{".bashrc", "a.txt", ".config/x.txt"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("one"), 0o666); err != nil {
			t.Fatal(err)
		}
	}
	for name, want := range map[string]bool{".bashrc": true, ".config": true, "a.txt": false, ".config/x.txt": false, "": false} {
		n, err := windows.UTF16PtrFromString(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		a, err := windows.GetFileAttributes(n)
		if err != nil || a&windows.FILE_ATTRIBUTE_HIDDEN != 0 != want {
			t.Errorf("%q: attributes %#x, %v; want hidden %v", name, a, err, want)
		}
	}
	rc := filepath.Join(dir, ".bashrc")
	n, err := windows.UTF16PtrFromString(rc)
	if err != nil {
		t.Fatal(err)
	}
	// CREATE_ALWAYS is not here: Windows refuses it for hidden files on any disk.
	for how, mode := range map[string]uint32{"truncate": windows.TRUNCATE_EXISTING, "open": windows.OPEN_ALWAYS} {
		h, err := windows.CreateFile(n, windows.GENERIC_WRITE, windows.FILE_SHARE_READ, nil, mode, windows.FILE_ATTRIBUTE_NORMAL, 0)
		if err != nil {
			t.Errorf("saving a hidden file with %s: %v", how, err)
			continue
		}
		windows.CloseHandle(h)
	}
	tmp := filepath.Join(dir, "tmp")
	if err := os.WriteFile(tmp, []byte("two"), 0o666); err != nil {
		t.Fatal(err)
	}
	if err := rename(tmp, rc); err != nil {
		t.Errorf("replacing a hidden file: %v", err)
	}
}

// rename tries for 5 s: a virus scanner may hold a new file for a moment, on
// any disk.
func rename(from, to string) error {
	err := os.Rename(from, to)
	for end := time.Now().Add(5 * time.Second); err != nil && time.Now().Before(end); err = os.Rename(from, to) {
		time.Sleep(50 * time.Millisecond)
	}
	return err
}

// TestHomeNoUpload: on the drive, new files are refused in the home
// directory (here the service one), and editing works as Word does it.
func TestHomeNoUpload(t *testing.T) {
	refused := make(chan string, 10)
	home := func(dir string) bool { return within(dir, "one") }
	root := mountRule(t, &homeRule{inHome: home, refused: func(n string) { refused <- n }})
	one, two := filepath.Join(root, "one"), filepath.Join(root, "two")
	doc := filepath.Join(one, "a.docx")
	if err := os.WriteFile(filepath.Join(localOne, "a.docx"), []byte("one"), 0o666); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(one, "new.txt"), []byte("x"), 0o666); !os.IsPermission(err) {
		t.Errorf("a new file: %v", err)
	} else if n := <-refused; n != "one/new.txt" {
		t.Errorf("refused %q", n)
	}
	if err := os.Mkdir(filepath.Join(one, "dir"), 0o777); !os.IsPermission(err) {
		t.Errorf("a new folder: %v", err)
	}
	if err := os.WriteFile(filepath.Join(two, "new.txt"), []byte("x"), 0o666); err != nil {
		t.Errorf("a new file elsewhere: %v", err)
	}
	if err := os.WriteFile(doc, []byte("two"), 0o666); err != nil {
		t.Errorf("editing in place: %v", err)
	}
	tmp, old := filepath.Join(one, "~WRD0001.tmp"), filepath.Join(one, "~WRL0002.tmp")
	if err := os.WriteFile(tmp, []byte("three"), 0o666); err != nil {
		t.Fatal(err)
	}
	if err := rename(doc, old); err != nil {
		t.Fatal(err)
	}
	if err := rename(tmp, doc); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(old); err != nil {
		t.Error(err)
	}
	if b, err := os.ReadFile(doc); err != nil || string(b) != "three" {
		t.Errorf("after saving: %q, %v", b, err)
	}
}

// TestMacFUSEFallback plays a Mac with a macFUSE that does not work: the
// drive must come up the normal way, and work.
func TestMacFUSEFallback(t *testing.T) {
	fn, files := macFUSEFn, macFUSEFiles
	t.Cleanup(func() { macFUSEFn, macFUSEFiles, macMount = fn, files, "" })
	tries := 0
	macFUSEFn = func(r *homeRule) mountlib.MountFn {
		return func(v *vfs.VFS, _ string, _ *mountlib.Options) (<-chan error, func() error, string, error) {
			r.attach(v)
			tries++
			return nil, nil, "", errors.New("not allowed")
		}
	}
	macFUSEFiles = []string{filepath.Join(t.TempDir(), "missing")}
	if MacFUSEInstalled() {
		t.Error("installed without its files")
	}
	macFUSEFiles = []string{t.TempDir()}
	for _, set := range []string{"", MacNFS, MacFUSE} {
		tries, macMount = 0, set
		root := mountLocal(t)
		want := 0
		if set == MacFUSE {
			want = 1
		}
		if tries != want || lastMounted.MacFUSE {
			t.Errorf("setting %q: %d tries, macFUSE %v", set, tries, lastMounted.MacFUSE)
		}
		if err := os.WriteFile(filepath.Join(root, "one", "a.txt"), []byte(set), 0o666); err != nil {
			t.Error(err)
		}
		if err := lastMounted.Unmount(); err != nil {
			t.Error(err)
		}
		if b, err := os.ReadFile(filepath.Join(localOne, "a.txt")); err != nil || string(b) != set {
			t.Errorf("setting %q: stored %q, %v", set, b, err)
		}
		lastMounted = nil
	}
}
