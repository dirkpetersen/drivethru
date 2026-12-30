package mail

import (
	"context"
	"os/exec"
)

func draft(ctx context.Context, subject, body, file string) error {
	return exec.CommandContext(ctx, "xdg-email", "--utf8", "--subject", subject, "--body", body, "--attach", file).Run()
}
