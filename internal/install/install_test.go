package install

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/dirkpetersen/drivethru/internal/icon"
)

// layout points the package at a temporary home for one OS.
func layout(t *testing.T, os_ string) string {
	t.Helper()
	home := t.TempDir()
	oh, og, os2 := homeDir, goos, shortcut
	t.Cleanup(func() { homeDir, goos, shortcut = oh, og, os2 })
	homeDir = func() (string, error) { return home, nil }
	goos = os_
	return home
}

func writeExe(t *testing.T, p, body string) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestSelfLinux(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("simulates Linux paths and file modes, which a Windows file system cannot hold")
	}
	home := layout(t, "linux")
	exe := writeExe(t, filepath.Join(home, "Downloads", "drivethru-linux-amd64"), "v1")
	r, err := Self(exe, true, []byte("png"))
	if err != nil || !r.Changed {
		t.Fatalf("first install: %+v %v", r, err)
	}
	dest := filepath.Join(home, ".local", "bin", "drivethru")
	if b, _ := os.ReadFile(dest); string(b) != "v1" || r.Exe != dest {
		t.Fatalf("copy: %q at %s", b, r.Exe)
	}
	if fi, _ := os.Stat(dest); fi.Mode().Perm()&0o100 == 0 {
		t.Fatalf("copy not executable: %v", fi.Mode())
	}
	d, _ := os.ReadFile(filepath.Join(home, ".local", "share", "applications", "drivethru.desktop"))
	if !strings.Contains(string(d), `Exec="`+dest+`"`) || !strings.Contains(string(d), "\nName=DriveThru\n") {
		t.Fatalf("desktop file: %s", d)
	}
	if !strings.Contains(r.Notice(), dest) || !strings.Contains(r.Notice(), "applications menu") {
		t.Fatalf("notice: %s", r.Notice())
	}
	// Same content again, and the installed copy itself: nothing to do.
	for _, e := range []string{exe, dest} {
		if r, err := Self(e, true, []byte("png")); err != nil || r.Changed || r.Notice() != "" {
			t.Fatalf("again from %s: %+v %v", e, r, err)
		}
	}
	// A different build replaces the copy.
	writeExe(t, exe, "v2")
	if r, _ := Self(exe, true, []byte("png")); !r.Changed {
		t.Fatal("update not copied")
	}
	if b, _ := os.ReadFile(dest); string(b) != "v2" {
		t.Fatalf("update: %q", b)
	}
}

func TestSelfTUIAndGoRun(t *testing.T) {
	home := layout(t, "linux")
	exe := writeExe(t, filepath.Join(home, "dl", "drivethru-linux-amd64"), "tui")
	r, err := Self(exe, false, nil)
	if err != nil || r.Icon != "" || r.Notice() != "DriveThru is installed in "+filepath.Join(home, ".local", "bin", "drivethru")+"." {
		t.Fatalf("tui: %+v %v %q", r, err, r.Notice())
	}
	if _, err := os.Stat(filepath.Join(home, ".local", "share")); err == nil {
		t.Fatal("the TUI added an icon")
	}
	if r, _ := Self(filepath.Join(home, "go-build123", "exe", "drivethru"), false, nil); r.Changed {
		t.Fatal("go run binary installed")
	}
}

func TestSelfWindows(t *testing.T) {
	home := layout(t, "windows")
	t.Setenv("APPDATA", filepath.Join(home, "AppData"))
	var calls []string
	shortcut = func(lnk, exe string) error {
		calls = append(calls, exe)
		return os.WriteFile(lnk, nil, 0o644)
	}
	if err := os.MkdirAll(filepath.Join(home, "AppData", "Microsoft", "Windows", "Start Menu", "Programs"), 0o755); err != nil {
		t.Fatal(err)
	}
	programs := filepath.Join(home, "AppData", "Microsoft", "Windows", "Start Menu", "Programs")
	writeExe(t, filepath.Join(programs, "drivethru.lnk"), "of v1.0.1")
	exe := writeExe(t, filepath.Join(home, "Downloads", "drivethru-windows-amd64 (1).exe"), "w")
	r, err := Self(exe, true, nil)
	if r.Exe != filepath.Join(home, ".local", "bin", "drivethru.exe") {
		t.Fatalf("installed as %s", r.Exe)
	}
	if err != nil || len(calls) != 1 || calls[0] != r.Exe || !strings.Contains(r.Notice(), "Pin to taskbar") {
		t.Fatalf("%+v %v %v", r, err, calls)
	}
	if e, _ := os.ReadDir(programs); len(e) != 1 || e[0].Name() != "DriveThru.lnk" {
		t.Errorf("Start menu: %v", e)
	}
	if r, _ := Self(exe, true, nil); r.Changed || len(calls) != 1 {
		t.Fatalf("again: %+v %v", r, calls)
	}
}

func TestSelfMacBundle(t *testing.T) {
	home := layout(t, "darwin")
	app := filepath.Join(home, "Downloads", "drivethru.app")
	exe := writeExe(t, filepath.Join(app, "Contents", "MacOS", "drivethru-darwin-arm64"), "m1")
	writeExe(t, filepath.Join(app, "Contents", "Info.plist"), "plist")
	if err := os.Symlink("MacOS/drivethru-darwin-arm64", filepath.Join(app, "Contents", "link")); err != nil {
		if runtime.GOOS == "windows" {
			t.Skipf("links need Developer Mode or administrator rights on Windows: %v", err)
		}
		t.Fatal(err)
	}
	r, err := Self(exe, true, nil)
	inst := filepath.Join(home, "Applications", "DriveThru.app")
	if err != nil || !r.Changed || r.App != inst {
		t.Fatalf("%+v %v", r, err)
	}
	if b, _ := os.ReadFile(filepath.Join(inst, "Contents", "Info.plist")); string(b) != "plist" {
		t.Fatal("bundle not copied")
	}
	if l, _ := os.Readlink(filepath.Join(home, ".local", "bin", "drivethru")); l != r.Exe {
		t.Fatalf("link %q, want %q", l, r.Exe)
	}
	if r, _ := Self(exe, true, nil); r.Changed {
		t.Fatal("same bundle copied again")
	}
	writeExe(t, exe, "m2")
	if r, _ := Self(exe, true, nil); !r.Changed {
		t.Fatal("new bundle not copied")
	}
	if b, _ := os.ReadFile(r.Exe); string(b) != "m2" {
		t.Fatalf("update: %q", b)
	}
	if _, err := os.Stat(inst + ".drivethru-old"); err == nil {
		t.Fatal("old bundle left behind")
	}
}

func TestSystemInstallSkipped(t *testing.T) {
	layout(t, "linux")
	for _, p := range []string{"/opt/drivethru/drivethru", "/usr/local/bin/drivethru"} {
		if !systemInstall(p) {
			t.Errorf("%s not seen as IT-installed", p)
		}
	}
	goos = "windows"
	t.Setenv("ProgramFiles", `C:\Program Files`)
	if !systemInstall(`c:\program files\drivethru\drivethru.exe`) || systemInstall(`C:\Users\u\Downloads\drivethru.exe`) {
		t.Error("Windows Program Files check")
	}
}

func TestDesktopQuoting(t *testing.T) {
	got := string(desktopFile(`/h/a b\c$d"e`, "/i.png"))
	if !strings.Contains(got, `Exec="/h/a b\\\\c\\$d\\"e"`) {
		t.Fatalf("%s", got)
	}
}

// M86.5: an older copy in bin under the download's name doesn't replace the
// fixed-name copy (it would downgrade it).
func TestSelfOldNameInBinSkipped(t *testing.T) {
	home := layout(t, "linux")
	bin := filepath.Join(home, ".local", "bin")
	writeExe(t, filepath.Join(bin, "drivethru"), "new")
	old := writeExe(t, filepath.Join(bin, "drivethru-linux-amd64"), "old")
	if r, err := Self(old, false, nil); err != nil || r.Changed {
		t.Fatalf("%+v %v", r, err)
	}
	if b, _ := os.ReadFile(filepath.Join(bin, "drivethru")); string(b) != "new" {
		t.Fatalf("drivethru replaced: %q", b)
	}
}

// On a real Mac this also starts the program through its icon.
func TestSelfMac(t *testing.T) {
	home := layout(t, "darwin")
	started := filepath.Join(home, "started")
	exe := writeExe(t, filepath.Join(home, "Downloads", "drivethru-macos"), "#!/bin/sh\necho \"$0\" > '"+started+"'\n")
	r, err := Self(exe, true, icon.PNG(256, icon.Blue))
	app := filepath.Join(home, "Applications", "DriveThru.app")
	if err != nil || !r.Changed || r.Icon != app || !strings.Contains(r.Notice(), "Applications folder") {
		t.Fatalf("%+v %v", r, err)
	}
	if r, err := Self(exe, true, icon.PNG(256, icon.Blue)); err != nil || r.Changed {
		t.Errorf("again: %+v %v", r, err)
	}
	if runtime.GOOS != "darwin" {
		return
	}
	if out, err := exec.Command("plutil", "-lint", filepath.Join(app, "Contents", "Info.plist")).CombinedOutput(); err != nil {
		t.Errorf("%s", out)
	}
	if out, err := exec.Command("sips", "-g", "pixelWidth", filepath.Join(app, "Contents", "Resources", "DriveThru.icns")).CombinedOutput(); err != nil || !strings.Contains(string(out), "256") {
		t.Errorf("icon: %s", out)
	}
	if out, err := exec.Command("open", app).CombinedOutput(); err != nil {
		t.Fatalf("open: %v %s", err, out)
	}
	for range 100 {
		if b, _ := os.ReadFile(started); len(b) > 0 {
			if got := strings.TrimSpace(string(b)); got != r.Exe {
				t.Errorf("the icon started %s, want %s", got, r.Exe)
			}
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Error("the icon did not start the program")
}
