package managed

import (
	"context"
	"fmt"
	"os/exec"
)

var rules = []rule{
	{"enrolled in device management (MDM)", enrolled},
	{"Platform SSO", func(ctx context.Context) (bool, error) { return OrgAccount(ctx), nil }},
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

// OrgAccount reports whether the name of the signed-in user is the one the
// organization gave them: with Platform SSO it is. Without it, Macs have
// local accounts, also when they are managed (owner, 2026-12-29).
func OrgAccount(ctx context.Context) bool {
	return platformSSO(output(ctx, "/usr/bin/app-sso", "platform", "-s"))
}

func enrolled(ctx context.Context) (bool, error) {
	out, err := exec.CommandContext(ctx, "/usr/bin/profiles", "status", "-type", "enrollment").Output()
	if err != nil {
		return false, fmt.Errorf("asking macOS for the MDM enrollment: %w", err)
	}
	return mdmEnrolled(string(out)), nil
}
