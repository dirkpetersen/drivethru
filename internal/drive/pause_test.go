package drive

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/rclone/rclone/cmd/mountlib"
)

// onServer returns the names in the folder of the "server".
func (x *guarded) onServer() string {
	x.Helper()
	entries, err := os.ReadDir(x.dir)
	if err != nil {
		x.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return strings.Join(names, " ")
}

func (x *guarded) counted() Uploads { return counted(x.v, x.f, uploadQueue(x.v, x.f)) }

// While the user pauses the uploads, saved files wait in the cache: nothing
// goes to the server, nothing counts as failed, and all else works.
func TestPauseUploads(t *testing.T) {
	x := newGuarded(t, 1)
	x.g.PauseUploads(true)
	x.g.PauseUploads(true) // twice is once
	if !x.g.UploadsPaused() {
		t.Fatal("not paused")
	}
	x.write("a.txt", original(1))
	x.write("b.txt", original(2))
	x.write("c.txt", original(3))
	// rclone starts them, and they wait in the guard.
	x.eventually("the uploads to start", func() bool { return uploads(x.v, x.f).Active == 3 })
	time.Sleep(2 * time.Second) // several times the delay of an upload
	if got := x.onServer(); got != x.name(0) {
		t.Fatalf("on the server during the pause: %s", got)
	}
	if u := uploads(x.v, x.f); u.Failing != 0 {
		t.Errorf("rclone counts failures: %+v", u)
	}
	if u := x.counted(); u != (Uploads{Waiting: 3}) {
		t.Errorf("the user sees %+v", u)
	}
	for _, u := range queueOf(x.v, x.f) {
		if !u.Paused || u.Active || u.Failing || u.Error != "" {
			t.Errorf("in the list: %+v", u)
		}
	}

	// Reading, saving again, renaming and deleting do not wait for the pause.
	done := make(chan struct{})
	go func() {
		defer close(done)
		if b, err := x.v.ReadFile("one/" + x.name(0)); err != nil || !bytes.Equal(b, original(0)) {
			t.Errorf("reading a file of the server: %v", err)
		}
		if b, err := x.v.ReadFile("one/a.txt"); err != nil || !bytes.Equal(b, original(1)) {
			t.Errorf("reading a file that waits: %v", err)
		}
		x.write("a.txt", original(4))
		if err := x.v.Remove("one/b.txt"); err != nil {
			t.Errorf("deleting a file that waits: %v", err)
		}
		if err := x.v.Rename("one/c.txt", "one/d.txt"); err != nil {
			t.Errorf("renaming a file that waits: %v", err)
		}
	}()
	select {
	case <-done:
	case <-time.After(20 * time.Second):
		t.Fatal("a program waits for the pause")
	}
	x.eventually("the changed files to wait again", func() bool { return uploads(x.v, x.f).Active == 2 })
	if got := x.onServer(); got != x.name(0) {
		t.Fatalf("on the server during the pause: %s", got)
	}
	if u := x.counted(); u != (Uploads{Waiting: 2}) {
		t.Errorf("after the changes the user sees %+v", u)
	}

	x.g.PauseUploads(false)
	x.eventually("the uploads after the pause", func() bool { return uploads(x.v, x.f) == Uploads{} })
	sameOnServer(t, filepath.Join(x.dir, "a.txt"), original(4))
	sameOnServer(t, filepath.Join(x.dir, "d.txt"), original(3))
	if got := x.onServer(); got != "a.txt d.txt "+x.name(0) {
		t.Errorf("on the server after the pause: %s", got)
	}
	for _, u := range queueOf(x.v, x.f) {
		t.Errorf("still in the list: %+v", u)
	}
}

// Disconnecting during a pause does not wait for the files, and does not
// lose them: they go up at the next connect.
func TestPauseDisconnect(t *testing.T) {
	x := newGuarded(t, 0)
	x.g.PauseUploads(true)
	x.write("a.txt", original(1))
	x.write("b.txt", original(2))
	x.eventually("the uploads to start", func() bool { return uploads(x.v, x.f).Active == 2 })

	m := &Mounted{mp: &mountlib.MountPoint{VFS: x.v}, f: x.f}
	start := time.Now()
	m.settle()
	if d := time.Since(start); d > 5*time.Second {
		t.Errorf("disconnecting waited %v for paused uploads", d)
	}
	if u := m.Uploads(); u.Waiting+u.Active+u.Failing != 2 {
		t.Errorf("left for the next connect: %+v", u)
	}
	x.disconnect()
	if got := x.onServer(); got != "" {
		t.Fatalf("on the server: %s", got)
	}

	x.connect() // a new guard, as after DriveThru quit: the pause is over
	if x.g.UploadsPaused() {
		t.Fatal("the pause outlived the guard")
	}
	x.v.ReadDir("one")
	x.eventually("the uploads at the next connect", func() bool { return uploads(x.v, x.f) == Uploads{} })
	sameOnServer(t, filepath.Join(x.dir, "a.txt"), original(1))
	sameOnServer(t, filepath.Join(x.dir, "b.txt"), original(2))
}

// A pause that the user ends before disconnecting: the files get their time.
func TestPauseThenUploadFirst(t *testing.T) {
	x := newGuarded(t, 0)
	x.g.PauseUploads(true)
	x.write("a.txt", original(1))
	x.eventually("the upload to start", func() bool { return uploads(x.v, x.f).Active == 1 })
	x.g.PauseUploads(false)
	(&Mounted{mp: &mountlib.MountPoint{VFS: x.v}, f: x.f}).settle()
	sameOnServer(t, filepath.Join(x.dir, "a.txt"), original(1))
}

// An upload that runs when the pause begins finishes; the next one waits.
func TestPauseRunningUpload(t *testing.T) {
	x := newGuarded(t, 0)
	x.g.SetUploadLimit(64 << 10) // slow, so that the pause comes in the middle
	defer x.g.SetUploadLimit(0)
	big := bytes.Repeat([]byte("a line of text that is no secret\n"), 200<<10/33)
	x.write("big.txt", big)
	x.eventually("the upload to run", func() bool { return x.f.underway.has("one/big.txt") && x.f.sent.Load() > 0 })
	x.g.PauseUploads(true)
	x.write("next.txt", original(1))
	x.eventually("the next file to wait", func() bool { return uploads(x.v, x.f).Active == 2 })
	if u := x.counted(); u != (Uploads{Active: 1, Waiting: 1}) {
		t.Errorf("the user sees %+v", u)
	}
	for _, u := range queueOf(x.v, x.f) {
		if u.Paused != (u.Name == "one/next.txt") || u.Active == u.Paused {
			t.Errorf("in the list: %+v", u)
		}
	}
	// Disconnecting waits for the running one only.
	(&Mounted{mp: &mountlib.MountPoint{VFS: x.v}, f: x.f}).settle()
	sameOnServer(t, filepath.Join(x.dir, "big.txt"), big)
	if got := x.onServer(); got != "big.txt" {
		t.Errorf("on the server: %s", got)
	}
	if u := x.counted(); u != (Uploads{Waiting: 1}) {
		t.Errorf("then the user sees %+v", u)
	}
	x.g.PauseUploads(false)
	x.eventually("the upload after the pause", func() bool { return uploads(x.v, x.f) == Uploads{} })
	sameOnServer(t, filepath.Join(x.dir, "next.txt"), original(1))
}

// The ransomware guard also holds during and after a pause.
func TestPauseKeepsGuard(t *testing.T) {
	x := newGuarded(t, alarmFiles)
	x.g.PauseUploads(true)
	for i := range alarmFiles {
		x.write(x.name(i), random(3000))
	}
	time.Sleep(time.Second)
	if x.g.Held() != nil || x.intact(alarmFiles) != alarmFiles {
		t.Fatalf("during the pause: held %q, %d intact", x.g.Held(), x.intact(alarmFiles))
	}
	x.g.PauseUploads(false)
	x.waitAlarm()
	if x.g.Held() == nil || x.intact(alarmFiles) == 0 {
		t.Errorf("after the pause: held %q, %d intact", x.g.Held(), x.intact(alarmFiles))
	}
	if err := x.g.Resume(false); err != nil {
		t.Fatal(err)
	}
}
