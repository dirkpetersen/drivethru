// Package managed limits the Enterprise edition, which is the default build, to
// computers that an organization manages. The standard edition (build tag
// "standard") runs anywhere.
package managed

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"regexp"
	"strconv"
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

// rule is one sign that an organization manages this computer. Each OS has its
// list, rules (owner, 2026-12-29).
type rule struct {
	name string
	ok   func(context.Context) (bool, error)
}

// managed reports whether at least one rule applies. A rule that fails counts
// only when no other one applies.
func managed(ctx context.Context) (bool, error) {
	name, err := firstOf(ctx, rules)
	return name != "", err
}

// firstOf returns the name of the first rule that applies, or "".
func firstOf(ctx context.Context, rules []rule) (string, error) {
	var errs []error
	for _, r := range rules {
		ok, err := r.ok(ctx)
		if err != nil {
			errs = append(errs, err)
		} else if ok {
			return r.name, nil
		}
	}
	return "", errors.Join(errs...)
}

// output runs a program and returns what it prints, or "" when it is missing,
// fails or takes too long: then the thing asked about is not running here.
func output(ctx context.Context, path string, args ...string) string {
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, path, args...).Output()
	if err != nil {
		return ""
	}
	return string(out)
}

var orgID = regexp.MustCompile(`^"?[0-9a-fA-F]{8}(-[0-9a-fA-F]{4}){3}-[0-9a-fA-F]{12}"?$`)

// defenderOrg reads the output of "mdatp health --field org_id" (macOS and
// Linux). Defender for Endpoint answers only while it runs, and has an
// organization only when it is onboarded; Defender for home users has none.
func defenderOrg(out string) bool { return orgID.MatchString(strings.TrimSpace(out)) }

// platformSSO reads the output of "app-sso platform -s" (macOS): each section
// is JSON, or (null) when Platform SSO is not configured.
func platformSSO(out string) bool {
	l := strings.ToLower(out)
	for _, section := range []string{"device configuration:", "login configuration:"} {
		if _, rest, ok := strings.Cut(l, section); ok && strings.HasPrefix(strings.TrimSpace(rest), "{") {
			return true
		}
	}
	return false
}

// agentRuns looks in the output of "ps -axo comm=" (macOS) for a program of
// Jamf or Intune. Only administrators can put programs in /Library.
func agentRuns(ps, folder, program string) bool {
	for _, p := range strings.Split(ps, "\n") {
		p = strings.ToLower(strings.TrimSpace(p))
		if strings.HasPrefix(p, folder) && strings.HasPrefix(p[strings.LastIndex(p, "/")+1:], program) {
			return true
		}
	}
	return false
}

// localUser looks for the user ID uid in the text of /etc/passwd (Linux).
func localUser(passwd string, uid int) bool {
	for _, l := range strings.Split(passwd, "\n") {
		if f := strings.Split(l, ":"); len(f) > 2 && f[2] == strconv.Itoa(uid) {
			return true
		}
	}
	return false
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
