// Package install puts drivethru's own executable in ~/.local/bin and, for the
// desktop app, adds a menu icon that starts that copy (owner, 2026-11-02,
// M84). Current user only; nothing needs administrator rights.
//
//   - Linux: ~/.local/bin/drivethru (the TUI: drivethru), ~/.local/share/applications/drivethru.desktop
//     and the icon in ~/.local/share/icons/hicolor/256x256/apps/drivethru.png.
//   - Windows: %USERPROFILE%\.local\bin\drivethru.exe (drivethru.exe) and a
//     Start menu shortcut.
//     Windows has no supported way for a program to pin itself to the
//     taskbar, so the notice says how to do it.
//   - macOS: ~/.local/bin/drivethru and ~/Applications/DriveThru.app, which
//     starts it (launcher.go).
//   - macOS (as an app; DriveThru is not released this way): the whole drivethru.app goes to ~/Applications (a
//     binary taken out of its bundle loses its Dock icon), with a link
//     ~/.local/bin/drivethru to the binary inside.
package install

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
)

// Variables so tests can use a temporary home and each OS's layout.
var (
	homeDir  = os.UserHomeDir
	goos     = runtime.GOOS
	shortcut = windowsShortcut // writes a Windows .lnk
)

// Result says what Self did.
type Result struct {
	Exe     string // the installed executable
	App     string // macOS: the installed drivethru.app
	Icon    string // the icon file or shortcut ("" when none)
	Changed bool   // something was copied or written
}

// Self installs the running executable exe. icon (a 256 px PNG) is used on
// Linux; with gui false no icon is added (the TUI). A program run by `go
// run` is not installed.
func Self(exe string, gui bool, icon []byte) (Result, error) {
	if strings.Contains(exe, "go-build") {
		return Result{}, nil
	}
	home, err := homeDir()
	if err != nil {
		return Result{}, err
	}
	if p, err := filepath.EvalSymlinks(exe); err == nil {
		exe = p
	}
	if systemInstall(exe) {
		return Result{}, nil
	}
	bin := filepath.Join(home, ".local", "bin")
	// An older copy under another name in bin (an M84 install kept the
	// download's name) stays as it is and doesn't replace the fixed-name one.
	realBin := bin // exe is resolved; resolve bin too (a linked home or bin)
	if p, err := filepath.EvalSymlinks(bin); err == nil {
		realBin = p
	}
	if samePath(filepath.Dir(exe), realBin) && !samePath(filepath.Base(exe), installName(gui)) {
		return Result{}, nil
	}
	if goos == "darwin" && gui {
		if app := bundleOf(exe); app != "" {
			return installApp(home, bin, app, exe)
		}
	}
	dest := filepath.Join(bin, installName(gui))
	changed, err := copyFile(exe, dest)
	if err != nil {
		return Result{}, err
	}
	r := Result{Exe: dest, Changed: changed}
	if !gui {
		return r, nil
	}
	switch goos {
	case "windows":
		appdata := os.Getenv("APPDATA")
		if appdata == "" {
			return r, nil
		}
		r.Icon = filepath.Join(appdata, "Microsoft", "Windows", "Start Menu", "Programs", "DriveThru.lnk")
		fixCase(r.Icon)
		if _, err := os.Stat(r.Icon); err != nil || changed {
			if err := shortcut(r.Icon, dest); err != nil {
				r.Icon = ""
				if changed { // report it once, not at every start
					return r, err
				}
				return r, nil
			}
			r.Changed = true
		}
	case "darwin":
		r.Icon = filepath.Join(home, "Applications", "DriveThru.app")
		w, err := launcher(r.Icon, dest, icon)
		if err != nil {
			return r, err
		}
		r.Changed = r.Changed || w
	case "linux":
		share := filepath.Join(home, ".local", "share")
		png := filepath.Join(share, "icons", "hicolor", "256x256", "apps", "drivethru.png")
		r.Icon = filepath.Join(share, "applications", "drivethru.desktop")
		for _, f := range []struct {
			path string
			data []byte
		}{{png, icon}, {r.Icon, desktopFile(dest, png)}} {
			w, err := writeIfDifferent(f.path, f.data, 0o644)
			if err != nil {
				return r, err
			}
			r.Changed = r.Changed || w
		}
	}
	return r, nil
}

// installName is the installed file's fixed name, whatever the download was
// called: release assets carry the platform (drivethru-linux-amd64) and a
// browser may add " (1)", but the docs and the icon use drivethru / drivethru.
func installName(gui bool) string {
	n := "drivethru"
	if gui {
		n = "drivethru"
	}
	if goos == "windows" {
		n += ".exe"
	}
	return n
}

// fixCase gives an existing file the upper and lower case of p. Windows shows
// the name the file was made with (drivethru up to v1.0.1).
func fixCase(p string) {
	entries, _ := os.ReadDir(filepath.Dir(p))
	for _, e := range entries {
		if n := e.Name(); n != filepath.Base(p) && strings.EqualFold(n, filepath.Base(p)) {
			_ = os.Rename(filepath.Join(filepath.Dir(p), n), p)
		}
	}
}

// samePath compares paths, ignoring case on Windows.
func samePath(a, b string) bool {
	if goos == "windows" {
		return strings.EqualFold(a, b)
	}
	return a == b
}

// System reports whether exe is in a folder that IT manages.
func System(exe string) bool { return systemInstall(exe) }

// systemInstall reports whether exe is in a folder that IT manages: such a
// copy gets its updates there, so a private copy would hide them.
func systemInstall(exe string) bool {
	var dirs []string
	if goos == "windows" {
		for _, v := range []string{"ProgramFiles", "ProgramFiles(x86)", "ProgramW6432"} {
			if d := os.Getenv(v); d != "" {
				dirs = append(dirs, strings.ToLower(strings.TrimRight(d, `\/`))+`\`)
			}
		}
		exe = strings.ToLower(exe)
	} else {
		dirs = []string{"/Applications/", "/usr/", "/opt/"}
	}
	for _, d := range dirs {
		if strings.HasPrefix(exe, d) {
			return true
		}
	}
	return false
}

// Notice is the message for the user, or "" when nothing changed.
func (r Result) Notice() string {
	if !r.Changed {
		return ""
	}
	switch {
	case r.App != "":
		return "DriveThru is installed in " + r.App + ", with a link in " + filepath.Dir(r.Exe) + ". Find it in Launchpad or in the Applications folder of your home folder; to keep it in the Dock, drag it there."
	case r.Icon == "":
		return "DriveThru is installed in " + r.Exe + "."
	case goos == "windows":
		return "DriveThru is installed in " + r.Exe + ". Its icon is in the Start menu. To add it to the taskbar, right-click the icon there and choose Pin to taskbar."
	case goos == "darwin":
		return "DriveThru is installed in " + r.Exe + ". Its icon is in the Applications folder of your home folder."
	default:
		return "DriveThru is installed in " + r.Exe + ". Its icon is in your applications menu: search for DriveThru."
	}
}

// desktopFile is the menu entry; the paths are quoted for the Exec and Icon
// keys (Desktop Entry spec).
func desktopFile(exe, icon string) []byte {
	q := strings.NewReplacer(`\`, `\\\\`, `"`, `\\"`, "`", "\\\\`", `$`, `\\$`, "%", "%%")
	return []byte("[Desktop Entry]\nType=Application\nName=DriveThru\nComment=Remote folders as a drive\n" +
		"Exec=\"" + q.Replace(exe) + "\"\nIcon=" + icon + "\nTerminal=false\nCategories=Science;Utility;\n")
}

// bundleOf returns the .app folder that holds exe, or "".
func bundleOf(exe string) string {
	for d := filepath.Dir(exe); d != filepath.Dir(d); d = filepath.Dir(d) {
		if strings.HasSuffix(d, ".app") {
			return d
		}
	}
	return ""
}

// installApp copies the bundle app to ~/Applications/DriveThru.app (unless it
// runs from there or that copy has the same binary) and links bin/<exe> to
// the binary inside.
func installApp(home, bin, app, exe string) (Result, error) {
	dst := filepath.Join(home, "Applications", "DriveThru.app")
	rel, err := filepath.Rel(app, exe)
	if err != nil {
		return Result{}, err
	}
	r := Result{App: dst, Exe: filepath.Join(dst, rel)}
	if app != dst {
		if same, _ := sameContent(exe, r.Exe); !same {
			if err := replaceDir(app, dst); err != nil {
				return Result{}, err
			}
			r.Changed = true
		}
	}
	link := filepath.Join(bin, installName(true))
	if cur, err := os.Readlink(link); err != nil || cur != r.Exe {
		if err := os.MkdirAll(bin, 0o755); err != nil {
			return r, err
		}
		tmp := link + ".drivethru-new"
		_ = os.Remove(tmp)
		if err := os.Symlink(r.Exe, tmp); err != nil {
			return r, err
		}
		if err := os.Rename(tmp, link); err != nil {
			return r, err
		}
		r.Changed = true
	}
	return r, nil
}

// replaceDir copies the folder src to dst, replacing an older dst only once
// the new copy is complete.
func replaceDir(src, dst string) error {
	tmp, old := dst+".drivethru-new", dst+".drivethru-old"
	_ = os.RemoveAll(tmp)
	if err := copyTree(src, tmp); err != nil {
		_ = os.RemoveAll(tmp)
		return err
	}
	_ = os.RemoveAll(old)
	if err := os.Rename(dst, old); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if err := os.Rename(tmp, dst); err != nil {
		_ = os.Rename(old, dst)
		return err
	}
	return os.RemoveAll(old) // the replaced copy of drivethru's own app
}

func copyTree(src, dst string) error {
	return filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, p)
		to := filepath.Join(dst, rel)
		switch {
		case d.Type()&fs.ModeSymlink != 0:
			l, err := os.Readlink(p)
			if err != nil {
				return err
			}
			return os.Symlink(l, to)
		case d.IsDir():
			return os.MkdirAll(to, 0o755)
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		return copyData(p, to, info.Mode().Perm())
	})
}

// copyFile copies src to dest through a temporary file in dest's folder
// (created if needed). It does nothing when src is dest or dest has the same
// content.
func copyFile(src, dest string) (bool, error) {
	if p, err := filepath.EvalSymlinks(dest); err == nil && p == src {
		return false, nil
	}
	if same, _ := sameContent(src, dest); same {
		return false, nil
	}
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return false, err
	}
	tmp := dest + ".drivethru-new"
	if err := copyData(src, tmp, 0o755); err != nil {
		_ = os.Remove(tmp)
		return false, err
	}
	// Windows can rename a running exe (the SSH helper may still run from
	// the old copy) but not replace or delete it: move it aside first.
	old := asideName(dest)
	if err := os.Rename(dest, old); err != nil && !errors.Is(err, fs.ErrNotExist) {
		_ = os.Remove(tmp)
		return false, err
	}
	if err := os.Rename(tmp, dest); err != nil {
		_ = os.Rename(old, dest)
		_ = os.Remove(tmp)
		return false, err
	}
	_ = os.Remove(old) // fails while it runs; the next update removes it
	return true, nil
}

// asideName deletes the old copies of dest that no process runs from any more
// and returns a free name for the next one.
func asideName(dest string) string {
	base := dest + ".drivethru-old"
	name := ""
	for i := range 100 {
		n := base
		if i > 0 {
			n += strconv.Itoa(i)
		}
		if err := os.Remove(n); (err == nil || errors.Is(err, fs.ErrNotExist)) && name == "" {
			name = n
		}
	}
	if name == "" {
		return base
	}
	return name
}

func copyData(src, dst string, perm fs.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, perm)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

func sameContent(a, b string) (bool, error) {
	ia, err := os.Stat(a)
	if err != nil {
		return false, err
	}
	ib, err := os.Stat(b)
	if err != nil || ia.Size() != ib.Size() {
		return false, err
	}
	ha, err := fileHash(a)
	if err != nil {
		return false, err
	}
	hb, err := fileHash(b)
	return err == nil && bytes.Equal(ha, hb), err
}

func fileHash(p string) ([]byte, error) {
	f, err := os.Open(p)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return nil, err
	}
	return h.Sum(nil), nil
}

// writeIfDifferent writes data to p unless p already holds it.
func writeIfDifferent(p string, data []byte, perm fs.FileMode) (bool, error) {
	if cur, err := os.ReadFile(p); err == nil && bytes.Equal(cur, data) {
		return false, nil
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return false, err
	}
	return true, os.WriteFile(p, data, perm)
}
