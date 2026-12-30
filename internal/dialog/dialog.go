// Package dialog shows small native dialogs: a text question, a yes/no
// question and a message. Windows uses WinForms through PowerShell and
// MessageBox, macOS uses osascript, Linux uses zenity or kdialog. Text goes
// to the helper programs as arguments or environment variables, never
// through a shell, and answers come back on stdout, never through a file.
package dialog

import (
	"context"
	"errors"
	"strconv"
	"strings"
)

// ErrCanceled means the user closed the dialog or chose Cancel.
var ErrCanceled = errors.New("canceled")

// Ask shows a question with a text field. secret hides what is typed.
func Ask(ctx context.Context, title, prompt, def string, secret bool) (string, error) {
	return ask(ctx, title, prompt, def, secret)
}

// Field is one line of a Form.
type Field struct {
	Label  string
	Value  string // the current value
	Secret bool   // hide what is typed
}

// Form shows all fields in one dialog and returns their new values, in order.
// (With kdialog, which has no such dialog, it asks for one after the other.)
func Form(ctx context.Context, title string, fields []Field) ([]string, error) {
	return form(ctx, title, fields)
}

// Choose shows a list and returns the index of the item the user picked.
func Choose(ctx context.Context, title, msg string, items []string) (int, error) {
	out, err := choose(ctx, title, msg, items)
	if err != nil {
		return 0, err
	}
	n, err := strconv.Atoi(strings.TrimSpace(out))
	if err != nil || n < 0 || n >= len(items) { // closed without a choice
		return 0, ErrCanceled
	}
	return n, nil
}

// Confirm shows a yes/no question and reports whether the user chose yes.
func Confirm(ctx context.Context, title, msg string) bool { return confirm(ctx, title, msg) }

// Warn shows a warning as a yes/no question. No is the default.
func Warn(ctx context.Context, title, msg string) bool { return warn(ctx, title, msg) }

// Info shows a message with an OK button and waits until it is closed.
func Info(ctx context.Context, title, msg string) { info(ctx, title, msg) }

// ErrNoTool means Linux has neither zenity nor kdialog installed.
var ErrNoTool = errors.New("no dialog program found: install zenity or kdialog")

// Notice shows msg without waiting for the user, for example "approve the
// sign-in on your phone". The returned function closes it (where the OS
// allows; a macOS notification closes by itself).
func Notice(title, msg string) (closeNotice func()) { return notice(title, msg) }
