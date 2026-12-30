package drive

import (
	"os"
	"os/exec"
	"strconv"
	"strings"

	"github.com/rclone/rclone/cmd/mountlib"
)

// Values of Drive.MacMount.
const (
	MacFUSE  = "macfuse" // use the kernel extension of macFUSE when it works, else NFS
	MacFSKit = "fskit"   // use macFUSE through Apple's FSKit when it works, else NFS
	MacNFS   = "nfs"     // never use macFUSE
)

// macFUSELib is the library of macFUSE 4 and later.
const macFUSELib = "/usr/local/lib/libfuse.2.dylib"

// macFUSEFiles must all exist for macFUSE to count as installed. Whether the
// user has allowed its kernel extension shows only when it is used.
var macFUSEFiles = []string{macFUSELib, "/Library/Filesystems/macfuse.fs"}

// macFUSEFn mounts with macFUSE, through FSKit or with the kernel extension.
// It is nil in builds that cannot.
var macFUSEFn func(r *homeRule, fskit bool) mountlib.MountFn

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

// MacFUSEGood is the version of macFUSE that DriveThru asks for. Before
// 5.4, FSKit could store zeros in place of small writes; 5.5 has more fixes.
const MacFUSEGood = "5.5.0"

// MacFUSEVersion is the version of the installed macFUSE, "" when unknown.
func MacFUSEVersion() string {
	out, err := exec.Command("/usr/bin/plutil", "-extract", "CFBundleShortVersionString", "raw", "-o", "-", "/Library/Filesystems/macfuse.fs/Contents/Info.plist").Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// MacFUSEOld reports whether version is older than MacFUSEGood.
func MacFUSEOld(version string) bool { return version != "" && older(version, MacFUSEGood) }

// FSKitAvailable reports whether macFUSE can work through Apple's FSKit on
// this Mac. Whether the user has turned its extension on shows only in use.
func FSKitAvailable() bool {
	out, err := exec.Command("/usr/bin/sw_vers", "-productVersion").Output()
	return err == nil && MacFUSEInstalled() && hasFSKit(strings.TrimSpace(string(out)), MacFUSEVersion())
}

func hasFSKit(macOS, macFUSE string) bool {
	return macOS != "" && macFUSE != "" && !older(macOS, "15.4") && !older(macFUSE, "5.0")
}

// older compares versions such as 5.10.1 number by number.
func older(a, b string) bool {
	x, y := strings.Split(a, "."), strings.Split(b, ".")
	for i := range max(len(x), len(y)) {
		var n, m int
		if i < len(x) {
			n, _ = strconv.Atoi(x[i])
		}
		if i < len(y) {
			m, _ = strconv.Atoi(y[i])
		}
		if n != m {
			return n < m
		}
	}
	return false
}
