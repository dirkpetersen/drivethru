package drive

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/windows"
)

func TestMakePrivate(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "a", "b")
	for range 2 { // new, then there already
		if err := makePrivate(dir); err != nil {
			t.Fatal(err)
		}
	}
	// What rclone makes in it has the same rights.
	sub := filepath.Join(dir, "vfs")
	if err := os.Mkdir(sub, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{dir, sub} {
		sd, err := windows.GetNamedSecurityInfo(p, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
		if err != nil {
			t.Fatal(err)
		}
		if s := sd.String(); openToOthers(s) || strings.Count(s, "(A;") != 3 {
			t.Errorf("%s: %s", p, s)
		}
	}
	// A folder that all users of the computer may read.
	open := filepath.Join(t.TempDir(), "open")
	if err := os.Mkdir(open, 0o700); err != nil {
		t.Fatal(err)
	}
	sd, err := windows.SecurityDescriptorFromString("D:(A;OICI;FA;;;WD)")
	if err != nil {
		t.Fatal(err)
	}
	acl, _, err := sd.DACL()
	if err != nil {
		t.Fatal(err)
	}
	if err := windows.SetNamedSecurityInfo(open, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION, nil, nil, acl, nil); err != nil {
		t.Fatal(err)
	}
	if err := makePrivate(open); err == nil || !strings.Contains(err.Error(), "other users") {
		t.Errorf("took a folder that everyone can open: %v", err)
	}
	if makePrivate(os.Getenv("SystemRoot")) == nil {
		t.Error("took the Windows folder")
	}
}

func TestOpenToOthers(t *testing.T) {
	const own = "(A;OICI;FA;;;S-1-5-21-1-2-3-1001)(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)"
	for sddl, want := range map[string]bool{
		"O:BAD:P" + own:                              false,
		"D:AI" + own + "(D;;FA;;;WD)":                false,
		"D:AI" + own + "(A;ID;0x1301bf;;;AU)":        true,
		"D:AI" + own + "(A;OICIID;0x1200a9;;;BU)":    true,
		"D:P" + own + "(A;;FR;;;S-1-5-21-1-2-3-513)": true,
		"D:NO_ACCESS_CONTROL":                        true,
		"O:BA":                                       true,
	} {
		if openToOthers(sddl) != want {
			t.Errorf("%s: %v", sddl, !want)
		}
	}
}
