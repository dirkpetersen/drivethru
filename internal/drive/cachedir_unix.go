//go:build !windows

package drive

import (
	"errors"
	"os"
	"syscall"
)

const exampleCacheDir = "/scratch/me/drivethru"

// makePrivate creates the folder dir for this user only. A folder that is
// there must belong to the user, and others may not change it.
func makePrivate(dir string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	i, err := os.Stat(dir)
	if err != nil {
		return err
	}
	if !i.IsDir() {
		return errors.New("it is not a folder")
	}
	if s, ok := i.Sys().(*syscall.Stat_t); !ok || int(s.Uid) != os.Getuid() {
		return errors.New("it belongs to another user")
	}
	if i.Mode().Perm()&0o022 != 0 {
		return errors.New("other users can change it. Use a new folder, which DriveThru creates for you only")
	}
	return writable(dir)
}
