// Command drivethru shows folders on SSH servers as one drive, with a folder
// per service: T: on Windows, /Volumes/drivethru on macOS, ~/drivethru on
// Linux.
//
//	drivethru              install to ~/.local/bin if needed, then run in the tray
//	drivethru --unattended --ssh-server h ...  the same without questions (see --help)
//	drivethru ssh-helper   hold the SSH logins (started on demand)
//	drivethru ssh-exec     relay one SFTP session through the helper (rclone runs it)
//	drivethru restore PATH show the earlier versions of PATH (File Explorer runs it)
//	drivethru version
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"time"

	"github.com/dirkpetersen/drivethru/internal/dialog"
	"github.com/dirkpetersen/drivethru/internal/icon"
	"github.com/dirkpetersen/drivethru/internal/install"
	"github.com/dirkpetersen/drivethru/internal/sshconfig"
	"github.com/dirkpetersen/drivethru/internal/sshx"
)

// version is set at build time with -ldflags "-X main.version=...".
var version = "dev"

const title = "DriveThru"

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	os.Exit(run(ctx, os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}

func run(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if len(args) == 0 || strings.HasPrefix(args[0], "-") && args[0] != "--version" {
		o, err := parseSetup(args, stderr)
		switch {
		case errors.Is(err, flag.ErrHelp):
			return 0
		case err != nil:
			report(stderr, err)
			return 2
		case o.unattended:
			return runUnattended(ctx, o, stderr)
		}
		return runTray(ctx, o)
	}
	switch args[0] {
	case "version", "--version":
		fmt.Fprintf(stdout, "drivethru %s\n", versionText())
		return 0
	case "restore":
		if len(args) != 2 {
			fmt.Fprintln(stderr, "usage: drivethru restore PATH")
			return 2
		}
		return runRestore(ctx, args[1])
	case "ssh-helper":
		if len(args) > 1 && args[1] == sshx.TiedArg {
			ctx = sshx.UntilEOF(ctx, stdin)
			context.AfterFunc(ctx, func() { // a dead connection must not keep it
				time.Sleep(3 * time.Second)
				os.Exit(0)
			})
		}
		return runHelper(ctx, stderr)
	case "ssh-exec":
		if len(args) < 2 {
			fmt.Fprintln(stderr, "drivethru ssh-exec: missing host name")
			return 2
		}
		code, err := sshx.Exec(ctx, args[1], args[2:], stdin, stdout, stderr, sshx.ExecOptions{})
		if err != nil {
			fmt.Fprintf(stderr, "drivethru ssh-exec: %v\n", err)
			return 255
		}
		return code
	}
	fmt.Fprintf(stderr, "drivethru: unknown command %q\n", args[0])
	return 2
}

// runHelper holds the SSH logins for every DriveThru process of this user.
func runHelper(ctx context.Context, stderr io.Writer) int {
	sock, err := sshx.SocketPath()
	if err != nil {
		fmt.Fprintf(stderr, "drivethru: %v\n", err)
		return 1
	}
	paths, err := sshconfig.DefaultPaths()
	if err != nil {
		fmt.Fprintf(stderr, "drivethru: %v\n", err)
		return 1
	}
	err = sshx.Serve(ctx, sshx.HelperOptions{SocketPath: sock, Paths: paths})
	if err != nil && ctx.Err() == nil && !strings.Contains(err.Error(), "already running") {
		fmt.Fprintf(stderr, "drivethru: ssh helper stopped: %v\n", err)
		return 1
	}
	return 0
}

// selfInstall copies the running file to ~/.local/bin. When this copy is
// not the installed one, it starts the installed one and reports true:
// the caller then exits. args are passed on.
func selfInstall(ctx context.Context, args []string) bool {
	exe, err := os.Executable()
	if err != nil {
		return false
	}
	r, err := install.Self(exe, true, icon.PNG(256, icon.Blue))
	if err != nil {
		dialog.Info(ctx, title, "DriveThru could not install itself in your .local/bin folder, so it runs from here.\n\n"+err.Error())
		return false
	}
	if r.Exe == "" {
		return false // already the installed copy, or a system install
	}
	// Compare the files, not the path text: Windows paths can differ in case.
	if a, err := os.Stat(exe); err == nil {
		if b, err := os.Stat(r.Exe); err == nil && os.SameFile(a, b) {
			return false
		}
	}
	if n := r.Notice(); n != "" {
		dialog.Info(ctx, title, n+"\n\nDriveThru now starts from there. Look for its icon in the "+trayWord()+".")
	}
	cmd := exec.Command(r.Exe, args...)
	detach(cmd)
	if err := cmd.Start(); err != nil {
		dialog.Info(ctx, title, "DriveThru could not start "+r.Exe+": "+err.Error())
		return false
	}
	return true
}

// stateDir is DriveThru's folder for the lock and the log.
func stateDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".local", "state", "drivethru"), nil
}

// lockTray makes sure only one tray runs per user.
func lockTray() (func(), error) {
	d, err := stateDir()
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(d, 0o700); err != nil {
		return nil, err
	}
	unlock, err := sshx.LockFile(filepath.Join(d, "tray.lock"))
	if errors.Is(err, sshx.ErrLockBusy) {
		return nil, errAlreadyRunning
	}
	return unlock, err
}

var errAlreadyRunning = errors.New("DriveThru is already running. Look for its icon in the " + trayWord() + ".")
