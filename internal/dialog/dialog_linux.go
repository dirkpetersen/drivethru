package dialog

import (
	"context"
	"html"
	"os/exec"
	"strconv"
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

func warn(ctx context.Context, title, msg string) bool {
	var err error
	if tool() == "kdialog" {
		_, err = run(ctx, "--title", title, "--warningyesno", msg)
	} else {
		_, err = run(ctx, "--question", "--no-markup", "--default-cancel", "--icon-name", "dialog-warning", "--title", title, "--text", msg)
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

// form: zenity cannot fill in the current values, so the labels show them: an
// empty field keeps its value and "-" clears it.
func form(ctx context.Context, title string, fields []Field) ([]string, error) {
	if tool() == "kdialog" {
		var out []string
		for _, f := range fields {
			v, err := ask(ctx, title, f.Label, f.Value, f.Secret)
			if err != nil {
				return nil, err
			}
			out = append(out, v)
		}
		return out, nil
	}
	const sep = "\x1f"
	args := []string{"--forms", "--title", title, "--separator", sep, "--text", "Leave a field empty to keep the value in [ ]. Enter - to clear it."}
	for _, f := range fields {
		if f.Secret {
			args = append(args, "--add-password", f.Label)
			continue
		}
		args = append(args, "--add-entry", f.Label+" ["+f.Value+"]")
	}
	s, err := run(ctx, args...)
	if err != nil {
		return nil, err
	}
	out, err := splitForm(s, sep, len(fields))
	if err != nil {
		return nil, err
	}
	for i, v := range out {
		switch strings.TrimSpace(v) {
		case "":
			out[i] = fields[i].Value
		case "-":
			out[i] = ""
		}
	}
	return out, nil
}

func choose(ctx context.Context, title, msg string, items []string) (string, error) {
	args := []string{"--title", title, "--menu", msg}
	if tool() != "kdialog" {
		args = []string{"--list", "--title", title, "--text", html.EscapeString(msg), "--width", "640", "--height", "480",
			"--hide-header", "--column", "n", "--column", "name", "--hide-column", "1", "--print-column", "1"}
	}
	for i, it := range items {
		args = append(args, strconv.Itoa(i), it)
	}
	return run(ctx, args...)
}
