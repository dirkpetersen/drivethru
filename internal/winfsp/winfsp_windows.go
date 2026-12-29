package winfsp

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// Installed reports whether the WinFsp DLL that rclone loads is present.
// It reads the same registry value as cgofuse.
func Installed() bool {
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, `SOFTWARE\WOW6432Node\WinFsp`, registry.QUERY_VALUE|registry.WOW64_32KEY)
	if err != nil {
		return false
	}
	defer k.Close()
	dir, _, err := k.GetStringValue("InstallDir")
	if err != nil {
		return false
	}
	_, err = os.Stat(filepath.Join(dir, "bin", "winfsp-x64.dll"))
	return err == nil
}

// Install runs the MSI with administrator rights (Windows shows its UAC
// prompt) and waits until it ends.
func Install(ctx context.Context, msi string) error {
	// The path goes in an environment variable, so it is never parsed as PowerShell.
	script := `$p = Start-Process -FilePath msiexec.exe -ArgumentList @('/i', ('"' + $env:DT_MSI + '"'), '/qb', '/norestart') -Verb RunAs -Wait -PassThru; exit $p.ExitCode`
	cmd := exec.CommandContext(ctx, "powershell.exe", "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-Command", script)
	cmd.Env = append(os.Environ(), "DT_MSI="+msi)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
	if err := cmd.Run(); err != nil && !restartNeeded(err) {
		return fmt.Errorf("WinFsp setup did not finish (administrator rights are needed): %w", err)
	}
	if !Installed() {
		return fmt.Errorf("WinFsp setup ended, but WinFsp is still not found")
	}
	return nil
}

// restartNeeded: Windows Installer succeeded, but wants a restart (3010).
func restartNeeded(err error) bool {
	var e *exec.ExitError
	return errors.As(err, &e) && e.ExitCode() == 3010
}

// Elevated reports whether this process has administrator rights.
func Elevated() bool { return windows.GetCurrentProcessToken().IsElevated() }

// InstallQuiet runs the MSI without any window. This process must be elevated.
func InstallQuiet(ctx context.Context, msi string) error {
	sys, err := windows.GetSystemDirectory()
	if err != nil {
		return err
	}
	cmd := exec.CommandContext(ctx, filepath.Join(sys, "msiexec.exe"), "/i", msi, "/qn", "/norestart")
	if err := cmd.Run(); err != nil && !restartNeeded(err) {
		return fmt.Errorf("WinFsp setup failed: %w", err)
	}
	if !Installed() {
		return errors.New("WinFsp setup ended, but WinFsp is still not found")
	}
	return nil
}
