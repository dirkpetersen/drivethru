package mail

import (
	"os/exec"
	"path/filepath"
	"testing"
)

// TestScript only compiles the script: running it would open a mail program.
func TestScript(t *testing.T) {
	if out, err := exec.Command("osacompile", "-l", "JavaScript", "-e", script, "-o", filepath.Join(t.TempDir(), "a.scpt")).CombinedOutput(); err != nil {
		t.Errorf("%v\n%s", err, out)
	}
}
