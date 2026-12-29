package drive

import (
	"os"

	"github.com/rclone/rclone/cmd/mountlib"
)

// Values of Drive.MacMount.
const (
	MacFUSE = "macfuse" // use macFUSE when it is installed and works, else NFS
	MacNFS  = "nfs"     // never use macFUSE
)

// macFUSELib is the library of macFUSE 4 and later.
const macFUSELib = "/usr/local/lib/libfuse.2.dylib"

// macFUSEFiles must all exist for macFUSE to count as installed. Whether the
// user has allowed its kernel extension shows only when it is used.
var macFUSEFiles = []string{macFUSELib, "/Library/Filesystems/macfuse.fs"}

// macFUSEFn mounts with macFUSE. It is nil in builds that cannot.
var macFUSEFn func(*homeRule) mountlib.MountFn

// MacFUSEInstalled reports whether this Mac has macFUSE and this build of
// DriveThru can use it.
func MacFUSEInstalled() bool {
	if macFUSEFn == nil {
		return false
	}
	for _, f := range macFUSEFiles {
		if _, err := os.Stat(f); err != nil {
			return false
		}
	}
	return true
}
