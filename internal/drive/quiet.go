package drive

import (
	"context"
	"log/slog"
	"strings"
	"sync"
)

// quiet keeps lines out of the log that would hide the real problems.
type quiet struct {
	slog.Handler
	seen *seen
}

func (q quiet) Handle(ctx context.Context, r slog.Record) error {
	object := ""
	r.Attrs(func(a slog.Attr) bool {
		if a.Key == "object" {
			object = a.Value.String()
		}
		return object == ""
	})
	if q.seen.skip(object + ": " + r.Message) {
		return nil
	}
	return q.Handler.Handle(ctx, r)
}

func (q quiet) WithAttrs(a []slog.Attr) slog.Handler { return quiet{q.Handler.WithAttrs(a), q.seen} }
func (q quiet) WithGroup(n string) slog.Handler      { return quiet{q.Handler.WithGroup(n), q.seen} }

// seen remembers the lines that belong in the log only once.
type seen struct {
	mu sync.Mutex
	m  map[string]bool
}

// skip reports whether line (without its time) does not belong in the log:
//   - Windows asks at each connect whether the drive itself is a link.
//   - Explorer looks into every folder, also those that the user may not open:
//     once per folder is enough. Other refusals, such as those of uploads, are
//     always logged.
func (s *seen) skip(line string) bool {
	if strings.Contains(line, "symlinks not supported without the --links flag: ") {
		return true
	}
	if !strings.Contains(line, "Dir.Stat error: ") || !strings.HasSuffix(strings.TrimSpace(line), "permission denied") {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.m[line] {
		return true
	}
	if s.m == nil || len(s.m) >= 10000 {
		s.m = map[string]bool{}
	}
	s.m[line] = true
	return false
}

// CleanLog removes the same lines from the text of a log, for example one
// that an older version wrote.
func CleanLog(text string) string {
	const stamp = len("2006/01/02 15:04:05 ")
	var s seen
	var b strings.Builder
	for l := range strings.Lines(text) {
		if len(l) > stamp && s.skip(l[stamp:]) {
			continue
		}
		b.WriteString(l)
	}
	return b.String()
}
