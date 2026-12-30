package main

import (
	"context"
	"fmt"
	"os"
	"os/user"
	"path/filepath"
	"regexp"
	"slices"
	"time"

	"github.com/shirou/gopsutil/v4/process"

	"github.com/dirkpetersen/drivethru/internal/dialog"
)

// programName matches the installed program and the release files, also with
// the number that a browser adds. Not drivethru-winres and the like.
var programName = regexp.MustCompile(`(?i)^drivethru(-macos|-(windows|linux)-(amd64|arm64))?( ?\(\d+\))?(\.exe)?$`)

// previous returns the processes of this user that run DriveThru and started
// before this one: a tray, or what an earlier one left behind. Later ones are
// not listed, so that of two that start together only one asks.
func previous(ctx context.Context) []*process.Process {
	me, err := user.Current()
	if err != nil {
		return nil
	}
	self, err := process.NewProcessWithContext(ctx, int32(os.Getpid()))
	if err != nil {
		return nil
	}
	started, err := self.CreateTimeWithContext(ctx)
	if err != nil {
		return nil
	}
	all, err := process.ProcessesWithContext(ctx)
	if err != nil {
		return nil
	}
	var ps []*process.Process
	for _, p := range all {
		if p.Pid == self.Pid {
			continue
		}
		if n, err := p.NameWithContext(ctx); err != nil || !programName.MatchString(n) {
			continue
		}
		if n, err := p.UsernameWithContext(ctx); err != nil || n != me.Username {
			continue
		}
		t, err := p.CreateTimeWithContext(ctx)
		if err == nil && !ended(ctx, p) && (t < started || t == started && p.Pid < self.Pid) {
			ps = append(ps, p)
		}
	}
	return ps
}

// ended reports whether p has ended and only waits for its parent to notice.
func ended(ctx context.Context, p *process.Process) bool {
	st, err := p.StatusWithContext(ctx) // an error on Windows, which has no such state
	return err == nil && slices.Contains(st, process.Zombie)
}

// waitPrevious waits until no earlier process runs and returns the rest.
func waitPrevious(ctx context.Context, wait time.Duration) []*process.Process {
	for end := time.Now().Add(wait); ; {
		ps := previous(ctx)
		if len(ps) == 0 || ctx.Err() != nil || time.Now().After(end) {
			return ps
		}
		time.Sleep(200 * time.Millisecond)
	}
}

// alone makes sure that no earlier DriveThru runs. When one does, the user
// decides (owner, 2026-12-29): end it, or this one ends and alone is false.
func alone(ctx context.Context) bool {
	// The program that started this one, for an upgrade or after installing
	// itself, is about to end.
	ps := waitPrevious(ctx, 3*time.Second)
	if len(ps) == 0 {
		return true
	}
	if trayRuns() {
		if !dialog.Warn(ctx, title, "DriveThru is already running. End it and start again?\n\n"+
			"Close files that are open on the drive first. Saved changes that are not on the server yet stay on this computer and are uploaded later.\n\n"+
			"If you choose No, the DriveThru that is running stays as it is. Look for its icon in the "+trayWord()+".") {
			return false
		}
	} else if !dialog.Confirm(ctx, title, "An earlier DriveThru did not end completely: "+countText(len(ps))+" still running. End this now and start DriveThru?\n\n"+
		"If you choose No, DriveThru does not start.") {
		return false
	}
	if n := len(endPrevious(ctx)); n > 0 {
		dialog.Info(ctx, title, "The earlier DriveThru could not be ended: "+countText(n)+" still running. Restart the computer, then start DriveThru again.")
		return false
	}
	return true
}

func countText(n int) string {
	if n == 1 {
		return "1 process is"
	}
	return fmt.Sprintf("%d processes are", n)
}

// trayRuns reports whether a tray of this user is running.
func trayRuns() bool {
	unlock, err := lockTray()
	if err == nil {
		unlock()
	}
	return err == errAlreadyRunning
}

// endPrevious ends the earlier processes and returns those that still run. It
// asks a tray to quit, so that the drive is removed properly, and kills what
// does not answer (v1.2.1 and older) or takes too long.
func endPrevious(ctx context.Context) []*process.Process {
	if f, err := quitFile(); err == nil && trayRuns() && os.WriteFile(f, nil, 0o600) == nil {
		answered := false
		for end := time.Now().Add(4 * time.Second); !answered && time.Now().Before(end); {
			time.Sleep(200 * time.Millisecond)
			_, err := os.Stat(f)
			answered = os.IsNotExist(err)
		}
		_ = os.Remove(f)
		if answered { // uploads may take a minute
			done := dialog.Notice(title, "The earlier DriveThru is ending. This can take a minute when files are still being uploaded.")
			waitPrevious(ctx, 75*time.Second)
			done()
		}
	}
	return killPrevious(ctx, previous(ctx))
}

// killPrevious kills ps and returns those that still run after a while.
func killPrevious(ctx context.Context, ps []*process.Process) []*process.Process {
	for _, p := range ps {
		_ = p.KillWithContext(ctx)
	}
	var left []*process.Process
	for end := time.Now().Add(5 * time.Second); ; time.Sleep(100 * time.Millisecond) {
		left = nil
		for _, p := range ps {
			if on, err := p.IsRunningWithContext(ctx); err == nil && on && !ended(ctx, p) {
				left = append(left, p)
			}
		}
		if len(left) == 0 || time.Now().After(end) {
			return left
		}
	}
}

// quitFile is how a new DriveThru asks the one that is running to quit.
func quitFile() (string, error) {
	d, err := stateDir()
	return filepath.Join(d, "quit"), err
}

// watchQuit calls quit once when a new DriveThru asks for it.
func watchQuit(ctx context.Context, quit func()) {
	f, err := quitFile()
	if err != nil {
		return
	}
	_ = os.Remove(f) // from before
	t := time.NewTicker(time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		if _, err := os.Stat(f); err == nil && os.Remove(f) == nil {
			quit()
			return
		}
	}
}
