package sshconfig

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func editPaths(t *testing.T, drivethru, user string) Paths {
	t.Helper()
	p := Paths{SSHDir: t.TempDir()}
	if drivethru != "" {
		if err := os.MkdirAll(filepath.Dir(p.DrivethruConfig()), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p.DrivethruConfig(), []byte(drivethru), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if user != "" {
		if err := os.WriteFile(p.UserConfig(), []byte(user), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return p
}

const drivethruFile = `# Managed by drivethru. Edit with care: drivethru may rewrite this file.

Host osujump
    HostName shell.hpc.oregonstate.edu
    User alice
    ServerAliveInterval 30
    # my own note
    ControlMaster auto

# the transfer host
Host files
    HostName files.hpc.oregonstate.edu
    User alice
    Port 2222
    IdentityFile ~/.ssh/id_ed25519
`

const userFile = `Include config.d/drivethru

Host *
    User fallback

Host mybox
    HostName box.example.org
    Port 2200

Host gw-*
    User x
`

func TestListHosts(t *testing.T) {
	p := editPaths(t, drivethruFile, userFile)
	got, err := ListHosts(p)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 {
		t.Fatalf("got %d entries: %+v", len(got), got)
	}
	if e := got[0]; e.Alias != "osujump" || !e.InDriveThru || e.HostName != "shell.hpc.oregonstate.edu" || e.User != "alice" || e.Port != 0 {
		t.Errorf("osujump = %+v", e)
	}
	if e := got[1]; e.Alias != "files" || !e.InDriveThru || e.Port != 2222 || e.IdentityFile != "~/.ssh/id_ed25519" {
		t.Errorf("files = %+v", e)
	}
	if e := got[2]; e.Alias != "mybox" || e.InDriveThru || e.HostName != "box.example.org" || e.Port != 2200 || e.User != "fallback" {
		t.Errorf("mybox = %+v", e)
	}
}

func TestPutDrivethruHostEditKeepsOtherLines(t *testing.T) {
	p := editPaths(t, drivethruFile, userFile)
	before, _ := os.ReadFile(p.UserConfig())
	created, err := PutDrivethruHost(p, Host{Alias: "osujump", HostName: "shell.hpc.oregonstate.edu", User: "bob", Port: 2022, ProxyJump: "gate"}, "linux")
	if err != nil || created {
		t.Fatalf("created=%v err=%v", created, err)
	}
	data, _ := os.ReadFile(p.DrivethruConfig())
	s := string(data)
	for _, want := range []string{"    User bob\n", "    Port 2022\n", "    ProxyJump gate\n", "    # my own note\n", "    ControlMaster auto\n", "# the transfer host\n", "    IdentityFile ~/.ssh/id_ed25519\n"} {
		if !strings.Contains(s, want) {
			t.Errorf("missing %q in:\n%s", want, s)
		}
	}
	if strings.Contains(s, "User alice\n    ServerAlive") {
		t.Errorf("old user still there:\n%s", s)
	}
	h, _, err := Lookup(p, "osujump")
	if err != nil || h.User != "bob" || h.Port != 2022 || h.ProxyJump != "gate" {
		t.Errorf("Lookup = %+v, %v", h, err)
	}
	// Clearing values removes the lines.
	if _, err := PutDrivethruHost(p, Host{Alias: "files", HostName: "files.hpc.oregonstate.edu"}, "linux"); err != nil {
		t.Fatal(err)
	}
	data, _ = os.ReadFile(p.DrivethruConfig())
	if strings.Contains(string(data), "Port 2222") || strings.Contains(string(data), "files.hpc.oregonstate.edu\n    User alice") {
		t.Errorf("cleared values still there:\n%s", data)
	}
	if !strings.Contains(string(data), "IdentityFile ~/.ssh/id_ed25519") {
		t.Errorf("IdentityFile was dropped:\n%s", data)
	}
	after, _ := os.ReadFile(p.UserConfig())
	if string(after) != string(before) {
		t.Error("the user's config changed")
	}
}

// PutDrivethruHosts writes all hosts in one step, or none: a host that fails
// validation leaves the file as it was.
func TestPutDrivethruHostsAllOrNothing(t *testing.T) {
	p := editPaths(t, "Host a\n    HostName a.example.edu\n    User old\n\nHost b\n    HostName b.example.edu\n    User old\n", "")
	before, _ := os.ReadFile(p.DrivethruConfig())
	_, err := PutDrivethruHosts(p, []Host{
		{Alias: "a", HostName: "a.example.edu", User: "new"},
		{Alias: "b", HostName: "b.example.edu", User: "bad name"},
	}, "linux")
	if err == nil {
		t.Fatal("invalid host accepted")
	}
	if after, _ := os.ReadFile(p.DrivethruConfig()); string(after) != string(before) {
		t.Errorf("file changed:\n%s", after)
	}
	created, err := PutDrivethruHosts(p, []Host{
		{Alias: "a", HostName: "a.example.edu", User: "new"},
		{Alias: "b", HostName: "b.example.edu", User: "new"},
		{Alias: "c", HostName: "c.example.edu", User: "new"},
	}, "linux")
	if err != nil || len(created) != 3 || created[0] || created[1] || !created[2] {
		t.Fatalf("created = %v, %v", created, err)
	}
	after, _ := os.ReadFile(p.DrivethruConfig())
	if strings.Count(string(after), "User new") != 3 || strings.Contains(string(after), "User old") {
		t.Errorf("file:\n%s", after)
	}
}

func TestPutDrivethruHostAppendAndRemove(t *testing.T) {
	p := editPaths(t, "", "")
	created, err := PutDrivethruHost(p, Host{Alias: "new", HostName: "new.example.edu", User: "u"}, "windows")
	if err != nil || !created {
		t.Fatalf("created=%v err=%v", created, err)
	}
	if _, err := PutDrivethruHost(p, Host{Alias: "two", HostName: "two.example.edu"}, "windows"); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(p.DrivethruConfig())
	if strings.Count(string(data), "# Managed by drivethru") != 1 || strings.Contains(string(data), "ControlMaster") {
		t.Errorf("unexpected file:\n%s", data)
	}
	if err := RemoveDrivethruHost(p, "new"); err != nil {
		t.Fatal(err)
	}
	list, err := ListHosts(p)
	if err != nil || len(list) != 1 || list[0].Alias != "two" {
		t.Errorf("after remove: %+v, %v", list, err)
	}
	if err := RemoveDrivethruHost(p, "new"); err == nil {
		t.Error("removing a missing host worked")
	}
	if _, err := PutDrivethruHost(p, Host{Alias: "bad", HostName: "x\nProxyCommand evil"}, "linux"); err == nil {
		t.Error("an injected value was accepted")
	}
}

func TestRemoveDrivethruHostKeepsNextComment(t *testing.T) {
	p := editPaths(t, drivethruFile, "")
	if err := RemoveDrivethruHost(p, "osujump"); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(p.DrivethruConfig())
	s := string(data)
	if strings.Contains(s, "osujump") || !strings.Contains(s, "# the transfer host\nHost files") || !strings.HasPrefix(s, "# Managed by drivethru") {
		t.Errorf("unexpected file:\n%s", s)
	}
}
