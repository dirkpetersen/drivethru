package sshconfig

import (
	"os"
	"strings"
	"testing"
)

func TestAddDrivethruIdentityFile(t *testing.T) {
	p := editPaths(t, drivethruFile, userFile)
	changed, err := AddDrivethruIdentityFile(p, "osujump", "~/.ssh/id_ed25519_drivethru_osujump")
	if err != nil || !changed {
		t.Fatalf("AddDrivethruIdentityFile = %v, %v", changed, err)
	}
	data, _ := os.ReadFile(p.DrivethruConfig())
	got := string(data)
	want := "    ControlMaster auto\n    IdentityFile \"~/.ssh/id_ed25519_drivethru_osujump\"\n\n# the transfer host\n"
	if !strings.Contains(got, want) {
		t.Errorf("IdentityFile line misplaced:\n%s", got)
	}
	// The other block is untouched, and a second call is a no-op.
	if !strings.Contains(got, "Port 2222\n    IdentityFile ~/.ssh/id_ed25519\n") {
		t.Errorf("other block changed:\n%s", got)
	}
	if changed, err := AddDrivethruIdentityFile(p, "osujump", "~/.ssh/id_ed25519_drivethru_osujump"); err != nil || changed {
		t.Errorf("second call = %v, %v; want no change", changed, err)
	}
	h, _, err := Lookup(p, "osujump")
	if err != nil || len(h.IdentityFiles) != 1 || h.IdentityFiles[0] != "~/.ssh/id_ed25519_drivethru_osujump" {
		t.Errorf("Lookup identity files = %v, %v", h.IdentityFiles, err)
	}
}

func TestAddDrivethruIdentityFileRefusals(t *testing.T) {
	p := editPaths(t, drivethruFile, userFile)
	if _, err := AddDrivethruIdentityFile(p, "mybox", "~/.ssh/k"); err == nil {
		t.Error("an alias outside drivethru's file must be refused")
	}
	for _, bad := range []string{"", "a\nb", `a"b`} {
		if _, err := AddDrivethruIdentityFile(p, "osujump", bad); err == nil {
			t.Errorf("path %q accepted", bad)
		}
	}
	// A path with a space is quoted and still read back.
	if _, err := AddDrivethruIdentityFile(p, "files", `C:\Users\Jo Doe\.ssh\id_x`); err != nil {
		t.Fatal(err)
	}
	h, _, _ := Lookup(p, "files")
	if len(h.IdentityFiles) != 2 || h.IdentityFiles[1] != `C:\Users\Jo Doe\.ssh\id_x` {
		t.Errorf("identity files = %v", h.IdentityFiles)
	}
}

// M86.8: a key name with ' is written quoted, so OpenSSH and Lookup read it.
func TestIdentityFileApostropheQuoted(t *testing.T) {
	p := Paths{SSHDir: t.TempDir()}
	if err := WriteHosts(p, []Host{{Alias: "a", HostName: "a.example.edu", IdentityFile: "~/.ssh/bob's_key"}}, "linux"); err != nil {
		t.Fatal(err)
	}
	if _, err := AddDrivethruIdentityFile(p, "a", "~/.ssh/o'neil"); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(p.DrivethruConfig())
	for _, want := range []string{`IdentityFile "~/.ssh/bob's_key"`, `IdentityFile "~/.ssh/o'neil"`} {
		if !strings.Contains(string(b), want) {
			t.Errorf("missing %s in:\n%s", want, b)
		}
	}
}
