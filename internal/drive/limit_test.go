package drive

import (
	"bytes"
	"path/filepath"
	"testing"
	"time"
)

func TestParseSpeed(t *testing.T) {
	for in, want := range map[string]int64{
		"": 0, " ": 0, "0": 0, "off": 0, "OFF": 0, "none": 0, "0M": 0,
		"2": 2 << 20, "0.5": 512 << 10, "0,5": 512 << 10, ".5": 512 << 10, "1.5": 3 << 19,
		"2M": 2 << 20, "2m": 2 << 20, "2 MiB/s": 2 << 20, "2MB/s": 2 << 20, "2 mib": 2 << 20, "2M/s": 2 << 20,
		"500K": 500 << 10, "500 KiB/s": 500 << 10, "1k": 1 << 10, "1G": 1 << 30,
	} {
		if got, err := ParseSpeed(in); err != nil || got != want {
			t.Errorf("%q: %d %v, want %d", in, got, err, want)
		}
	}
	for _, in := range []string{"fast", "2 Mbit", "-1", "1e3", "0.5K", "0.0001", "2//s", "2B", "99999999999G", "1.2.3"} {
		if got, err := ParseSpeed(in); err == nil {
			t.Errorf("%q: %d without an error", in, got)
		}
	}
	for n, want := range map[int64]string{2 << 20: "2 MiB/s", 3 << 19: "1.5 MiB/s", 512 << 10: "512 KiB/s", 1 << 10: "1 KiB/s", 1234567: "1.18 MiB/s", 1 << 30: "1024 MiB/s"} {
		got := SpeedText(n)
		if got != want {
			t.Errorf("%d: %q, want %q", n, got, want)
		}
		if back, err := ParseSpeed(got); err != nil || back < n*99/100 || back > n*101/100 {
			t.Errorf("%q read again: %d %v", got, back, err)
		}
	}
}

// The limit slows an upload, and taking it away lets the upload go.
func TestUploadLimitLocal(t *testing.T) {
	x := newGuarded(t, 0)
	defer x.g.SetUploadLimit(0)
	data := bytes.Repeat([]byte("a line of text that is no secret\n"), 300<<10/33)
	x.g.SetUploadLimit(100 << 10) // 3 s, less what goes at once
	start := time.Now()
	x.write("slow.txt", data)
	x.eventually("the slow upload", func() bool { return uploads(x.v, x.f) == Uploads{} })
	if d := time.Since(start); d < 2*time.Second || d > 15*time.Second {
		t.Errorf("%v for %d KiB with a limit of 100 KiB/s", d, len(data)>>10)
	}
	sameOnServer(t, filepath.Join(x.dir, "slow.txt"), data)
	x.g.SetUploadLimit(0)
	start = time.Now()
	x.write("fast.txt", data)
	x.eventually("the fast upload", func() bool { return uploads(x.v, x.f) == Uploads{} })
	if d := time.Since(start); d > 2*time.Second {
		t.Errorf("%v without a limit", d)
	}
}
