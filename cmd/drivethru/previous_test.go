package main

import (
	"context"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/shirou/gopsutil/v4/process"
)

func TestProgramName(t *testing.T) {
	for n, want := range map[string]bool{
		"drivethru": true, "drivethru.exe": true, "DriveThru.exe": true, "drivethru-macos": true,
		"drivethru-windows-amd64 (1).exe": true, "drivethru-linux-arm64": true,
		"drivethru-winres.exe": false, "drivethru.test": false, "mydrivethru.exe": false, "drivethru-notes.exe": false,
	} {
		if programName.MatchString(n) != want {
			t.Errorf("%s: want %v", n, want)
		}
	}
}

// TestPrevious starts a program named drivethru that starts another one. The
// second must find the first, and can end it; the first must not see the
// second. It never touches other processes: DriveThru may be in use here.
func TestPrevious(t *testing.T) {
	exe := filepath.Join(t.TempDir(), "drivethru.exe")
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(self)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(exe, b, 0o755); err != nil {
		t.Fatal(err)
	}
	start := func() *exec.Cmd {
		c := exec.Command(exe, "-test.run=^TestHelperChild$")
		c.Env = append(os.Environ(), "DRIVETHRU_CHILD=wait")
		out, _ := c.StdoutPipe()
		if _, err := c.StdinPipe(); err != nil {
			t.Fatal(err)
		}
		if err := c.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = c.Process.Kill(); _ = c.Wait() })
		if _, err := io.ReadFull(out, make([]byte, 6)); err != nil { // "ready\n"
			t.Fatal(err)
		}
		return c
	}
	first := start()
	time.Sleep(50 * time.Millisecond)
	second := exec.Command(exe, "-test.run=^TestHelperChild$")
	second.Env = append(os.Environ(), "DRIVETHRU_CHILD=previous", "DRIVETHRU_PID="+strconv.Itoa(first.Process.Pid))
	if out, err := second.CombinedOutput(); err != nil {
		t.Fatalf("the second: %v\n%s", err, out)
	}
	done := make(chan struct{})
	go func() { _ = first.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Error("the first still runs")
	}
	// This test program is older than both, and has another name.
	third := start()
	for _, p := range previous(context.Background()) {
		if int(p.Pid) == third.Process.Pid {
			t.Error("a process that started later counts as an earlier one")
		}
	}
}

func onlyPid(ps []*process.Process, pid string) (r []*process.Process) {
	for _, p := range ps {
		if strconv.Itoa(int(p.Pid)) == pid {
			r = append(r, p)
		}
	}
	return r
}

// TestQuitFile: a running DriveThru quits when a new one asks, and not
// because of a request from before.
func TestQuitFile(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	f, err := quitFile()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(f), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(f, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	quit := make(chan struct{})
	go watchQuit(t.Context(), func() { close(quit) })
	select {
	case <-quit:
		t.Fatal("quits because of an old request")
	case <-time.After(1500 * time.Millisecond):
	}
	if err := os.WriteFile(f, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	select {
	case <-quit:
	case <-time.After(5 * time.Second):
		t.Fatal("does not quit")
	}
	if _, err := os.Stat(f); !os.IsNotExist(err) {
		t.Error("the request is still there")
	}
}
