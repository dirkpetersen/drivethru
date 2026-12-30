package main

import (
	"errors"
	"fmt"
	"path"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/dirkpetersen/drivethru/internal/dialog"
	"github.com/dirkpetersen/drivethru/internal/drive"
)

// historian is what the restore dialogs need of a drive.History.
type historian interface {
	Folder(dir string) ([]drive.HistoryEntry, int, error)
	Base() string
}

// finder reads the folders of a service for the restore dialogs, each once.
type finder struct {
	h       historian
	service drive.Service
	point   string // where the drive is, or ""

	mu    sync.Mutex
	known map[string]folder
}

type folder struct {
	list      []drive.HistoryEntry
	snapshots int
}

func (f *finder) folder(dir string) (folder, error) {
	f.mu.Lock()
	d, ok := f.known[dir]
	f.mu.Unlock()
	if ok {
		return d, nil
	}
	var err error
	if d.list, d.snapshots, err = f.h.Folder(dir); err != nil {
		return d, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.known == nil {
		f.known = map[string]folder{}
	}
	f.known[dir] = d
	return d, nil
}

// forget makes the next folder read dir again.
func (f *finder) forget(dir string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.known, dir)
}

// find looks for the path that a user typed or pasted. dir is the folder, or
// that of file. When there is nothing with that name, note says so and dir is
// the last folder that is there.
func (f *finder) find(text string) (dir string, file *drive.HistoryEntry, note string, err error) {
	name, err := f.relative(text)
	if err != nil || name == "" {
		return "", nil, "", err
	}
	parts := strings.Split(name, "/")
	var wg sync.WaitGroup
	limit := make(chan struct{}, 4)
	for i := range parts { // all at once: each can take a second
		wg.Go(func() {
			limit <- struct{}{}
			defer func() { <-limit }()
			_, _ = f.folder(strings.Join(parts[:i], "/"))
		})
	}
	wg.Wait()
	for i, p := range parts {
		d, err := f.folder(dir)
		if err != nil {
			return "", nil, "", err
		}
		n := slices.IndexFunc(d.list, func(e drive.HistoryEntry) bool { return e.Name == p })
		if n < 0 {
			n = slices.IndexFunc(d.list, func(e drive.HistoryEntry) bool { return strings.EqualFold(e.Name, p) })
		}
		switch {
		case n < 0:
			return dir, nil, "No earlier version of " + printable(p) + " was found in this folder.", nil
		case d.list[n].Dir:
			dir = path.Join(dir, d.list[n].Name)
		case i < len(parts)-1:
			return dir, nil, printable(p) + " is a file, not a folder.", nil
		default:
			return dir, &d.list[n], "", nil
		}
	}
	return dir, nil, "", nil
}

var windowsPath = regexp.MustCompile(`^([A-Za-z]:|//)`)

// relative is the path text below the service's folder. It takes a path on
// the drive, on the server, or below the service's folder, and in a snapshot.
func (f *finder) relative(text string) (string, error) {
	p := strings.Trim(strings.TrimSpace(text), `"'`)
	windows := runtime.GOOS == "windows"
	if windows {
		p = strings.ReplaceAll(p, `\`, "/")
	}
	below := func(root string) (string, bool) {
		if root = strings.TrimRight(strings.ReplaceAll(root, `\`, "/"), "/"); root == "" || len(p) < len(root) {
			return "", false
		}
		if p[:len(root)] != root && !(windows && strings.EqualFold(p[:len(root)], root)) {
			return "", false
		}
		rest := p[len(root):]
		return rest, rest == "" || rest[0] == '/'
	}
	roots := []string{f.point}
	if windows {
		roots = append(roots, drive.UNC)
	}
	for _, r := range roots {
		if r == "" {
			continue
		}
		rest, ok := below(r)
		if !ok {
			continue
		}
		service, sub, _ := strings.Cut(strings.Trim(rest, "/"), "/")
		if service != "" && service != f.service.Name && !(windows && strings.EqualFold(service, f.service.Name)) {
			return "", fmt.Errorf("this path is in %s, and this window shows %s. Choose %s in the menu, then Restore earlier version…", printable(service), f.service.Name, printable(service))
		}
		return withoutSnapshot(sub), nil
	}
	if windows && windowsPath.MatchString(p) {
		return "", errors.New("this path is not on the DriveThru drive")
	}
	if strings.HasPrefix(p, "/") {
		if f.h.Base() == "/" {
			return withoutSnapshot(p), nil
		}
		for _, r := range []string{f.h.Base(), f.service.Root} {
			if !strings.HasPrefix(r, "/") {
				continue
			}
			if rest, ok := below(r); ok {
				return withoutSnapshot(rest), nil
			}
		}
		return "", fmt.Errorf("this path is not in %s, the folder of %s on the server", printable(f.h.Base()), f.service.Name)
	}
	return withoutSnapshot(p), nil
}

// withoutSnapshot cleans a path and takes the snapshot out of it:
// a/.snap/daily-1/b.txt is a/b.txt.
func withoutSnapshot(p string) string {
	parts := strings.Split(strings.Trim(path.Clean("/"+p), "/"), "/")
	for i, n := range parts {
		skip := 0
		switch n {
		case ".snap", ".snapshot":
			skip = 2 // and the name of the snapshot
		case ".snapshots":
			if skip = 2; i+2 < len(parts) && parts[i+2] == "snapshot" { // snapper
				skip = 3
			}
		case ".zfs":
			skip = 3 // .zfs/snapshot/name
		}
		if skip > 0 {
			return strings.Join(slices.Delete(parts, i, min(i+skip, len(parts))), "/")
		}
	}
	return strings.Join(parts, "/")
}

// restoreWindow answers the requests of dialog.Browse. Folders and files have
// numbers there.
type restoreWindow struct {
	*finder
	dirs    []string
	files   []restoreItem
	may     func(dir string, e drive.HistoryEntry, v drive.Version) (beside, replace bool)
	restore func(dir string, e drive.HistoryEntry, v drive.Version, how string) (string, error)
}

type restoreItem struct {
	dir   string
	entry drive.HistoryEntry
}

func (w *restoreWindow) dirID(dir string) string {
	i := slices.Index(w.dirs, dir)
	if i < 0 {
		i = len(w.dirs)
		w.dirs = append(w.dirs, dir)
	}
	return strconv.Itoa(i)
}

func (w *restoreWindow) fileID(dir string, e drive.HistoryEntry) string {
	i := slices.IndexFunc(w.files, func(r restoreItem) bool { return r.dir == dir && r.entry.Name == e.Name })
	if i < 0 {
		i = len(w.files)
		w.files = append(w.files, restoreItem{})
	}
	w.files[i] = restoreItem{dir, e}
	return strconv.Itoa(i)
}

func (w *restoreWindow) answer(request string) string {
	if len(w.dirs) == 0 {
		w.dirs = []string{""}
	}
	what, arg, _ := strings.Cut(request, " ")
	var r [][]string
	var err error
	switch what {
	case "folder":
		r, err = w.showFolder(arg)
	case "goto":
		r, err = w.showPath(arg)
	case "file":
		r, err = w.showFile(arg)
	case "restore":
		r, err = w.restoreItem(arg)
	default:
		err = errors.New("unknown request")
	}
	if err != nil {
		t := printable(err.Error())
		if t != "" {
			t = strings.ToUpper(t[:1]) + t[1:]
		}
		r = [][]string{{"error"}, {t}}
	}
	return dialog.Reply(r...)
}

func (w *restoreWindow) showFolder(id string) ([][]string, error) {
	i, err := strconv.Atoi(id)
	if err != nil || i < 0 || i >= len(w.dirs) {
		return nil, errors.New("unknown folder")
	}
	dir := w.dirs[i]
	d, err := w.folder(dir)
	if err != nil {
		return nil, err
	}
	r := [][]string{{"folder"}, {""}}
	files := 0
	for _, e := range d.list {
		state := ""
		if e.Deleted {
			state = "deleted"
		}
		if e.Dir {
			t := printable(e.Name)
			if e.Deleted {
				t += "   (deleted)"
			}
			r = append(r, []string{"D", w.dirID(path.Join(dir, e.Name)), t})
			continue
		}
		files++
		r = append(r, []string{"F", w.fileID(dir, e), printable(e.Name), strconv.Itoa(len(e.Versions)), state})
	}
	switch {
	case d.snapshots == 0:
		r[1][0] = "The server shows no snapshots for this folder."
	case files == 0:
		r[1][0] = "No file in this folder has an earlier version."
	default:
		r[1][0] = "Choose a file, then one of its earlier versions."
	}
	return r, nil
}

func (w *restoreWindow) showPath(text string) ([][]string, error) {
	dir, file, note, err := w.find(text)
	if err != nil {
		return nil, err
	}
	id := ""
	if file != nil {
		id = w.fileID(dir, *file)
	}
	r := [][]string{{"goto"}, {note}, {id}}
	at := ""
	for _, p := range strings.Split(dir, "/") {
		if p != "" {
			at = path.Join(at, p)
			r = append(r, []string{w.dirID(at)})
		}
	}
	return r, nil
}

func (w *restoreWindow) file(id string) (restoreItem, error) {
	i, err := strconv.Atoi(id)
	if err != nil || i < 0 || i >= len(w.files) {
		return restoreItem{}, errors.New("unknown file")
	}
	return w.files[i], nil
}

func (w *restoreWindow) showFile(id string) ([][]string, error) {
	f, err := w.file(id)
	if err != nil {
		return nil, err
	}
	r := [][]string{{"file"}, {printable(path.Join(w.service.Name, f.dir, f.entry.Name))}}
	for _, v := range f.entry.Versions {
		how := "d"
		beside, replace := w.may(f.dir, f.entry, v)
		if beside {
			how += "c"
		}
		if replace && f.entry.Deleted {
			how += "b"
		} else if replace {
			how += "r"
		}
		r = append(r, []string{how, versionLine(v)})
	}
	return r, nil
}

func (w *restoreWindow) restoreItem(arg string) ([][]string, error) {
	a := strings.Fields(arg)
	if len(a) != 3 {
		return nil, errors.New("unknown request")
	}
	f, err := w.file(a[0])
	if err != nil {
		return nil, err
	}
	n, err := strconv.Atoi(a[1])
	if err != nil || n < 0 || n >= len(f.entry.Versions) {
		return nil, errors.New("unknown version")
	}
	t, err := w.restore(f.dir, f.entry, f.entry.Versions[n], a[2])
	if err != nil {
		return nil, err
	}
	w.forget(f.dir)
	return [][]string{{"done"}, {printable(t)}}, nil
}
