//go:build !windows

package winfsp

import "context"

// Installed is true: only Windows needs WinFsp.
func Installed() bool { return true }

// Install does nothing outside Windows.
func Install(context.Context, string) error { return nil }

// Elevated is only asked on Windows.
func Elevated() bool { return false }

// InstallQuiet does nothing outside Windows.
func InstallQuiet(context.Context, string) error { return nil }
