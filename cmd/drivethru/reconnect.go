package main

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/dirkpetersen/drivethru/internal/dialog"
	"github.com/dirkpetersen/drivethru/internal/drive"
	"github.com/dirkpetersen/drivethru/internal/sshx"
)

// retry says when to try a connection again.
type retry struct {
	tries  int
	next   time.Time
	gaveUp bool // the server refused the sign-in: only the user can try again
	hung   int  // how often the server closed the connection at once
}

// hungPauses are the pauses after the server closed the connection: servers
// block an address that connects too often. After the last one only the user
// can try again.
var hungPauses = []time.Duration{time.Minute, 5 * time.Minute, 15 * time.Minute}

// blockedText explains a sign-in that failed with sshx.ErrHungUp.
const blockedText = "The server closed the connection before the sign-in. It may be blocking your computer for a while, because of too many connections. Wait some time before you try again, or ask the support of the server."

// failed plans the next try after err: after 10, 20, 40 and then every 60
// seconds when the network is the problem, later and only a few times when the
// server closed the connection, and never when it refused the sign-in.
func (r *retry) failed(now time.Time, err error) {
	r.gaveUp = !errors.Is(err, sshx.ErrUnreachable)
	if errors.Is(err, sshx.ErrHungUp) {
		if r.gaveUp = r.hung >= len(hungPauses); !r.gaveUp {
			r.next = now.Add(hungPauses[r.hung])
			r.hung++
		}
		return
	}
	r.next = now.Add(min(10*time.Second<<min(r.tries, 3), time.Minute))
	r.tries++
}

// hungUntil is the end of a pause that sleep does not shorten, or zero.
func (r *retry) hungUntil() time.Time {
	if r.hung > 0 {
		return r.next
	}
	return time.Time{}
}

func (r *retry) due(now time.Time) bool { return !r.gaveUp && !now.Before(r.next) }

// passwords are those that servers accepted, by ssh alias and host. They are
// only in memory, until DriveThru quits, so that it can sign in again after
// sleep or a network change without a question (owner, 2026-12-29).
type passwords struct {
	mu sync.Mutex
	m  map[[2]string]string
}

// attempt is the use of passwords during one sign-in.
type attempt struct {
	store *passwords
	alias string
	typed map[string]string // by host, not known to be right yet
	used  map[string]bool   // hosts that got a remembered password
}

func (p *passwords) attempt(alias string) *attempt {
	return &attempt{store: p, alias: alias, typed: map[string]string{}, used: map[string]bool{}}
}

// password returns the remembered password for host, once, or asks. A
// remembered password never goes to another host or alias.
func (t *attempt) password(host string, ask func() (string, error)) (string, error) {
	key := [2]string{t.alias, host}
	t.store.mu.Lock()
	pw, ok := t.store.m[key]
	if t.used[host] { // it was refused
		delete(t.store.m, key)
		ok = false
	}
	t.store.mu.Unlock()
	if ok {
		t.used[host] = true
		return pw, nil
	}
	pw, err := ask()
	if err == nil {
		t.typed[host] = pw
	}
	return pw, err
}

// done keeps the passwords of a sign-in that worked. When a server refused
// the password it forgets those that were used.
func (t *attempt) done(err error) {
	t.store.mu.Lock()
	defer t.store.mu.Unlock()
	if err == nil {
		if t.store.m == nil {
			t.store.m = map[[2]string]string{}
		}
		for host, pw := range t.typed {
			t.store.m[[2]string{t.alias, host}] = pw
		}
		return
	}
	if errors.Is(err, sshx.ErrAuthDenied) {
		for host := range t.used {
			delete(t.store.m, [2]string{t.alias, host})
		}
	}
}

// login makes the helper hold a login for alias, asking with dialogs. A
// remembered password that is no longer right is asked for again, once.
func (a *app) login(alias string) error {
	for {
		t := a.passwords.attempt(alias)
		cl, err := sshx.Connect(a.ctx, alias, prompter{a, t}, sshx.ConnectOptions{})
		t.done(err)
		if err == nil {
			return cl.Close()
		}
		if len(t.used) == 0 || !errors.Is(err, sshx.ErrPasswordRejected) {
			return fmt.Errorf("signing in: %w", err)
		}
	}
}

// lostText says that a connection is gone, or "". The caller holds mu.
func (a *app) lostText() string {
	if a.m == nil {
		switch {
		case a.offline == nil:
		case a.offline.gaveUp:
			return "No connection to the server"
		default:
			return "No connection to the server, trying again"
		}
		return ""
	}
	var trying, all []string
	for _, s := range a.m.Services {
		if r := a.lost[s.Alias]; r != nil {
			all = append(all, s.Name)
			if !r.gaveUp {
				trying = append(trying, s.Name)
			}
		}
	}
	switch {
	case len(trying) > 0:
		return "No connection to " + strings.Join(trying, ", ") + ", trying again"
	case len(all) > 0 && len(all) == len(a.m.Services):
		return "No connection to " + strings.Join(all, ", ")
	}
	return ""
}

// watch signs in again when a login was lost (sleep, network change) or the
// drive could not connect. It also picks up settings that another DriveThru
// saved (--unattended).
func (a *app) watch() {
	const tick = 5 * time.Second
	t := time.NewTicker(tick)
	defer t.Stop()
	last := time.Now().Round(0) // the clock on the wall also counts sleep
	for n := 1; ; n++ {
		select {
		case <-a.ctx.Done():
			return
		case <-t.C:
		}
		now := time.Now().Round(0)
		woke := now.Sub(last) > 4*tick
		a.checkSettings()
		if a.retryNow(now, woke) || woke || n%6 == 0 {
			a.checkLogins()
		}
		last = time.Now().Round(0)
	}
}

// retryNow connects the drive when that is due, and reports whether a lost
// login is due. After sleep everything is.
func (a *app) retryNow(now time.Time, woke bool) (login bool) {
	a.mu.Lock()
	drive := false
	if r := a.offline; r != nil && a.m == nil {
		if woke && !r.gaveUp {
			*r = retry{hung: r.hung, next: r.hungUntil()}
		}
		drive = r.due(now)
	}
	for _, r := range a.lost {
		if woke && !r.gaveUp {
			*r = retry{hung: r.hung, next: r.hungUntil()}
		}
		login = login || r.due(now)
	}
	a.mu.Unlock()
	if drive {
		a.connectAuto()
	}
	return login
}

// checkLogins signs in again where a login was lost. The drive stays: files
// that are open keep their data, and saved files wait in the cache.
func (a *app) checkLogins() {
	a.mu.Lock()
	m := a.m
	names := map[string][]string{} // services by alias
	if m != nil {
		for _, s := range m.Services {
			if s.S3() {
				continue // no sign-in to lose
			}
			names[s.Alias] = append(names[s.Alias], s.Name)
		}
	}
	a.mu.Unlock()
	for _, alias := range slices.Sorted(maps.Keys(names)) {
		if cl, err := sshx.ConnectCached(a.ctx, alias, sshx.ConnectOptions{}); err == nil {
			cl.Close()
			a.setLost(m, alias, nil)
			continue
		}
		a.mu.Lock()
		r := a.lost[alias]
		a.mu.Unlock()
		if r != nil && !r.due(time.Now()) {
			continue
		}
		if !a.begin() {
			return
		}
		if r == nil {
			a.setStatus("Signing in again…")
		}
		err := a.login(alias)
		a.end()
		if err != nil && !a.setLost(m, alias, err) {
			return // disconnected meanwhile
		}
		if err == nil {
			a.setLost(m, alias, nil)
		}
		a.setStatus("")
		if err == nil || a.ctx.Err() != nil {
			continue
		}
		if errors.Is(err, sshx.ErrUnreachable) {
			a.mu.Lock()
			r := a.lost[alias]
			stopped := r != nil && r.gaveUp
			a.mu.Unlock()
			if !stopped {
				continue
			}
			err = fmt.Errorf("%s\n\n%w", blockedText, err)
		}
		// The server refused: more tries could lock the account, or send one
		// two-factor request after the other.
		go dialog.Info(a.ctx, title, "The connection to "+strings.Join(names[alias], ", ")+" was lost and signing in again did not work.\n\n"+err.Error()+
			"\n\nTo try again, choose the service in the menu, then Connect again.")
	}
}

// signInText is err for the user, with the reason when the server may be
// blocking this computer.
func signInText(err error) string {
	if errors.Is(err, sshx.ErrHungUp) {
		return blockedText + "\n\n" + err.Error()
	}
	return err.Error()
}

// setLost notes whether the login for alias is lost (err) or fine (nil). It
// reports false when m is no longer the drive.
func (a *app) setLost(m *drive.Mounted, alias string, err error) bool {
	a.mu.Lock()
	if m == nil || a.m != m {
		a.mu.Unlock()
		return false
	}
	r := a.lost[alias]
	switch {
	case err == nil && r == nil:
		a.mu.Unlock()
		return true
	case err == nil:
		delete(a.lost, alias)
	default:
		if r == nil {
			r = &retry{}
			a.lost[alias] = r
		}
		r.failed(time.Now(), err)
	}
	a.mu.Unlock()
	a.setStatus("")
	a.showServices()
	return true
}

// connectService signs in to a service whose login was lost. A service that
// is not on the drive needs a new drive.
func (a *app) connectService(s drive.Service) {
	a.mu.Lock()
	m := a.m
	a.mu.Unlock()
	if m == nil || !slices.ContainsFunc(m.Services, func(o drive.Service) bool { return o.Name == s.Name }) {
		a.reconnect()
		return
	}
	if !a.begin() {
		dialog.Info(a.ctx, title, "DriveThru is connecting. Wait until it is finished, then try again.")
		return
	}
	a.setStatus("Signing in to " + s.Host + "…")
	err := a.login(s.Alias)
	a.end()
	a.setLost(m, s.Alias, err)
	a.setStatus("")
	if err != nil && !canceled(err) {
		dialog.Info(a.ctx, title, s.Name+": "+signInText(err))
	}
}
