package sshx

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/dirkpetersen/drivethru/internal/sshconfig"
	"github.com/dirkpetersen/drivethru/internal/sshx/sshtest"
)

// Every way in which systems report that the other side closed the connection.
func TestHungUp(t *testing.T) {
	for _, e := range []error{io.EOF, syscall.EPIPE, syscall.ECONNRESET, syscall.ENOTCONN} {
		if !hungUp(fmt.Errorf("ssh: handshake failed: %w", &net.OpError{Op: "write", Net: "unix", Err: os.NewSyscallError("write", e)})) {
			t.Errorf("%v is not recognized", e)
		}
	}
	if hungUp(syscall.ECONNREFUSED) || hungUp(nil) {
		t.Error("recognized too much")
	}
}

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
	err = dial(l.Addr().String(), "pw")
	if got, _ := DecodeRelayError(EncodeRelayError(err)); !errors.Is(err, ErrHungUp) || !errors.Is(got, ErrHungUp) || !errors.Is(got, ErrUnreachable) {
		t.Errorf("hung up: %v, after the relay: %v", err, got)
	}
	l.Close()
	err = dial(l.Addr().String(), "pw")
	if !errors.Is(err, ErrUnreachable) || errors.Is(err, ErrHungUp) {
		t.Errorf("nothing listens: %v", err)
	}
	if got, ok := DecodeRelayError(EncodeRelayError(err)); !ok || !errors.Is(got, ErrUnreachable) || !strings.Contains(got.Error(), "connecting to") {
		t.Errorf("after the relay: %v", got)
	}
}
