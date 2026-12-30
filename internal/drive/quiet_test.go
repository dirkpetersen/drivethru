package drive

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"

	rlog "github.com/rclone/rclone/fs/log"
)

func TestQuietLog(t *testing.T) {
	var out bytes.Buffer
	l := slog.New(quiet{rlog.NewOutputHandler(&out, nil, 0), &seen{}})
	for range 3 {
		l.Error("symlinks not supported without the --links flag: /")
		l.Error(`Dir.Stat error: error listing "a": permission denied`, "object", "s/a/")
		l.Error(`Dir.Stat error: error listing "b": permission denied`, "object", "s/b/")
		l.Error("Failed to copy: permission denied", "object", "s/f.docx")
		l.Error("Dir.Stat error: unexpected EOF", "object", "s/")
	}
	for text, want := range map[string]int{"symlinks": 0, "s/a/": 1, "s/b/": 1, "Failed to copy": 3, "unexpected EOF": 3} {
		if got := strings.Count(out.String(), text); got != want {
			t.Errorf("%q: %d times, want %d", text, got, want)
		}
	}
}

func TestCleanLog(t *testing.T) {
	const old = `2026/12/29 11:43:45 ERROR : symlinks not supported without the --links flag: /
2026/12/29 11:44:12 ERROR : storage/x/: Dir.Stat error: error listing "x": permission denied
2026/12/29 11:44:13 ERROR : storage/x/: Dir.Stat error: error listing "x": permission denied
2026/12/29 18:17:01 ERROR : IO error: unexpected EOF
2026/12/29 18:17:22 ERROR : IO error: unexpected EOF
short
`
	want := strings.Join(strings.SplitAfter(old, "\n")[1:2], "") + strings.Join(strings.SplitAfter(old, "\n")[3:], "")
	if got := CleanLog(old); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}
