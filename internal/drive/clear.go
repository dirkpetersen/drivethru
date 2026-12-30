package drive

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"sync"

	"github.com/rclone/rclone/fs/config"
	"github.com/rclone/rclone/vfs"
	"github.com/rclone/rclone/vfs/vfscache"
)

// CacheUsed is how many bytes of files the cache has.
func (m *Mounted) CacheUsed() (int64, error) { return cacheUsed(config.GetCacheDir()) }

// CacheUsed is Mounted.CacheUsed for a drive with the settings d that is not
// connected. rclone's own setting is then the folder of the last connect, or
// the normal one: d can say another.
func CacheUsed(d Drive) (int64, error) {
	if err := initRclone(); err != nil {
		return 0, err
	}
	return cacheUsed(d.nextCache())
}

// ClearCache removes the files from the cache that no program has open and
// that are on the servers. It returns how many bytes that freed.
func (m *Mounted) ClearCache() (int64, error) { return clearLive(m.mp.VFS) }

var errClear = errors.New("the cache cannot be cleared while the drive is connected. Disconnect first")

// clearLive does what rclone's own cleaner does for a cache that is too large:
// under the lock of the cache, each file decides whether it may go. rclone
// exports neither. TestClearCache fails when it renames them.
func clearLive(v *vfs.VFS) (freed int64, err error) {
	c := cacheOf(v)
	if c == nil {
		return 0, errClear
	}
	mu, items := reflect.ValueOf(c).Elem().FieldByName("mu"), reflect.ValueOf(c).Elem().FieldByName("item")
	if !mu.IsValid() || mu.Type() != reflect.TypeFor[sync.Mutex]() || !items.IsValid() || items.Type() != reflect.TypeFor[map[string]*vfscache.Item]() {
		return 0, errClear
	}
	lock := (*sync.Mutex)(mu.Addr().UnsafePointer())
	lock.Lock()
	defer lock.Unlock()
	m := *(*map[string]*vfscache.Item)(items.Addr().UnsafePointer())
	for name, i := range m {
		removed, n := i.RemoveNotInUse(0, false)
		freed += n
		if removed {
			delete(m, name)
		}
	}
	return freed, nil
}

// ClearCache is Mounted.ClearCache for a drive with the settings d that is not
// connected. It removes nothing but DriveThru's cached files: the user chose
// the folder, so it can have others, also of another rclone.
func ClearCache(d Drive) (freed int64, err error) {
	if err := initRclone(); err != nil {
		return 0, err
	}
	dir := d.nextCache()
	data, meta := filepath.Join(dir, "vfs", cacheName), filepath.Join(dir, "vfsMeta", cacheName)
	var failed error
	err = filepath.WalkDir(meta, func(p string, e fs.DirEntry, err error) error {
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil || !e.Type().IsRegular() {
			return err
		}
		b, err := os.ReadFile(p)
		if err != nil {
			failed = err
			return nil
		}
		var info struct {
			Dirty *bool
			Rs    []struct{ Size int64 }
		}
		// Keep all that is not surely on the server.
		if json.Unmarshal(b, &info) != nil || info.Dirty == nil || *info.Dirty {
			return nil
		}
		rel, err := filepath.Rel(meta, p)
		if err != nil {
			return err
		}
		if err := os.Remove(filepath.Join(data, rel)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			failed = err
			return nil
		}
		for _, r := range info.Rs {
			freed += r.Size
		}
		if err := os.Remove(p); err != nil {
			failed = err
		}
		return nil
	})
	return freed, errors.Join(err, failed)
}
