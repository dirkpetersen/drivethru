//go:build !windows

package sshx

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The client never talks to a helper socket in a folder other users can
// write (a shared XDG_RUNTIME_DIR), or through a symlinked folder.
func TestDialHelperRefusesOpenFolder(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "drivethru")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o777); err != nil {
		t.Fatal(err)
	}
	if _, err := dialHelper(context.Background(), filepath.Join(dir, "ssh-v1.sock"), nil); err == nil || !strings.Contains(err.Error(), "written by other users") {
		t.Errorf("open folder: %v", err)
	}
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(dir, link); err != nil {
		t.Fatal(err)
	}
	if _, err := dialHelper(context.Background(), filepath.Join(link, "ssh-v1.sock"), nil); err == nil || !strings.Contains(err.Error(), "symlink") {
		t.Errorf("symlinked folder: %v", err)
	}
	os.Chmod(dir, 0o700)
	var de *dialError
	if _, err := dialHelper(context.Background(), filepath.Join(dir, "ssh-v1.sock"), nil); err == nil || !errors.As(err, &de) {
		t.Errorf("private folder, no socket: %v, want a dial error (spawn a helper)", err)
	}
}
