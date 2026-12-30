package main

import (
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/dirkpetersen/drivethru/internal/account"
	"github.com/dirkpetersen/drivethru/internal/drive"
	"github.com/dirkpetersen/drivethru/internal/managed"
	"github.com/dirkpetersen/drivethru/internal/sshconfig"
)

// setOrgAccount says whether the account of this computer is the organization's.
func setOrgAccount(t *testing.T, is bool) {
	old := orgAccount
	t.Cleanup(func() { orgAccount = old })
	orgAccount = func() bool { return is }
}

// TestUserName: the Enterprise edition takes the name of the account on this
// computer, or, when that is a local one, one name that was typed or given.
func TestUserName(t *testing.T) {
	if !managed.Enterprise {
		t.Skip("standard edition")
	}
	home := t.TempDir()
	for _, k := range []string{"HOME", "USERPROFILE", "APPDATA", "XDG_CONFIG_HOME"} {
		t.Setenv(k, home)
	}
	p, err := sshconfig.DefaultPaths()
	if err != nil {
		t.Fatal(err)
	}
	var d drive.Drive
	add := func(args ...string) {
		t.Helper()
		o, err := parseSetup(args, io.Discard)
		if err == nil {
			err = o.apply(&d, p)
		}
		if err == nil {
			d, err = enforceAccount(d)
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	check := func(what, account, user string) {
		t.Helper()
		if d.Account != account {
			t.Errorf("%s: saved name %q, want %q", what, d.Account, account)
		}
		jump := "gate.example.edu"
		if user != "" {
			jump = user + "@" + jump
		}
		for _, s := range d.Services {
			h, _, err := sshconfig.Lookup(p, s.Alias)
			if s.User != user || s.Jump != jump || h.User != user || err != nil {
				t.Errorf("%s: %+v, ssh user %q, %v; want %q", what, s, h.User, err, user)
			}
		}
	}
	setOrgAccount(t, false)
	add("--ssh-server", "a.example.edu", "--bastion-host", "root@gate.example.edu")
	check("nothing given", "", "")
	add("--ssh-server", "b.example.edu", "--bastion-host", "gate.example.edu", "--username", `CORP\jdoe`)
	check("given", "jdoe", "jdoe")
	add("--ssh-server", "c.example.edu", "--bastion-host", "gate.example.edu")
	check("kept", "jdoe", "jdoe")
	if err := put(&d, "a", drive.Service{Name: "a", Host: "a.example.edu", User: "jane", Jump: "jane@gate.example.edu"}); err != nil {
		t.Fatal(err)
	}
	check("changed in one service", "jane", "jane")
	setOrgAccount(t, true)
	add("--ssh-server", "d.example.edu", "--bastion-host", "gate.example.edu", "--username", "other")
	check("account of the organization", "jane", account.Name())
}

func TestParseSetup(t *testing.T) {
	setOrgAccount(t, true)
	o, err := parseSetup([]string{"--unattended", "--ssh-server", "h.example.edu", "--username=other", "--bastion-host", "root@gate",
		"--service-name", "lab", "--folder", "/projects/lab", "--drive-letter", "r:"}, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	want := drive.Service{Name: "lab", Host: "h.example.edu", User: "other", Jump: "root@gate", Root: "/projects/lab"}
	if managed.Enterprise {
		want.User, want.Jump = account.Name(), account.Name()+"@gate"
	}
	if !o.unattended || o.letter != "R" || o.service != want {
		t.Errorf("%+v, want %+v", o, want)
	}
	if o, err := parseSetup([]string{"--ssh-server", "h.example.edu"}, io.Discard); err != nil || o.service.Name != "h" || o.service.User != account.Name() {
		t.Errorf("defaults: %+v %v", o, err)
	}
	for _, bad := range [][]string{{"--username", "x"}, {"--nope"}, {"extra"}, {"--ssh-server", "a b"}, {"--drive-letter", "C"}, {"--vfs-cache-max-size", "10"}, {"--vfs-cache-max-age", "soon"}, {"--cache-dir", "cache"}} {
		if _, err := parseSetup(bad, io.Discard); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}

func TestApplySetup(t *testing.T) {
	p := sshconfig.Paths{SSHDir: t.TempDir()}
	var d drive.Drive
	add := func(args ...string) {
		t.Helper()
		o, err := parseSetup(args, io.Discard)
		if err == nil {
			err = o.apply(&d, p)
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	add("--ssh-server", "a.example.edu")
	if runtime.GOOS == "windows" && d.Letter == "" {
		t.Error("no drive letter chosen")
	}
	add("--ssh-server", "b.example.edu", "--drive-letter", "Q")
	add("--ssh-server", "c.example.edu", "--service-name", "A") // replaces a
	add("--drive-letter", "P")
	if len(d.Services) != 2 || d.Services[0].Host != "c.example.edu" || d.Services[1].Name != "b" || d.Letter != "P" {
		t.Errorf("%+v", d)
	}
}

func TestNoMacFUSE(t *testing.T) {
	for _, c := range []struct {
		args       []string
		given      string
		before, on string // the setting before, and after apply on a Mac
	}{
		{[]string{"--unattended"}, "", "", drive.MacFUSE},
		{[]string{"--unattended"}, "", drive.MacNFS, drive.MacNFS}, // keeps the choice
		{[]string{"--unattended", "--no-mac-fuse"}, drive.MacNFS, "", drive.MacNFS},
		{[]string{"--unattended", "--no-mac-fuse"}, drive.MacNFS, drive.MacFUSE, drive.MacNFS},
		{[]string{"--unattended", "--no-mac-fuse=false"}, drive.MacFUSE, drive.MacNFS, drive.MacFUSE},
		{nil, "", "", ""}, // the user is asked
		{[]string{"--no-mac-fuse"}, drive.MacNFS, "", drive.MacNFS},
	} {
		o, err := parseSetup(c.args, io.Discard)
		if err != nil || o.macMount != c.given {
			t.Errorf("%q: %q, %v; want %q", c.args, o.macMount, err, c.given)
		}
		d := drive.Drive{MacMount: c.before}
		if err := o.apply(&d, sshconfig.Paths{SSHDir: t.TempDir()}); err != nil {
			t.Fatal(err)
		}
		want := c.before
		if runtime.GOOS == "darwin" {
			want = c.on
		}
		if d.MacMount != want {
			t.Errorf("%q after %q: %q, want %q", c.args, c.before, d.MacMount, want)
		}
	}
}

func TestCacheDirOption(t *testing.T) {
	for _, k := range []string{"LocalAppData", "XDG_CACHE_HOME", "HOME"} {
		t.Setenv(k, t.TempDir()) // not the user's own cache
	}
	dir := filepath.Join(t.TempDir(), "cache")
	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	d := drive.Drive{Letter: "Q"}
	for _, c := range []struct{ arg, want, note string }{
		{dir, dir, "The cache is now in " + dir + "."},
		{"", dir, ""}, // not given: it stays
		{"auto", "", "The cache is now in "},
		{filepath.Join(file, "x"), "", "The cache folder"},
	} {
		o := setup{cacheDir: c.arg}
		if note := o.moveCache(&d); d.CacheDir != c.want || !strings.HasPrefix(note, c.note) || c.note == "" && note != "" {
			t.Errorf("%q: %q, %q", c.arg, d.CacheDir, note)
		}
	}
	if o, err := parseSetup([]string{"--unattended", "--cache-dir", dir + "/"}, io.Discard); err != nil || o.cacheDir != dir {
		t.Errorf("%q, %v", o.cacheDir, err)
	}
}

func TestCacheOptions(t *testing.T) {
	d := drive.Drive{}
	for _, c := range []struct {
		args []string
		want drive.CacheLimits
	}{
		{[]string{"--unattended", "--vfs-cache-max-size", "20G", "--vfs-cache-max-age", "7d", "--vfs-cache-min-free-space", "5G"}, drive.CacheLimits{MaxSize: "20G", MaxAge: "7d", MinFree: "5G"}},
		{[]string{"--unattended"}, drive.CacheLimits{MaxSize: "20G", MaxAge: "7d", MinFree: "5G"}},
		{[]string{"--unattended", "--vfs-cache-max-size", "auto"}, drive.CacheLimits{MaxAge: "7d", MinFree: "5G"}},
	} {
		o, err := parseSetup(c.args, io.Discard)
		if err != nil {
			t.Fatal(err)
		}
		if err := o.apply(&d, sshconfig.Paths{SSHDir: t.TempDir()}); err != nil {
			t.Fatal(err)
		}
		if d.Cache != c.want {
			t.Errorf("%q: %+v", c.args, d.Cache)
		}
	}
}
