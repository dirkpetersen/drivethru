package drive

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	rfs "github.com/rclone/rclone/fs"
	"github.com/rclone/rclone/fs/config"
)

// cacheHome is the normal cache folder. The hold of the ransomware guard is
// always there, so another cache folder does not end it.
var cacheHome string

// CleanCacheDir checks the form of a cache folder that the user typed.
func CleanCacheDir(dir string) (string, error) {
	dir = strings.TrimSpace(dir)
	if dir == "" || dir == auto {
		return dir, nil
	}
	if !filepath.IsAbs(dir) || strings.ContainsAny(dir, "\r\n\x00") {
		return "", fmt.Errorf("the cache folder %q must be a full path, for example %s", dir, exampleCacheDir)
	}
	return filepath.Clean(dir), nil
}

// MoveCache makes dir (from CleanCacheDir) the cache folder from the next
// Mount on. It changes nothing while files in the cache in use now wait for
// their upload. note is what the user should know.
func (d *Drive) MoveCache(dir string) (note string, err error) {
	if dir == "" {
		return "", nil
	}
	if err := initRclone(); err != nil {
		return "", err
	}
	old, to := d.cacheDir(), dir
	if dir == auto {
		to = cacheHome
	}
	if samePath(old, to) {
		return "", nil
	}
	if below(old, to) || below(to, old) {
		return "", fmt.Errorf("the cache folder cannot be changed from %s to %s, because one is inside the other", old, to)
	}
	for _, o := range []string{old, d.OldCacheDir} {
		if o == "" || samePath(o, to) {
			continue
		}
		files, err := waiting(o)
		if err != nil {
			return "", fmt.Errorf("the cache folder was not changed: looking for files that wait for their upload: %w", err)
		}
		if len(files) > 0 {
			return "", fmt.Errorf("the cache folder was not changed, because %d saved files are not on the server yet, for example %s. Wait until the icon is blue, then try again", len(files), files[0])
		}
	}
	if dir == auto {
		d.CacheDir = ""
	} else {
		if d.onDrive(to) { // before anything touches it
			return "", fmt.Errorf("the cache folder %s cannot be on the DriveThru drive itself", to)
		}
		if err := makePrivate(to); err != nil {
			return "", fmt.Errorf("the cache folder %s cannot be used: %w", to, err)
		}
		if err := onlyCache(to); err != nil {
			return "", err
		}
		d.CacheDir = to
	}
	d.OldCacheDir = old
	note = "The cache is now in " + to + "."
	if _, err := os.Stat(filepath.Join(old, "vfs")); err == nil {
		note += " When DriveThru is connected again and the icon is blue, you can delete the folders vfs and vfsMeta in " + old + "."
	}
	if dir != auto && onNetwork(to) {
		note += "\n\nThis folder is on a network drive. A folder on a disk of this computer is faster and safer."
	}
	return note, nil
}

// cacheDir is the cache folder of the settings d, after initRclone.
func (d Drive) cacheDir() string {
	if d.CacheDir != "" {
		return d.CacheDir
	}
	return cacheHome
}

// nextCache is the cache folder for the next connect, after initRclone. When
// files in the folder before still wait for their upload, for example because
// they were saved while the setting changed, it is that one once more.
func (d Drive) nextCache() string {
	dir := d.cacheDir()
	if old := d.OldCacheDir; old != "" && !samePath(old, dir) {
		files, err := waiting(old)
		if err != nil {
			rfs.Errorf(nil, "looking for waiting uploads in the old cache folder: %v", err)
		} else if len(files) > 0 {
			rfs.Logf(nil, "%d files in the old cache folder %s are not on the server yet, so it is used once more", len(files), old)
			dir = old
		}
	}
	return dir
}

// useCache makes rclone use the cache folder of d.
func useCache(d Drive) error {
	if err := initRclone(); err != nil {
		return err
	}
	dir := d.nextCache()
	if !samePath(dir, cacheHome) {
		if err := makePrivate(dir); err != nil {
			return fmt.Errorf("the cache folder %s cannot be used: %w", dir, err)
		}
	}
	return config.SetCacheDir(dir)
}

// onDrive reports whether dir is on the drive that DriveThru shows.
func (d Drive) onDrive(dir string) bool {
	if runtime.GOOS == "windows" && below(UNC, dir) {
		return true
	}
	roots := []string{"/Volumes/drivethru"}
	if runtime.GOOS == "windows" {
		roots = nil
	}
	if p, err := d.MountPoint(); err == nil {
		roots = append(roots, p)
	}
	return slices.ContainsFunc(roots, func(r string) bool { return below(r, dir) })
}

// below reports whether p is root or below it.
func below(root, p string) bool {
	sep := string(filepath.Separator)
	root, p = strings.TrimRight(root, sep)+sep, strings.TrimRight(p, sep)+sep
	return len(p) >= len(root) && samePath(p[:len(root)], root)
}

func samePath(a, b string) bool {
	return a == b || runtime.GOOS != "linux" && strings.EqualFold(a, b)
}

// onlyCache refuses a folder with other files: users are told that they can
// delete an old cache.
func onlyCache(dir string) error {
	list, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, e := range list {
		if !slices.Contains([]string{"vfs", "vfsMeta", "set-aside", "ransomware-hold.json", ".DS_Store", "desktop.ini"}, e.Name()) {
			return fmt.Errorf("the cache folder %s has other files in it. Use a new or empty folder", dir)
		}
	}
	return nil
}

// cacheInfo is what DriveThru reads of rclone's vfscache.Info.
type cacheInfo struct {
	Rs    []struct{ Size int64 }
	Dirty bool // changed and not uploaded yet
}

// eachCached calls fn for every file in the cache folder dir. bad gets the
// error when a file about it cannot be read.
func eachCached(dir string, fn func(name string, i cacheInfo), bad func(error) error) error {
	meta := filepath.Join(dir, "vfsMeta")
	return filepath.WalkDir(meta, func(p string, e fs.DirEntry, err error) error {
		if errors.Is(err, fs.ErrNotExist) {
			return nil // no cache yet, or just removed
		}
		if err != nil || e.IsDir() {
			return err
		}
		b, err := os.ReadFile(p)
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return bad(err)
		}
		var i cacheInfo
		if json.Unmarshal(b, &i) == nil { // rclone ignores a damaged one too
			name, _ := filepath.Rel(meta, p)
			fn(name, i)
		}
		return nil
	})
}

// waiting lists the files in the cache folder dir that are not on the server.
func waiting(dir string) (files []string, err error) {
	err = eachCached(dir, func(name string, i cacheInfo) {
		if i.Dirty {
			_, name, _ = strings.Cut(filepath.ToSlash(name), "/") // the remote's name
			files = append(files, name)
		}
	}, func(err error) error { return err })
	return files, err
}

// writable tries to store a file in dir.
func writable(dir string) error {
	f, err := os.CreateTemp(dir, ".drivethru-*")
	if err != nil {
		return err
	}
	return errors.Join(f.Close(), os.Remove(f.Name()))
}
