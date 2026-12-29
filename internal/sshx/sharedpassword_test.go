package sshx

import (
	"context"
	"net"
	"path/filepath"
	"testing"

	"github.com/dirkpetersen/drivethru/internal/sshconfig"
	"github.com/dirkpetersen/drivethru/internal/sshx/sshtest"
)

// TestDialSharesPassword: behind a bastion the password is asked once. It is
// asked again for another user name, and once when the server refuses it.
func TestDialSharesPassword(t *testing.T) {
	for name, tc := range map[string]struct {
		jumpUser, user, password string // user and password of the target
		configured               bool   // the user names are in the ssh config
		passwords, names         int    // questions
	}{
		"same":           {"alice", "alice", "pw", true, 1, 0},
		"names asked":    {"alice", "alice", "pw", false, 1, 1},
		"other password": {"alice", "alice", "pw2", true, 2, 0},
		"other user":     {"alice", "bob", "pw", true, 2, 0},
	} {
		t.Run(name, func(t *testing.T) {
			jump := sshtest.New(t, sshtest.Options{User: tc.jumpUser, Password: "pw", Duo: sshtest.DuoApprove, AllowTCPForward: true})
			target := sshtest.New(t, sshtest.Options{User: tc.user, Password: tc.password})
			p := sshconfig.Paths{SSHDir: filepath.Join(t.TempDir(), ".ssh")}
			jh, jp, _ := net.SplitHostPort(jump.Addr)
			_, tp, _ := net.SplitHostPort(target.Addr)
			hosts := []sshconfig.Host{
				{Alias: "jump", HostName: jh, Port: atoi(t, jp)},
				{Alias: "target", HostName: "localhost", Port: atoi(t, tp), ProxyJump: "jump"}, // another name than the bastion
			}
			if tc.configured {
				hosts[0].User, hosts[1].User = tc.jumpUser, tc.user
			}
			if err := sshconfig.WriteHosts(p, hosts, "linux"); err != nil {
				t.Fatal(err)
			}
			pr := &fakePrompter{
				answers: map[QuestionKind]string{AskHostKey: "yes", AskUsername: tc.jumpUser, AskPassword: "pw"},
				perHost: map[string]map[QuestionKind]string{"localhost": {AskPassword: tc.password}},
			}
			c, err := Dial(context.Background(), p, "target", pr, LoginOptions{})
			if err != nil {
				t.Fatal(err)
			}
			defer c.Close()
			if a, b := pr.count(AskPassword), pr.count(AskUsername); a != tc.passwords || b != tc.names {
				t.Errorf("asked %d passwords and %d user names, want %d and %d", a, b, tc.passwords, tc.names)
			}
			if c.User() != tc.user || jump.Logins() != 1 || target.Logins() != 1 {
				t.Errorf("signed in as %s; logins: %d, %d", c.User(), jump.Logins(), target.Logins())
			}
		})
	}
}
