//go:build windows

package install

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

// windowsShortcut writes the .lnk at lnk that starts exe. PowerShell's
// WScript.Shell does it without a new dependency; the paths go in through
// the environment, so they are never parsed as script.
func windowsShortcut(lnk, exe string) error {
	if err := os.MkdirAll(filepath.Dir(lnk), 0o755); err != nil {
		return err
	}
	root := os.Getenv("SystemRoot")
	if root == "" {
		root = `C:\Windows`
	}
	ps := filepath.Join(root, "System32", "WindowsPowerShell", "v1.0", "powershell.exe")
	script := `$s=(New-Object -ComObject WScript.Shell).CreateShortcut($env:DRIVETHRU_LNK); ` +
		`$s.TargetPath=$env:DRIVETHRU_EXE; $s.WorkingDirectory=(Split-Path $env:DRIVETHRU_EXE); $s.IconLocation=$env:DRIVETHRU_EXE+',0'; $s.Save()`
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, ps, "-NoProfile", "-NonInteractive", "-Command", script)
	cmd.Env = append(os.Environ(), "DRIVETHRU_LNK="+lnk, "DRIVETHRU_EXE="+exe)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000} // CREATE_NO_WINDOW
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("couldn't add the Start menu icon: %v %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}
