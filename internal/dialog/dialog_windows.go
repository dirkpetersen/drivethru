package dialog

import (
	"context"
	"os"
	"os/exec"
	"strings"
	"syscall"

	"golang.org/x/sys/windows"
)

// askScript is a WinForms input box. It reads its text from environment
// variables, so no user text is ever parsed as PowerShell.
const askScript = `Add-Type -AssemblyName System.Windows.Forms
Add-Type -AssemblyName System.Drawing
[System.Windows.Forms.Application]::EnableVisualStyles()
$f = New-Object System.Windows.Forms.Form
$f.Text = $env:DT_TITLE; $f.TopMost = $true; $f.FormBorderStyle = 'FixedDialog'
$f.MaximizeBox = $false; $f.MinimizeBox = $false; $f.StartPosition = 'CenterScreen'
$f.AutoSize = $true; $f.AutoSizeMode = 'GrowAndShrink'; $f.Padding = 12
$l = New-Object System.Windows.Forms.Label
$l.Text = $env:DT_PROMPT; $l.AutoSize = $true; $l.MaximumSize = New-Object System.Drawing.Size(460,0)
$l.Location = New-Object System.Drawing.Point(12,12)
$f.Controls.Add($l)
$y = $l.PreferredSize.Height + 24
$t = New-Object System.Windows.Forms.TextBox
$t.Text = $env:DT_DEFAULT; $t.Width = 460; $t.Location = New-Object System.Drawing.Point(12,$y)
if ($env:DT_SECRET -eq '1') { $t.UseSystemPasswordChar = $true }
$f.Controls.Add($t)
$ok = New-Object System.Windows.Forms.Button
$ok.Text = 'OK'; $ok.DialogResult = 'OK'; $ok.Location = New-Object System.Drawing.Point(316,($y+36))
$ca = New-Object System.Windows.Forms.Button
$ca.Text = 'Cancel'; $ca.DialogResult = 'Cancel'; $ca.Location = New-Object System.Drawing.Point(397,($y+36))
$f.Controls.Add($ok); $f.Controls.Add($ca); $f.AcceptButton = $ok; $f.CancelButton = $ca
$f.Add_Shown({ $f.Activate(); $t.Focus() })
if ($f.ShowDialog() -ne 'OK') { exit 1 }
[Console]::OutputEncoding = [System.Text.Encoding]::UTF8
[Console]::Out.Write($t.Text)`

func ask(ctx context.Context, title, prompt, def string, secret bool) (string, error) {
	cmd := exec.CommandContext(ctx, "powershell.exe", "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-Command", askScript)
	s := "0"
	if secret {
		s = "1"
	}
	cmd.Env = append(os.Environ(), "DT_TITLE="+title, "DT_PROMPT="+prompt, "DT_DEFAULT="+def, "DT_SECRET="+s)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
	out, err := cmd.Output()
	if err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		return "", ErrCanceled
	}
	return strings.TrimRight(string(out), "\r\n"), nil
}

func messageBox(title, msg string, flags uint32) int32 {
	t, _ := windows.UTF16PtrFromString(title)
	m, _ := windows.UTF16PtrFromString(msg)
	r, _ := windows.MessageBox(0, m, t, flags|windows.MB_TOPMOST|windows.MB_SETFOREGROUND)
	return r
}

func confirm(_ context.Context, title, msg string) bool {
	return messageBox(title, msg, windows.MB_YESNO|windows.MB_ICONQUESTION) == 6 // IDYES
}

func info(_ context.Context, title, msg string) {
	messageBox(title, msg, windows.MB_OK|windows.MB_ICONINFORMATION)
}

const noticeScript = `Add-Type -AssemblyName System.Windows.Forms
[System.Windows.Forms.Application]::EnableVisualStyles()
$f = New-Object System.Windows.Forms.Form
$f.Text = $env:DT_TITLE; $f.TopMost = $true; $f.FormBorderStyle = 'FixedDialog'
$f.MaximizeBox = $false; $f.MinimizeBox = $false; $f.StartPosition = 'CenterScreen'
$f.AutoSize = $true; $f.AutoSizeMode = 'GrowAndShrink'; $f.Padding = 16
$l = New-Object System.Windows.Forms.Label
$l.Text = $env:DT_PROMPT; $l.AutoSize = $true; $l.MaximumSize = New-Object System.Drawing.Size(460,0)
$f.Controls.Add($l)
[void]$f.ShowDialog()`

func notice(title, msg string) func() {
	cmd := exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-Command", noticeScript)
	cmd.Env = append(os.Environ(), "DT_TITLE="+title, "DT_PROMPT="+msg)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
	return startNotice(cmd)
}
