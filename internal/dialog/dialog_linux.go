package dialog

import (
	"context"
	"os/exec"
	"strings"
)

// tool returns "zenity" or "kdialog", whichever is installed ("" if none).
func tool() string {
	for _, t := range []string{"zenity", "kdialog"} {
		if _, err := exec.LookPath(t); err == nil {
			return t
		}
	}
	return ""
}

func run(ctx context.Context, args ...string) (string, error) {
	t := tool()
	if t == "" {
		return "", ErrNoTool
	}
	out, err := exec.CommandContext(ctx, t, args...).Output()
	if err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		return "", ErrCanceled
	}
	return strings.TrimRight(string(out), "\n"), nil
}

func ask(ctx context.Context, title, prompt, def string, secret bool) (string, error) {
	switch {
	case tool() == "kdialog" && secret:
		return run(ctx, "--title", title, "--password", prompt)
	case tool() == "kdialog":
		return run(ctx, "--title", title, "--inputbox", prompt, def)
	case secret:
		return run(ctx, "--password", "--title", title+": "+prompt)
	}
	return run(ctx, "--entry", "--no-markup", "--title", title, "--text", prompt, "--entry-text", def)
}

func confirm(ctx context.Context, title, msg string) bool {
	var err error
	if tool() == "kdialog" {
		_, err = run(ctx, "--title", title, "--yesno", msg)
	} else {
		_, err = run(ctx, "--question", "--no-markup", "--title", title, "--text", msg)
	}
	return err == nil
}

func info(ctx context.Context, title, msg string) {
	if tool() == "kdialog" {
		run(ctx, "--title", title, "--msgbox", msg)
		return
	}
	run(ctx, "--info", "--no-markup", "--title", title, "--text", msg)
}

func notice(title, msg string) func() {
	switch tool() {
	case "zenity":
		return startNotice(exec.Command("zenity", "--info", "--no-markup", "--title", title, "--text", msg))
	case "kdialog":
		return startNotice(exec.Command("kdialog", "--title", title, "--msgbox", msg))
	}
	if _, err := exec.LookPath("notify-send"); err == nil {
		exec.Command("notify-send", title, msg).Run()
	}
	return func() {}
}
