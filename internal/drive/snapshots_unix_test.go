//go:build linux || darwin

package drive

import (
	"context"
	"os"
	"os/exec"
	"runtime"
	"testing"
)

func mountSnapshots(t *testing.T, server string) (string, func()) {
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
	f, err := combined(context.Background(), map[string]string{"one": server})
	if err != nil {
		t.Fatal(err)
	}
	g, err := NewGuard(nil)
	if err != nil {
		t.Fatal(err)
	}
	m, err := mountFs(Drive{}, g.wrap(cephFs{f, server}))
	if err != nil {
		t.Fatal(err)
	}
	return m.Point, func() {
		if err := m.Unmount(); err != nil {
			t.Error(err)
		}
	}
}

func checkFind(*testing.T, string) {}
