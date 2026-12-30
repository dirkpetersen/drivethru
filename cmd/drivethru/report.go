package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/dirkpetersen/drivethru/internal/dialog"
	"github.com/dirkpetersen/drivethru/internal/drive"
	"github.com/dirkpetersen/drivethru/internal/mail"
	"github.com/dirkpetersen/drivethru/internal/managed"
	"github.com/dirkpetersen/drivethru/internal/sshconfig"
	"github.com/dirkpetersen/drivethru/internal/sshx"
	"github.com/dirkpetersen/drivethru/internal/textsafe"
	"github.com/dirkpetersen/drivethru/internal/winfsp"
)

// report writes a file for the IT support and tries to put it into a new
// email. The user sends it.
func (a *app) report() {
	if !dialog.Confirm(a.ctx, title, "Make a report for your IT support?\n\n"+
		"It has the version, the settings, a connection test and the latest log. The log has names of servers and files, and your user name. It has no passwords and no file contents.\n\n"+
		"DriveThru opens a new email with the report. Nothing is sent until you send it.") {
		return
	}
	a.setStatus("Making a report…")
	text := a.reportText()
	file := freeName(downloads(), "DriveThru report "+time.Now().Format("2006-01-02 15.04")+".txt")
	err := os.WriteFile(file, []byte(text), 0o600)
	if err != nil {
		a.setStatus("")
		dialog.Info(a.ctx, title, "The report could not be saved: "+err.Error())
		return
	}
	a.setStatus("Opening an email…")
	err = mail.Draft(a.ctx, "DriveThru problem report", "What did you do, and what went wrong?\n\n\n\n"+
		"The report is attached. It is also in "+file+"\n", file)
	a.setStatus("")
	if err != nil {
		reveal(file)
		dialog.Info(a.ctx, title, "The report is ready:\n\n"+file+"\n\nDriveThru could not open an email with it. Send this file to your IT support, and write what went wrong.")
	}
}

func (a *app) reportText() string {
	var b strings.Builder
	head := func(s string) { fmt.Fprintf(&b, "\n== %s ==\n", s) }
	fmt.Fprintf(&b, "DriveThru problem report, %s\n", time.Now().Format(time.RFC1123Z))
	fmt.Fprintf(&b, "Version: %s, %s/%s, %s\n", versionText(), runtime.GOOS, runtime.GOARCH, runtime.Version())
	ctx, cancel := context.WithTimeout(a.ctx, 30*time.Second)
	defer cancel()
	fmt.Fprintf(&b, "System: %s\n", systemText(ctx))
	if exe, err := os.Executable(); err == nil {
		fmt.Fprintf(&b, "Program: %s\n", exe)
	}
	switch runtime.GOOS {
	case "windows":
		fmt.Fprintf(&b, "WinFsp installed: %v\n", winfsp.Installed())
	case "darwin":
		fmt.Fprintf(&b, "macFUSE installed: %v %s\n", drive.MacFUSEInstalled(), drive.MacFUSEVersion())
	}
	if managed.Enterprise {
		fmt.Fprintf(&b, "Account of the organization: %v\n", orgAccount())
	}

	head("State")
	a.menuMu.Lock()
	fmt.Fprintf(&b, "Menu: %s\n", a.shown.text)
	a.menuMu.Unlock()
	a.mu.Lock()
	d, m, u, left, stopped := a.d, a.m, a.uploads, a.left, a.problem
	a.mu.Unlock()
	fmt.Fprintf(&b, "Connected: %v, problem: %v, changes stopped: %v, uploads paused: %v\n", m != nil, stopped, a.guard.Held() != nil, a.guard.UploadsPaused())
	fmt.Fprintf(&b, "Uploads: %d waiting, %d active, %d failing, %d left from before\n", u.Waiting, u.Active, u.Failing, left)
	if m != nil {
		fmt.Fprintf(&b, "Drive: %s, macFUSE: %v, FSKit: %v\n", m.Point, m.MacFUSE, m.FSKit)
		for name, err := range m.Failed {
			fmt.Fprintf(&b, "Service %s failed: %v\n", name, err)
		}
	}

	head("Settings")
	j, _ := json.MarshalIndent(d, "", "  ")
	b.Write(append(j, '\n'))

	head("Connection test")
	p, err := sshconfig.DefaultPaths()
	for _, s := range d.Services {
		if s.S3() {
			fmt.Fprintf(&b, "%s: a bucket, not tested\n", s.Name)
			continue
		}
		if err != nil {
			fmt.Fprintln(&b, err)
			break
		}
		fmt.Fprintf(&b, "%s: %s\n", s.Name, testService(ctx, p, s))
	}

	if dir, err := stateDir(); err == nil {
		for _, f := range []struct {
			name string
			most int64
		}{{"drivethru.log", 512 << 10}, {"ssh-helper.log", 64 << 10}} {
			head("End of " + f.name)
			b.WriteString(drive.CleanLog(tail(filepath.Join(dir, f.name), f.most)))
		}
	}
	return textsafe.RedactSecrets(textsafe.CleanKeepTabs(b.String()))
}

// testService says whether there is a sign-in, and whether the first server on
// the way answers. It never signs in, so it asks nothing. With a sign-in there
// is no test: servers count connections without one, and may block the user.
func testService(ctx context.Context, p sshconfig.Paths, s drive.Service) string {
	const in = "not signed in"
	if cl, err := sshx.ConnectCached(ctx, s.Alias, sshx.ConnectOptions{}); err == nil {
		cl.Close()
		return "signed in"
	}
	h, _, err := sshconfig.Lookup(p, s.Alias)
	if err != nil {
		return in + "; " + err.Error()
	}
	if h.ProxyJump != "" {
		first, _, _ := strings.Cut(h.ProxyJump, ",")
		first = strings.TrimSpace(first[strings.LastIndex(first, "@")+1:])
		port := 0
		if host, n, err := net.SplitHostPort(first); err == nil {
			first = host
			port, _ = strconv.Atoi(n)
		}
		if h, _, err = sshconfig.Lookup(p, first); err != nil {
			return in + "; " + err.Error()
		}
		if port != 0 {
			h.Port = port
		}
	}
	return in + "; " + testServer(ctx, net.JoinHostPort(h.HostName, strconv.Itoa(h.Port)))
}

func testServer(ctx context.Context, addr string) string {
	start := time.Now()
	c, err := (&net.Dialer{Timeout: 5 * time.Second}).DialContext(ctx, "tcp", addr)
	if err != nil {
		return "no connection to " + addr + ": " + err.Error()
	}
	defer c.Close()
	took := time.Since(start).Round(time.Millisecond)
	c.SetReadDeadline(time.Now().Add(5 * time.Second))
	buf := make([]byte, 100)
	n, err := c.Read(buf)
	if err != nil {
		return fmt.Sprintf("%s accepts connections (%v) but does not answer: %v", addr, took, err)
	}
	line, _, _ := strings.Cut(string(buf[:n]), "\n")
	return fmt.Sprintf("%s answers in %v: %s", addr, took, strings.TrimSpace(line))
}

// tail returns the last lines of a file, at most most bytes.
func tail(name string, most int64) string {
	f, err := os.Open(name)
	if err != nil {
		return "(" + err.Error() + ")\n"
	}
	defer f.Close()
	cut := false
	if i, err := f.Stat(); err == nil && i.Size() > most {
		_, err := f.Seek(-most, io.SeekEnd)
		cut = err == nil
	}
	b, err := io.ReadAll(io.LimitReader(f, most))
	if err != nil {
		return "(" + err.Error() + ")\n"
	}
	if cut { // the first line is not whole
		_, b, _ = bytes.Cut(b, []byte("\n"))
	}
	return string(b)
}

// systemText is the name and version of the operating system.
func systemText(ctx context.Context) string {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = exec.CommandContext(ctx, "cmd.exe", "/c", "ver")
		hideWindow(cmd)
	case "darwin":
		cmd = exec.CommandContext(ctx, "/usr/bin/sw_vers")
	default:
		b, err := os.ReadFile("/etc/os-release")
		if err != nil {
			return err.Error()
		}
		for line := range strings.Lines(string(b)) {
			if v, ok := strings.CutPrefix(line, "PRETTY_NAME="); ok {
				return strings.Trim(strings.TrimSpace(v), `"`)
			}
		}
		return "Linux"
	}
	out, err := cmd.Output()
	if err != nil {
		return err.Error()
	}
	return strings.Join(strings.Fields(string(out)), " ")
}

// reveal shows file in the file manager.
func reveal(file string) {
	switch runtime.GOOS {
	case "windows":
		selectInExplorer(file)
	case "darwin":
		exec.Command("open", "-R", file).Start()
	default:
		exec.Command("xdg-open", filepath.Dir(file)).Start()
	}
}
