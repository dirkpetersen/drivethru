//go:build !no_s3

package drive

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// The limit slows uploads to an SSH server and to a bucket, and nothing else.
func TestUploadLimit(t *testing.T) {
	x := newMixed(t)
	g := x.f.g
	defer g.SetUploadLimit(0)
	const size, limit = 300 << 10, 100 << 10 // 3 s, less what goes at once
	data := random(size)
	upload := func(name string) time.Duration {
		t.Helper()
		start := time.Now()
		if err := x.v.WriteFile(name, data, 0o600); err != nil {
			t.Fatal(err)
		}
		x.uploaded()
		return time.Since(start)
	}
	for _, service := range []string{"ssh", "bucket"} {
		g.SetUploadLimit(0)
		if d := upload(service + "/fast.bin"); d > 2*time.Second {
			t.Errorf("%s: %v without a limit", service, d)
		}
		g.SetUploadLimit(limit)
		sent := x.f.sent.Load()
		d := upload(service + "/slow.bin")
		if d < 2*time.Second || d > 15*time.Second {
			t.Errorf("%s: %v for %d KiB with a limit of %s", service, d, size>>10, SpeedText(limit))
		}
		if n := x.f.sent.Load() - sent; n < size {
			t.Errorf("%s: %d bytes counted, want %d", service, n, size)
		}
		if b, err := x.v.ReadFile(service + "/slow.bin"); err != nil || !bytes.Equal(b, data) {
			t.Errorf("%s: the file is not the same after the slow upload: %v", service, err)
		}
	}
	sameOnServer(t, filepath.Join(x.ssh, "slow.bin"), data)

	// Opening files is as fast as before.
	big := random(4 << 20)
	if err := os.WriteFile(filepath.Join(x.ssh, "big.bin"), big, 0o600); err != nil {
		t.Fatal(err)
	}
	x.v.FlushDirCache()
	start := time.Now()
	b, err := x.v.ReadFile("ssh/big.bin")
	if d := time.Since(start); err != nil || !bytes.Equal(b, big) || d > 5*time.Second {
		t.Errorf("reading %d MiB with an upload limit: %v, %v", len(big)>>20, d, err)
	}

	// A change of the limit reaches an upload that is running.
	g.SetUploadLimit(16 << 10) // 19 s for this file
	start = time.Now()
	if err := x.v.WriteFile("ssh/freed.bin", data, 0o600); err != nil {
		t.Fatal(err)
	}
	for end := time.Now().Add(10 * time.Second); !x.f.underway.has("ssh/freed.bin") && time.Now().Before(end); {
		time.Sleep(10 * time.Millisecond)
	}
	g.SetUploadLimit(0)
	x.uploaded()
	if d := time.Since(start); d > 8*time.Second {
		t.Errorf("%v after the limit was taken away", d)
	}
	sameOnServer(t, filepath.Join(x.ssh, "freed.bin"), data)
}
