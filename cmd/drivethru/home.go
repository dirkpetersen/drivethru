package main

import (
	"path"
	"strings"
	"time"

	"github.com/dirkpetersen/drivethru/internal/dialog"
)

// noticePause keeps a copy of many files from showing many messages.
const noticePause = 20 * time.Second

// homeRefused tells the user that name was not stored. It does not block.
func (a *app) homeRefused(name string) {
	if !a.homeNotice.TryLock() {
		return // it is on screen
	}
	if time.Since(a.homeShown) < noticePause {
		a.homeNotice.Unlock()
		return
	}
	go func() {
		defer a.homeNotice.Unlock()
		dialog.Info(a.ctx, title, homeText(name))
		a.homeShown = time.Now()
	}()
}

func homeText(name string) string {
	service, _, _ := strings.Cut(name, "/")
	return "“" + path.Base(name) + "” was not stored.\n\n" +
		"This is your home directory (" + service + "). It is meant for your settings and software, not for data. " +
		"You can open and edit the files that are already there, but not add new ones.\n\n" +
		"Please use a shared folder on the server for your data, even if you are the only one who uses it. " +
		"If you do not have one, ask your research computing support.\n\n" +
		"To add the shared folder to the drive, choose “Add Service…” in the DriveThru menu."
}
