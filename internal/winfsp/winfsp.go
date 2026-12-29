// Package winfsp finds WinFsp, which Windows needs to show a drive, and
// installs the newest release from GitHub when the user agrees.
package winfsp

import (
	"context"
	"fmt"
	"strings"

	"github.com/dirkpetersen/drivethru/internal/release"
)

// Download saves the newest WinFsp MSI in dir and returns its path.
func Download(ctx context.Context, dir string) (string, error) {
	r, err := release.Latest(ctx, "winfsp/winfsp")
	if err != nil {
		return "", fmt.Errorf("finding the newest WinFsp: %w", err)
	}
	return r.Download(ctx, dir, func(name string) bool { return strings.HasSuffix(strings.ToLower(name), ".msi") })
}
