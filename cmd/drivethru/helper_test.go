package main

import (
	"bufio"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/dirkpetersen/drivethru/internal/sshx"
)

// TestMain lets this test program be the helper, which runs the same file.
func TestMain(m *testing.M) {
	if len(os.Args) > 1 && os.Args[1] == "ssh-helper" {
		os.Exit(run(context.Background(), os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
	}
	os.Exit(m.Run())
}

// TestHelperChild is the program, or the tray, that the tests below start.
func TestHelperChild(t *testing.T) {
	switch os.Getenv("DRIVETHRU_CHILD") {
	case "":
		t.Skip("only for the tests of the helper")
	case "wait":
		os.Stdout.WriteString("ready\n")
		time.Sleep(time.Minute)
	case "previous":
		ctx := context.Background()
		first := onlyPid(previous(ctx), os.Getenv("DRIVETHRU_PID"))
		if len(first) != 1 {
			t.Fatal("does not find the first")
		}
		if left := killPrevious(ctx, first); len(left) != 0 {
			t.Fatal("the first still runs")
		}
	case "tray": // signs in, which starts a helper, and then waits
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		_, err := sshx.Connect(ctx, "no-such-host.invalid", yesPrompter{}, sshx.ConnectOptions{})
		os.Stdout.WriteString("connected: " + strings.ReplaceAll(err.Error(), "\n", " ") + "\n")
		b := bufio.NewReader(os.Stdin)
		if l, _ := b.ReadString('\n'); l == "quit\n" {
			sshx.StopHelpers(5 * time.Second)
			os.Stdout.WriteString("stopped\n")
		}
		time.Sleep(time.Minute)
	}
}

func helperRuns(t *testing.T) bool {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	h, err := sshx.Hold(ctx, sshx.ConnectOptions{})
	if err == nil {
		h.Close()
		return true
	}
	if !errors.Is(err, sshx.ErrNoHelper) {
		t.Logf("Hold: %v", err)
	}
	return false
}

// The helper must end with the tray: at once when the user quits, and also
// when the tray is killed.
func TestHelperEndsWithTray(t *testing.T) {
	for _, how := range []string{"quit", "kill"} {
		t.Run(how, func(t *testing.T) {
			home, err := os.MkdirTemp("", "dt") // short: the socket's path has a limit
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { os.RemoveAll(home) })
			for _, k := range []string{"HOME", "USERPROFILE"} {
				t.Setenv(k, home)
			}
			t.Setenv("XDG_RUNTIME_DIR", "")
			t.Setenv("XDG_STATE_HOME", "")
			exe := filepath.Join(home, "drivethru.exe")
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
			c := exec.Command(exe, "-test.run=^TestHelperChild$")
			c.Env = append(os.Environ(), "DRIVETHRU_CHILD=tray")
			in, _ := c.StdinPipe()
			out, _ := c.StdoutPipe()
			if err := c.Start(); err != nil {
				t.Fatal(err)
			}
			defer func() { _ = c.Process.Kill(); _ = c.Wait() }()
			r := bufio.NewReader(out)
			l, err := r.ReadString('\n')
			t.Logf("%s (%v)", strings.TrimSpace(l), err)
			if !helperRuns(t) {
				t.Fatal("no helper runs, so this test shows nothing")
			}
			if how == "quit" {
				if _, err := in.Write([]byte("quit\n")); err != nil {
					t.Fatal(err)
				}
				if l, err := r.ReadString('\n'); l != "stopped\n" {
					t.Fatalf("%q, %v", l, err)
				}
				if helperRuns(t) {
					t.Error("the helper still runs after StopHelpers")
				}
				return
			}
			_ = c.Process.Kill()
			_ = c.Wait()
			// On Windows the file can be deleted only when no process runs from it.
			end := time.Now().Add(8 * time.Second)
			for time.Now().Before(end) && (helperRuns(t) || os.Remove(exe) != nil) {
				time.Sleep(50 * time.Millisecond)
			}
			if _, err := os.Stat(exe); err == nil {
				t.Error("the helper still runs after the tray was killed")
			}
		})
	}
}
