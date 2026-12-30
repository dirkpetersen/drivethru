package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"sync"
	"testing"

	"github.com/dirkpetersen/drivethru/internal/drive"
)

// mountProcess is the drive in a process of its own, as in real use. A Go
// program that uses a drive it serves itself can freeze: Go's poller asks the
// drive about each open file, and waits for an answer from its own process.
type mountProcess struct {
	point string
	stop  func() error
}

// Unmount disconnects the drive and waits for it.
func (m *mountProcess) Unmount() error { return m.stop() }

func startMount(t *testing.T, d drive.Service, bin string) *mountProcess {
	t.Helper()
	b, err := json.Marshal(d)
	if err != nil {
		t.Fatal(err)
	}
	c := exec.Command(os.Args[0], "-test.run=^TestMountProcess$", "-test.v")
	c.Env = append(os.Environ(), "DRIVETHRU_MOUNT="+string(b), "DRIVETHRU_BIN="+bin)
	in, err := c.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	out, err := c.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	c.Stderr = os.Stderr
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	lines := bufio.NewScanner(out)
	stop := sync.OnceValue(func() error {
		in.Close()
		var rest strings.Builder
		for lines.Scan() {
			rest.WriteString(lines.Text() + "\n")
		}
		if err := c.Wait(); err != nil {
			return fmt.Errorf("the drive's process: %w\n%s", err, rest.String())
		}
		return nil
	})
	t.Cleanup(func() {
		if err := stop(); err != nil {
			t.Error(err)
		}
	})
	for lines.Scan() {
		if p, ok := strings.CutPrefix(lines.Text(), "mounted at "); ok {
			return &mountProcess{point: p, stop: stop}
		}
		t.Log(lines.Text())
	}
	t.Fatal("no drive")
	return nil
}

// TestMountProcess is the other side of startMount, not a test.
func TestMountProcess(t *testing.T) {
	if os.Getenv("DRIVETHRU_MOUNT") == "" {
		t.Skip("only for the live tests")
	}
	var d drive.Service
	if err := json.Unmarshal([]byte(os.Getenv("DRIVETHRU_MOUNT")), &d); err != nil {
		t.Fatal(err)
	}
	g, err := drive.NewGuard(func() { t.Error("ransomware alarm during normal work") })
	if err != nil {
		t.Fatal(err)
	}
	m, err := drive.Mount(context.Background(), drive.Drive{MacMount: os.Getenv("DRIVETHRU_MAC_MOUNT"), CacheDir: liveCache()}, g, []drive.Service{d},
		func(alias string) []string { return []string{os.Getenv("DRIVETHRU_BIN"), "ssh-exec", alias} })
	if err != nil {
		t.Fatal(err)
	}
	fmt.Printf("\nmacFUSE installed: %v, used: %v, through FSKit: %v\n", drive.MacFUSEInstalled(), m.MacFUSE, m.FSKit)
	fmt.Println("mounted at " + m.Point)
	io.Copy(io.Discard, os.Stdin) // until Unmount
	if err := m.Unmount(); err != nil {
		t.Fatal(err)
	}
}
