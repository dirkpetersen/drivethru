package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/dirkpetersen/drivethru/internal/dialog"
	"github.com/dirkpetersen/drivethru/internal/drive"
)

// restoreRequest is the file through which "drivethru restore PATH", which
// File Explorer starts, asks the tray to show the earlier versions of PATH.
func restoreRequest() (string, error) {
	d, err := stateDir()
	return filepath.Join(d, "restore"), err
}

// runRestore hands name over to the tray.
func runRestore(ctx context.Context, name string) int {
	f, err := restoreRequest()
	if err == nil && !trayRuns() {
		err = errors.New("DriveThru is not running. Start it, then try again")
	}
	if err == nil {
		err = handOver(f, name, 10*time.Second)
	}
	if err != nil {
		dialog.Info(ctx, title, err.Error())
		return 1
	}
	return 0
}

func handOver(file, name string, wait time.Duration) error {
	name, err := filepath.Abs(name)
	if err != nil || strings.ContainsAny(name, "\r\n") {
		return errors.New("this path cannot be used")
	}
	allowFront()
	tmp := file + ".new"
	if err := os.WriteFile(tmp, []byte(name), 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, file); err != nil { // so the tray never reads half of it
		return err
	}
	for end := time.Now().Add(wait); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
		if _, err := os.Lstat(file); errors.Is(err, os.ErrNotExist) {
			return nil
		}
	}
	_ = os.Remove(file)
	return errors.New("DriveThru did not answer. Quit it and start it again")
}

// watchRestore calls show with each path that is handed over.
func watchRestore(ctx context.Context, show func(string)) {
	f, err := restoreRequest()
	if err != nil {
		return
	}
	_ = os.Remove(f) // from before
	t := time.NewTicker(300 * time.Millisecond)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		if b, err := os.ReadFile(f); err == nil && os.Remove(f) == nil {
			go show(string(b))
		}
	}
}

// restorePath shows the earlier versions of name, a path on the drive.
func (a *app) restorePath(name string) {
	a.mu.Lock()
	m, services := a.m, a.d.Services
	a.mu.Unlock()
	if m == nil {
		dialog.Info(a.ctx, title, "The drive is not connected. Choose Connect in the menu, then try again.")
		return
	}
	first, ok := serviceOf(m.Point, name)
	if !ok {
		dialog.Info(a.ctx, title, "This is not on the DriveThru drive: "+printable(name))
		return
	}
	for _, s := range services {
		if s.Name == first || runtime.GOOS == "windows" && strings.EqualFold(s.Name, first) {
			if s.S3() {
				dialog.Info(a.ctx, title, s.Name+" is an S3 bucket. DriveThru cannot restore earlier versions there.")
				return
			}
			a.restoreFile(s, name)
			return
		}
	}
	dialog.Info(a.ctx, title, "Choose a file or folder in one of the services on the drive.")
}

// serviceOf is the first folder of name, a path on the drive at point.
func serviceOf(point, name string) (string, bool) {
	roots := []string{point}
	if runtime.GOOS == "windows" {
		roots = append(roots, drive.UNC, drive.OldUNC)
	}
	for _, r := range roots {
		if rest, ok := belowRoot(r, name); ok {
			first, _, _ := strings.Cut(strings.Trim(rest, "/"), "/")
			return first, true
		}
	}
	return "", false
}
