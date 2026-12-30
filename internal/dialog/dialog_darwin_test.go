package dialog

import (
	"context"
	"os"
	"testing"
	"time"
)

// Each dialog must open and wait for the user. A mistake in a script ends it
// at once instead. It needs a screen, so it runs only with DRIVETHRU_DIALOGS=1.
func TestDialogsOpen(t *testing.T) {
	if os.Getenv("DRIVETHRU_DIALOGS") == "" {
		t.Skip("set DRIVETHRU_DIALOGS=1 to run")
	}
	const msg = "It's a \"test\" with 100 % & ümlauts.\n\nhpc/a b.docx"
	for name, open := range map[string]func(context.Context){
		"ask":    func(ctx context.Context) { Ask(ctx, "DriveThru", msg, "default", false) },
		"secret": func(ctx context.Context) { Ask(ctx, "DriveThru", msg, "", true) },
		"form": func(ctx context.Context) {
			Form(ctx, "DriveThru", []Field{{Label: "SSH server", Value: "a"}, {Label: "Secret", Secret: true}})
		},
		"confirm": func(ctx context.Context) { Confirm(ctx, "DriveThru", msg) },
		"warn":    func(ctx context.Context) { Warn(ctx, "DriveThru", msg) },
		"choose":  func(ctx context.Context) { Choose(ctx, "DriveThru", msg, []string{"a \"b\"", "ü/", "c"}) },
		"info":    func(ctx context.Context) { Info(ctx, "DriveThru", msg) },
	} {
		t.Run(name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			start := time.Now()
			open(ctx)
			if d := time.Since(start); d < 4*time.Second {
				t.Errorf("closed by itself after %v", d)
			}
		})
	}
}
