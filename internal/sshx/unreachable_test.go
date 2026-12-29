package sshx

import (
	"context"
	"errors"
	"net"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dirkpetersen/drivethru/internal/sshconfig"
	"github.com/dirkpetersen/drivethru/internal/sshx/sshtest"
)

// TestUnreachable: only a network problem counts as one, also after the relay
// from the helper. A refused password must never look like it, because the
// tray tries network problems again by itself.
func TestUnreachable(t *testing.T) {
	dial := func(addr, password string) error {
		p := sshconfig.Paths{SSHDir: filepath.Join(t.TempDir(), ".ssh")}
		host, port, _ := net.SplitHostPort(addr)
		if err := sshconfig.WriteHosts(p, []sshconfig.Host{{Alias: "a", HostName: host, Port: atoi(t, port), User: "alice"}}, "linux"); err != nil {
			t.Fatal(err)
		}
		pr := &fakePrompter{answers: map[QuestionKind]string{AskHostKey: "yes", AskPassword: password}}
		c, err := Dial(context.Background(), p, "a", pr, LoginOptions{})
		if err == nil {
			c.Close()
		}
		return err
	}
	srv := sshtest.New(t, sshtest.Options{User: "alice", Password: "pw"})
	if err := dial(srv.Addr, "wrong"); !errors.Is(err, ErrPasswordRejected) || errors.Is(err, ErrUnreachable) {
		t.Errorf("wrong password: %v", err)
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go func() { // a server that hangs up at once
		if c, err := l.Accept(); err == nil {
			c.Close()
		}
	}()
	if err := dial(l.Addr().String(), "pw"); !errors.Is(err, ErrUnreachable) {
		t.Errorf("hung up: %v", err)
	}
	l.Close()
	err = dial(l.Addr().String(), "pw")
	if !errors.Is(err, ErrUnreachable) {
		t.Errorf("nothing listens: %v", err)
	}
	if got, ok := DecodeRelayError(EncodeRelayError(err)); !ok || !errors.Is(got, ErrUnreachable) || !strings.Contains(got.Error(), "connecting to") {
		t.Errorf("after the relay: %v", got)
	}
}
