package install

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

// TestRunningChild is the program that TestReplaceTwiceWhileRunning runs.
func TestRunningChild(t *testing.T) {
	if os.Getenv("INSTALL_CHILD") == "" {
		t.Skip("only for TestReplaceTwiceWhileRunning")
	}
	os.Stdout.WriteString("running\n")
	time.Sleep(time.Minute)
}

// Two upgrades while a process still runs from the first version, as the SSH
// helper does: v1.1.0 failed at the second one on Windows.
func TestReplaceTwiceWhileRunning(t *testing.T) {
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	dest := filepath.Join(dir, "drivethru.exe")
	if err := copyData(self, dest, 0o755); err != nil {
		t.Fatal(err)
	}
	c := exec.Command(dest, "-test.run=^TestRunningChild$")
	c.Env = append(os.Environ(), "INSTALL_CHILD=1")
	out, err := c.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	stop := func() { _ = c.Process.Kill(); _ = c.Wait() }
	defer stop()
	if _, err := out.Read(make([]byte, 8)); err != nil {
		t.Fatal(err)
	}
	upgrade := func(text string) {
		t.Helper()
		src := filepath.Join(t.TempDir(), "new")
		if err := os.WriteFile(src, []byte(text), 0o755); err != nil {
			t.Fatal(err)
		}
		if _, err := copyFile(src, dest); err != nil {
			t.Fatalf("upgrade to %s: %v", text, err)
		}
		if b, err := os.ReadFile(dest); err != nil || string(b) != text {
			t.Fatalf("after the upgrade to %s: %q, %v", text, b, err)
		}
	}
	upgrade("two")
	upgrade("three")
	upgrade("four")
	stop()
	upgrade("five")
	files, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 1 {
		t.Errorf("old copies are left: %v", files)
	}
}
