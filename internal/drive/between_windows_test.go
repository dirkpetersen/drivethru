//go:build cmount

package drive

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"golang.org/x/sys/windows"
)

// TestExplorerMovesBetweenServers: Windows and Explorer copy what goes to
// another server, and delete the old one afterwards.
func TestExplorerMovesBetweenServers(t *testing.T) {
	root := mountLocal(t)
	lastMounted.f.servers = map[string]string{"one": "a", "two": "b"}
	one, two := filepath.Join(root, "one"), filepath.Join(root, "two")
	write(t, "file", one, "a.txt")
	write(t, "in folder", one, "dir", "sub", "b.txt")
	if err := os.Rename(filepath.Join(one, "a.txt"), filepath.Join(two, "a.txt")); !errors.Is(err, windows.ERROR_NOT_SAME_DEVICE) {
		t.Errorf("rename to another server: %v", err)
	}
	holds(t, "file", one, "a.txt")
	// Another case is the same service.
	if err := os.Rename(filepath.Join(one, "a.txt"), filepath.Join(root, "ONE", "b.txt")); err != nil {
		t.Error(err)
	}
	if err := os.Rename(filepath.Join(root, "ONE", "b.txt"), filepath.Join(one, "a.txt")); err != nil {
		t.Error(err)
	}
	// Through the shell, as Explorer does it.
	const script = `$ErrorActionPreference = 'Stop'; Add-Type -AssemblyName Microsoft.VisualBasic
$fs = [Microsoft.VisualBasic.FileIO.FileSystem]
$fs::MoveFile("$env:ONE\a.txt", "$env:TWO\a.txt", 'OnlyErrorDialogs', 'ThrowException')
$fs::MoveDirectory("$env:ONE\dir", "$env:TWO\dir", 'OnlyErrorDialogs', 'ThrowException')`
	c := exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-Command", script)
	c.Env = append(os.Environ(), "ONE="+one, "TWO="+two)
	if out, err := c.CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	holds(t, "file", two, "a.txt")
	holds(t, "in folder", two, "dir", "sub", "b.txt")
	for _, n := range []string{"a.txt", "dir"} {
		if _, err := os.Stat(filepath.Join(one, n)); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s is still there: %v", n, err)
		}
	}
}
