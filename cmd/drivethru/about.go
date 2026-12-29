package main

import (
	"context"
	"fmt"
	"os"
	"runtime"
	"runtime/debug"
	"time"

	"fyne.io/systray"

	"github.com/dirkpetersen/drivethru/internal/dialog"
	"github.com/dirkpetersen/drivethru/internal/drive"
	"github.com/dirkpetersen/drivethru/internal/icon"
	"github.com/dirkpetersen/drivethru/internal/install"
	"github.com/dirkpetersen/drivethru/internal/managed"
	"github.com/dirkpetersen/drivethru/internal/release"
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
	exe, exeErr := os.Executable()
	news := "\n\n"
	switch {
	case err != nil:
		news += "Could not check for a new version: " + err.Error()
	case !release.Newer(r.Tag, version):
		news += "The latest release is " + r.Tag + ". You do not need to upgrade."
	case !managed.Enterprise || !drive.HomeNoUpload: // the releases have the default options
		news += "Version " + r.Tag + " is available. Your build has other options than the releases: build it from the source code to upgrade."
	case exeErr != nil || install.System(exe):
		news += "Version " + r.Tag + " is available. Your IT department installed DriveThru and upgrades it."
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
	systray.Quit()
}

// installRelease downloads and installs r and returns the installed program.
func installRelease(ctx context.Context, r release.Release) (string, error) {
	dir, err := os.MkdirTemp("", "drivethru-upgrade-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(dir)
	want := releaseFile(runtime.GOOS, runtime.GOARCH)
	file, err := r.Download(ctx, dir, func(name string) bool { return name == want })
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
		return "", fmt.Errorf("%s could not be installed", want)
	}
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
