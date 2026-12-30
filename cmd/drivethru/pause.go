package main

import (
	"github.com/dirkpetersen/drivethru/internal/dialog"
	"github.com/dirkpetersen/drivethru/internal/drive"
	"github.com/dirkpetersen/drivethru/internal/icon"
)

// pauseUploads is "Pause uploads" and "Resume uploads" in the menu. The pause
// is only in memory (drive.Guard), so it ends when DriveThru quits.
func (a *app) pauseUploads() {
	a.guard.PauseUploads(!a.guard.UploadsPaused())
	a.showServices() // the menu item gets its other name
}

// pausedIdle is the status text during a pause while no file waits.
const pausedIdle = "Uploads paused"

// pausedState is state during a pause: files that wait are no problem, so
// the icon is not red for them.
func pausedState(on bool, u drive.Uploads) (icon.Color, string) {
	wait := countOf(u.Waiting, "file") + " wait"
	if u.Waiting == 1 {
		wait += "s"
	}
	switch {
	case u.Active > 0 && u.Waiting > 0: // on their way when the pause began
		return icon.Green, "Uploads paused: finishing " + countOf(u.Active, "file") + ", " + wait
	case u.Active > 0:
		return icon.Green, "Uploads paused: finishing " + countOf(u.Active, "file")
	case u.Waiting > 0:
		return icon.Orange, "Uploads paused: " + wait
	case on:
		return icon.Blue, pausedIdle
	}
	return icon.Gray, ""
}

// uploadFirst asks what to do with the files that wait because uploads are
// paused, before the drive is disconnected or DriveThru quits. It reports
// whether to go on.
func (a *app) uploadFirst(quitting bool) bool {
	a.mu.Lock()
	m := a.m
	a.mu.Unlock()
	if m == nil || !a.guard.UploadsPaused() || a.guard.Held() != nil {
		return true
	}
	n := len(m.Queue())
	if n == 0 {
		return true
	}
	first, later := pausedChoices(quitting)
	i, err := dialog.Choose(a.ctx, title, pausedQuestion(n), []string{first, later})
	if err != nil {
		return false // closed: stay connected
	}
	if i == 0 {
		a.guard.PauseUploads(false)
		a.showServices()
	}
	return true
}

func pausedQuestion(files int) string {
	are := " are"
	if files == 1 {
		are = " is"
	}
	return "Uploads are paused. " + countOf(files, "saved file") + are + " not on the server yet. A copy is safe on this computer.\n\nWhat do you want to do?"
}

func pausedChoices(quitting bool) (first, later string) {
	if quitting {
		return "Upload first, then quit (waits up to 1 minute)", "Quit now. The upload goes on the next time DriveThru connects"
	}
	return "Upload first, then disconnect (waits up to 1 minute)", "Disconnect now. The upload goes on after you connect again and resume uploads"
}

// limitUploads asks for the fastest upload speed and keeps it in the settings.
// The drive stays connected.
func (a *app) limitUploads() {
	a.mu.Lock()
	limit := a.d.UploadLimit
	a.mu.Unlock()
	def := ""
	if limit > 0 {
		def = drive.SpeedText(limit)
	}
	const question = "Fastest upload speed, in MiB per second (for example 2 or 0.5). Leave it empty for no limit.\n\n" +
		"A limit helps on a slow connection, for example in a hotel or over a phone: uploads leave room for other programs. Opening files is not slowed down."
	prompt := question
	for {
		answer, err := dialog.Ask(a.ctx, title+": upload speed", prompt, def, false)
		if err != nil {
			return
		}
		if limit, err = drive.ParseSpeed(answer); err == nil {
			break
		}
		def, prompt = answer, "This is not a speed: "+err.Error()+".\n\n"+question
	}
	if !a.begin() { // a connect or a change of the settings
		dialog.Info(a.ctx, title, "DriveThru is still connecting. Wait until it is finished, then try again.")
		return
	}
	a.mu.Lock()
	a.d.UploadLimit = limit
	d := a.d
	a.mu.Unlock()
	err := drive.Save(d)
	a.guard.SetUploadLimit(limit) // also for uploads that are running
	a.end()
	a.showServices()
	if err != nil {
		dialog.Info(a.ctx, title, "The limit is in use, but could not be saved for the next start: "+err.Error())
	}
}

// limitItem is the text of the menu item for the upload speed.
func limitItem(limit int64) string {
	if limit <= 0 {
		return "Limit upload speed…"
	}
	return "Limit upload speed… (" + drive.SpeedText(limit) + ")"
}
