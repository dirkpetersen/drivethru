package dialog

import (
	"sync"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	user32              = windows.NewLazySystemDLL("user32.dll")
	getWindowTextLength = user32.NewProc("GetWindowTextLengthW")
	isIconic            = user32.NewProc("IsIconic")
	showWindow          = user32.NewProc("ShowWindow")
	setWindowPos        = user32.NewProc("SetWindowPos")
	setForegroundWindow = user32.NewProc("SetForegroundWindow")
)

type windowSearch struct {
	pid   uint32
	found windows.HWND
}

// The callback is made once: Windows allows only a few thousand.
var onWindow = sync.OnceValue(func() uintptr {
	return syscall.NewCallback(func(h windows.HWND, s *windowSearch) uintptr {
		var pid uint32
		if _, err := windows.GetWindowThreadProcessId(h, &pid); err != nil || pid != s.pid || !windows.IsWindowVisible(h) {
			return 1
		}
		if n, _, _ := getWindowTextLength.Call(uintptr(h)); n == 0 {
			return 1
		}
		s.found = h
		return 0 // stop
	})
})

// front brings the top window of the process pid to the front. That is the
// question of a window when it asks one, and the window comes with it.
func front(pid uint32) bool {
	const (
		swRestore = 9
		flags     = 0x1 | 0x2 | 0x40 // SWP_NOSIZE, SWP_NOMOVE, SWP_SHOWWINDOW
		topmost   = ^uintptr(0)      // HWND_TOPMOST, -1
		normal    = ^uintptr(1)      // HWND_NOTOPMOST, -2
	)
	s := windowSearch{pid: pid}
	_ = windows.EnumWindows(onWindow(), unsafe.Pointer(&s)) // an error also when it stops early
	h := uintptr(s.found)
	if h == 0 {
		return false
	}
	if r, _, _ := isIconic.Call(h); r != 0 {
		showWindow.Call(h, swRestore)
	}
	// Windows can refuse the last call. The window is then in front, but the
	// keyboard stays where it was.
	setWindowPos.Call(h, topmost, 0, 0, 0, 0, flags)
	setWindowPos.Call(h, normal, 0, 0, 0, 0, flags)
	setForegroundWindow.Call(h)
	return true
}
