package shutdown

import (
	"os"
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	wmEndSession      = 0x0016
	wmQueryEndSession = 0x0011
	wmUpdate          = 0x8000 + 0x2d7 // WM_APP + a number of our own
	critical          = 0x40000000     // ENDSESSION_CRITICAL: cannot be refused
)

var (
	user32         = windows.NewLazySystemDLL("user32.dll")
	findWindowEx   = user32.NewProc("FindWindowExW")
	getWindowLong  = user32.NewProc("GetWindowLongPtrW")
	setWindowLong  = user32.NewProc("SetWindowLongPtrW")
	callWindowProc = user32.NewProc("CallWindowProcW")
	postMessage    = user32.NewProc("PostMessageW")
	reasonCreate   = user32.NewProc("ShutdownBlockReasonCreate")
	reasonDestroy  = user32.NewProc("ShutdownBlockReasonDestroy")

	mu     sync.Mutex
	window uintptr // the tray's window; 0 until it is found
	next   uintptr // its own window procedure
	proc   = sync.OnceValue(func() uintptr { return windows.NewCallback(windowProc) })
)

func update(int) {
	mu.Lock()
	defer mu.Unlock()
	if window == 0 {
		w := trayWindow()
		if w == 0 {
			return
		}
		attach(w)
	}
	postMessage.Call(window, wmUpdate, 0, 0) // the reason belongs to the window's thread
}

// attach puts windowProc in front of the window's own procedure. systray has
// no hook for these messages.
func attach(w uintptr) {
	window = w
	const gwlpWndProc = ^uintptr(3)                 // -4
	next, _, _ = getWindowLong.Call(w, gwlpWndProc) // before a message can arrive
	setWindowLong.Call(w, gwlpWndProc, proc())
}

// trayWindow finds the hidden window that systray made in this process.
func trayWindow() uintptr {
	class, _ := windows.UTF16PtrFromString("SystrayClass")
	var w uintptr
	for {
		w, _, _ = findWindowEx.Call(0, w, uintptr(unsafe.Pointer(class)), 0)
		if w == 0 {
			return 0
		}
		var pid uint32
		windows.GetWindowThreadProcessId(windows.HWND(w), &pid)
		if int(pid) == os.Getpid() {
			return w
		}
	}
}

func windowProc(w, msg, wParam, lParam uintptr) uintptr {
	n := int(pending.Load())
	switch msg {
	case wmUpdate:
		setReason(w, n)
		return 0
	case wmQueryEndSession:
		if n > 0 && lParam&critical == 0 {
			setReason(w, n)
			return 0 // Windows now asks the user
		}
	case wmEndSession:
		if wParam == 0 { // the user chose to wait; systray would end the drive
			return 0
		}
	}
	r, _, _ := callWindowProc.Call(next, w, msg, wParam, lParam)
	return r
}

func setReason(w uintptr, n int) {
	if n == 0 {
		reasonDestroy.Call(w)
		return
	}
	s, _ := windows.UTF16PtrFromString(reason(n))
	reasonCreate.Call(w, uintptr(unsafe.Pointer(s)))
}
