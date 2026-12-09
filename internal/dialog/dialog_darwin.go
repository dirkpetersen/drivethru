package dialog

import (
	"context"
	"os"
	"os/exec"
	"strings"
)

// osa runs an AppleScript that reads its text from environment variables
// (system attribute), so no user text is parsed as AppleScript.
func osa(ctx context.Context, script string, env ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "osascript", "-e", script)
	cmd.Env = append(os.Environ(), env...)
	out, err := cmd.Output()
	if err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		return "", ErrCanceled
	}
	return strings.TrimRight(string(out), "\n"), nil
}

func ask(ctx context.Context, title, prompt, def string, secret bool) (string, error) {
	s := `text returned of (display dialog (system attribute "DT_PROMPT") default answer (system attribute "DT_DEFAULT") with title (system attribute "DT_TITLE")`
	if secret {
		s += " with hidden answer"
	}
	return osa(ctx, s+")", "DT_TITLE="+title, "DT_PROMPT="+prompt, "DT_DEFAULT="+def)
}

func confirm(ctx context.Context, title, msg string) bool {
	_, err := osa(ctx, `display dialog (system attribute "DT_PROMPT") with title (system attribute "DT_TITLE") buttons {"No", "Yes"} default button "Yes" cancel button "No"`, "DT_TITLE="+title, "DT_PROMPT="+msg)
	return err == nil
}

func info(ctx context.Context, title, msg string) {
	osa(ctx, `display dialog (system attribute "DT_PROMPT") with title (system attribute "DT_TITLE") buttons {"OK"} default button "OK"`, "DT_TITLE="+title, "DT_PROMPT="+msg)
}

func notice(title, msg string) func() {
	osa(context.Background(), `display notification (system attribute "DT_PROMPT") with title (system attribute "DT_TITLE")`, "DT_TITLE="+title, "DT_PROMPT="+msg)
	return func() {}
}
