package managed

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os/exec"
	"strings"
)

// managed: the computer is joined to a domain (Active Directory, FreeIPA)
// through realmd. The fixed paths keep a program in the user's PATH from
// answering instead.
func managed(ctx context.Context) (bool, error) {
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
