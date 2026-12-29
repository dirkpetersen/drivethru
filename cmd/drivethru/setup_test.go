package main

import (
	"io"
	"runtime"
	"testing"

	"github.com/dirkpetersen/drivethru/internal/account"
	"github.com/dirkpetersen/drivethru/internal/drive"
	"github.com/dirkpetersen/drivethru/internal/managed"
	"github.com/dirkpetersen/drivethru/internal/sshconfig"
)

func TestParseSetup(t *testing.T) {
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
	for _, bad := range [][]string{{"--username", "x"}, {"--nope"}, {"extra"}, {"--ssh-server", "a b"}, {"--drive-letter", "C"}, {"--vfs-cache-max-size", "10"}, {"--vfs-cache-max-age", "soon"}} {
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
