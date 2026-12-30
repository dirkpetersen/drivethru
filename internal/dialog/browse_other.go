//go:build !windows

package dialog

import (
	"context"
	"errors"
)

// HasBrowse: osascript, zenity and kdialog have no folder tree that a program
// can fill.
const HasBrowse = false

func browse(context.Context, *Window, string, string, Answer) error {
	return errors.ErrUnsupported
}

func uploads(context.Context, *Window, string, Answer) error { return errors.ErrUnsupported }

func front(uint32) bool { return false }
