package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"fyne.io/systray"

	"github.com/dirkpetersen/drivethru/internal/autostart"
	"github.com/dirkpetersen/drivethru/internal/dialog"
	"github.com/dirkpetersen/drivethru/internal/drive"
	"github.com/dirkpetersen/drivethru/internal/icon"
	"github.com/dirkpetersen/drivethru/internal/sshconfig"
	"github.com/dirkpetersen/drivethru/internal/sshx"
	"github.com/dirkpetersen/drivethru/internal/winfsp"
)

func init() { runtime.LockOSThread() } // the tray loop must run on the main thread (macOS)

// app is the tray app. mu guards d, m and busy.
type app struct {
	ctx  context.Context
	mu   sync.Mutex
	d    drive.Drive
	m    *drive.Mounted
	busy bool

	status, toggle, open *systray.MenuItem

	noticeMu    sync.Mutex
	closeNotice func() // closes the sign-in notice on screen, if any
}

func runTray(ctx context.Context) int {
	if selfInstall(ctx) {
		return 0
	}
	unlock, err := lockTray()
	if err != nil {
		dialog.Info(ctx, title, err.Error())
		return 1
	}
	defer unlock()
	if d, err := stateDir(); err == nil {
		drive.InitLog(filepath.Join(d, "drivethru.log"))
	}
	a := &app{ctx: ctx}
	systray.Run(a.ready, a.exit)
	return 0
}

func trayIcon(connected bool) []byte {
	if runtime.GOOS == "windows" {
		return icon.ICO(32, connected)
	}
	return icon.PNG(64, connected)
}

func (a *app) ready() {
	systray.SetIcon(trayIcon(false))
	systray.SetTooltip(title)
	a.status = systray.AddMenuItem("Not connected", "")
	a.status.Disable()
	systray.AddSeparator()
	a.toggle = systray.AddMenuItem("Connect", "Connect the drive")
	a.open = systray.AddMenuItem("Open drive", "Show the drive's files")
	a.open.Disable()
	settings := systray.AddMenuItem("Change drive…", "Change the server, folder or drive letter")
	login := systray.AddMenuItemCheckbox("Start when I log in", "Start DriveThru and connect the drive when you log in", autostart.Enabled())
	systray.AddSeparator()
	quit := systray.AddMenuItem("Quit DriveThru", "Disconnect and quit")

	// The keeper holds the SSH helper open while the tray runs, so a login
	// is not dropped when no file is open for a while.
	go (&sshx.Keeper{}).Run(a.ctx)
	go a.watch()

	go func() {
		for {
			select {
			case <-a.toggle.ClickedCh:
				go a.toggleDrive()
			case <-a.open.ClickedCh:
				a.openDrive()
			case <-settings.ClickedCh:
				go a.changeDrive()
			case <-login.ClickedCh:
				on := !login.Checked()
				if err := setAutostart(on); err != nil {
					go dialog.Info(a.ctx, title, "Changing \"Start when I log in\" failed: "+err.Error())
				} else if on {
					login.Check()
				} else {
					login.Uncheck()
				}
			case <-quit.ClickedCh:
				a.disconnect()
				systray.Quit()
				return
			case <-a.ctx.Done():
				systray.Quit()
				return
			}
		}
	}()

	go func() {
		d, err := drive.Load()
		switch {
		case errors.Is(err, drive.ErrNotSet):
			// First run: start at login by default, so the drive is there after a restart.
			if err := setAutostart(true); err == nil {
				login.Check()
			}
			a.changeDrive()
		case err != nil:
			dialog.Info(a.ctx, title, err.Error())
		default:
			a.mu.Lock()
			a.d = d
			a.mu.Unlock()
			a.connect()
		}
	}()
}

func (a *app) exit() { a.disconnect() }

// setStatus updates the menu and the icon.
func (a *app) setStatus(msg string) {
	a.mu.Lock()
	on := a.m != nil
	a.mu.Unlock()
	if msg == "" {
		msg = "Not connected"
		if on {
			msg = "Connected: " + a.label()
		}
	}
	a.status.SetTitle(msg)
	systray.SetTooltip(title + ": " + msg)
	systray.SetIcon(trayIcon(on))
	if on {
		a.toggle.SetTitle("Disconnect")
		a.open.Enable()
	} else {
		a.toggle.SetTitle("Connect")
		a.open.Disable()
	}
}

// label is how the drive is named in the menu, e.g. T: (\\hpc\home).
func (a *app) label() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.m == nil {
		return a.d.UNC()
	}
	if runtime.GOOS == "windows" {
		return a.m.Point + " (" + a.d.UNC() + ")"
	}
	return a.m.Point
}

func (a *app) toggleDrive() {
	a.mu.Lock()
	on := a.m != nil
	a.mu.Unlock()
	if on {
		a.disconnect()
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

// connect signs in (if needed) and shows the drive.
func (a *app) connect() {
	if !a.begin() {
		return
	}
	defer a.end()
	a.mu.Lock()
	d, on := a.d, a.m != nil
	a.mu.Unlock()
	if on || d.Alias == "" {
		return
	}
	if err := a.ensureWinFsp(); err != nil {
		a.fail(err)
		return
	}
	a.setStatus("Signing in to " + d.Host + "…")
	if err := a.login(d.Alias); err != nil {
		a.fail(err)
		return
	}
	exe, err := os.Executable()
	if err != nil {
		a.fail(err)
		return
	}
	a.setStatus("Connecting the drive…")
	m, err := drive.Mount(a.ctx, d, []string{exe, "ssh-exec", d.Alias})
	if err != nil {
		a.fail(err)
		return
	}
	a.mu.Lock()
	a.m = m
	a.mu.Unlock()
	a.setStatus("")
	go func() {
		err := <-m.Errors()
		a.mu.Lock()
		gone := a.m == m
		if gone {
			a.m = nil
		}
		a.mu.Unlock()
		if gone {
			a.setStatus("")
			if err != nil {
				a.fail(fmt.Errorf("the drive stopped: %w", err))
			}
		}
	}()
}

// login makes the helper hold a login for alias, asking with dialogs.
func (a *app) login(alias string) error {
	cl, err := sshx.Connect(a.ctx, alias, prompter{a}, sshx.ConnectOptions{})
	if err != nil {
		return fmt.Errorf("signing in: %w", err)
	}
	return cl.Close()
}

func (a *app) fail(err error) {
	a.setStatus("")
	if errors.Is(err, dialog.ErrCanceled) || errors.Is(err, context.Canceled) {
		return
	}
	dialog.Info(a.ctx, title, err.Error())
}

// disconnect removes the drive. Files saved just before are uploaded first.
func (a *app) disconnect() {
	a.mu.Lock()
	m := a.m
	a.m = nil
	a.mu.Unlock()
	if m == nil {
		return
	}
	a.setStatus("Disconnecting…")
	if err := m.Unmount(); err != nil {
		dialog.Info(a.ctx, title, "Disconnecting the drive failed: "+err.Error())
	}
	a.setStatus("")
}

// watch signs in again when the login was lost (sleep, network change)
// while the drive is connected. Logins with keys need no questions.
func (a *app) watch() {
	t := time.NewTicker(30 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-a.ctx.Done():
			return
		case <-t.C:
		}
		a.mu.Lock()
		on, alias := a.m != nil, a.d.Alias
		a.mu.Unlock()
		if !on {
			continue
		}
		cl, err := sshx.ConnectCached(a.ctx, alias, sshx.ConnectOptions{})
		if err == nil {
			cl.Close()
			continue
		}
		if !a.begin() {
			continue
		}
		a.setStatus("Signing in again…")
		err = a.login(alias)
		a.end()
		if err != nil {
			// One try only: retrying every 30 s would show a dialog every 30 s.
			a.disconnect()
			dialog.Info(a.ctx, title, "The connection to the server was lost and signing in again did not work. Choose Connect to try again.")
			continue
		}
		a.setStatus("")
	}
}

// ensureWinFsp offers to install WinFsp on Windows when it is missing.
func (a *app) ensureWinFsp() error {
	if winfsp.Installed() {
		return nil
	}
	if !dialog.Confirm(a.ctx, title, "DriveThru needs WinFsp (free, from winfsp.dev) to show a drive in Windows. It is not installed.\n\n"+
		"Installing it needs administrator rights: Windows will ask for permission, maybe for an administrator password.\n\nDownload and install WinFsp now?") {
		return errors.New("DriveThru cannot show the drive without WinFsp. Install it from https://winfsp.dev and choose Connect again.")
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

// changeDrive asks for the drive settings, saves them and connects.
func (a *app) changeDrive() {
	a.mu.Lock()
	d := a.d
	a.mu.Unlock()
	nd, err := askDrive(a.ctx, d)
	if err != nil {
		if !errors.Is(err, dialog.ErrCanceled) {
			dialog.Info(a.ctx, title, err.Error())
		}
		return
	}
	a.mu.Lock()
	busy := a.busy
	a.mu.Unlock()
	if busy {
		dialog.Info(a.ctx, title, "DriveThru is still connecting. Wait until it is finished, then choose Change drive… again.")
		return
	}
	a.disconnect()
	a.mu.Lock()
	a.d = nd
	a.mu.Unlock()
	a.connect()
}

// askDrive asks for each setting in turn, with the current value prefilled.
func askDrive(ctx context.Context, d drive.Drive) (drive.Drive, error) {
	ask := func(prompt, def string) (string, error) { return dialog.Ask(ctx, title+" setup", prompt, def, false) }
	var err error
	if d.Host, err = ask("SSH server name (for example login.example.edu):", d.Host); err != nil {
		return d, err
	}
	if d.User == "" {
		if u, uerr := user.Current(); uerr == nil {
			d.User = u.Username[strings.LastIndex(u.Username, `\`)+1:]
		}
	}
	if d.User, err = ask("Your user name on "+strings.TrimSpace(d.Host)+":", d.User); err != nil {
		return d, err
	}
	if d.Jump, err = ask("Bastion (jump) host, if you must go through one first.\nLeave empty if not (for example me@bastion.example.edu):", d.Jump); err != nil {
		return d, err
	}
	svc := d.Service
	if svc == "" {
		h, _, _ := strings.Cut(strings.TrimSpace(d.Host), ".")
		svc = h
	}
	if d.Service, err = ask(`Service name. The drive shows as \\service\folder (default: the server name):`, svc); err != nil {
		return d, err
	}
	if d.Root, err = ask("Folder on the server. Leave empty for your home folder (for example /projects/mylab):", d.Root); err != nil {
		return d, err
	}
	if runtime.GOOS == "windows" {
		l := d.Letter
		if l == "" {
			l = "T"
		}
		if d.Letter, err = ask("Drive letter:", l); err != nil {
			return d, err
		}
	}
	if err := d.Clean(); err != nil {
		return d, err
	}
	p, err := sshconfig.DefaultPaths()
	if err != nil {
		return d, err
	}
	if d, err = drive.SetupSSH(p, d); err != nil {
		return d, err
	}
	return d, drive.Save(d)
}

// openDrive shows the drive in Explorer, Finder or the file manager.
func (a *app) openDrive() {
	a.mu.Lock()
	m := a.m
	a.mu.Unlock()
	if m == nil {
		return
	}
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = exec.Command("explorer.exe", m.Point+`\`)
	case "darwin":
		cmd = exec.Command("open", m.Point)
	default:
		cmd = exec.Command("xdg-open", m.Point)
	}
	cmd.Start()
}

// prompter answers sign-in questions with dialogs.
type prompter struct{ a *app }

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
	prompt := q.Prompt
	if q.Kind == sshx.AskUsername && prompt == "" {
		prompt = "User name:"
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
