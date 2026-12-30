package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/dirkpetersen/drivethru/internal/dialog"
	"github.com/dirkpetersen/drivethru/internal/drive"
)

// Ways to restore a whole folder. None replaces a file.
const (
	folderCopy     = "copy"     // as a new folder next to it
	folderMissing  = "missing"  // only files that are not there now
	folderDownload = "download" // to this computer
)

var folderText = map[string]string{
	folderCopy:     "As a new folder next to it",
	folderMissing:  "Put back only files that are missing now",
	folderDownload: "Into the Downloads folder of this computer",
}

// folderWays says how the folder dir of the service s can be restored now.
func (a *app) folderWays(s drive.Service, dir string) []string {
	a.mu.Lock()
	m := a.m
	a.mu.Unlock()
	var l []string
	if m != nil && dir != "" {
		if m.MayStore(path.Join(s.Name, folderName(dir, "x"))) {
			l = append(l, folderCopy)
		}
		if m.MayStore(path.Join(s.Name, dir, "x")) {
			l = append(l, folderMissing)
		}
	}
	return append(l, folderDownload)
}

var snapshotDate = regexp.MustCompile(`\d{4}-\d\d-\d\d`)

// folderName is the name of a restored copy of dir, e.g. "data (2026-12-24)".
func folderName(dir, snapshot string) string {
	d := snapshotDate.FindString(snapshot)
	if d == "" {
		d = localName(snapshot)
	}
	return dir + " (" + d + ")"
}

// folderPlace finds a place for the folder dir from snapshot, and what to
// call it.
func (a *app) folderPlace(s drive.Service, dir, snapshot, how string) (drive.Place, string, error) {
	if how == folderDownload {
		name := path.Base(dir)
		if dir == "" {
			name = s.Name
		}
		f := freeName(downloads(), localName(folderName(name, snapshot)))
		return drive.LocalPlace{Folder: f, Safe: localName}, f, nil
	}
	if !slices.Contains(a.folderWays(s, dir), how) {
		return nil, "", errors.New("the folder cannot be stored there now")
	}
	a.mu.Lock()
	m := a.m
	a.mu.Unlock()
	if m == nil {
		return nil, "", errors.New("the drive is not connected")
	}
	name := path.Join(s.Name, dir)
	if how == folderCopy {
		base := path.Join(s.Name, folderName(dir, snapshot))
		name = base
		for i := 2; m.Exists(name); i++ {
			name = fmt.Sprintf("%s %d", base, i)
		}
	}
	return m.Place(name, func() bool {
		a.mu.Lock()
		defer a.mu.Unlock()
		return a.m == m
	}), printable(name), nil
}

// treeText asks whether to restore t to the place called to.
func treeText(t *drive.Tree, snapshot, to, how string) string {
	s := fmt.Sprintf("Snapshot %s has %s in this folder and the folders in it (%s).", printable(snapshot), countOf(len(t.Files), "file"), sizeText(t.Bytes))
	if t.Unread > 0 {
		s += fmt.Sprintf(" You may not read %s; what is in there is left out.", countOf(t.Unread, "folder"))
	}
	if t.Links > 0 {
		s += fmt.Sprintf(" %s will be left out.", countOf(t.Links, "link"))
	}
	if how == folderMissing {
		return s + "\n\nPut back the files that are missing now in " + to + "? Files that are there stay as they are, also when they have changed."
	}
	return s + "\n\nRestore all of it to the new folder " + to + "?"
}

// restoredText tells what became of a folder.
func restoredText(r drive.Restored, to, how string, stopped error) string {
	s := fmt.Sprintf("Restored %s (%s) to %s.", countOf(r.Files, "file"), sizeText(r.Bytes), to)
	switch {
	case errors.Is(stopped, context.Canceled):
		s = "Stopped. " + s
	case stopped != nil:
		s = "Not finished: " + stopped.Error() + ". " + s
	}
	if r.There > 0 {
		s += " " + countOf(r.There, "file") + " already there: not changed."
	}
	if r.Failed > 0 {
		s += fmt.Sprintf(" Not restored: %d. The first problem: %s.", r.Failed, printable(fmt.Sprint(r.Err)))
	}
	if r.Files > 0 && how != folderDownload {
		s += " The files now go to the server; the icon is blue again when all are there."
	}
	return s
}

// restoreTree restores t and returns what to tell the user.
func (a *app) restoreTree(ctx context.Context, h *drive.History, t *drive.Tree, p drive.Place, to, how string, say func(string)) (string, error) {
	total := countOf(len(t.Files), "file")
	defer a.setStatus("")
	a.setStatus("Restoring " + total + "…")
	r, err := h.RestoreTree(ctx, t, p, func(r drive.Restored) {
		say(fmt.Sprintf("Restoring: %d of %s, %s of %s", r.Files+r.There+r.Failed, total, sizeText(r.Bytes), sizeText(t.Bytes)))
	})
	if r.Files+r.There+r.Failed == 0 && err != nil && !errors.Is(err, context.Canceled) {
		return "", err
	}
	if how == folderDownload && r.Files > 0 {
		reveal(to)
	}
	return restoredText(r, to, how, err), nil
}

// restoreFolder is the way without a window: a list of the snapshots, then
// where to put the folder. done is false when the user went back.
func (a *app) restoreFolder(h *drive.History, s drive.Service, dir string, snaps []drive.Snapshot) (done bool, err error) {
	const caption = title + ": restore a folder"
	back := func(err error) (bool, error) {
		if canceled(err) && a.ctx.Err() == nil {
			return false, nil
		}
		return false, err
	}
	items := make([]string, len(snaps))
	for i, c := range snaps {
		items[i] = printable(c.Name)
	}
	n, err := dialog.Choose(a.ctx, caption, "Restore the folder "+printable(path.Join(s.Name, dir))+" with all that is in it. From which snapshot?", items)
	if err != nil {
		return back(err)
	}
	snap := snaps[n]
	ways := a.folderWays(s, dir)
	items = nil
	for _, w := range ways {
		items = append(items, folderText[w])
	}
	if n, err = dialog.Choose(a.ctx, caption, "Where do you want it? No file is replaced.", items); err != nil {
		return back(err)
	}
	how := ways[n]
	p, to, err := a.folderPlace(s, dir, snap.Name, how)
	if err != nil {
		return false, err
	}
	a.setStatus("Counting the files…")
	t, err := h.Tree(a.ctx, snap)
	a.setStatus("")
	if err != nil {
		return false, err
	}
	if !dialog.Confirm(a.ctx, caption, treeText(t, snap.Name, to, how)) {
		return false, nil
	}
	text, err := a.restoreTree(a.ctx, h, t, p, to, how, a.setStatus)
	if err != nil {
		return false, err
	}
	dialog.Info(a.ctx, caption, text)
	return true, nil
}

// programs are files that the system runs, not opens. An old version from a
// server must not start like that.
var programs = regexp.MustCompile(`(?i)\.(exe|com|scr|pif|bat|cmd|ps1|psm1|vbs|vbe|js|jse|wsf|wsh|hta|msi|msp|msc|cpl|dll|jar|lnk|url|scf|reg|inf|gadget|application|appref-ms|chm|hlp|py|pyw|rb|pl|sh|bash|zsh|csh|command|tool|workflow|terminal|app|pkg|dmg|iso|img|vhdx?|desktop|appimage|run|deb|rpm|webloc|inetloc|fileloc|library-ms|search-ms|settingcontent-ms|diagcab|xll|appinstaller|msix|appx)$`)

// look opens the version v of the file called name in its program, as a
// read-only copy on this computer.
func (a *app) look(ctx context.Context, h *drive.History, v drive.Version, name string) (string, error) {
	local := localName(copyName(name, v))
	if programs.MatchString(local) {
		return "", errors.New("DriveThru does not open programs and scripts from here. Save the file in Downloads and look at it there")
	}
	base, err := lookDir()
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(base, 0o700); err != nil {
		return "", err
	}
	dir, err := os.MkdirTemp(base, "")
	if err != nil {
		return "", err
	}
	file := filepath.Join(dir, local)
	if err := h.Fetch(ctx, v, file); err != nil {
		os.RemoveAll(dir)
		return "", err
	}
	if err := os.Chmod(file, 0o400); err != nil {
		return "", err
	}
	if err := openFile(file); err != nil {
		return "", fmt.Errorf("no program opened %s: %w", local, err)
	}
	return "Opened a read-only copy of this version. The file on the drive has not changed.", nil
}

// lookDir has the copies that look opened.
func lookDir() (string, error) {
	d, err := stateDir()
	return filepath.Join(d, "looked-at"), err
}

// clearLooked removes them. Those that a program still has open stay until
// the next time.
func clearLooked() {
	d, err := lookDir()
	if err != nil {
		return
	}
	list, _ := os.ReadDir(d)
	for _, e := range list {
		_ = os.RemoveAll(filepath.Join(d, e.Name()))
	}
}

// openSnapshot shows the folder c, which is in a snapshot, on the drive.
func (a *app) openSnapshot(s drive.Service, c drive.Snapshot) (string, error) {
	a.mu.Lock()
	m := a.m
	a.mu.Unlock()
	if m == nil {
		return "", errors.New("the drive is not connected")
	}
	if c.Path == "" {
		return "", errors.New("this snapshot is not on the drive: the server keeps it above the folder of " + s.Name + ". You can still restore from it here")
	}
	if err := openFolder(onDrive(m.Point, path.Join(s.Name, c.Path))); err != nil {
		return "", err
	}
	return "Opened the snapshot, read-only. Copy what you need to another folder.", nil
}

// onDrive is the path on this computer of name (service/folder/file).
func onDrive(point, name string) string {
	if !windowsNames {
		return filepath.Join(point, name)
	}
	return strings.TrimRight(point, `\`) + `\` + strings.ReplaceAll(toWindows(name), "/", `\`)
}

// WinFsp shows characters that Windows does not allow in names, such as the
// colons in the names of Ceph's snapshots, as characters of a private range.
const (
	notInWindows = `"*:<>?|`
	privateRange = 0xf000
)

func toWindows(name string) string {
	return strings.Map(func(r rune) rune {
		if r > 0 && r < ' ' || strings.ContainsRune(notInWindows, r) {
			return r + privateRange
		}
		return r
	}, name)
}

func fromWindows(name string) string {
	return strings.Map(func(r rune) rune {
		if c := r - privateRange; c > 0 && c < ' ' || c > 0 && c < 128 && strings.ContainsRune(notInWindows, c) {
			return c
		}
		return r
	}, name)
}
