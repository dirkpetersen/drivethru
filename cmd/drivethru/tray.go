package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf16"

	"fyne.io/systray"

	"github.com/dirkpetersen/drivethru/internal/account"
	"github.com/dirkpetersen/drivethru/internal/autostart"
	"github.com/dirkpetersen/drivethru/internal/dialog"
	"github.com/dirkpetersen/drivethru/internal/drive"
	"github.com/dirkpetersen/drivethru/internal/icon"
	"github.com/dirkpetersen/drivethru/internal/managed"
	"github.com/dirkpetersen/drivethru/internal/release"
	"github.com/dirkpetersen/drivethru/internal/shutdown"
	"github.com/dirkpetersen/drivethru/internal/sshconfig"
	"github.com/dirkpetersen/drivethru/internal/sshx"
	"github.com/dirkpetersen/drivethru/internal/winfsp"
)

func init() { runtime.LockOSThread() } // the tray loop must run on the main thread (macOS)

// app is the tray app. mu guards the fields up to left.
type app struct {
	ctx     context.Context
	mu      sync.Mutex
	d       drive.Drive
	m       *drive.Mounted
	busy    bool
	lost    map[string]*retry // by alias: sign-ins that were lost and could not be renewed
	offline *retry            // the drive could not connect because there is no network; nil otherwise
	newer   release.Release   // a new version the user can upgrade to
	problem bool              // the last connect had problems, or the drive stopped
	closing *drive.Mounted    // being disconnected, maybe still uploading
	uploads drive.Uploads     // of m or closing
	left    int               // files that wait for their upload until the next connect

	passwords passwords                 // for signing in again
	windows   map[string]*dialog.Window // on screen, see window; under mu
	first     setup                     // command line options for a service to add
	fskitMu   sync.Mutex                // the question about FSKit is on screen
	macAsked  bool                      // the user just chose macFUSE; guarded by busy
	guard     *drive.Guard
	aboutOpen sync.Mutex // held while About is on screen
	restart   string     // the upgraded program to start after quitting; guarded by mu
	warning   sync.Mutex // held while the ransomware warning is on screen

	homeNotice sync.Mutex // held while homeRefused shows its message; guards homeShown
	homeShown  time.Time

	// menuMu guards the menu. Never lock it while holding mu.
	menuMu               sync.Mutex
	status, toggle, open *systray.MenuItem
	statusText           string
	shown                look               // what the icon and the status line show
	tip                  string             // the tooltip
	menuKey              string             // the services the menu shows
	menuStop             context.CancelFunc // ends the click handlers

	noticeMu    sync.Mutex
	closeNotice func() // closes the sign-in notice on screen, if any
}

func runTray(ctx context.Context, o setup) int {
	if err := managed.Check(ctx); err != nil { // before the install, so nothing is copied
		dialog.Info(ctx, title, err.Error())
		return 1
	}
	if !alone(ctx) { // before anything changes
		return 0
	}
	if selfInstall(ctx, o.args) {
		return 0
	}
	unlock, err := lockTray()
	if err != nil {
		dialog.Info(ctx, title, err.Error())
		return 1
	}
	unlock = sync.OnceFunc(unlock)
	defer unlock()
	if d, err := stateDir(); err == nil {
		drive.InitLog(filepath.Join(d, "drivethru.log"))
	}
	a := &app{ctx: ctx, first: o}
	if a.guard, err = drive.NewGuard(a.warnEncrypted); err != nil {
		dialog.Info(ctx, title, err.Error())
		return 1
	}
	a.guard.OnRefuse = a.homeRefused
	systray.Run(a.ready, a.exit)
	sshx.StopHelpers(5 * time.Second) // nothing runs on after quitting (owner, 2026-12-29)
	a.mu.Lock()
	exe := a.restart
	a.mu.Unlock()
	if exe != "" {
		unlock() // the new version needs it
		cmd := exec.Command(exe)
		detach(cmd)
		if err := cmd.Start(); err != nil {
			dialog.Info(context.Background(), title, "DriveThru was upgraded but could not start again: "+err.Error())
			return 1
		}
	}
	return 0
}

func trayIcon(c icon.Color) []byte {
	if runtime.GOOS == "windows" {
		return icon.ICO(32, c)
	}
	return icon.PNG(64, c)
}

func (a *app) ready() {
	systray.SetTooltip(title)
	a.showServices()

	// The keeper holds the SSH helper open while the tray runs, so a login
	// is not dropped when no file is open for a while.
	go (&sshx.Keeper{}).Run(a.ctx)
	go func() {
		<-a.ctx.Done()
		quit()
	}()
	go watchQuit(a.ctx, func() {
		a.disconnect()
		quit()
	})
	go watchRestore(a.ctx, a.restorePath)
	go clearLooked()
	go a.watchUploads()
	go a.watchReleases()
	go func() {
		a.start()
		a.watch()
	}()
}

// quit ends the tray. Nothing asks the user to wait any more.
func quit() {
	shutdown.Allow()
	systray.Quit()
}

// start loads the settings and connects, or asks for the first service.
func (a *app) start() {
	d, err := drive.Load()
	if errors.Is(err, drive.ErrNotSet) {
		// First run: start at login by default, so the drive is there after a restart.
		if setAutostart(true) == nil {
			a.rebuildMenu()
		}
		a.mu.Lock()
		a.d = d // may have settings without a service
		a.first.options(&a.d)
		note := a.first.moveCache(&a.d)
		a.mu.Unlock()
		if note != "" {
			dialog.Info(a.ctx, title, note)
		}
		go a.addService()
		return
	}
	if err == nil {
		d, err = enforceAccount(d)
	}
	note := ""
	if err == nil {
		old := d
		a.first.options(&d)
		if note = a.first.moveCache(&d); !reflect.DeepEqual(d, old) {
			err = drive.Save(d)
		}
	}
	if err != nil {
		dialog.Info(a.ctx, title, err.Error())
		return
	}
	a.mu.Lock()
	a.d = d
	a.mu.Unlock()
	a.showServices()
	if note != "" {
		go dialog.Info(a.ctx, title, note)
	}
	a.connectAuto()
	if a.guard.Held() != nil { // since before a restart
		go a.warnEncrypted()
	}
	if a.first.service.Host != "" {
		go a.addService()
	}
}

// enforceAccount makes the Enterprise edition sign in to every service with
// the same user name (signInName), also when the settings say something else.
func enforceAccount(d drive.Drive) (drive.Drive, error) {
	if !managed.Enterprise || signInName(d.Account) == "" { // askAccount asks
		return d, nil
	}
	p, err := sshconfig.DefaultPaths()
	if err != nil {
		return d, err
	}
	changed := false
	for _, s := range d.Services {
		if s.S3() {
			continue
		}
		old := s
		if err := useAccount(&s, d.Account); err != nil {
			return d, err
		}
		h, _, err := sshconfig.Lookup(p, s.Alias)
		if err != nil {
			return d, err
		}
		if s == old && h.User == s.User {
			continue
		}
		if s, err = drive.SetupSSH(p, s, d.Others(s.Name)); err != nil {
			return d, err
		}
		if err := d.Put(s.Name, s); err != nil {
			return d, err
		}
		changed = true
	}
	if changed {
		return d, drive.Save(d)
	}
	return d, nil
}

// exit runs after the menu is gone, so it only removes the drive.
func (a *app) exit() {
	clearExplorer()
	clearLooked()
	if m := a.takeDrive(); m != nil {
		m.Unmount()
	}
	sshx.StopHelpers(5 * time.Second) // here too: on macOS systray.Run may not return
}

// takeDrive returns the live drive, if any, and marks it as disconnected.
func (a *app) takeDrive() *drive.Mounted {
	a.mu.Lock()
	defer a.mu.Unlock()
	m := a.m
	a.m = nil
	return m
}

// setStatus updates the menu and the icon.
func (a *app) setStatus(msg string) {
	a.menuMu.Lock()
	defer a.menuMu.Unlock()
	a.statusText = msg
	a.applyStatus()
}

// look is what the icon and the status line show.
type look struct {
	color icon.Color
	text  string
	on    bool
}

// applyStatus shows the current state. The caller holds menuMu.
func (a *app) applyStatus() {
	a.mu.Lock()
	on, held := a.m != nil, a.guard.Held() != nil
	l := look{on: on}
	u := a.uploads
	l.color, l.text = state(on, held, a.guard.UploadsPaused(), a.problem || len(a.lost) > 0, u, a.left)
	gone := a.lostText()
	a.mu.Unlock()
	switch {
	case a.statusText == disconnecting && l.color == icon.Green:
		l.text = "Disconnecting: u" + l.text[1:]
	case a.statusText != "":
		l.text = a.statusText
	case gone != "" && !held:
		l.text = gone
	case on && l.text == pausedIdle:
		l.text += ". Connected: " + a.label()
	case on && l.text == "":
		l.text = "Connected: " + a.label()
	case l.text == "":
		l.text = "Not connected"
	}
	if tip := tooltip(l, u); tip != a.tip {
		a.tip = tip
		systray.SetTooltip(tip)
	}
	if l == a.shown {
		return
	}
	a.shown = l
	a.status.SetTitle(l.text)
	systray.SetIcon(trayIcon(l.color))
	if on {
		a.toggle.SetTitle("Disconnect")
		a.open.Enable()
	} else {
		a.toggle.SetTitle("Connect")
		a.open.Disable()
	}
}

// disconnecting is the status text while a drive is being removed.
const disconnecting = "Disconnecting…"

// tooltip is the text at the icon. While files are uploaded it shows the
// progress. Windows shows 127 characters at most.
func tooltip(l look, u drive.Uploads) string {
	s := title + ": " + l.text
	if l.color == icon.Green {
		s += fmt.Sprintf(", %d%%", u.Percent)
		if u.Speed > 0 {
			s += fmt.Sprintf(", %.1f MiB/s", u.Speed/(1<<20))
		}
	}
	switch { // see uploadWait in internal/drive
	case l.text == disconnecting:
		s += " takes up to 1 min"
	case strings.HasPrefix(l.text, "Disconnecting"):
		s += ", takes up to 1 min"
	}
	if r := utf16.Encode([]rune(s)); len(r) > 127 {
		s = string(utf16.Decode(r[:126])) + "…"
	}
	return s
}

// state picks the icon color, and the status text if there is something to
// say about it. Problems come first, then uploads. paused means that the user
// paused the uploads.
func state(on, held, paused, problem bool, u drive.Uploads, left int) (icon.Color, string) {
	files := func(n int) string {
		if n == 1 {
			return "1 file"
		}
		return fmt.Sprintf("%d files", n)
	}
	switch {
	case held:
		return icon.Red, "Changes stopped: files look encrypted"
	case u.Failing > 0:
		return icon.Red, "Upload failed, trying again: " + files(u.Failing)
	case problem && !on:
		return icon.Red, "Not connected: there was a problem"
	case problem:
		return icon.Red, "" // the menu shows which service is not connected
	case paused && (on || u.Active+u.Waiting > 0):
		return pausedState(on, u)
	case u.Active > 0:
		return icon.Green, "Uploading " + files(u.Active+u.Waiting)
	case u.Waiting > 0:
		return icon.Orange, "Waiting to upload " + files(u.Waiting)
	case on:
		return icon.Blue, ""
	case left > 0:
		return icon.Orange, "Not connected, not uploaded yet: " + files(left)
	}
	return icon.Gray, ""
}

// watchUploads keeps the icon up to date with the uploads.
func (a *app) watchUploads() {
	t := time.NewTicker(500 * time.Millisecond)
	defer t.Stop()
	for {
		select {
		case <-a.ctx.Done():
			return
		case <-t.C:
		}
		a.mu.Lock()
		m := a.m
		if m == nil {
			m = a.closing
		}
		a.mu.Unlock()
		var u drive.Uploads
		if m != nil {
			u = m.Uploads()
		}
		a.mu.Lock()
		a.uploads = u
		a.mu.Unlock()
		wait := u.Waiting + u.Active + u.Failing
		if a.guard.Held() != nil {
			wait = 0 // waiting does not help
		} else if a.guard.UploadsPaused() {
			wait = u.Active // the others go up at the next start
		}
		shutdown.Hold(wait)
		a.menuMu.Lock()
		a.applyStatus()
		a.menuMu.Unlock()
	}
}

func (a *app) setProblem(p bool) {
	a.mu.Lock()
	a.problem = p
	a.mu.Unlock()
}

// label is how the drive is named in the menu, e.g. T: (hpc, lab).
func (a *app) label() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.m == nil {
		return drive.UNC
	}
	var names []string
	for _, s := range a.m.Services {
		if a.lost[s.Alias] == nil {
			names = append(names, s.Name)
		}
	}
	return a.m.Point + " (" + strings.Join(names, ", ") + ")"
}

// showServices rebuilds the menu when the services in it have changed.
func (a *app) showServices() { a.buildMenu(false) }

// rebuildMenu rebuilds the menu in any case.
func (a *app) rebuildMenu() { a.buildMenu(true) }

// buildMenu makes the whole menu: systray can only add items at the end, and
// the services are in the middle.
func (a *app) buildMenu(always bool) {
	a.menuMu.Lock()
	defer a.menuMu.Unlock()
	a.mu.Lock()
	services, on, connected := a.d.Services, map[string]bool{}, a.m != nil
	macMount, macWorks := a.d.MacMount, a.m == nil || a.m.MacFUSE
	limit := a.d.UploadLimit
	if connected {
		for _, s := range a.m.Services {
			on[s.Name] = a.lost[s.Alias] == nil
		}
	}
	newer := a.newer.Tag
	a.mu.Unlock()
	held, paused := a.guard.Held() != nil, a.guard.UploadsPaused()
	macFUSE := drive.MacFUSEInstalled()
	key := fmt.Sprint(connected, on, services, held, macFUSE, macMount, macWorks, newer, paused, limit)
	if a.menuStop != nil {
		if !always && key == a.menuKey {
			return
		}
		a.menuStop()
		systray.ResetMenu()
	}
	a.shown = look{} // the new menu items have no text yet
	a.menuKey = key
	ctx, stop := context.WithCancel(a.ctx)
	a.menuStop = stop
	onClick := func(it *systray.MenuItem, do func()) {
		go func() {
			for {
				select {
				case <-ctx.Done():
					return
				case _, ok := <-it.ClickedCh:
					if !ok || ctx.Err() != nil {
						return // removing an item closes the channel: not a click
					}
					go do()
				}
			}
		}()
	}

	a.status = systray.AddMenuItem("", "")
	a.status.Disable()
	if held {
		onClick(systray.AddMenuItem("Review encrypted files…", "Decide whether the changes may go to the server"), a.warnEncrypted)
		onClick(systray.AddMenuItem("Discard waiting changes…", "Keep the files on the server as they are"), a.discardChanges)
	}
	a.toggle = systray.AddMenuItem("Connect", "Connect or disconnect the drive")
	onClick(a.toggle, a.toggleDrive)
	a.open = systray.AddMenuItem("Open drive", "Show the drive's files")
	onClick(a.open, func() { a.openDrive("") })
	onClick(systray.AddMenuItem("Waiting uploads…", "Show the saved files that are not on the server yet"), a.showUploads)
	if paused {
		onClick(systray.AddMenuItem("Resume uploads", "Upload the saved files that wait on this computer"), a.pauseUploads)
	} else {
		onClick(systray.AddMenuItem("Pause uploads for 1 hour", "Keep saved files on this computer for now, for example on a slow connection"), a.pauseUploads)
	}

	systray.AddSeparator()
	for _, s := range services {
		text := s.Name
		if connected && !on[s.Name] {
			text += " (not connected)"
		}
		it := systray.AddMenuItem(text, s.Where())
		if on[s.Name] {
			onClick(it.AddSubMenuItem("Open", ""), func() { a.openDrive(s.Name) })
			if !s.S3() {
				onClick(it.AddSubMenuItem("Restore earlier version…", "Get back an old or deleted file from the snapshots of the server"), func() { a.restoreFile(s, "") })
			} else {
				onClick(it.AddSubMenuItem("Restore earlier version…", "Get back an old or deleted file from the versions that the bucket keeps"), func() { a.restoreFile(s, "") })
			}
		} else if connected {
			onClick(it.AddSubMenuItem("Connect again", ""), func() { a.connectService(s) })
		}
		onClick(it.AddSubMenuItem("Change…", ""), func() { a.editService(s) })
		onClick(it.AddSubMenuItem("Remove…", ""), func() { a.removeService(s) })
	}
	onClick(systray.AddMenuItem("Add Service…", "Add a folder on an SSH server to the drive"), a.addService)
	systray.AddSeparator()

	adv := systray.AddMenuItem("Advanced Config…", "Settings that few users need")
	if runtime.GOOS == "windows" {
		onClick(adv.AddSubMenuItem("Change drive letter…", "Use another drive letter"), a.changeLetter)
	}
	if drive.HasS3 {
		onClick(adv.AddSubMenuItem("Add S3 Service…", "Add a bucket on Amazon S3 or a local S3 service to the drive"), a.addS3)
	}
	onClick(adv.AddSubMenuItem(limitItem(limit), "Set the fastest speed for uploads, for example on a slow connection"), a.limitUploads)
	if macFUSE {
		text, use := "Use macFUSE", macMount == drive.MacFUSE || macMount == drive.MacFSKit
		if macMount == drive.MacFSKit {
			text += " with FSKit"
		}
		if use && !macWorks {
			text += " (does not work, using NFS)"
		}
		onClick(systray.AddMenuItemCheckbox(text, "Show the drive with macFUSE. Other users of this Mac cannot reach it then", use), func() { a.useMacFUSE(!use) })
	}
	login := systray.AddMenuItemCheckbox("Start when I log in", "Start DriveThru and connect the drive when you log in", autostart.Enabled())
	onClick(login, func() {
		on := !login.Checked()
		if err := setAutostart(on); err != nil {
			dialog.Info(a.ctx, title, "Changing \"Start when I log in\" failed: "+err.Error())
		} else if on {
			login.Check()
		} else {
			login.Uncheck()
		}
	})
	onClick(systray.AddMenuItem("Clear cache…", "Remove the copies of files on this computer that are also on the server"), a.clearCache)
	onClick(systray.AddMenuItem("Report a problem…", "Collect details for your IT support"), a.report)
	if newer != "" {
		onClick(systray.AddMenuItem("Upgrade to "+newer+"…", "A new version of DriveThru is available"), a.about)
	}
	onClick(systray.AddMenuItem("About DriveThru…", "Version, credits and upgrade"), a.about)
	onClick(systray.AddMenuItem("Quit DriveThru", "Disconnect and quit"), func() {
		if !a.mayDisconnect() || !a.uploadFirst(true) {
			return
		}
		a.disconnect()
		quit()
	})
	a.applyStatus()
}

func (a *app) toggleDrive() {
	a.mu.Lock()
	on := a.m != nil
	a.mu.Unlock()
	if on {
		if a.mayDisconnect() && a.uploadFirst(false) {
			a.disconnect()
		}
		return
	}
	a.connect()
}

// begin marks a connect or disconnect as running; false when one already is.
func (a *app) begin() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.busy {
		return false
	}
	a.busy = true
	return true
}

func (a *app) end() {
	a.mu.Lock()
	a.busy = false
	a.mu.Unlock()
}

// connect signs in to every service (if needed) and shows the drive. A
// service that does not work is left out, so the others stay usable.
func (a *app) connect() { a.connectNow(false) }

// connectAuto is connect without a message when there is no network: it is
// tried again later.
func (a *app) connectAuto() { a.connectNow(true) }

func (a *app) connectNow(auto bool) {
	if !a.begin() {
		return
	}
	if !auto {
		a.setProblem(false)
	}
	problems, offline := a.connectAll(auto)
	stopped := false
	a.mu.Lock()
	a.problem = len(problems) > 0
	if offline == nil {
		a.offline = nil
	} else {
		if a.offline == nil {
			a.offline = &retry{}
		}
		a.offline.failed(time.Now(), offline)
		stopped = a.offline.gaveUp
	}
	a.mu.Unlock()
	a.end()
	a.setStatus("")
	a.showServices()
	if len(problems) == 0 || offline != nil && auto && !stopped {
		return
	}
	msg := strings.Join(problems, "\n\n")
	if stopped {
		msg += "\n\nDriveThru does not try again by itself. Choose Connect in the menu later."
	} else if offline != nil {
		msg += "\n\nDriveThru keeps trying and connects when the network is back, for example after you start your VPN."
	}
	dialog.Info(a.ctx, title, msg)
}

// connectAll does the work of connect and returns what to tell the user.
// offline is set when there is no drive only because of the network: it is one
// of the errors, sshx.ErrHungUp first.
func (a *app) connectAll(auto bool) (problems []string, offline error) {
	a.mu.Lock()
	d, on := a.d, a.m != nil
	a.mu.Unlock()
	if on || len(d.Services) == 0 {
		return nil, nil
	}
	if err := a.ensureWinFsp(); err != nil {
		return []string{err.Error()}, nil
	}
	d, err := a.askAccount(d)
	if canceled(err) {
		return nil, nil
	}
	if err == nil {
		d, err = a.askMacFUSE(d)
	}
	if err != nil {
		return []string{err.Error()}, nil
	}
	exe, err := os.Executable()
	if err != nil {
		return []string{err.Error()}, nil
	}
	var ready, buckets []drive.Service
	logins := map[string]error{} // by alias: services can share a sign-in
	for _, s := range d.Services {
		if s.S3() { // needs no sign-in
			if err := s3Usable(d, s); err != nil {
				problems = append(problems, s.Name+": "+err.Error())
			} else {
				buckets = append(buckets, s)
			}
			continue
		}
		err, done := logins[s.Alias]
		if !done {
			a.setStatus("Signing in to " + s.Host + "…")
			err = a.login(s.Alias)
			logins[s.Alias] = err
			if err != nil && !canceled(err) {
				problems = append(problems, s.Name+": "+signInText(err))
			}
		}
		if err == nil {
			ready = append(ready, s)
		}
	}
	if len(ready) == 0 || a.ctx.Err() != nil {
		refused := false
		for _, err := range logins {
			if !errors.Is(err, sshx.ErrUnreachable) {
				refused = true
			} else if offline == nil || errors.Is(err, sshx.ErrHungUp) {
				offline = err
			}
		}
		if refused {
			offline = nil
		}
		// By itself DriveThru waits for the servers, because they cannot be
		// added to a connected drive. The user can have the buckets at once.
		if len(buckets) == 0 || a.ctx.Err() != nil || auto && offline != nil {
			return problems, offline
		}
		offline = nil
	}
	if len(buckets) > 0 {
		ready = append(ready, buckets...)
		setBucketIcon()
	}
	a.setStatus("Connecting the drive…")
	m, err := drive.Mount(a.ctx, d, a.guard, ready, func(alias string) []string { return []string{exe, "ssh-exec", alias} })
	if err != nil {
		return append(problems, err.Error()), nil
	}
	for name, err := range m.Failed {
		problems = append(problems, name+": "+err.Error())
	}
	a.mu.Lock()
	a.m, a.lost, a.left = m, map[string]*retry{}, 0
	a.mu.Unlock()
	if err := setExplorer(m.Point); err != nil {
		log.Printf("adding the entry to File Explorer: %v", err)
	}
	if len(buckets) > 0 {
		go a.checkBuckets(m)
	}
	asked := a.macAsked
	a.macAsked = false
	switch {
	case m.MacFUSE:
	case d.MacMount == drive.MacFUSE && drive.FSKitAvailable():
		go a.askFSKit() // the drive works through NFS meanwhile
	case asked && d.MacMount == drive.MacFSKit:
		go dialog.Info(a.ctx, title, fskitText)
	case asked:
		go dialog.Info(a.ctx, title, macFUSEText)
	}
	go func() {
		err := <-m.Errors()
		a.mu.Lock()
		gone := a.m == m
		if gone {
			a.m, a.problem = nil, err != nil
		}
		a.mu.Unlock()
		if gone {
			a.setStatus("")
			a.showServices()
			if err != nil {
				a.fail(fmt.Errorf("the drive stopped: %w", err))
			}
		}
	}()
	return problems, nil
}

func (a *app) reconnect() {
	if !a.mayDisconnect() {
		return
	}
	a.disconnect()
	a.connect()
}

func canceled(err error) bool {
	return errors.Is(err, dialog.ErrCanceled) || errors.Is(err, context.Canceled)
}

func (a *app) fail(err error) {
	a.setStatus("")
	if canceled(err) {
		return
	}
	dialog.Info(a.ctx, title, err.Error())
}

// mayDisconnect asks the user when files on the drive are open for editing.
// Files that are only being read, for example by Explorer, do not matter.
func (a *app) mayDisconnect() bool {
	a.mu.Lock()
	m := a.m
	a.mu.Unlock()
	if m == nil {
		return true
	}
	files := m.Editing()
	return len(files) == 0 || dialog.Warn(a.ctx, title, editingText(files))
}

func editingText(files []string) string {
	const most = 10
	list := files
	if len(files) > most {
		list = append(slices.Clone(files[:most]), fmt.Sprintf("and %d more", len(files)-most))
	}
	return "These files on the drive are open for editing:\n\n" + strings.Join(list, "\n") + "\n\n" +
		"Choose No, then save and close them first. If you disconnect now, you can lose changes that you have not saved.\n\nDisconnect anyway?"
}

// disconnect removes the drive. Files saved just before are uploaded first.
func (a *app) disconnect() {
	m := a.takeDrive()
	if m == nil {
		return
	}
	a.mu.Lock()
	a.closing, a.problem, a.lost, a.offline = m, false, nil, nil
	a.mu.Unlock()
	clearExplorer()
	a.setStatus(disconnecting)
	if err := m.Unmount(); err != nil {
		dialog.Info(a.ctx, title, "Disconnecting the drive failed: "+err.Error())
	}
	a.mu.Lock()
	a.closing, a.uploads, a.left = nil, drive.Uploads{}, m.Left
	a.mu.Unlock()
	a.setStatus("")
	a.showServices()
}

func (a *app) checkSettings() {
	if !a.begin() {
		return // connecting, or saving settings itself
	}
	a.mu.Lock()
	cur := a.d
	a.mu.Unlock()
	d, err := drive.Load()
	if err != nil || reflect.DeepEqual(d, cur) {
		a.end()
		return
	}
	d, err = enforceAccount(d)
	if err != nil || reflect.DeepEqual(d, cur) {
		a.end()
		return
	}
	a.use(d)
}

// askAccount asks once for the user name when this computer does not know it,
// and returns d with it. The caller is between begin and end.
func (a *app) askAccount(d drive.Drive) (drive.Drive, error) {
	ssh := slices.ContainsFunc(d.Services, func(s drive.Service) bool { return !s.S3() })
	if !managed.Enterprise || !ssh || signInName(d.Account) != "" {
		return d, nil
	}
	n, err := askUserName(a.ctx, "")
	if err != nil {
		return d, err
	}
	d.Account = n
	if d, err = enforceAccount(d); err != nil {
		return d, err
	}
	a.mu.Lock()
	a.d = d
	a.mu.Unlock()
	return d, drive.Save(d)
}

// askUserName asks for the name the user has at the organization until there
// is one.
func askUserName(ctx context.Context, def string) (string, error) {
	const question = "Your user name at your organization. You use it to sign in to your servers. It can differ from your user name on this computer:"
	prompt := question
	for {
		n, err := dialog.Ask(ctx, title+" setup", prompt, def, false)
		if err != nil {
			return "", err
		}
		s := drive.Service{Host: "x", User: account.Clean(n)}
		if err = s.Clean(); err == nil && s.User != "" {
			return s.User, nil
		}
		prompt = "Type a user name without spaces.\n\n" + question
	}
}

// askMacFUSE asks once whether to use an installed macFUSE and returns d with
// the answer. The caller is between begin and end.
func (a *app) askMacFUSE(d drive.Drive) (drive.Drive, error) {
	if d.MacMount != "" || !drive.MacFUSEInstalled() {
		return d, nil
	}
	d.MacMount = drive.MacNFS
	if dialog.Confirm(a.ctx, title, "macFUSE is installed on this Mac. Use it to show the drive? This is recommended: other users of this Mac cannot reach your files then.\n\n"+
		"If you choose No, DriveThru uses the NFS client of macOS. You can change this later in the menu."+oldMacFUSE(drive.MacFUSEVersion())) {
		d.MacMount, a.macAsked = drive.MacFUSE, true
	}
	if a.ctx.Err() != nil { // quitting is not an answer
		return d, a.ctx.Err()
	}
	a.mu.Lock()
	a.d.MacMount = d.MacMount
	a.mu.Unlock()
	return d, drive.Save(d)
}

const macFUSEText = "macFUSE does not work yet, so DriveThru uses NFS for now. Your drive is connected.\n\n" +
	"macOS must allow the kernel extension of macFUSE first: open System Settings, Privacy & Security, choose Allow and restart. " +
	"Macs with Apple silicon also need a change in Recovery Mode. The macFUSE website has the steps: https://macfuse.github.io\n\n" +
	"DriveThru tries macFUSE again each time it connects."

// oldMacFUSE asks for an upgrade when version is too old. DriveThru goes on
// with the old one.
func oldMacFUSE(version string) string {
	if !drive.MacFUSEOld(version) {
		return ""
	}
	return "\n\nYour macFUSE is version " + version + ". Please upgrade it to " + drive.MacFUSEGood + " or newer, from https://macfuse.github.io. You can continue now and upgrade later."
}

// fskitQuestion is for a Mac where only the FSKit part of macFUSE can work.
func fskitQuestion(version string) string {
	s := "The kernel extension of macFUSE does not work on this Mac. macFUSE can use Apple's FSKit instead, but FSKit may not be mature yet: " +
		"it is slower, and reading a file can fail when the file has just changed on the server."
	if drive.MacFUSEOld(version) {
		s += " Versions of macFUSE before 5.4 can also damage files with FSKit."
	}
	return s + "\n\nDo you want to continue with FSKit?\n\nYes: use FSKit.\nNo: use the NFS client of macOS, as now. Your drive is already connected this way." + oldMacFUSE(version)
}

const fskitText = "macFUSE does not work with FSKit yet, so DriveThru uses NFS for now. Your drive is connected.\n\n" +
	"macOS must allow the macFUSE file system extension first: open System Settings, General, Login Items & Extensions, " +
	"and turn macFUSE on under File System Extensions. Then disconnect and connect again."

// askFSKit asks whether to use macFUSE through FSKit or NFS, when the kernel
// extension does not work.
func (a *app) askFSKit() {
	if !a.fskitMu.TryLock() {
		return // already on screen
	}
	defer a.fskitMu.Unlock()
	yes := dialog.Warn(a.ctx, title, fskitQuestion(drive.MacFUSEVersion()))
	if a.ctx.Err() != nil { // quitting is not an answer
		return
	}
	if yes {
		a.change(func(d *drive.Drive) error {
			d.MacMount, a.macAsked = drive.MacFSKit, true
			return nil
		})
		return
	}
	if !a.begin() {
		return // busy: the question comes again
	}
	a.mu.Lock()
	a.d.MacMount = drive.MacNFS // the drive uses it already
	d := a.d
	a.mu.Unlock()
	err := drive.Save(d)
	a.end()
	a.showServices()
	if err != nil {
		dialog.Info(a.ctx, title, err.Error())
	}
}

// useMacFUSE switches between macFUSE and NFS. Turned on, it tries the kernel
// extension first.
func (a *app) useMacFUSE(on bool) {
	a.change(func(d *drive.Drive) error {
		d.MacMount, a.macAsked = drive.MacNFS, on
		if on {
			d.MacMount = drive.MacFUSE
		}
		return nil
	})
}

const fuse3Text = "DriveThru needs the package fuse3 to show a drive on Linux. It is not installed (there is no program fusermount3).\n\n" +
	"Install it, or ask your administrator, then choose Connect:\n\n" +
	"Debian, Ubuntu: sudo apt install fuse3\nFedora, RHEL, Rocky: sudo dnf install fuse3\nopenSUSE: sudo zypper install fuse3\nArch: sudo pacman -S fuse3"

// ensureWinFsp offers to install WinFsp on Windows when it is missing. On
// Linux it checks for fuse3, which only an administrator can install.
func (a *app) ensureWinFsp() error {
	if winfsp.Installed() {
		if runtime.GOOS == "linux" {
			if _, err := exec.LookPath("fusermount3"); err != nil {
				return errors.New(fuse3Text)
			}
		}
		return nil
	}
	if !dialog.Confirm(a.ctx, title, "DriveThru needs WinFsp (free, from winfsp.dev) to show a drive in Windows. It is not installed.\n\n"+
		"You must be an administrator of this computer to install it. If you are not one all the time, become an administrator now, before you continue "+
		"(for example with \"Make Me Admin\", if your organization has it).\n\n"+
		"Then choose Yes: DriveThru downloads WinFsp, and Windows asks for permission to install it.") {
		return errors.New("DriveThru cannot show the drive without WinFsp. When you are an administrator, choose Connect again, or install WinFsp from https://winfsp.dev.")
	}
	a.setStatus("Downloading WinFsp…")
	dir, err := os.MkdirTemp("", "drivethru-winfsp-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	msi, err := winfsp.Download(a.ctx, dir)
	if err != nil {
		return err
	}
	a.setStatus("Installing WinFsp…")
	return winfsp.Install(a.ctx, msi)
}

// warnEncrypted tells the user that the guard holds all changes and asks
// whether the encryption was intended.
func (a *app) warnEncrypted() {
	if !a.warning.TryLock() {
		return // already on screen
	}
	defer a.warning.Unlock()
	files := a.guard.Held()
	if files == nil {
		return
	}
	a.showServices()
	a.setStatus("")
	question := fmt.Sprintf("WARNING: suddenly %d files on your drive are encrypted:\n\n%s\n\n"+
		"This may be ransomware. DriveThru has stopped all changes to the server. Is this what you intended?\n\n"+
		"If NOT, or if you are not sure: choose Cancel.\n\n"+
		"If you encrypted these files yourself: type the word YES below, then choose OK. The changes then go to the server.",
		len(files), strings.Join(files, "\n"))
	prompt := question
	for {
		answer, err := dialog.Ask(a.ctx, title+": possible ransomware", prompt, "", false)
		if err != nil {
			dialog.Info(a.ctx, title, "DriveThru keeps holding back all changes, so the files on the server are safe.\n\n"+
				"Disconnect this computer from the network and call your IT support.\n\n"+
				"To answer again, choose \"Review encrypted files…\" in the menu.")
			return
		}
		if typedYes(answer) {
			break
		}
		prompt = question + "\n\nYou did not type YES. Type the whole word, or choose Cancel."
	}
	a.release(true)
}

// typedYes reports whether the user wrote the word yes. A click or a
// single key must not be enough to let encrypted files through.
func typedYes(s string) bool { return strings.EqualFold(strings.TrimSpace(s), "yes") }

// release lets changes go to the servers again.
func (a *app) release(intended bool) {
	if err := a.guard.Resume(intended); err != nil {
		dialog.Info(a.ctx, title, err.Error())
	}
	a.showServices()
	a.setStatus("")
}

// discardChanges drops the changes the guard holds, so the servers keep
// their files. A copy stays on this computer.
func (a *app) discardChanges() {
	if !dialog.Warn(a.ctx, title, "Discard all changes that are not on the server yet? The files on the server stay as they are.\n\n"+
		"Do this only when the ransomware is gone from this computer. DriveThru then lets new changes through again.") {
		return
	}
	if !a.begin() {
		dialog.Info(a.ctx, title, "DriveThru is still connecting. Wait until it is finished, then try again.")
		return
	}
	if a.guard.Held() == nil { // released meanwhile
		a.end()
		return
	}
	a.disconnect()
	a.mu.Lock()
	d := a.d
	a.mu.Unlock()
	dir, err := drive.SetAside(d)
	if err == nil {
		a.release(false)
	}
	a.end()
	a.connect()
	if err != nil {
		dialog.Info(a.ctx, title, "The changes are still held back: "+err.Error())
		return
	}
	dialog.Info(a.ctx, title, "The waiting changes were discarded. A copy is in "+dir+". Delete it when you do not need it.")
}

// change applies edit to the drive settings, saves them and connects again.
func (a *app) change(edit func(*drive.Drive) error) {
	if !a.mayDisconnect() {
		return
	}
	if !a.begin() {
		dialog.Info(a.ctx, title, "DriveThru is still connecting. Wait until it is finished, then try again.")
		return
	}
	a.mu.Lock()
	d := a.d
	a.mu.Unlock()
	err := edit(&d)
	if err == nil {
		err = drive.Save(d)
	}
	if err != nil {
		a.end()
		dialog.Info(a.ctx, title, err.Error())
		return
	}
	a.use(d)
}

// use connects the drive with the settings d. It ends what begin started.
func (a *app) use(d drive.Drive) {
	a.disconnect()
	a.mu.Lock()
	a.d = d
	a.mu.Unlock()
	a.end()
	a.showServices()
	a.connect()
}

// addService asks for a new service, one question after the other.
func (a *app) addService() {
	a.mu.Lock()
	letter, name := a.d.Letter, a.d.Account
	a.mu.Unlock()
	s, err := askService(a.ctx, a.first.service, name)
	if err == nil && runtime.GOOS == "windows" && letter == "" {
		letter, err = askLetter(a.ctx, a.first.letter)
	}
	if err != nil {
		if !canceled(err) {
			dialog.Info(a.ctx, title, err.Error())
		}
		return
	}
	a.first = setup{}
	a.change(func(d *drive.Drive) error {
		if letter != "" {
			d.Letter = letter
		}
		return put(d, "", s)
	})
}

// editService shows all settings of the service old in one dialog, again
// with what was typed when something is wrong.
func (a *app) editService(old drive.Service) {
	if old.S3() {
		a.editS3(old)
		return
	}
	s := old
	for {
		fields := []struct {
			label string
			value *string
		}{
			{"SSH server", &s.Host},
			{"User name", &s.User},
			{"Bastion (jump) host, empty if none", &s.Jump},
			{"Service name (folder on the drive)", &s.Name},
			{"Folder on the server, empty for your home folder", &s.Root},
		}
		if managed.Enterprise { // one name for all servers
			s.Jump = drive.BareJump(s.Jump)
			fields[1].label = "User name (for all services)"
			if orgAccount() {
				fields = append(fields[:1], fields[2:]...)
			}
		}
		var form []dialog.Field
		for _, f := range fields {
			form = append(form, dialog.Field{Label: f.label, Value: *f.value})
		}
		out, err := dialog.Form(a.ctx, title+": "+old.Name, form)
		if canceled(err) {
			return
		}
		if err == nil {
			for i, f := range fields {
				*f.value = out[i]
			}
			if err = useAccount(&s, s.User); err == nil {
				err = s.Clean()
			}
		}
		if err == nil {
			if s.Alias = old.Alias; s.Host != old.Host {
				s.Alias = "" // it belongs to the old server
			}
			if s == old {
				return // nothing changed
			}
			a.mu.Lock()
			d := a.d
			a.mu.Unlock()
			if err = d.Put(old.Name, s); err == nil { // the name is free
				a.change(func(d *drive.Drive) error { return put(d, old.Name, s) })
				return
			}
		}
		dialog.Info(a.ctx, title, err.Error())
		if out == nil {
			return // the dialog itself does not work
		}
	}
}

// put writes the SSH entry of s and puts s on d in place of old ("" for a
// new service).
func put(d *drive.Drive, old string, s drive.Service) error {
	others := d.Others(old)
	if err := d.Put(old, s); err != nil { // the name, before anything is written
		return err
	}
	p, err := sshconfig.DefaultPaths()
	if err != nil {
		return err
	}
	if s, err = drive.SetupSSH(p, s, others); err != nil {
		return err
	}
	if err := d.Put(s.Name, s); err != nil || !managed.Enterprise || orgAccount() {
		return err
	}
	d.Account = s.User // the other services get the name too
	*d, err = enforceAccount(*d)
	return err
}

func (a *app) removeService(s drive.Service) {
	if !dialog.Confirm(a.ctx, title, "Remove "+s.Name+" from the drive?\n\nThe files on "+s.Where()+" are not touched.") {
		return
	}
	a.change(func(d *drive.Drive) error {
		d.Remove(s.Name)
		return nil
	})
}

func (a *app) changeLetter() {
	a.mu.Lock()
	l := a.d.Letter
	a.mu.Unlock()
	l, err := askLetter(a.ctx, l)
	if err != nil {
		if !canceled(err) {
			dialog.Info(a.ctx, title, err.Error())
		}
		return
	}
	a.change(func(d *drive.Drive) error {
		d.Letter = l
		return nil
	})
}

func askLetter(ctx context.Context, l string) (string, error) {
	if l == "" {
		l = drive.FreeLetter()
	}
	l, err := dialog.Ask(ctx, title+" setup", "Drive letter. All your services share this drive:", l, false)
	if err != nil {
		return "", err
	}
	return drive.CleanLetter(l)
}

// askService asks for each setting in turn; s has the values to start with.
// name is the user name given before (Enterprise edition).
func askService(ctx context.Context, s drive.Service, name string) (drive.Service, error) {
	ask := func(prompt, def string) (string, error) { return dialog.Ask(ctx, title+" setup", prompt, def, false) }
	var err error
	if s.Host, err = ask("SSH server name (for example login.example.edu):", s.Host); err != nil {
		return s, err
	}
	bastion := "me@bastion.example.edu"
	if managed.Enterprise { // one name for all servers
		s.Jump, bastion = drive.BareJump(s.Jump), "bastion.example.edu"
		if name = signInName(name); name == "" {
			if name, err = askUserName(ctx, s.User); err != nil {
				return s, err
			}
		}
	} else {
		if s.User == "" {
			s.User = account.Name()
		}
		if s.User, err = ask("Your user name on "+strings.TrimSpace(s.Host)+":", s.User); err != nil {
			return s, err
		}
	}
	if s.Jump, err = ask("Bastion (jump) host, if you must go through one first.\nLeave empty if not (for example "+bastion+"):", s.Jump); err != nil {
		return s, err
	}
	if s.Name == "" {
		s.Name = drive.DefaultName(s.Host)
	}
	if s.Name, err = ask("Service name. It is the name of the folder on the drive (default: the server name):", s.Name); err != nil {
		return s, err
	}
	if s.Root, err = ask("Folder on the server. Leave empty for your home folder (for example /projects/mylab):", s.Root); err != nil {
		return s, err
	}
	if err := useAccount(&s, name); err != nil {
		return s, err
	}
	return s, s.Clean()
}

// openDrive shows the folder of a service, or the drive when service is "",
// in Explorer, Finder or the file manager.
func (a *app) openDrive(service string) {
	a.mu.Lock()
	m := a.m
	a.mu.Unlock()
	if m == nil {
		return
	}
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = exec.Command("explorer.exe", m.Point+`\`+service)
	case "darwin":
		cmd = exec.Command("open", filepath.Join(m.Point, service))
	default:
		cmd = exec.Command("xdg-open", filepath.Join(m.Point, service))
	}
	cmd.Start()
}

// prompter answers sign-in questions with dialogs.
type prompter struct {
	a *app
	*attempt
}

func (p prompter) Ask(ctx context.Context, q sshx.Question) (string, error) {
	t := title + ": " + q.Host
	switch q.Kind {
	case sshx.AskHostKey, sshx.AskKeyCreate, sshx.AskKeyCopy:
		if dialog.Confirm(ctx, t, q.Prompt) {
			return "yes", nil
		}
		return "no", nil
	case sshx.AskKeyUpload:
		if dialog.Confirm(ctx, t, q.Prompt+"\n\n"+q.Data+"\n\nChoose Yes when the key is uploaded.") {
			return "yes", nil
		}
		return "", dialog.ErrCanceled
	}
	if q.Kind == sshx.AskUsername && managed.Enterprise {
		p.a.mu.Lock()
		n := p.a.d.Account
		p.a.mu.Unlock()
		if n = signInName(n); n != "" {
			return n, nil
		}
	}
	prompt := q.Prompt
	if q.Kind == sshx.AskUsername && prompt == "" {
		prompt = "User name:"
	}
	if q.Kind == sshx.AskPassword {
		return p.password(q.Host, func() (string, error) { return dialog.Ask(ctx, t, prompt, "", true) })
	}
	return dialog.Ask(ctx, t, prompt, "", !q.Echo)
}

// Notify shows sign-in progress (for example "approve the push on your
// phone") in the tray menu; an empty message clears it.
func (p prompter) Notify(msg string) {
	p.a.noticeMu.Lock()
	if p.a.closeNotice != nil {
		p.a.closeNotice()
		p.a.closeNotice = nil
	}
	if msg != "" {
		p.a.closeNotice = dialog.Notice(title, msg)
	}
	p.a.noticeMu.Unlock()
	if msg == "" {
		p.a.setStatus("Signing in…")
		return
	}
	p.a.setStatus(msg)
}

// setAutostart turns "Start when I log in" on or off for the running copy.
func setAutostart(on bool) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	return autostart.Set(on, exe)
}
