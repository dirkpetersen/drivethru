package main

import (
	"errors"
	"os"
	"os/exec"
	"strings"
	"syscall"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const windowsNames = true

// verb is the key of "Restore earlier version…" in File Explorer. Windows 11
// shows it under "Show more options": its short menu takes only entries from
// signed app packages.
var verb = "DriveThru.Restore"

var verbClasses = []string{`Software\Classes\*\shell\`, `Software\Classes\Directory\shell\`}

// setExplorer adds the entry for files and folders at point (T:), for this
// user only.
func setExplorer(point string) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	for _, c := range verbClasses {
		if err := setVerb(c+verb, exe, strings.TrimRight(point, `\`)+`\`); err != nil {
			return err
		}
	}
	return nil
}

func setVerb(key, exe, root string) error {
	k, _, err := registry.CreateKey(registry.CURRENT_USER, key, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	for _, v := range [][2]string{
		{"", "Restore earlier version…"},
		{"Icon", exe},
		{"AppliesTo", `System.ItemPathDisplay:~<"` + root + `"`}, // begins with
		{"MultiSelectModel", "Single"},
	} {
		if err := k.SetStringValue(v[0], v[1]); err != nil {
			return err
		}
	}
	c, _, err := registry.CreateKey(registry.CURRENT_USER, key+`\command`, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer c.Close()
	return c.SetStringValue("", `"`+exe+`" restore "%1"`)
}

// clearExplorer removes the entry.
func clearExplorer() {
	for _, c := range verbClasses {
		for _, k := range []string{c + verb + `\command`, c + verb} {
			if err := registry.DeleteKey(registry.CURRENT_USER, k); err != nil && !errors.Is(err, registry.ErrNotExist) {
				return
			}
		}
	}
}

// allowFront lets the tray bring its window to the front: only the program
// that the user just started may do that.
func allowFront() {
	const any = ^uintptr(0)
	windows.NewLazySystemDLL("user32.dll").NewProc("AllowSetForegroundWindow").Call(any)
}

// openFolder shows dir in Explorer, which does not read its command line the
// usual way.
func openFolder(dir string) error {
	cmd := exec.Command("explorer.exe")
	cmd.SysProcAttr = &syscall.SysProcAttr{CmdLine: `explorer.exe "` + dir + `"`}
	return cmd.Start()
}

// openFile opens name in the program for its type.
func openFile(name string) error {
	n, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return err
	}
	v, _ := windows.UTF16PtrFromString("open")
	return windows.ShellExecute(0, v, n, nil, nil, windows.SW_SHOWNORMAL)
}
