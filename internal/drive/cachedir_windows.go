package drive

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

const exampleCacheDir = `D:\DriveThru-cache`

// makePrivate creates the folder dir for this user only (and SYSTEM and
// Administrators, as in the user's profile). In a folder that is there, the
// large groups may not have any rights.
func makePrivate(dir string) error {
	u, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return fmt.Errorf("looking up your Windows account: %w", err)
	}
	user := u.User.Sid.String()
	if err := os.MkdirAll(filepath.Dir(dir), 0o700); err != nil {
		return err
	}
	sd, err := windows.SecurityDescriptorFromString("D:P(A;OICI;FA;;;" + user + ")(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)")
	if err != nil {
		return err
	}
	name, err := windows.UTF16PtrFromString(dir)
	if err != nil {
		return err
	}
	sa := windows.SecurityAttributes{SecurityDescriptor: sd}
	sa.Length = uint32(unsafe.Sizeof(sa))
	if err := windows.CreateDirectory(name, &sa); err != nil && !errors.Is(err, windows.ERROR_ALREADY_EXISTS) {
		return err
	}
	if i, err := os.Stat(dir); err != nil {
		return err
	} else if !i.IsDir() {
		return errors.New("it is not a folder")
	}
	if sd, err = windows.GetNamedSecurityInfo(dir, windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION|windows.DACL_SECURITY_INFORMATION); err != nil {
		return err
	}
	owner, _, err := sd.Owner()
	if err != nil || owner == nil {
		return errors.New("it has no owner")
	}
	if !owner.Equals(u.User.Sid) && !owner.IsWellKnown(windows.WinBuiltinAdministratorsSid) {
		return errors.New("it belongs to another user")
	}
	if openToOthers(sd.String()) {
		return errors.New("other users can open it. Use a new folder, which DriveThru creates for you only")
	}
	return writable(dir)
}

// openToOthers reports whether the rights sddl allow a large group anything.
func openToOthers(sddl string) bool {
	_, dacl, ok := strings.Cut(sddl, "D:")
	if !ok || strings.HasPrefix(dacl, "NO_ACCESS_CONTROL") {
		return true // no list: everyone may do everything
	}
	for _, ace := range strings.Split(dacl, "(")[1:] {
		f := strings.Split(strings.TrimRight(ace, ")"), ";")
		if len(f) < 6 || !strings.HasPrefix(f[0], "A") && !strings.HasPrefix(f[0], "XA") {
			continue
		}
		switch who := f[5]; {
		case who == "WD", who == "AU", who == "BU", who == "IU", who == "NU", who == "BG", who == "AN", who == "DU", who == "DG",
			strings.HasPrefix(who, "S-1-5-21-") && (strings.HasSuffix(who, "-513") || strings.HasSuffix(who, "-514")): // Domain Users, Guests
			return true
		}
	}
	return false
}

// onNetwork reports whether dir is on a network drive.
func onNetwork(dir string) bool {
	v := filepath.VolumeName(dir)
	if strings.HasPrefix(v, `\\`) {
		return true
	}
	p, err := windows.UTF16PtrFromString(v + `\`)
	return err == nil && windows.GetDriveType(p) == windows.DRIVE_REMOTE
}
