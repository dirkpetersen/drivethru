//go:build !windows

package install

import "errors"

func windowsShortcut(lnk, exe string) error {
	return errors.New("Start menu shortcuts exist only on Windows")
}
