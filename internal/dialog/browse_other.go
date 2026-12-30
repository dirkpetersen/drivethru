//go:build !windows

package dialog

import (
	"context"
	"errors"
)

// HasBrowse: osascript, zenity and kdialog have no folder tree that a program
// can fill.
const HasBrowse = false

func browse(context.Context, string, string, func(string) string) error {
	return errors.ErrUnsupported
}
