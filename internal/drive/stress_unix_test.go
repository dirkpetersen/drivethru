//go:build linux || darwin

package drive

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

func TestStress(t *testing.T) {
	if runtime.GOOS == "linux" {
		_, err := os.Stat("/dev/fuse")
		if _, err2 := exec.LookPath("fusermount3"); err != nil || err2 != nil {
			t.Skip("no FUSE here")
		}
	}
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	if err := initRclone(); err != nil {
		t.Fatal(err)
	}
	server := t.TempDir()
	f, err := combined(context.Background(), map[string]string{"one": server})
	if err != nil {
		t.Fatal(err)
	}
	g, err := NewGuard(nil)
	if err != nil {
		t.Fatal(err)
	}
	m, err := mountFs(Drive{}, g.wrap(f))
	if err != nil {
		t.Fatal(err)
	}
	stressDrive(t, filepath.Join(m.Point, "one"), server, func() {
		time.Sleep(time.Second) // the system closes files a little later
		waitUploads(m.mp.VFS, m.f)
		if err := m.Unmount(); err != nil { // also deletes what macOS left
			t.Error(err)
		}
	})
}
