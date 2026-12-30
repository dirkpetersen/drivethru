package main

import (
	"errors"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/dirkpetersen/drivethru/internal/dialog"
	"github.com/dirkpetersen/drivethru/internal/drive"
	"github.com/dirkpetersen/drivethru/internal/sshx"
)

func TestRetry(t *testing.T) {
	now := time.Now()
	var r retry
	if !r.due(now) {
		t.Error("the first try is not due")
	}
	for _, want := range []time.Duration{10, 20, 40, 60, 60} {
		r.failed(now, sshx.ErrUnreachable)
		if got := r.next.Sub(now); got != want*time.Second {
			t.Errorf("waits %v, want %d s", got, want)
		}
	}
	if r.due(now.Add(59*time.Second)) || !r.due(now.Add(time.Minute)) {
		t.Error("due at the wrong time")
	}
	if r.gaveUp = true; r.due(now.Add(time.Hour)) {
		t.Error("tries again after the server refused")
	}
}

// TestRetryHungUp: a server that closes the connection may be blocking the
// user, so DriveThru waits longer, also after sleep, and stops after a few tries.
func TestRetryHungUp(t *testing.T) {
	now := time.Now()
	r := &retry{}
	for _, want := range []time.Duration{1, 5, 15} {
		r.failed(now, sshx.ErrHungUp)
		if got := r.next.Sub(now); got != want*time.Minute || r.gaveUp {
			t.Errorf("waits %v, want %d min; gave up: %v", got, want, r.gaveUp)
		}
	}
	a := &app{lost: map[string]*retry{"h": r}}
	if a.retryNow(now.Add(time.Minute), true) {
		t.Error("sleep shortens the pause")
	}
	if r.failed(now, sshx.ErrHungUp); !r.gaveUp {
		t.Error("never stops")
	}
	if r = (&retry{}); true {
		r.failed(now, sshx.ErrAuthDenied)
	}
	if !r.gaveUp {
		t.Error("tries again after a refused sign-in")
	}
}

// TestPasswords: a password is reused only after a server accepted it, only
// for that server, and never again after it was refused.
func TestPasswords(t *testing.T) {
	var p passwords
	asked := 0
	get := func(a *attempt, host, typed string) string {
		t.Helper()
		pw, err := a.password(host, func() (string, error) { asked++; return typed, nil })
		if err != nil {
			t.Fatal(err)
		}
		return pw
	}
	a := p.attempt("hpc")
	get(a, "bastion", "wrong")
	a.done(sshx.ErrPasswordRejected)
	if a = p.attempt("hpc"); get(a, "bastion", "pw") != "pw" || asked != 2 {
		t.Error("kept a password that was refused")
	}
	a.done(nil)
	if a = p.attempt("hpc"); get(a, "bastion", "?") != "pw" || asked != 2 {
		t.Error("asked again")
	}
	if get(a, "login", "other") != "other" || get(p.attempt("lab"), "bastion", "x") != "x" || asked != 4 {
		t.Error("used the password for another server")
	}
	a.done(errors.New("network"))
	if a = p.attempt("hpc"); get(a, "bastion", "?") != "pw" {
		t.Error("forgot the password because of the network")
	}
	if get(a, "bastion", "new") != "new" { // asked twice in one sign-in
		t.Error("gave a refused password twice")
	}
	a.done(nil)
	a = p.attempt("hpc")
	if get(a, "bastion", "?") != "new" {
		t.Error("did not keep the new password")
	}
	a.done(sshx.ErrPasswordRejected)
	if get(p.attempt("hpc"), "bastion", "asked") != "asked" {
		t.Error("kept a password after it was refused")
	}
	if _, err := p.attempt("x").password("h", func() (string, error) { return "", dialog.ErrCanceled }); !canceled(err) {
		t.Error(err)
	}
}

func TestLostText(t *testing.T) {
	a := &app{}
	if a.lostText() != "" {
		t.Error("text without a drive")
	}
	a.offline = &retry{}
	if s := a.lostText(); !strings.Contains(s, "trying again") {
		t.Error(s)
	}
	a.m = &drive.Mounted{Services: []drive.Service{{Name: "hpc", Alias: "h"}, {Name: "lab", Alias: "l"}}}
	for want, lost := range map[string]map[string]*retry{
		"":                                   {},
		"No connection to hpc, trying again": {"h": {}},
		"No connection to hpc, lab":          {"h": {gaveUp: true}, "l": {gaveUp: true}},
		"No connection to lab, trying again": {"h": {gaveUp: true}, "l": {}},
	} {
		a.lost = lost
		if got := a.lostText(); got != want {
			t.Errorf("%q, want %q", got, want)
		}
	}
	a.lost = map[string]*retry{"h": {gaveUp: true}}
	if s := a.lostText(); s != "" { // the label shows the others
		t.Error(s)
	}
}

func TestRestoreNames(t *testing.T) {
	v := drive.Version{Time: time.Date(2026, 12, 27, 14, 3, 0, 0, time.Local), Size: 12600, Snapshot: "_daily\n1"}
	for name, want := range map[string]string{
		"a.docx": "a (2026-12-27 14.03).docx", "Makefile": "Makefile (2026-12-27 14.03)", ".bashrc": ".bashrc (2026-12-27 14.03)",
	} {
		if got := copyName(name, v); got != want {
			t.Errorf("%q, want %q", got, want)
		}
	}
	if got := versionLine(v); got != "Changed 2026-12-27 14:03, 12.3 KiB   (snapshot _daily?1)" {
		t.Error(got)
	}
	if got := entryText(drive.HistoryEntry{Name: "a.txt", Deleted: true, Versions: make([]drive.Version, 2)}); got != "a.txt   (deleted)   2 earlier versions" {
		t.Error(got)
	}
	if got := localName(`../a:b?.txt. `); got != ".._a_b_.txt" {
		t.Error(got)
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if got := filepath.Base(freeName(dir, "a.txt")); got != "a (2).txt" {
		t.Error(got)
	}
}

func TestFirstTime(t *testing.T) {
	f := filepath.Join(t.TempDir(), "told")
	if !firstTime(f, "v1.2.0") || firstTime(f, "v1.2.0") || !firstTime(f, "v1.3.0") {
		t.Error("must be true once per version")
	}
	if firstTime(filepath.Join(f, "no", "folder"), "v1.2.0") {
		t.Error("true although it cannot be noted")
	}
}

func TestReportParts(t *testing.T) {
	f := filepath.Join(t.TempDir(), "log")
	if err := os.WriteFile(f, []byte("first line\nsecond\nthird\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := tail(f, 8); got != "third\n" {
		t.Errorf("%q", got)
	}
	if got := tail(f, 1000); !strings.HasPrefix(got, "first") {
		t.Errorf("%q", got)
	}
	if got := systemText(t.Context()); got == "" || strings.Contains(got, "exit status") {
		t.Errorf("%q", got)
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		if c, err := l.Accept(); err == nil {
			c.Write([]byte("SSH-2.0-Test\r\n"))
			c.Close()
		}
	}()
	addr := l.Addr().String()
	if got := testServer(t.Context(), addr); !strings.Contains(got, "answers in") || !strings.HasSuffix(got, "SSH-2.0-Test") {
		t.Error(got)
	}
	l.Close()
	if got := testServer(t.Context(), addr); !strings.HasPrefix(got, "no connection to ") {
		t.Error(got)
	}
}
