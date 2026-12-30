package dialog

import (
	"context"
	"os"
	"os/exec"
	"strings"
)

// osa runs an AppleScript that reads its text from environment variables
// (system attribute), so no user text is parsed as AppleScript.
func osa(ctx context.Context, script string, env ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "osascript", "-e", script)
	cmd.Env = append(os.Environ(), env...)
	out, err := cmd.Output()
	if err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		return "", ErrCanceled
	}
	return strings.TrimRight(string(out), "\n"), nil
}

func ask(ctx context.Context, title, prompt, def string, secret bool) (string, error) {
	s := `text returned of (display dialog (system attribute "DT_PROMPT") default answer (system attribute "DT_DEFAULT") with title (system attribute "DT_TITLE")`
	if secret {
		s += " with hidden answer"
	}
	return osa(ctx, s+")", "DT_TITLE="+title, "DT_PROMPT="+prompt, "DT_DEFAULT="+def)
}

func confirm(ctx context.Context, title, msg string) bool {
	_, err := osa(ctx, `display dialog (system attribute "DT_PROMPT") with title (system attribute "DT_TITLE") buttons {"No", "Yes"} default button "Yes" cancel button "No"`, "DT_TITLE="+title, "DT_PROMPT="+msg)
	return err == nil
}

func warn(ctx context.Context, title, msg string) bool {
	_, err := osa(ctx, `display dialog (system attribute "DT_PROMPT") with title (system attribute "DT_TITLE") buttons {"Yes", "No"} default button "No" cancel button "No" with icon caution`, "DT_TITLE="+title, "DT_PROMPT="+msg)
	return err == nil
}

func info(ctx context.Context, title, msg string) {
	osa(ctx, `display dialog (system attribute "DT_PROMPT") with title (system attribute "DT_TITLE") buttons {"OK"} default button "OK"`, "DT_TITLE="+title, "DT_PROMPT="+msg)
}

func notice(title, msg string) func() {
	osa(context.Background(), `display notification (system attribute "DT_PROMPT") with title (system attribute "DT_TITLE")`, "DT_TITLE="+title, "DT_PROMPT="+msg)
	return func() {}
}

// editScript (JavaScript for Automation) shows an alert with a text field per
// value. Its arguments are the title, then label, value and "secret" or "" of
// each field.
const editScript = `ObjC.import('Cocoa');
function run(argv) {
  const app = $.NSApplication.sharedApplication;
  app.setActivationPolicy($.NSApplicationActivationPolicyAccessory);
  const n = (argv.length - 1) / 3, view = $.NSView.alloc.initWithFrame($.NSMakeRect(0, 0, 420, n * 50)), boxes = [];
  for (let i = 0; i < n; i++) {
    const y = (n - 1 - i) * 50;
    const l = $.NSTextField.labelWithString(argv[1 + 3 * i]);
    l.frame = $.NSMakeRect(0, y + 26, 420, 18);
    const t = (argv[3 + 3 * i] ? $.NSSecureTextField : $.NSTextField).alloc.initWithFrame($.NSMakeRect(0, y, 420, 24));
    t.stringValue = argv[2 + 3 * i];
    view.addSubview(l); view.addSubview(t); boxes.push(t);
  }
  for (let i = 0; i + 1 < n; i++) boxes[i].nextKeyView = boxes[i + 1];
  const a = $.NSAlert.alloc.init;
  a.messageText = argv[0];
  a.addButtonWithTitle('Save'); a.addButtonWithTitle('Cancel');
  a.accessoryView = view; a.window.initialFirstResponder = boxes[0];
  app.activateIgnoringOtherApps(true);
  if (a.runModal != 1000) throw new Error('canceled');
  return boxes.map(b => b.stringValue.js).join('\n');
}`

func form(ctx context.Context, title string, fields []Field) ([]string, error) {
	args := []string{"-l", "JavaScript", "-e", editScript, title}
	for _, f := range fields {
		secret := ""
		if f.Secret {
			secret = "secret"
		}
		args = append(args, f.Label, f.Value, secret)
	}
	out, err := exec.CommandContext(ctx, "osascript", args...).Output()
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, ErrCanceled
	}
	return splitForm(string(out), "\n", len(fields))
}

// chooseScript shows a list. Its arguments are title, text and the items,
// which must differ from each other.
const chooseScript = `function run(argv) {
  const app = Application.currentApplication();
  app.includeStandardAdditions = true;
  app.activate();
  const items = argv.slice(2);
  const r = app.chooseFromList(items, {withTitle: argv[0], withPrompt: argv[1], defaultItems: items.slice(0, 1)});
  return r === false ? '' : items.indexOf(r[0]);
}`

func choose(ctx context.Context, title, msg string, items []string) (string, error) {
	out, err := exec.CommandContext(ctx, "osascript", append([]string{"-l", "JavaScript", "-e", chooseScript, title, msg}, items...)...).Output()
	if err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		return "", ErrCanceled
	}
	return string(out), nil
}
