// Package mail opens a draft with an attachment in the user's mail program. It
// never sends anything.
package mail

import (
	"context"
	"time"
)

// Draft shows a new message with the file attached. An error means that no
// mail program on this computer can do that.
func Draft(ctx context.Context, subject, body, file string) error {
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	return draft(ctx, subject, body, file)
}
