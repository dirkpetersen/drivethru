package managed

import (
	"context"
	"fmt"
	"os/exec"
)

var rules = []rule{
	{"enrolled in device management (MDM)", enrolled},
	{"Platform SSO", func(ctx context.Context) (bool, error) {
		return platformSSO(output(ctx, "/usr/bin/app-sso", "platform", "-s")), nil
	}},
	{"Jamf", func(ctx context.Context) (bool, error) {
		return agentRuns(output(ctx, "/bin/ps", "-axo", "comm="), "/library/application support/jamf/", "jamf"), nil
	}},
	{"Intune", func(ctx context.Context) (bool, error) {
		return agentRuns(output(ctx, "/bin/ps", "-axo", "comm="), "/library/intune/", "intunemdm"), nil
	}},
	{"Defender for Endpoint", func(ctx context.Context) (bool, error) {
		return defenderOrg(output(ctx, "/Applications/Microsoft Defender.app/Contents/MacOS/wdavdaemonclient", "health", "--field", "org_id")), nil
	}},
}

func enrolled(ctx context.Context) (bool, error) {
	out, err := exec.CommandContext(ctx, "/usr/bin/profiles", "status", "-type", "enrollment").Output()
	if err != nil {
		return false, fmt.Errorf("asking macOS for the MDM enrollment: %w", err)
	}
	return mdmEnrolled(string(out)), nil
}
