package drive

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"strings"

	rfs "github.com/rclone/rclone/fs"
	"github.com/rclone/rclone/fs/config"
	"github.com/rclone/rclone/lib/diskusage"
)

// CacheLimits are the user's limits for the VFS cache, in rclone's notation.
// "" means DriveThru's default.
type CacheLimits struct {
	MaxSize string `json:"max_size,omitempty"` // default: see autoCacheSize
	MaxAge  string `json:"max_age,omitempty"`
	MinFree string `json:"min_free_space,omitempty"`
}

// auto as a limit goes back to the default.
const auto = "auto"

// Clean checks the limits.
func (c *CacheLimits) Clean() error {
	for _, l := range []struct {
		name, example string
		value         *string
		parsed        interface{ Set(string) error }
	}{
		{"cache size", "20G", &c.MaxSize, new(rfs.SizeSuffix)},
		{"cache age", "24h", &c.MaxAge, new(rfs.Duration)},
		{"free disk space", "2G", &c.MinFree, new(rfs.SizeSuffix)},
	} {
		v := strings.TrimSpace(*l.value)
		*l.value = v
		if v == "" || v == auto {
			continue
		}
		// For rclone, a number alone is KiB or seconds: surely not meant.
		if last := v[len(v)-1]; v[0] == '-' || last >= '0' && last <= '9' || l.parsed.Set(v) != nil {
			return fmt.Errorf("%q is not a %s. Use a number with a unit, for example %s, or off or auto", v, l.name, l.example)
		}
	}
	return nil
}

// Update takes the limits that are set in n.
func (c *CacheLimits) Update(n CacheLimits) {
	for _, l := range []struct {
		to   *string
		from string
	}{{&c.MaxSize, n.MaxSize}, {&c.MaxAge, n.MaxAge}, {&c.MinFree, n.MinFree}} {
		switch l.from {
		case "":
		case auto:
			*l.to = ""
		default:
			*l.to = l.from
		}
	}
}

// settings is vfsSettings with the limits.
func (c CacheLimits) settings() map[string]string {
	m := maps.Clone(vfsSettings)
	if c.MaxAge != "" {
		m["vfs_cache_max_age"] = c.MaxAge
	}
	if c.MinFree != "" {
		m["vfs_cache_min_free_space"] = c.MinFree
	}
	if c.MaxSize != "" {
		m["vfs_cache_max_size"] = c.MaxSize
	} else if n, err := autoCacheSize(config.GetCacheDir()); err != nil {
		rfs.Errorf(nil, "finding out the free disk space: %v", err) // keep the fixed size
	} else {
		m["vfs_cache_max_size"] = fmt.Sprintf("%dB", n)
	}
	rfs.Logf(nil, "cache limits: size %s, age %s, free disk space %s", m["vfs_cache_max_size"], m["vfs_cache_max_age"], m["vfs_cache_min_free_space"])
	return m
}

// minCacheSize is the least autoCacheSize returns. A full disk is protected
// by vfs_cache_min_free_space.
const minCacheSize = 1 << 30

// autoCacheSize is half of the disk space that is free without the cache in
// dir. Without counting the cache as free, it would shrink at every start.
func autoCacheSize(dir string) (int64, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return 0, err
	}
	d, err := diskusage.New(dir)
	if err != nil {
		return 0, err
	}
	used, err := cacheUsed(dir)
	if err != nil {
		return 0, err
	}
	return max((int64(d.Available)+used)/2, minCacheSize), nil
}

// cacheUsed adds up the cached parts of the files. The files themselves are
// sparse, so their sizes say nothing.
func cacheUsed(dir string) (n int64, err error) {
	err = filepath.WalkDir(filepath.Join(dir, "vfsMeta"), func(p string, e fs.DirEntry, err error) error {
		if errors.Is(err, fs.ErrNotExist) {
			return nil // no cache yet, or just removed
		}
		if err != nil || e.IsDir() {
			return err
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return nil
		}
		var info struct{ Rs []struct{ Size int64 } }
		if json.Unmarshal(b, &info) == nil {
			for _, r := range info.Rs {
				n += r.Size
			}
		}
		return nil
	})
	return n, err
}
