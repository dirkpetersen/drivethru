package mail

import (
	"os"
	"os/exec"
	"testing"
)

// TestScript only parses the script: running it would open a draft in the
// developer's own Outlook.
func TestScript(t *testing.T) {
	cmd := exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-Command", "$null = [scriptblock]::Create($env:DT_SCRIPT)")
	cmd.Env = append(os.Environ(), "DT_SCRIPT="+script)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Errorf("%v\n%s", err, out)
	}
}
