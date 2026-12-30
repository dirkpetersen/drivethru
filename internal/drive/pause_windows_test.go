package drive

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// TestPausedDrive: programs save, read and save again on the drive during a
// pause, and disconnecting does not wait for the files that wait.
func TestPausedDrive(t *testing.T) {
	root := mountLocal(t)
	m := lastMounted
	g := m.f.g
	file, server := filepath.Join(root, "one", "notes.txt"), filepath.Join(localOne, "notes.txt")
	waits := func(what string, n int) {
		t.Helper()
		for end := time.Now().Add(30 * time.Second); ; time.Sleep(50 * time.Millisecond) {
			// rclone has started the upload, and it waits in the guard.
			if u := m.Uploads(); u.Waiting == n && u.Active+u.Failing == 0 && uploads(m.mp.VFS, m.f).Active == n {
				return
			} else if time.Now().After(end) {
				t.Fatalf("%s: %+v", what, u)
			}
		}
	}

	g.PauseUploads(true)
	if err := os.WriteFile(file, []byte("first"), 0o666); err != nil {
		t.Fatal(err)
	}
	waits("saved during the pause", 1)
	if _, err := os.Stat(server); err == nil {
		t.Fatal("the file is on the server during the pause")
	}
	if b, err := os.ReadFile(file); err != nil || string(b) != "first" {
		t.Errorf("reading it on the drive: %q %v", b, err)
	}
	if err := os.WriteFile(file, []byte("second"), 0o666); err != nil {
		t.Fatalf("saving it again: %v", err)
	}
	waits("saved again", 1)
	if l := m.Queue(); len(l) != 1 || !l[0].Paused || l[0].Failing {
		t.Errorf("the list: %+v", l)
	}

	g.PauseUploads(false)
	for end := time.Now().Add(30 * time.Second); m.Uploads() != (Uploads{}); time.Sleep(50 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("after the pause: %+v", m.Uploads())
		}
	}
	sameOnServer(t, server, []byte("second"))

	g.PauseUploads(true)
	if err := os.WriteFile(file, []byte("third"), 0o666); err != nil {
		t.Fatal(err)
	}
	waits("saved during the second pause", 1)
	start := time.Now()
	err := m.Unmount()
	lastMounted = nil
	if d := time.Since(start); err != nil || d > 20*time.Second {
		t.Errorf("disconnected after %v: %v", d, err)
	}
	if m.Left != 1 {
		t.Errorf("%d files left for the next connect, want 1", m.Left)
	}
	sameOnServer(t, server, []byte("second"))
}
