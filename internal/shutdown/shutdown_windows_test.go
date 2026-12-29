package shutdown

import (
	"runtime"
	"strings"
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"
)

// TestWindowProc sends the messages of a shutdown to a hidden window. It does
// not shut anything down.
func TestWindowProc(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	class, _ := windows.UTF16PtrFromString("STATIC")
	w, _, err := user32.NewProc("CreateWindowExW").Call(0, uintptr(unsafe.Pointer(class)), 0, 0, 0, 0, 0, 0, 0, 0, 0, 0)
	if w == 0 {
		t.Fatal(err)
	}
	defer user32.NewProc("DestroyWindow").Call(w)
	mu.Lock()
	attach(w)
	mu.Unlock()
	t.Cleanup(func() { window, next = 0, 0; pending.Store(0) })
	if next == 0 {
		t.Fatal("not attached")
	}
	send := func(msg, wParam, lParam uintptr) uintptr {
		r, _, _ := user32.NewProc("SendMessageW").Call(w, msg, wParam, lParam)
		return r
	}
	shown := func() string {
		buf := make([]uint16, 200)
		n := uint32(len(buf))
		ok, _, _ := user32.NewProc("ShutdownBlockReasonQuery").Call(w, uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&n)))
		if ok == 0 {
			return ""
		}
		return windows.UTF16ToString(buf)
	}
	if send(wmQueryEndSession, 0, 0) != 1 || shown() != "" {
		t.Error("refused without uploads")
	}
	pending.Store(2)
	if send(wmQueryEndSession, 0, 0) != 0 || !strings.HasPrefix(shown(), "2 files are still uploading") {
		t.Errorf("not refused, or without a reason: %q", shown())
	}
	if send(wmQueryEndSession, 0, critical) != 1 {
		t.Error("a critical shutdown was refused")
	}
	pending.Store(0)
	send(wmUpdate, 0, 0)
	if send(wmQueryEndSession, 0, 0) != 1 || shown() != "" {
		t.Errorf("still refused: %q", shown())
	}
}
