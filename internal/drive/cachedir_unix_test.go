//go:build !windows

package drive

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

func TestMakePrivate(t *testing.T) {
	defer syscall.Umask(syscall.Umask(0))
	dir := filepath.Join(t.TempDir(), "a", "b")
	if err := makePrivate(dir); err != nil {
		t.Fatal(err)
	}
	if i, err := os.Stat(dir); err != nil || i.Mode().Perm() != 0o700 {
		t.Errorf("%v %v", i.Mode(), err)
	}
	for mode, ok := range map[os.FileMode]bool{0o755: true, 0o775: false, 0o1777: false, 0o702: false} {
		if err := syscall.Chmod(dir, uint32(mode)); err != nil {
			t.Fatal(err)
		}
		if err := makePrivate(dir); (err == nil) != ok {
			t.Errorf("%o: %v", mode, err)
		}
	}
	if os.Getuid() != 0 && makePrivate("/usr") == nil {
		t.Error("took a folder of another user")
	}
	if l, _ := os.ReadDir(dir); len(l) > 0 {
		t.Errorf("left %v", l)
	}
}
