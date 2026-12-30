package sshx

import (
	"context"
	"io"
	"os"
	"os/exec"
	"sync"
	"time"
)

// TiedArg after "ssh-helper" makes the helper end when its standard input
// ends. spawnHelper keeps the other end, so the system closes it when this
// process ends in any way, also a crash or Task Manager.
const TiedArg = "tied"

// spawned are the helpers that this process started and that still run.
var spawned struct {
	sync.Mutex
	m map[*spawnedHelper]struct{}
}

type spawnedHelper struct {
	proc *os.Process
	line io.Closer
	done chan struct{} // closed when the process has ended
}

// startTied starts cmd, a helper with TiedArg, and remembers it.
func startTied(cmd *exec.Cmd) error {
	line, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	h := &spawnedHelper{cmd.Process, line, make(chan struct{})}
	spawned.Lock()
	if spawned.m == nil {
		spawned.m = map[*spawnedHelper]struct{}{}
	}
	spawned.m[h] = struct{}{}
	spawned.Unlock()
	go func() {
		_ = cmd.Wait()
		spawned.Lock()
		delete(spawned.m, h)
		spawned.Unlock()
		close(h.done)
	}()
	return nil
}

// StopHelpers ends the helpers that this process started and returns when
// they are gone. One that does not end within wait is killed.
func StopHelpers(wait time.Duration) {
	spawned.Lock()
	var hs []*spawnedHelper
	for h := range spawned.m {
		hs = append(hs, h)
	}
	spawned.Unlock()
	for _, h := range hs {
		h.line.Close()
	}
	limit := time.After(wait)
	for _, h := range hs {
		select {
		case <-h.done:
			continue
		case <-limit:
			limit = time.After(0) // for the others too
		}
		_ = h.proc.Kill()
		select {
		case <-h.done:
		case <-time.After(2 * time.Second):
		}
	}
}

// UntilEOF returns a context that ends when in does.
func UntilEOF(ctx context.Context, in io.Reader) context.Context {
	ctx, cancel := context.WithCancel(ctx)
	go func() {
		_, _ = io.Copy(io.Discard, in)
		cancel()
	}()
	return ctx
}
