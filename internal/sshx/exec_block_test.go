package sshx

import (
	"context"
	"io"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/dirkpetersen/drivethru/internal/sshconfig"
	"github.com/dirkpetersen/drivethru/internal/sshx/sshtest"
)

// Explorer looks at the drive all the time. Without a login that must never
// reach the server: many failed sign-ins get the user's address blocked.
func TestExecNeverSignsIn(t *testing.T) {
	var dials atomic.Int32
	_, sock, _ := helperEnvDial(t, sshtest.Options{User: "alice", Password: "pw"}, time.Minute,
		func(ctx context.Context, p sshconfig.Paths, alias string, pr Prompter, o LoginOptions) (*ssh.Client, error) {
			dials.Add(1)
			return Dial(ctx, p, alias, pr, o)
		})
	for range 5 {
		_, err := Exec(context.Background(), "osu", []string{"-s", "sftp"}, strings.NewReader(""), io.Discard, io.Discard,
			ExecOptions{Connect: ConnectOptions{SocketPath: sock, Spawn: noSpawn}})
		if err == nil || !strings.Contains(err.Error(), "not logged in") {
			t.Errorf("err = %v", err)
		}
	}
	if n := dials.Load(); n != 0 {
		t.Errorf("5 file accesses without a login connected to the server %d times", n)
	}
}

// The log starts anew when it is too large, and the last one is kept.
func TestHelperLogLimit(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	p := helperLogPath()
	write := func(n int) {
		t.Helper()
		f := openHelperLog()
		if f == nil {
			t.Fatal("no log")
		}
		defer f.Close()
		if _, err := f.Write(make([]byte, n)); err != nil {
			t.Fatal(err)
		}
	}
	write(maxHelperLog)
	write(1) // not too large yet
	write(2)
	for name, want := range map[string]int64{p: 2, p + ".old": maxHelperLog + 1} {
		if fi, err := os.Stat(name); err != nil || fi.Size() != want {
			t.Errorf("%s: %v, %v; want %d bytes", name, fi, err, want)
		}
	}
}
