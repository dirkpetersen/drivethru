package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/dirkpetersen/drivethru/internal/account"
	"github.com/dirkpetersen/drivethru/internal/autostart"
	"github.com/dirkpetersen/drivethru/internal/awsconf"
	"github.com/dirkpetersen/drivethru/internal/drive"
	"github.com/dirkpetersen/drivethru/internal/icon"
	"github.com/dirkpetersen/drivethru/internal/install"
	"github.com/dirkpetersen/drivethru/internal/managed"
	"github.com/dirkpetersen/drivethru/internal/sshconfig"
	"github.com/dirkpetersen/drivethru/internal/winfsp"
)

// setup holds the command line options for a service.
type setup struct {
	args        []string // as given, for the installed copy
	unattended  bool
	service     drive.Service
	letter      string
	macMount    string // drive.MacNFS, drive.MacFUSE or "" when not given
	cache       drive.CacheLimits
	cacheDir    string  // "" when not given
	s3Endpoint  *string // nil when not given
	s3Allow     *[]string
	uploadLimit *int64 // bytes per second; nil when not given
}

// parseSetup reads the options. Without --unattended they are the values the
// add-service questions start with.
func parseSetup(args []string, stderr io.Writer) (setup, error) {
	o := setup{args: args}
	fs := flag.NewFlagSet("drivethru", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.BoolVar(&o.unattended, "unattended", false, "install and set up without any question")
	fs.StringVar(&o.service.Host, "ssh-server", "", "SSH server `name`")
	userHelp := "user `name` on the server (default: the signed-in user)"
	if managed.Enterprise {
		userHelp = "user `name` on every server. Ignored where the account on this computer is the organization's: Windows, Macs with Platform SSO, Linux domain accounts"
	}
	fs.StringVar(&o.service.User, "username", "", userHelp)
	fs.StringVar(&o.service.Jump, "bastion-host", "", "jump `host` in front of the server")
	fs.StringVar(&o.service.Name, "service-name", "", "folder `name` on the drive (default: the first part of the server name)")
	fs.StringVar(&o.service.Root, "folder", "", "`folder` on the server (default: the home folder)")
	fs.StringVar(&o.letter, "drive-letter", "", "Windows drive `letter` (default: the first free one counting down from T)")
	fs.StringVar(&o.cache.MaxSize, "vfs-cache-max-size", "", "largest `size` of the cache on this computer, for example 20G (default: auto, half of the free disk space)")
	fs.StringVar(&o.cache.MaxAge, "vfs-cache-max-age", "", "`time` after which files not used are removed from the cache, for example 12h or 7d (default: 24h)")
	fs.StringVar(&o.cache.MinFree, "vfs-cache-min-free-space", "", "free disk space the cache leaves, a `size` such as 5G (default: 2G)")
	fs.StringVar(&o.cacheDir, "cache-dir", "", "`folder` on this computer for the cache, or auto for the normal one")
	fs.Func("upload-limit", "fastest upload `speed` in MiB per second, for example 2 or 0.5, or off for no limit (default: no limit)", func(v string) error {
		n, err := drive.ParseSpeed(v)
		o.uploadLimit = &n
		return err
	})
	noMacFUSE := fs.Bool("no-mac-fuse", false, "on a Mac, do not use macFUSE when it is installed")
	if drive.HasS3 {
		fs.Func("s3-endpoint", "`address` of your organization's S3 service, offered when a user sets up S3 keys", func(v string) (err error) {
			if v != "" { // empty takes it away
				v, err = awsconf.CleanEndpoint(v)
			}
			o.s3Endpoint = &v
			return err
		})
		fs.Func("s3-allow", "the only S3 `servers` to use, for example s3.example.edu,aws (default: any)", func(v string) error {
			l, err := drive.CleanS3Allow(v)
			o.s3Allow = &l
			return err
		})
	}
	if err := fs.Parse(args); err != nil {
		return o, err
	}
	fs.Visit(func(f *flag.Flag) {
		if f.Name == "no-mac-fuse" {
			o.macMount = drive.MacFUSE
			if *noMacFUSE {
				o.macMount = drive.MacNFS
			}
		}
	})
	if fs.NArg() > 0 {
		return o, fmt.Errorf("unexpected argument %q", fs.Arg(0))
	}
	if err := o.cache.Clean(); err != nil {
		return o, err
	}
	var err error
	if o.cacheDir, err = drive.CleanCacheDir(o.cacheDir); err != nil {
		return o, err
	}
	if o.letter, err = drive.CleanLetter(o.letter); err != nil {
		return o, err
	}
	if o.service.Host == "" {
		if o.service != (drive.Service{}) {
			return o, errors.New("--ssh-server is missing")
		}
		return o, nil
	}
	o.service.User = strings.TrimSpace(o.service.User)
	if managed.Enterprise {
		o.service.UseAccount(signInName(account.Clean(o.service.User)))
	} else if o.service.User == "" {
		o.service.User = account.Name()
	}
	return o, o.service.Clean()
}

// orgAccount reports whether the name of the account on this computer is the
// one the user has at the organization. A variable for the tests.
var orgAccount = sync.OnceValue(func() bool { return managed.OrgAccount(context.Background()) })

// signInName is the user name on every server in the Enterprise edition: the
// name of the account on this computer when that is the organization's, else
// typed, which the user or --username gave. "" means the user must be asked.
func signInName(typed string) string {
	if orgAccount() {
		if n := account.Name(); n != "" {
			return n
		}
	}
	return typed
}

// useAccount makes the Enterprise edition use one user name everywhere.
func useAccount(s *drive.Service, typed string) error {
	if !managed.Enterprise {
		return nil
	}
	n := signInName(account.Clean(typed))
	if n == "" {
		return errors.New("your user name is missing")
	}
	s.UseAccount(n)
	return nil
}

// options puts the options that are not about a service into d.
func (o setup) options(d *drive.Drive) {
	if runtime.GOOS == "darwin" && o.macMount != "" {
		d.MacMount = o.macMount
	}
	d.Cache.Update(o.cache)
	if o.uploadLimit != nil {
		d.UploadLimit = *o.uploadLimit
	}
	if o.s3Endpoint != nil {
		d.S3Endpoint = *o.s3Endpoint
	}
	if o.s3Allow != nil {
		d.S3Allow = *o.s3Allow
	}
}

// moveCache changes the cache folder in d when --cache-dir asks for it, and
// returns what to tell the user, also when it did not work.
func (o setup) moveCache(d *drive.Drive) string {
	note, err := d.MoveCache(o.cacheDir)
	if err != nil {
		note = err.Error()
		return strings.ToUpper(note[:1]) + note[1:] + "."
	}
	return note
}

// apply puts all options into d.
func (o setup) apply(d *drive.Drive, p sshconfig.Paths) error {
	if o.letter != "" {
		d.Letter = o.letter
	} else if d.Letter == "" {
		d.Letter = drive.FreeLetter()
	}
	o.options(d)
	if runtime.GOOS == "darwin" && o.unattended && d.MacMount == "" { // never ask
		d.MacMount = drive.MacFUSE
	}
	if o.service.Host == "" {
		return nil
	}
	if managed.Enterprise {
		if !orgAccount() && o.service.User != "" {
			d.Account = o.service.User
		}
		o.service.UseAccount(signInName(d.Account))
	}
	old := ""
	for _, s := range d.Services { // the same name again: replace it
		if strings.EqualFold(s.Name, o.service.Name) {
			old = s.Name
			if !s.S3() && s.Host == o.service.Host {
				o.service.Alias = s.Alias
			}
		}
	}
	s, err := drive.SetupSSH(p, o.service, d.Others(old))
	if err != nil {
		return err
	}
	return d.Put(old, s)
}

// runUnattended installs DriveThru, saves the settings and starts the tray,
// without any dialog. A tray that is already running reads the new settings
// by itself. Signing in to the server can still ask the user something.
func runUnattended(ctx context.Context, o setup, stderr io.Writer) int {
	err := func() error {
		if err := managed.Check(ctx); err != nil {
			return err
		}
		d, err := drive.Load()
		if err != nil && !errors.Is(err, drive.ErrNotSet) {
			return err
		}
		first := errors.Is(err, drive.ErrNotSet)
		if first && o.service.Host == "" {
			return errors.New("--ssh-server is missing")
		}
		if err := winFspQuiet(ctx); err != nil { // before anything is installed
			return err
		}
		note, err := d.MoveCache(o.cacheDir)
		if err != nil {
			return err
		}
		exe, err := os.Executable()
		if err != nil {
			return err
		}
		r, err := install.Self(exe, true, icon.PNG(256, icon.Blue))
		if err != nil {
			return fmt.Errorf("installing: %w", err)
		}
		if r.Exe != "" {
			exe = r.Exe
		}
		p, err := sshconfig.DefaultPaths()
		if err != nil {
			return err
		}
		if err := o.apply(&d, p); err != nil {
			return err
		}
		if err := drive.Save(d); err != nil {
			return err
		}
		if note != "" {
			logSetup(stderr, "NOTICE: ", note)
		}
		if first {
			if err := autostart.Set(true, exe); err != nil {
				return fmt.Errorf("turning on start at login: %w", err)
			}
		}
		unlock, err := lockTray()
		if errors.Is(err, errAlreadyRunning) {
			return nil
		}
		if err != nil {
			return err
		}
		unlock()
		// No tray runs, so these are leftovers: without this the tray would ask.
		killPrevious(ctx, previous(ctx))
		cmd := exec.Command(exe)
		if winfsp.Elevated() {
			// Explorer does not see drives of a program with administrator
			// rights, so let Explorer start the tray with normal rights.
			cmd = exec.Command("explorer.exe", exe)
		}
		detach(cmd)
		return cmd.Start()
	}()
	if err != nil {
		report(stderr, err)
		return 1
	}
	return 0
}

// winFspQuiet installs WinFsp when it is missing. Without administrator
// rights it fails at once: asking for them would show a prompt.
func winFspQuiet(ctx context.Context) error {
	if winfsp.Installed() {
		return nil
	}
	if !winfsp.Elevated() {
		return errors.New("WinFsp is not installed, and installing it needs administrator rights")
	}
	dir, err := os.MkdirTemp("", "drivethru-winfsp-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	msi, err := winfsp.Download(ctx, dir)
	if err != nil {
		return err
	}
	return winfsp.InstallQuiet(ctx, msi)
}

// report writes err to stderr and to the log: the Windows program has no console.
func report(stderr io.Writer, err error) { logSetup(stderr, "ERROR : ", err.Error()) }

func logSetup(stderr io.Writer, level, text string) {
	fmt.Fprintf(stderr, "drivethru: %s\n", text)
	d, derr := stateDir()
	if derr != nil || os.MkdirAll(d, 0o700) != nil {
		return
	}
	f, ferr := os.OpenFile(filepath.Join(d, "drivethru.log"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if ferr != nil {
		return
	}
	defer f.Close()
	fmt.Fprintf(f, "%s %ssetup: %s\n", time.Now().Format("2006/01/02 15:04:05"), level, strings.ReplaceAll(text, "\n\n", " "))
}
