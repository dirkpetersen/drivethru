package shutdown

import (
	"context"
	"sync"
	"syscall"
	"time"

	"github.com/godbus/dbus/v5"
)

var (
	mu   sync.Mutex
	lock = -1 // the file that holds the inhibitor lock; -1 without one
)

// update takes or gives back an inhibitor lock of systemd-logind. Without
// systemd nothing happens.
func update(int) { go sync1() }

func sync1() {
	mu.Lock()
	defer mu.Unlock()
	switch n := pending.Load(); {
	case n == 0 && lock >= 0:
		syscall.Close(lock)
		lock = -1
	case n > 0 && lock < 0:
		bus, err := dbus.SystemBus()
		if err != nil {
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		var fd dbus.UnixFD
		if bus.Object("org.freedesktop.login1", "/org/freedesktop/login1").
			CallWithContext(ctx, "org.freedesktop.login1.Manager.Inhibit", 0, "shutdown", "DriveThru",
				"Files are still uploading. Wait until the DriveThru icon is blue.", "block").Store(&fd) == nil {
			lock = int(fd)
		}
	}
}
