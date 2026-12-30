package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strings"
	"sync"
	"time"

	"github.com/dirkpetersen/drivethru/internal/dialog"
	"github.com/dirkpetersen/drivethru/internal/drive"
	"github.com/dirkpetersen/drivethru/internal/icon"
	"github.com/dirkpetersen/drivethru/internal/install"
	"github.com/dirkpetersen/drivethru/internal/managed"
	"github.com/dirkpetersen/drivethru/internal/release"
	rfs "github.com/rclone/rclone/fs"
)

const repo = "dirkpetersen/drivethru"

func versionText() string {
	if managed.Enterprise {
		return version + " (Enterprise)"
	}
	return version
}

// aboutText names the version and the projects DriveThru is built on. The
// license of WinFsp requires its notice, word for word, and the link.
func aboutText() string {
	rclone := "rclone"
	if b, ok := debug.ReadBuildInfo(); ok {
		for _, d := range b.Deps {
			if d.Path == "github.com/rclone/rclone" {
				rclone += " " + d.Version
			}
		}
	}
	return "DriveThru " + versionText() + "\n" +
		"Folders on SSH servers as a drive. MIT License.\n" +
		"https://github.com/" + repo + "\n\n" +
		"With thanks to the projects that make it possible:\n\n" +
		rclone + ", Copyright (C) Nick Craig-Wood. MIT License.\n" +
		"https://github.com/rclone/rclone\n\n" +
		"WinFsp - Windows File System Proxy, Copyright (C) Bill Zissimopoulos. GPLv3 with FLOSS exception.\n" +
		"https://github.com/winfsp/winfsp"
}

// about shows the version and the credits, and offers a newer version.
func (a *app) about() {
	if !a.aboutOpen.TryLock() {
		return // already on screen
	}
	defer a.aboutOpen.Unlock()
	ctx, cancel := context.WithTimeout(a.ctx, 5*time.Second)
	r, err := release.Latest(ctx, repo)
	cancel()
	news := "\n\n"
	switch {
	case err != nil:
		news += "Could not check for a new version: " + err.Error()
	case !release.Newer(r.Tag, version):
		news += "The latest release is " + r.Tag + ". You do not need to upgrade."
	case noUpgrade() != "":
		news += "Version " + r.Tag + " is available. " + noUpgrade()
	default:
		if dialog.Confirm(a.ctx, "About "+title, aboutText()+news+"Version "+r.Tag+" is available. Upgrade now?\n\n"+
			"DriveThru downloads it, disconnects the drive and starts again. Close files that are open on the drive first.") {
			a.upgrade(r)
		}
		return
	}
	dialog.Info(a.ctx, "About "+title, aboutText()+news)
}

// upgrade installs release r in place of this program and restarts.
func (a *app) upgrade(r release.Release) {
	if !a.mayDisconnect() {
		return
	}
	a.setStatus("Downloading DriveThru " + r.Tag + "…")
	exe, err := installRelease(a.ctx, r)
	if err != nil {
		a.setStatus("")
		dialog.Info(a.ctx, title, "The upgrade did not work, so this version keeps running.\n\n"+err.Error())
		return
	}
	a.disconnect()
	a.mu.Lock()
	a.restart = exe
	a.mu.Unlock()
	quit()
}

// noUpgrade says why this copy cannot be upgraded from a release, or "".
func noUpgrade() string {
	if !managed.Enterprise || !drive.HomeNoUpload || !drive.HasS3 { // the releases have the default options
		return "Your build has other options than the releases: build it from the source code to upgrade."
	}
	if exe, err := os.Executable(); err != nil || install.System(exe) {
		return "Your IT department installed DriveThru and upgrades it."
	}
	return ""
}

// watchReleases looks for a new version once a day (owner, 2026-12-29). It
// tells the user once per version; the menu then has an entry for it.
func (a *app) watchReleases() {
	if noUpgrade() != "" {
		return
	}
	wait := 2 * time.Minute // signing in comes first
	for {
		select {
		case <-a.ctx.Done():
			return
		case <-time.After(wait):
		}
		wait = 24 * time.Hour
		ctx, cancel := context.WithTimeout(a.ctx, 30*time.Second)
		r, err := release.Latest(ctx, repo)
		cancel()
		if err != nil {
			wait = time.Hour // no network, maybe
			continue
		}
		if !release.Newer(r.Tag, version) {
			if d, err := upgradeDir(); err == nil {
				_ = os.RemoveAll(d) // from the last upgrade
			}
			continue
		}
		a.mu.Lock()
		a.newer = r
		a.mu.Unlock()
		a.showServices()
		ctx, cancel = context.WithTimeout(a.ctx, 30*time.Minute)
		_, err = downloadRelease(ctx, r)
		cancel()
		if err != nil {
			rfs.Infof(nil, "new version %s: %v", r.Tag, err)
			wait = time.Hour
			continue // the menu has an entry already
		}
		if d, err := stateDir(); err != nil || !firstTime(filepath.Join(d, "told-version"), r.Tag) {
			continue
		}
		if dialog.Confirm(a.ctx, title, "DriveThru "+r.Tag+" is downloaded and ready to install. You have "+version+". Install it now?\n\n"+
			"DriveThru disconnects the drive and starts again. Close files that are open on the drive first.\n\n"+
			"If you choose No, you can upgrade later: choose \"Upgrade to "+r.Tag+"…\" in the menu.") {
			a.upgrade(r)
		}
	}
}

// firstTime reports whether file does not say tag yet, and writes it there.
// When it cannot be written the answer is no: better silent than every day.
func firstTime(file, tag string) bool {
	if b, err := os.ReadFile(file); err == nil && strings.TrimSpace(string(b)) == tag {
		return false
	}
	return os.WriteFile(file, []byte(tag+"\n"), 0o600) == nil
}

// upgradeDir is where a downloaded version waits for the user's yes.
func upgradeDir() (string, error) {
	d, err := stateDir()
	return filepath.Join(d, "upgrade"), err
}

var downloading sync.Mutex // the daily look and About can come together

// downloadRelease returns the program of r, downloaded now or before.
func downloadRelease(ctx context.Context, r release.Release) (string, error) {
	downloading.Lock()
	defer downloading.Unlock()
	dir, err := upgradeDir()
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	want := releaseFile(runtime.GOOS, runtime.GOARCH)
	return r.Download(ctx, dir, func(name string) bool { return name == want })
}

// installRelease downloads and installs r and returns the installed program.
func installRelease(ctx context.Context, r release.Release) (string, error) {
	file, err := downloadRelease(ctx, r) // checks the file again when it is there
	if err != nil {
		return "", err
	}
	if err := os.Chmod(file, 0o755); err != nil {
		return "", err
	}
	res, err := install.Self(file, true, icon.PNG(256, icon.Blue))
	if err != nil {
		return "", err
	}
	if res.Exe == "" {
		return "", fmt.Errorf("%s could not be installed", filepath.Base(file))
	}
	_ = os.RemoveAll(filepath.Dir(file))
	return res.Exe, nil
}

// releaseFile is the name of the release file for a system (see Makefile).
func releaseFile(goos, goarch string) string {
	switch goos {
	case "darwin":
		return "drivethru-macos"
	case "windows":
		return "drivethru-windows-" + goarch + ".exe"
	}
	return "drivethru-" + goos + "-" + goarch
}
