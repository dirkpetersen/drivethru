// Package shutdown asks the user to wait when the computer shuts down while
// files are still being uploaded. The question comes from the system: Windows
// shows which program holds the shutdown up, macOS shows DriveThru's own
// question, and Linux desktops show who holds an inhibitor lock of systemd.
// The user can always go on.
package shutdown

import (
	"fmt"
	"sync/atomic"
)

var (
	pending atomic.Int64 // files that are not on the server yet
	allowed atomic.Bool  // set by Allow
)

// Hold says how many files are not uploaded yet. With 0 the computer may shut
// down without a question. Call it after the tray icon is there.
func Hold(files int) {
	if allowed.Load() {
		files = 0
	}
	if old := pending.Swap(int64(files)); old != int64(files) {
		update(files)
	}
}

// Allow ends all questions, because DriveThru quits.
func Allow() {
	allowed.Store(true)
	Hold(0)
}

func reason(files int) string {
	if files == 1 {
		return "1 file is still uploading. Cancel and wait until the DriveThru icon is blue."
	}
	return fmt.Sprintf("%d files are still uploading. Cancel and wait until the DriveThru icon is blue.", files)
}
