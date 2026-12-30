//go:build cmount

package drive

import (
	"os"
	"os/exec"
	"strings"
	"testing"

	"golang.org/x/sys/windows"
)

func mountSnapshots(t *testing.T, server string) (string, func()) {
	wrapServer = func(d string) cephFs { return cephFs{server: server} }
	defer func() { wrapServer = nil }()
	localOne = server
	root := mountRule(t, nil)
	m := lastMounted
	return root, func() {
		lastMounted = nil
		if err := m.Unmount(); err != nil {
			t.Error(err)
		}
	}
}

// checkFind: Explorer looks for the name in the folder above.
func checkFind(t *testing.T, name string) {
	n, err := windows.UTF16PtrFromString(name)
	if err != nil {
		t.Fatal(err)
	}
	var d windows.Win32finddata
	h, err := windows.FindFirstFile(n, &d)
	if err != nil {
		t.Errorf("Windows does not find %s: %v", name, err)
		return
	}
	windows.FindClose(h)
	if d.FileAttributes&windows.FILE_ATTRIBUTE_DIRECTORY == 0 {
		t.Errorf("%s is no folder", name)
	}
	// The same as typing it in the address bar.
	c := exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-Command", "(New-Object -ComObject Shell.Application).NameSpace($env:DT_DIR).Items() | ForEach-Object Name")
	c.Env = append(os.Environ(), "DT_DIR="+name)
	if out, err := c.CombinedOutput(); err != nil || strings.TrimSpace(string(out)) != "daily" {
		t.Errorf("Explorer shows %q in %s, %v", out, name, err)
	}
}
