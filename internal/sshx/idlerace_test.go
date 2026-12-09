//go:build !windows

package sshx

import (
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// A helper that hangs up before the login (its idle exit just fired) is
// treated like no helper: Connect starts a new one (M77.9).
func TestConnectSpawnsAfterHelperHangsUp(t *testing.T) {
	dir, err := os.MkdirTemp("", "yh") // short: Unix socket paths are limited
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	sock := filepath.Join(dir, "ssh.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			c.Close()
		}
	}()
	spawned := false
	stop := errors.New("spawn called")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, err = Connect(ctx, "osu", &fakePrompter{}, ConnectOptions{SocketPath: sock,
		Spawn: func() error { spawned = true; return stop }})
	if !spawned || !errors.Is(err, stop) {
		t.Errorf("spawned = %v, err = %v", spawned, err)
	}
}
