package mail

import (
	"context"
	"os"
	"os/exec"
	"syscall"

	"golang.org/x/sys/windows"
)

// script needs classic Outlook. The new Outlook has no way to do this.
const script = `$ErrorActionPreference = 'Stop'
$m = (New-Object -ComObject Outlook.Application).CreateItem(0)
$m.Subject = $env:DT_SUBJECT; $m.Body = $env:DT_BODY
[void]$m.Attachments.Add($env:DT_FILE)
$m.Display()`

func draft(ctx context.Context, subject, body, file string) error {
	cmd := exec.CommandContext(ctx, "powershell.exe", "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-Command", script)
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NO_WINDOW}
	cmd.Env = append(os.Environ(), "DT_SUBJECT="+subject, "DT_BODY="+body, "DT_FILE="+file)
	return cmd.Run()
}
