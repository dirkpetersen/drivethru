package managed

import (
	"context"
	"fmt"
	"os/exec"
)

// managed: the Mac is enrolled in device management (MDM).
func managed(ctx context.Context) (bool, error) {
	out, err := exec.CommandContext(ctx, "/usr/bin/profiles", "status", "-type", "enrollment").Output()
	if err != nil {
		return false, fmt.Errorf("asking macOS for the MDM enrollment: %w", err)
	}
	return mdmEnrolled(string(out)), nil
}
