package main

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/dirkpetersen/drivethru/internal/dialog"
	"github.com/dirkpetersen/drivethru/internal/drive"
)

// window returns the window called key when it is on screen already, or makes
// a new one. Then done must be called when it is closed.
func (a *app) window(key string) (win *dialog.Window, done func()) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if w := a.windows[key]; w != nil {
		return w, nil
	}
	if a.windows == nil {
		a.windows = map[string]*dialog.Window{}
	}
	w := &dialog.Window{}
	a.windows[key] = w
	return w, func() {
		a.mu.Lock()
		defer a.mu.Unlock()
		delete(a.windows, key)
	}
}

// waiting returns the files that wait for their upload, and what to say.
func (a *app) waiting() (list []drive.Upload, note string, m *drive.Mounted) {
	a.mu.Lock()
	m, left := a.m, a.left
	if m == nil {
		m = a.closing
	}
	a.mu.Unlock()
	if m == nil {
		if left > 0 {
			return nil, "The drive is not connected. " + countOf(left, "saved file") + " waiting on this computer. The upload goes on when you connect.", nil
		}
		return nil, "The drive is not connected.", nil
	}
	list = m.Queue()
	return list, queueNote(list, a.guard.Held() != nil, a.guard.UploadsPaused()), m
}

func queueNote(list []drive.Upload, held, paused bool) string {
	failing := 0
	for _, u := range list {
		if u.Failing {
			failing++
		}
	}
	switch {
	case held:
		return "DriveThru holds back all changes, because files look encrypted. Choose \"Review encrypted files…\" in the menu."
	case paused && len(list) == 0:
		return "Uploads are paused. All saved files are on the server."
	case paused:
		return "Uploads are paused. " + countOf(len(list), "saved file") + " not on the server yet. A copy of each is safe on this computer. Choose \"Resume uploads\" in the menu to upload them."
	case len(list) == 0:
		return "All saved files are on the server."
	case failing > 0:
		return countOf(len(list), "saved file") + " not on the server yet, " + fmt.Sprint(failing) + " failed. A copy of each is safe on this computer, and DriveThru keeps trying."
	}
	return countOf(len(list), "saved file") + " on the way to the server."
}

func uploadState(u drive.Upload, held bool) string {
	switch {
	case held:
		return "Held back"
	case u.Failing:
		s := "Failed"
		if u.Active {
			s = "Trying again"
		} else if n := u.Next.Round(time.Second); n > 0 {
			s += ", next try in " + n.String()
		}
		if u.Error != "" {
			s += ": " + printable(u.Error)
		}
		return s
	case u.Paused:
		return "Paused"
	case u.Active:
		return "Uploading"
	}
	return "Waiting"
}

// showUploads shows the files that are not on the server yet.
func (a *app) showUploads() {
	win, done := a.window("uploads")
	if done == nil {
		win.Front()
		return
	}
	defer done()
	const caption = title + ": waiting uploads"
	err := dialog.Uploads(a.ctx, win, caption, func(_ context.Context, request string) string {
		if request == "now" {
			if _, _, m := a.waiting(); m != nil {
				_ = m.UploadNow()
			}
		}
		return a.queueReply()
	})
	if errors.Is(err, errors.ErrUnsupported) {
		a.listUploads(caption)
	} else if err != nil && !canceled(err) {
		dialog.Info(a.ctx, title, err.Error())
	}
}

// maxShown keeps the window quick.
const maxShown = 500

func (a *app) queueReply() string {
	list, note, _ := a.waiting()
	held := a.guard.Held() != nil
	now := "0"
	for _, u := range list {
		if !u.Active && !held && !u.Paused {
			now = "1"
		}
	}
	if len(list) > maxShown {
		note += fmt.Sprintf(" The list shows the first %d.", maxShown)
		list = list[:maxShown]
	}
	r := [][]string{{note}, {now}}
	for _, u := range list {
		bad := "0"
		if u.Failing || held {
			bad = "1"
		}
		r = append(r, []string{printable(u.Name), sizeText(u.Size), uploadState(u, held), bad})
	}
	return dialog.Reply(r...)
}

// listUploads is showUploads for systems without such a window.
func (a *app) listUploads(caption string) {
	list, note, m := a.waiting()
	held := a.guard.Held() != nil
	const most = 15
	var lines []string
	for i, u := range list {
		if i == most {
			lines = append(lines, fmt.Sprintf("and %d more", len(list)-most))
			break
		}
		lines = append(lines, printable(u.Name)+" ("+sizeText(u.Size)+"): "+uploadState(u, held))
	}
	text := note
	if len(lines) > 0 {
		text += "\n\n" + strings.Join(lines, "\n")
	}
	if len(list) == 0 || held || m == nil || a.guard.UploadsPaused() {
		dialog.Info(a.ctx, caption, text)
		return
	}
	if dialog.Confirm(a.ctx, caption, text+"\n\nUpload them now, without waiting?") {
		if err := m.UploadNow(); err != nil {
			dialog.Info(a.ctx, caption, err.Error())
		}
	}
}

// clearCache removes the files from the cache that are on the server anyway.
func (a *app) clearCache() {
	a.mu.Lock()
	m, d := a.m, a.d
	if m == nil {
		m = a.closing
	}
	a.mu.Unlock()
	var used int64
	var err error
	if m != nil {
		used, err = m.CacheUsed()
	} else {
		used, err = drive.CacheUsed(d)
	}
	if err != nil {
		dialog.Info(a.ctx, title, "The cache cannot be read: "+err.Error())
		return
	}
	if !dialog.Confirm(a.ctx, title, "DriveThru keeps copies of files that you opened on this computer, so that they open faster. They use "+sizeText(used)+" now.\n\n"+
		"Remove these copies? Your files on the server do not change. Files that are open, or not on the server yet, stay.") {
		return
	}
	if !a.begin() { // a connect or a change of the settings
		dialog.Info(a.ctx, title, "DriveThru is still connecting. Wait until it is finished, then try again.")
		return
	}
	a.mu.Lock()
	m, d = a.m, a.d // they can have changed meanwhile
	closing := a.closing != nil
	a.mu.Unlock()
	var freed int64
	switch {
	case m != nil:
		freed, err = m.ClearCache()
	case closing:
		err = errors.New("the drive is being disconnected. Try again in a minute")
	default:
		freed, err = drive.ClearCache(d)
	}
	a.end()
	text := "Removed " + sizeText(freed) + " from the cache."
	if err != nil {
		text += " Not all could be removed: " + err.Error()
	}
	dialog.Info(a.ctx, title, text)
}
