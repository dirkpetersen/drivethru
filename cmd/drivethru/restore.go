package main

import (
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"
	"unicode"

	"github.com/dirkpetersen/drivethru/internal/dialog"
	"github.com/dirkpetersen/drivethru/internal/drive"
)

const timeText = "2006-01-02 15:04"

// restoreFile lets the user pick a file of the service s, one of its earlier
// versions in the server's snapshots, and where to put it.
func (a *app) restoreFile(s drive.Service) {
	if !a.restoring.TryLock() {
		return // already on screen
	}
	defer a.restoring.Unlock()
	err := a.restoreFrom(s)
	a.setStatus("")
	if err != nil && !canceled(err) {
		dialog.Info(a.ctx, title, "Restoring from "+s.Name+" did not work: "+err.Error())
	}
}

func (a *app) restoreFrom(s drive.Service) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	a.setStatus("Looking for earlier versions…")
	h, err := drive.OpenHistory([]string{exe, "ssh-exec", s.Alias}, s.Root)
	if err != nil {
		return err
	}
	defer h.Close()
	dir := ""
	for {
		a.setStatus("Looking for earlier versions…")
		list, snapshots, err := h.Folder(dir)
		a.setStatus("")
		if err != nil {
			return err
		}
		if dir == "" && snapshots == 0 && len(list) == 0 {
			return errors.New("the server shows no snapshots for this folder. Ask your IT support whether there is a backup")
		}
		var items []string
		if dir != "" {
			items = append(items, "[Up one folder]")
		}
		for _, e := range list {
			items = append(items, entryText(e))
		}
		n, err := dialog.Choose(a.ctx, title+": restore an earlier version", restoreText(path.Join(s.Name, dir), snapshots), items)
		if err != nil {
			return err
		}
		if dir != "" {
			if n == 0 {
				if dir = path.Dir(dir); dir == "." {
					dir = ""
				}
				continue
			}
			n--
		}
		if e := list[n]; e.Dir {
			dir = path.Join(dir, e.Name)
		} else if done, err := a.restoreVersion(h, s, path.Join(dir, e.Name), e); done || err != nil {
			return err
		}
	}
}

func restoreText(folder string, snapshots int) string {
	if snapshots == 0 {
		return "Folder " + printable(folder) + "\n\nThe server shows no snapshots here. Choose a folder:"
	}
	return "Folder " + printable(folder) + "\n\nChoose a file to see its earlier versions, or a folder to open it. Only files that have an earlier version are listed:"
}

// printable keeps names from the server from breaking a list.
func printable(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return '?'
		}
		return r
	}, s)
}

func entryText(e drive.HistoryEntry) string {
	s := printable(e.Name)
	if e.Dir {
		s += "/"
	}
	if e.Deleted {
		s += "   (deleted)"
	}
	if n := len(e.Versions); n == 1 {
		s += "   1 earlier version"
	} else if n > 1 {
		s += fmt.Sprintf("   %d earlier versions", n)
	}
	return s
}

func versionLine(v drive.Version) string {
	return fmt.Sprintf("Changed %s, %s   (snapshot %s)", v.Time.Local().Format(timeText), sizeText(v.Size), printable(v.Snapshot))
}

func sizeText(n int64) string {
	const units = "KMGTPE"
	if n < 1024 {
		return fmt.Sprintf("%d bytes", n)
	}
	f, i := float64(n)/1024, 0
	for ; f >= 1024 && i < len(units)-1; i++ {
		f /= 1024
	}
	return fmt.Sprintf("%.1f %ciB", f, units[i])
}

// copyName is the name of a restored copy, e.g. "a (2026-12-27 14.03).docx".
func copyName(name string, v drive.Version) string {
	ext := path.Ext(name)
	if ext == name { // .bashrc
		ext = ""
	}
	return strings.TrimSuffix(name, ext) + v.Time.Local().Format(" (2006-01-02 15.04)") + ext
}

// restoreVersion restores the file name (below the service's folder). done is
// false when the user went back to the list.
func (a *app) restoreVersion(h *drive.History, s drive.Service, name string, e drive.HistoryEntry) (done bool, err error) {
	items := make([]string, len(e.Versions))
	for i, v := range e.Versions {
		items[i] = versionLine(v)
	}
	n, err := dialog.Choose(a.ctx, title+": "+printable(e.Name), "Earlier versions of "+printable(e.Name)+", the newest first. Choose one:", items)
	if canceled(err) && a.ctx.Err() == nil {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	v := e.Versions[n]

	a.mu.Lock()
	m := a.m
	a.mu.Unlock()
	onDrive := path.Join(s.Name, name)
	beside := path.Join(path.Dir(onDrive), copyName(e.Name, v))
	type place struct{ text, name string } // without a name: the Downloads folder
	var places []place
	if m != nil {
		if m.MayStore(beside) && !m.Exists(beside) {
			places = append(places, place{"Save it as a copy in the same folder: " + printable(path.Base(beside)), beside})
		}
		if m.MayStore(onDrive) {
			text := "Replace the current file"
			if e.Deleted {
				text = "Put it back under its old name"
			}
			places = append(places, place{text, onDrive})
		}
	}
	places = append(places, place{"Save it in the Downloads folder of this computer", ""})
	texts := make([]string, len(places))
	for i, p := range places {
		texts[i] = p.text
	}
	n, err = dialog.Choose(a.ctx, title+": "+printable(e.Name), versionLine(v)+"\n\nWhere do you want it?", texts)
	if canceled(err) && a.ctx.Err() == nil {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	a.setStatus("Restoring " + printable(e.Name) + "…")
	to := places[n].name
	if to == "" {
		file := freeName(downloads(), localName(copyName(e.Name, v)))
		if err := h.Fetch(v, file); err != nil {
			return false, err
		}
		a.setStatus("")
		reveal(file)
		return true, nil
	}
	// First to this computer, so a lost connection cannot leave half a file.
	tmp, err := os.MkdirTemp("", "drivethru-restore-")
	if err != nil {
		return false, err
	}
	defer os.RemoveAll(tmp)
	file := filepath.Join(tmp, "file")
	if err := h.Fetch(v, file); err != nil {
		return false, err
	}
	for _, f := range m.Editing() {
		if f == to {
			return false, errors.New("the file is open in a program. Close it first")
		}
	}
	if err := m.Store(file, to); err != nil {
		return false, err
	}
	a.setStatus("")
	dialog.Info(a.ctx, title, "Restored: "+printable(to)+"\n\nIt goes to the server in a few seconds, when the icon is blue again.")
	return true, nil
}

// localName makes name safe for a file on this computer.
func localName(name string) string {
	name = strings.TrimRight(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || strings.ContainsRune(`<>:"/\|?*`, r) {
			return '_'
		}
		return r
	}, name), ". ")
	if name == "" {
		return "file"
	}
	return name
}

// freeName is the path of a file in dir that does not exist yet.
func freeName(dir, name string) string {
	ext := filepath.Ext(name)
	for i := 1; ; i++ {
		p := filepath.Join(dir, name)
		if i > 1 {
			p = filepath.Join(dir, fmt.Sprintf("%s (%d)%s", strings.TrimSuffix(name, ext), i, ext))
		}
		if _, err := os.Lstat(p); errors.Is(err, os.ErrNotExist) || i == 1000 {
			return p
		}
	}
}

// downloads is the user's Downloads folder, or the home folder without one.
func downloads() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return os.TempDir()
	}
	d := filepath.Join(home, "Downloads")
	if i, err := os.Stat(d); err == nil && i.IsDir() {
		return d
	}
	return home
}
