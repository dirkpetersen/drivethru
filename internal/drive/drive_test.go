package drive

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/rclone/rclone/cmd/mountlib"
	rfs "github.com/rclone/rclone/fs"
	"github.com/rclone/rclone/fs/config/configstruct"
	"github.com/rclone/rclone/fs/fspath"
	"github.com/rclone/rclone/vfs/vfscommon"

	"github.com/dirkpetersen/drivethru/internal/sshconfig"
)

func TestClean(t *testing.T) {
	s := Service{Host: " login.example.edu "}
	if err := s.Clean(); err != nil || s.Name != "login" || s.Host != "login.example.edu" {
		t.Fatalf("%+v %v", s, err)
	}
	for _, bad := range []Service{{}, {Host: "a b"}, {Host: "h", Name: "a/b"}, {Host: "h", Name: "a=b"}, {Host: "h", Name: ".."}, {Host: "h", Jump: `x"y`}} {
		if err := bad.Clean(); err == nil {
			t.Errorf("%+v accepted", bad)
		}
	}
	if l, err := CleanLetter("t:"); err != nil || l != "T" {
		t.Errorf("t: gave %q, %v", l, err)
	}
	for _, bad := range []string{"C", "TT", "1"} {
		if _, err := CleanLetter(bad); err == nil {
			t.Errorf("letter %s accepted", bad)
		}
	}
}

func TestParseOldSettings(t *testing.T) {
	want := Service{Name: "files", Host: "files.example.edu", User: "me", Root: "/storage", Alias: "files-alias"}
	old, err := parse([]byte(`{"host":"files.example.edu","user":"me","service":"files","root":"/storage","letter":"R","alias":"files-alias"}`))
	if err != nil || old.Letter != "R" || len(old.Services) != 1 || old.Services[0] != want {
		t.Fatalf("%+v %v", old, err)
	}
	b, _ := json.Marshal(old)
	again, err := parse(b)
	if err != nil || !reflect.DeepEqual(again, old) {
		t.Fatalf("saved and read again: %+v %v", again, err)
	}
	if d, _ := parse([]byte(`{"host":"files.example.edu","alias":"x"}`)); len(d.Services) != 1 || d.Services[0].Name != "files" {
		t.Fatalf("no default name: %+v", d)
	}
}

func TestPutRemove(t *testing.T) {
	var d Drive
	for _, n := range []string{"a", "b"} {
		if err := d.Put("", Service{Name: n}); err != nil {
			t.Fatal(err)
		}
	}
	before := d
	if err := d.Put("", Service{Name: "A"}); err == nil {
		t.Error("same name accepted")
	}
	if err := d.Put("a", Service{Name: "B"}); err == nil {
		t.Error("rename to an existing name accepted")
	}
	if err := d.Put("a", Service{Name: "c"}); err != nil || d.Services[0].Name != "c" || len(d.Services) != 2 {
		t.Errorf("rename: %+v %v", d, err)
	}
	if before.Services[0].Name != "a" {
		t.Error("Put changed a copy")
	}
	if o := d.Others("c"); len(o) != 1 || o[0].Name != "b" || len(d.Services) != 2 {
		t.Errorf("Others: %+v", o)
	}
}

func TestSetupSSHSharesLogins(t *testing.T) {
	p := sshconfig.Paths{SSHDir: filepath.Join(t.TempDir(), ".ssh")}
	set := func(s Service, others ...Service) Service {
		t.Helper()
		s, err := SetupSSH(p, s, others)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	a := set(Service{Name: "a", Host: "h.example.edu", User: "me"})
	b := set(Service{Name: "b", Host: "h.example.edu", User: "me"}, a)
	if a.Alias != "drivethru-a" || b.Alias != a.Alias {
		t.Fatalf("same login, but aliases %q and %q", a.Alias, b.Alias)
	}
	c := set(Service{Name: "c", Host: "h.example.edu", User: "other"}, a, b)
	if c.Alias == a.Alias {
		t.Fatal("another user got the same entry")
	}
	if again := set(c, a, b); again.Alias != c.Alias {
		t.Fatalf("setting c up again made %q", again.Alias)
	}
	if h, _, err := sshconfig.Lookup(p, a.Alias); err != nil || h.User != "me" {
		t.Fatalf("a's entry changed: %+v %v", h, err)
	}
}

// A user's own entry for another user stays as it is; DriveThru's copy keeps
// its bastion and key.
func TestSetupSSHOtherUser(t *testing.T) {
	p := sshconfig.Paths{SSHDir: t.TempDir()}
	const conf = "Host mine\n    HostName h.example.edu\n    User old\n    ProxyJump gate\n    IdentityFile ~/.ssh/k\n"
	if err := os.WriteFile(p.UserConfig(), []byte(conf), 0o600); err != nil {
		t.Fatal(err)
	}
	if s, err := SetupSSH(p, Service{Name: "a", Host: "h.example.edu", User: "old"}, nil); err != nil || s.Alias != "mine" {
		t.Fatalf("own entry not used: %+v %v", s, err)
	}
	s, err := SetupSSH(p, Service{Name: "a", Host: "h.example.edu", User: "me"}, nil)
	if err != nil || s.Alias != "drivethru-a" {
		t.Fatalf("%+v %v", s, err)
	}
	h, _, err := sshconfig.Lookup(p, s.Alias)
	if err != nil || h.User != "me" || h.ProxyJump != "gate" || h.IdentityFile != "~/.ssh/k" {
		t.Fatalf("%+v %v", h, err)
	}
	if h, _, _ := sshconfig.Lookup(p, "mine"); h.User != "old" {
		t.Fatalf("the user's entry changed: %+v", h)
	}
}

func TestUseAccount(t *testing.T) {
	s := Service{User: "x", Jump: "root@a, b:22"}
	s.UseAccount("me")
	if s.User != "me" || s.Jump != "me@a,me@b:22" || BareJump(s.Jump) != "a,b:22" {
		t.Errorf("%+v", s)
	}
	s = Service{}
	if x := (Service{User: "old", Jump: "root@a,b"}); true {
		if x.UseAccount(""); x.User != "" || x.Jump != "a,b" {
			t.Errorf("unknown name: %+v", x)
		}
	}
	if s.UseAccount("me"); s.Jump != "" {
		t.Errorf("bastion made up: %+v", s)
	}
}

func TestPickLetter(t *testing.T) {
	bit := func(ls string) (m uint32) {
		for _, l := range ls {
			m |= 1 << (l - 'A')
		}
		return m
	}
	for used, want := range map[string]string{"ACD": "T", "ACT": "S", "ACTSR": "Q", "ABCDEFGHIJKLMNOPQRST": "Z"} {
		if got := pickLetter(bit(used)); got != want {
			t.Errorf("used %s: %q, want %q", used, got, want)
		}
	}
	if got := pickLetter(1<<26 - 1); got != "" {
		t.Errorf("all used: %q", got)
	}
}

// Paths and commands with special characters must reach the sftp backend
// unchanged through both levels of quoting.
func TestRemoteQuoting(t *testing.T) {
	cmd := []string{`C:\Users\O'Neil, "x" y\drivethru.exe`, "ssh-exec", "a"}
	r, err := sftpRemote(Service{Root: `/my "lab", it's: a=b`}, cmd)
	if err != nil {
		t.Fatal(err)
	}
	var up, got rfs.SpaceSepList
	if err := up.Set(rfs.SpaceSepList{"n=" + r, "m=x"}.String()); err != nil || len(up) != 2 || up[0] != "n="+r {
		t.Fatalf("upstreams: %q %v", up, err)
	}
	c, err := fspath.Parse(r)
	if err != nil || c.Name != ":sftp" || c.Path != `/my "lab", it's: a=b` {
		t.Fatalf("%+v %v", c, err)
	}
	if err := got.Set(c.Config["ssh"]); err != nil || !reflect.DeepEqual([]string(got), cmd) {
		t.Fatalf("ssh command %q %v", got, err)
	}
	if c.Config["shell_type"] != "none" || c.Config["known_hosts_file"] != "none" {
		t.Fatalf("options lost: %v", c.Config)
	}
}

// The settings must parse with rclone's own option types.
func TestSettingsParse(t *testing.T) {
	var v vfscommon.Options
	if err := configstruct.Set(defaults(vfscommon.OptionsInfo, vfsSettings), &v); err != nil {
		t.Fatal(err)
	}
	if v.CacheMode != vfscommon.CacheModeFull || !v.FastFingerprint || v.CacheMaxSize != 10<<30 {
		t.Fatalf("%+v", v)
	}
	var m mountlib.Options
	if err := configstruct.Set(defaults(mountlib.OptionsInfo, map[string]string{"volname": `\\a\b`, "network_mode": "true"}), &m); err != nil || !m.NetworkMode || m.VolumeName != `\\a\b` {
		t.Fatalf("%+v %v", m, err)
	}
}

// The user may enter the name of an entry in the SSH config as the server.
func TestSetupSSHAliasAsServer(t *testing.T) {
	p := sshconfig.Paths{SSHDir: t.TempDir()}
	conf := "Host jump\n  HostName login.example.edu\n  Port 2222\n  User alice\n\nHost *\n  ServerAliveInterval 30\n"
	if err := os.WriteFile(filepath.Join(p.SSHDir, "config"), []byte(conf), 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := SetupSSH(p, Service{Name: "a", Host: "jump", User: "alice"}, nil)
	if err != nil || s.Alias != "jump" {
		t.Fatalf("%+v %v", s, err)
	}
	s, err = SetupSSH(p, Service{Name: "b", Host: "jump", User: "bob"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	h, _, err := sshconfig.Lookup(p, s.Alias)
	if err != nil || s.Alias == "jump" || h.HostName != "login.example.edu" || h.Port != 2222 || h.User != "bob" {
		t.Errorf("%+v: %+v %v", s, h, err)
	}
	// "Host *" alone does not make a server an entry.
	s, err = SetupSSH(p, Service{Name: "c", Host: "other.example.edu", User: "alice"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if h, _, _ := sshconfig.Lookup(p, s.Alias); h.HostName != "other.example.edu" || s.Alias == "other.example.edu" {
		t.Errorf("%+v: %+v", s, h)
	}
}
