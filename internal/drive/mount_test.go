package drive

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/rclone/rclone/cmd/mountlib"
	"github.com/rclone/rclone/fs/config"
	"github.com/rclone/rclone/vfs"
	"github.com/rclone/rclone/vfs/vfscommon"
)

// A drive never comes up without its cache.
func TestMountCached(t *testing.T) {
	x := newGuarded(t, 0)
	x.disconnect()
	opt := x.v.Opt
	var used *vfs.VFS
	fn := func(v *vfs.VFS, _ string, _ *mountlib.Options) (<-chan error, func() error, string, error) {
		used = v
		return nil, nil, "", nil
	}
	mount := func() error {
		_, err := mountCached(fn, "x", x.f, &mountlib.Options{}, &opt)
		return err
	}
	block := filepath.Join(config.GetCacheDir(), "vfs") // a file in place of the folder
	if err := os.RemoveAll(block); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(block, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := mount(); !errors.Is(err, errNoCache) || used != nil {
		t.Errorf("mounted without a cache: %v", err)
	}
	time.AfterFunc(2*cachePause, func() { os.Remove(block) })
	if err := mount(); err != nil || used == nil || used.Opt.CacheMode != vfscommon.CacheModeFull {
		t.Fatalf("did not wait for the cache: %v", err)
	}
	used.Shutdown()
}
