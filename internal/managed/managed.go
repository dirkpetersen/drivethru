// Package managed limits the Enterprise edition, which is the default build, to
// computers that an organization manages. The standard edition (build tag
// "standard") runs anywhere.
package managed

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
)

// ErrNotManaged means the Enterprise edition runs on a computer that no
// organization manages.
var ErrNotManaged = errors.New("this is the Enterprise edition of DriveThru. It can only be installed on a computer that your organization manages, and this one is not. Ask your IT department for help")

// Check returns nil when this edition may be installed and run here. The
// Enterprise edition refuses when it cannot find out. It only looks at local
// state, so it works without a network.
func Check(ctx context.Context) error {
	if !Enterprise {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	return verdict(managed(ctx))
}

func verdict(ok bool, err error) error {
	if err != nil {
		return fmt.Errorf("DriveThru Enterprise could not find out whether your organization manages this computer: %w", err)
	}
	if !ok {
		return ErrNotManaged
	}
	return nil
}

// mdmEnrolled reads the output of "profiles status -type enrollment" (macOS).
func mdmEnrolled(out string) bool {
	for _, l := range strings.Split(out, "\n") {
		k, v, ok := strings.Cut(l, ":")
		if ok && strings.EqualFold(strings.TrimSpace(k), "MDM enrollment") {
			return strings.HasPrefix(strings.ToLower(strings.TrimSpace(v)), "yes")
		}
	}
	return false
}
