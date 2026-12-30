package drive

import (
	"context"
	"log/slog"
	"strings"
)

// quiet keeps lines out of the log that would hide the real problems.
type quiet struct{ slog.Handler }

func (q quiet) Handle(ctx context.Context, r slog.Record) error {
	if normal(r.Message) {
		return nil
	}
	return q.Handler.Handle(ctx, r)
}

func (q quiet) WithAttrs(a []slog.Attr) slog.Handler { return quiet{q.Handler.WithAttrs(a)} }
func (q quiet) WithGroup(n string) slog.Handler      { return quiet{q.Handler.WithGroup(n)} }

// normal reports whether a line of the log is about something that is no
// problem:
//   - Windows asks at each connect whether the drive itself is a link.
//   - Explorer looks into every folder, also those of other people, which the
//     user may not open (owner, 2026-12-29). Other refusals, such as those of
//     uploads, are always logged.
func normal(line string) bool {
	return strings.Contains(line, "symlinks not supported without the --links flag: ") ||
		strings.Contains(line, "Dir.Stat error: ") && strings.HasSuffix(strings.TrimSpace(line), "permission denied")
}

// CleanLog removes the same lines from the text of a log, for example one
// that an older version wrote.
func CleanLog(text string) string {
	var b strings.Builder
	for l := range strings.Lines(text) {
		if !normal(l) {
			b.WriteString(l)
		}
	}
	return b.String()
}
