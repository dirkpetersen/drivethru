//go:build cmount

package drive

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/dirkpetersen/drivethru/internal/icon"
)

// shellIcon asks Windows where the icon of a folder comes from.
func shellIcon(t *testing.T, name string) string {
	t.Helper()
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if err := windows.CoInitializeEx(0, windows.COINIT_APARTMENTTHREADED); err == nil {
		defer windows.CoUninitialize()
	}
	var info struct {
		icon       uintptr
		index      int32
		attributes uint32
		name       [260]uint16
		kind       [80]uint16
	}
	p, err := windows.UTF16PtrFromString(name)
	if err != nil {
		t.Fatal(err)
	}
	const iconLocation = 0x1000
	windows.NewLazySystemDLL("shell32.dll").NewProc("SHGetFileInfoW").Call(uintptr(unsafe.Pointer(p)), 0, uintptr(unsafe.Pointer(&info)), unsafe.Sizeof(info), iconLocation)
	return windows.UTF16ToString(info.name[:])
}

func TestBucketIcon(t *testing.T) {
	BucketIcon = filepath.Join(t.TempDir(), "bücket.ico")
	defer func() { BucketIcon = "" }()
	if err := os.WriteFile(BucketIcon, icon.BucketICO(), 0o600); err != nil {
		t.Fatal(err)
	}
	root := mountLocal(t)
	lastMounted.f.buckets = map[string]bool{"one": true, "two": false}
	one, two := filepath.Join(root, "one"), filepath.Join(root, "two")
	if got := shellIcon(t, one); !strings.EqualFold(got, BucketIcon) {
		t.Errorf("icon of the bucket: %q, want %q", got, BucketIcon)
	}
	if got := shellIcon(t, two); strings.EqualFold(got, BucketIcon) {
		t.Error("an SSH service has the icon of a bucket")
	}
	ini := filepath.Join(one, "desktop.ini")
	if e, err := os.ReadDir(one); err != nil || len(e) != 0 {
		t.Errorf("listed: %v, %v", e, err)
	}
	if err := openWrite(ini, os.O_WRONLY); err == nil {
		t.Error("the icon file can be changed")
	}
	// The mark on the folder must not protect it.
	write(t, "x", one, "sub", "a.txt")
	holds(t, "x", one, "sub", "a.txt")
	if err := os.RemoveAll(filepath.Join(one, "sub")); err != nil {
		t.Error(err)
	}
	if _, err := os.Stat(filepath.Join(localOne, "desktop.ini")); err == nil {
		t.Error("desktop.ini is on the server")
	}
	// One that is really there wins.
	write(t, "own", localOne, "desktop.ini")
	lastMounted.mp.VFS.FlushDirCache()
	holds(t, "own", one, "desktop.ini")
}
