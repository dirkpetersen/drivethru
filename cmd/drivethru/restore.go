package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"unicode"

	"github.com/dirkpetersen/drivethru/internal/awsconf"
	"github.com/dirkpetersen/drivethru/internal/dialog"
	"github.com/dirkpetersen/drivethru/internal/drive"
)

const timeText = "2006-01-02 15:04"

// restoreFile lets the user pick a file of the service s, one of its earlier
// versions in the server's snapshots or in the versions that a bucket keeps,
// and where to put it.
//
// at is a path to begin with, or "".
func (a *app) restoreFile(s drive.Service, at string) {
	win, done := a.window("restore " + s.Alias + " " + s.Name)
	win.Show(at)
	if done == nil {
		win.Front() // already on screen, perhaps behind other windows
		return
	}
	defer done()
	err := a.restoreFrom(s, win, at)
	a.setStatus("")
	if err != nil && !canceled(err) {
		dialog.Info(a.ctx, title, "Restoring from "+s.Name+" did not work: "+err.Error())
	}
}

func (a *app) restoreFrom(s drive.Service, win *dialog.Window, at string) error {
	a.setStatus("Looking for earlier versions…")
	h, from, err := a.openHistory(s)
	if err != nil {
		return err
	}
	defer h.Close()
	a.mu.Lock()
	point := ""
	if a.m != nil {
		point = a.m.Point
	}
	a.mu.Unlock()
	find := &finder{h: from, service: s, point: point}
	if dialog.HasBrowse {
		a.setStatus("")
		w := &restoreWindow{finder: find}
		w.may = func(dir string, e drive.HistoryEntry, v drive.Version) (bool, bool) {
			beside, replace := a.mayRestore(s, path.Join(dir, e.Name), v)
			return beside != "", replace
		}
		w.open = func(c drive.Snapshot) (string, error) { return a.openSnapshot(s, c) }
		w.ways = func(dir string) []string { return a.folderWays(s, dir) }
		w.count = func(ctx context.Context, dir string, c drive.Snapshot, how string) (string, error) {
			w.whole = func(context.Context) (string, error) { return "", errors.New("unknown request") }
			p, to, err := a.folderPlace(s, dir, c.Name, how)
			if err != nil {
				return "", err
			}
			t, err := h.Tree(ctx, c)
			if err != nil {
				return "", err
			}
			w.whole = func(ctx context.Context) (string, error) { return a.restoreTree(ctx, h, t, p, to, how, win.Progress) }
			return treeText(t, c.Name, to, how), nil
		}
		w.restore = func(ctx context.Context, dir string, e drive.HistoryEntry, v drive.Version, how string) (string, error) {
			if how == "open" {
				return a.look(ctx, h, v, e.Name)
			}
			name := path.Join(dir, e.Name)
			to := ""
			switch beside, replace := a.mayRestore(s, name, v); {
			case how == "copy" && beside != "":
				to = beside
			case how == "replace" && replace:
				to = path.Join(s.Name, name)
			case how != "download":
				return "", errors.New("the file cannot be stored there now")
			}
			return a.restoreTo(ctx, h, v, e.Name, to)
		}
		return dialog.Browse(a.ctx, win, title+": restore an earlier version", s.Name, w.answer)
	}
	dir := ""
	if at != "" {
		a.setStatus("Looking for earlier versions…")
		d, file, note, err := find.find(at)
		a.setStatus("")
		if err != nil {
			return err
		}
		if dir = d; file != nil && len(file.Versions) > 0 {
			if done, err := a.restoreVersion(h, s, path.Join(dir, file.Name), *file); done || err != nil {
				return err
			}
		} else if note != "" {
			dialog.Info(a.ctx, title, note)
		}
	}
	for {
		a.setStatus("Looking for earlier versions…")
		d, err := find.folder(dir)
		// Only files with an earlier version: this list has no room for more.
		list := slices.DeleteFunc(slices.Clone(d.list), func(e drive.HistoryEntry) bool { return !e.Dir && len(e.Versions) == 0 })
		a.setStatus("")
		if err != nil {
			return err
		}
		if dir == "" && len(d.snapshots) == 0 && len(list) == 0 {
			if s.S3() {
				return errors.New("no file or folder in " + s.Name + " has an earlier version")
			}
			return errors.New("the server shows no snapshots for this folder. Ask your IT support whether there is a backup")
		}
		items := []string{"[Go to a path…]"}
		whole := 0 // a bucket has no snapshots to restore a whole folder from
		if dir != "" {
			items = append(items, "[Up one folder]")
			if !s.S3() {
				items, whole = append(items, "[Restore this whole folder…]"), 1
			}
		}
		for _, e := range list {
			items = append(items, entryText(e))
		}
		text := restoreText(path.Join(s.Name, dir), len(d.snapshots))
		if s.S3() {
			text = "Folder " + printable(path.Join(s.Name, dir)) + "\n\nChoose a file to see its earlier versions, or a folder to open it. Files without an earlier version are not listed:"
		}
		n, err := dialog.Choose(a.ctx, title+": restore an earlier version", text, items)
		if err != nil {
			return err
		}
		if n == 0 {
			to, err := a.askPath(find)
			if err != nil {
				return err
			}
			if to.entry.Name != "" {
				if done, err := a.restoreVersion(h, s, path.Join(to.dir, to.entry.Name), to.entry); done || err != nil {
					return err
				}
			}
			dir = to.dir
			continue
		}
		n--
		if dir != "" {
			if n == 0 {
				if dir = path.Dir(dir); dir == "." {
					dir = ""
				}
				continue
			}
			if whole == 1 && n == 1 {
				if len(d.snapshots) == 0 {
					dialog.Info(a.ctx, title, "The server shows no snapshots for this folder.")
				} else if done, err := a.restoreFolder(h, s, dir, d.snapshots); done || err != nil {
					return err
				}
				continue
			}
			n -= 1 + whole
		}
		if e := list[n]; e.Dir {
			dir = path.Join(dir, e.Name)
		} else if done, err := a.restoreVersion(h, s, path.Join(dir, e.Name), e); done || err != nil {
			return err
		}
	}
}

// askPath asks for a path and returns its folder, and its entry when it is a
// file. When the user cancels, it is the service's folder.
func (a *app) askPath(f *finder) (restoreItem, error) {
	const question = "Path of a file or folder, on the drive or on the server:"
	prompt := question
	for {
		text, err := dialog.Ask(a.ctx, title+": restore an earlier version", prompt, "", false)
		if canceled(err) && a.ctx.Err() == nil {
			return restoreItem{}, nil
		}
		if err != nil {
			return restoreItem{}, err
		}
		a.setStatus("Looking for earlier versions…")
		dir, file, note, err := f.find(text)
		a.setStatus("")
		switch {
		case err != nil:
			prompt = "That did not work: " + err.Error() + "\n\n" + question
		case file != nil && len(file.Versions) == 0:
			d, err := f.folder(dir)
			if err != nil {
				return restoreItem{}, err
			}
			dialog.Info(a.ctx, title, d.unchanged(*file))
			return restoreItem{dir: dir}, nil
		case file != nil:
			return restoreItem{dir, *file}, nil
		default:
			if note != "" {
				dialog.Info(a.ctx, title, note)
			}
			return restoreItem{dir: dir}, nil
		}
	}
}

func restoreText(folder string, snapshots int) string {
	if snapshots == 0 {
		return "Folder " + printable(folder) + "\n\nThe server shows no snapshots here. Choose a folder:"
	}
	return "Folder " + printable(folder) + "\n\nChoose a file to see its earlier versions, or a folder to open it. This folder is in " + countOf(snapshots, "snapshot") + "; files that are the same in all of them are not listed:"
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
	s := fmt.Sprintf("Changed %s, %s", v.Time.Local().Format(timeText), sizeText(v.Size))
	if v.Snapshot == "" { // a version that a bucket keeps
		return s
	}
	return s + "   (snapshot " + printable(v.Snapshot) + ")"
}

// openHistory finds where the earlier versions of the files of s are: in the
// snapshots of a server, or in the versions that a bucket keeps. from is h
// for the dialogs.
func (a *app) openHistory(s drive.Service) (h *drive.History, from historian, err error) {
	if s.S3() {
		p, err := awsconf.Find(s.Profile)
		if err != nil {
			return nil, nil, err
		}
		if h, err = drive.OpenS3History(a.ctx, p, s); err != nil {
			return nil, nil, s3Problem(p, err)
		}
		return h, bucketVersions{h, p}, nil
	}
	exe, err := os.Executable()
	if err != nil {
		return nil, nil, err
	}
	if h, err = drive.OpenHistory([]string{exe, "ssh-exec", s.Alias}, s.Root); err != nil {
		return nil, nil, err
	}
	return h, h, nil
}

// bucketVersions says in the words of s3Text why a folder cannot be read.
type bucketVersions struct {
	*drive.History
	p awsconf.Profile
}

func (b bucketVersions) Folder(dir string) ([]drive.HistoryEntry, []drive.Snapshot, error) {
	list, snaps, err := b.History.Folder(dir)
	return list, snaps, s3Problem(b.p, err)
}

// s3Problem is err, in the words of s3Text when it has some.
func s3Problem(p awsconf.Profile, err error) error {
	for _, known := range []error{drive.ErrS3SignIn, drive.ErrS3Keys, drive.ErrS3Denied, drive.ErrS3NoBucket} {
		if errors.Is(err, known) {
			return errors.New(strings.TrimSuffix(s3Text(p, err), "."))
		}
	}
	return err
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

	type place struct{ text, name string } // without a name: the Downloads folder
	const looking = "\x00"
	var places []place
	beside, replace := a.mayRestore(s, name, v)
	if beside != "" {
		places = append(places, place{"Save it as a copy in the same folder: " + printable(path.Base(beside)), beside})
	}
	if replace {
		text := "Replace the current file"
		if e.Deleted {
			text = "Put it back under its old name"
		}
		places = append(places, place{text, path.Join(s.Name, name)})
	}
	places = append(places, place{"Save it in the Downloads folder of this computer", ""}, place{"Only look at it: open a read-only copy", looking})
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
	if places[n].name == looking {
		_, err := a.look(a.ctx, h, v, e.Name)
		return false, err
	}
	text, err := a.restoreTo(a.ctx, h, v, e.Name, places[n].name)
	if err != nil {
		return false, err
	}
	if places[n].name != "" {
		dialog.Info(a.ctx, title, text)
	}
	return true, nil
}

// mayRestore says where on the drive the version v of the file name (below
// the service's folder) can go: beside is the path of a copy, or "", and
// replace whether it can take the place of the file.
func (a *app) mayRestore(s drive.Service, name string, v drive.Version) (beside string, replace bool) {
	a.mu.Lock()
	m := a.m
	a.mu.Unlock()
	if m == nil {
		return "", false
	}
	onDrive := path.Join(s.Name, name)
	beside = path.Join(path.Dir(onDrive), copyName(path.Base(name), v))
	if !m.MayStore(beside) || m.Exists(beside) {
		beside = ""
	}
	return beside, m.MayStore(onDrive)
}

// restoreTo stores v, a version of the file called name, as to on the drive,
// or in the Downloads folder when to is "". It returns what to tell the user.
func (a *app) restoreTo(ctx context.Context, h *drive.History, v drive.Version, name, to string) (string, error) {
	a.setStatus("Restoring " + printable(name) + "…")
	defer a.setStatus("")
	if to == "" {
		file := freeName(downloads(), localName(copyName(name, v)))
		if err := h.Fetch(ctx, v, file); err != nil {
			return "", err
		}
		reveal(file)
		return "Saved: " + file, nil
	}
	a.mu.Lock()
	m := a.m
	a.mu.Unlock()
	if m == nil {
		return "", errors.New("the drive is not connected")
	}
	// First to this computer, so a lost connection cannot leave half a file.
	tmp, err := os.MkdirTemp("", "drivethru-restore-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(tmp)
	file := filepath.Join(tmp, "file")
	if err := h.Fetch(ctx, v, file); err != nil {
		return "", err
	}
	if slices.Contains(m.Editing(), to) {
		return "", errors.New("the file is open in a program. Close it first")
	}
	if err := m.Store(file, to); err != nil {
		return "", err
	}
	return "Restored: " + printable(to) + ". It goes to the server in a few seconds, when the icon is blue again.", nil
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
