package managed

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"strings"
)

var rules = []rule{
	{"joined to a domain", domainJoined},
	{"Defender for Endpoint", func(ctx context.Context) (bool, error) {
		return defenderOrg(output(ctx, "/opt/microsoft/mdatp/sbin/wdavdaemonclient", "health", "--field", "org_id")), nil
	}},
}

// OrgAccount reports whether the name of the signed-in user is the one the
// organization gave them: the computer is joined to a domain and the user is
// not a local one.
func OrgAccount(ctx context.Context) bool {
	b, err := os.ReadFile("/etc/passwd")
	if err != nil || localUser(string(b), os.Getuid()) {
		return false
	}
	ok, err := domainJoined(ctx)
	return ok && err == nil
}

// domainJoined: the computer is joined to a domain (Active Directory, FreeIPA)
// through realmd. The fixed paths keep a program in the user's PATH from
// answering instead.
func domainJoined(ctx context.Context) (bool, error) {
	for _, p := range []string{"/usr/sbin/realm", "/usr/bin/realm"} {
		out, err := exec.CommandContext(ctx, p, "list", "--name-only").Output()
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return false, fmt.Errorf("asking realmd for the domain: %w", err)
		}
		return strings.TrimSpace(string(out)) != "", nil
	}
	return false, nil // no realmd: not joined with it
}
