package mail

import (
	"context"
	"os/exec"
)

// script asks macOS for the mail program that can take an attachment.
const script = `ObjC.import('AppKit');
function run(argv) {
  const app = $.NSApplication.sharedApplication;
  app.setActivationPolicy($.NSApplicationActivationPolicyAccessory);
  const s = $.NSSharingService.sharingServiceNamed($.NSSharingServiceNameComposeEmail);
  const items = $([$(argv[1]), $.NSURL.fileURLWithPath(argv[2])]);
  if (s.isNil() || !s.canPerformWithItems(items)) throw new Error('no mail program');
  s.subject = argv[0];
  s.performWithItems(items);
  $.NSRunLoop.currentRunLoop.runUntilDate($.NSDate.dateWithTimeIntervalSinceNow(5));
}`

func draft(ctx context.Context, subject, body, file string) error {
	return exec.CommandContext(ctx, "osascript", "-l", "JavaScript", "-e", script, subject, body, file).Run()
}
