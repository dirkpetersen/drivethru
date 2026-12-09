//go:build !windows

package autostart

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
)

// Enabled reports whether DriveThru starts at login.
func Enabled() bool {
	f, err := file()
	if err != nil {
		return false
	}
	_, err = os.Stat(f)
	return err == nil
}

// Set turns starting exe at login on or off.
func Set(on bool, exe string) error {
	f, err := file()
	if err != nil {
		return err
	}
	if !on {
		if err := os.Remove(f); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(f), 0o755); err != nil {
		return err
	}
	return os.WriteFile(f, []byte(content(runtime.GOOS, exe)), 0o644)
}
