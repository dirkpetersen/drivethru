package dialog

import (
	"context"
	"os"
	"os/exec"
	"strconv"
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
$l.Location = New-Object System.Drawing.Point(12,12); $l.UseMnemonic = $false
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
[Console]::OutputEncoding = New-Object System.Text.UTF8Encoding($false)
[Console]::Out.Write($t.Text)`

// formCommand runs a WinForms script without a console window. It must not
// set HideWindow: Windows applies that to the first window the program shows,
// which here is the dialog itself, so the dialog would be invisible.
func formCommand(ctx context.Context, script string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, "powershell.exe", "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-Command", script)
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NO_WINDOW}
	return cmd
}

func ask(ctx context.Context, title, prompt, def string, secret bool) (string, error) {
	cmd := formCommand(ctx, askScript)
	s := "0"
	if secret {
		s = "1"
	}
	cmd.Env = append(os.Environ(), "DT_TITLE="+title, "DT_PROMPT="+prompt, "DT_DEFAULT="+def, "DT_SECRET="+s)
	out, err := cmd.Output()
	if err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		return "", ErrCanceled
	}
	return strings.TrimRight(string(out), "\r\n"), nil
}

// editScript is a WinForms dialog with a text box per field. Labels and
// values come from DT_L0, DT_V0 and so on; the answer has one line per field.
const editScript = `Add-Type -AssemblyName System.Windows.Forms
Add-Type -AssemblyName System.Drawing
[System.Windows.Forms.Application]::EnableVisualStyles()
$f = New-Object System.Windows.Forms.Form
$f.Text = $env:DT_TITLE; $f.TopMost = $true; $f.FormBorderStyle = 'FixedDialog'
$f.MaximizeBox = $false; $f.MinimizeBox = $false; $f.StartPosition = 'CenterScreen'
$f.AutoSize = $true; $f.AutoSizeMode = 'GrowAndShrink'; $f.Padding = 12
$g = New-Object System.Windows.Forms.TableLayoutPanel
$g.AutoSize = $true; $g.ColumnCount = 1; $g.Location = New-Object System.Drawing.Point(12,8)
$boxes = @()
for ($i = 0; $i -lt [int]$env:DT_COUNT; $i++) {
  $l = New-Object System.Windows.Forms.Label
  $l.Text = [Environment]::GetEnvironmentVariable("DT_L$i"); $l.AutoSize = $true; $l.UseMnemonic = $false
  $l.MaximumSize = New-Object System.Drawing.Size(460,0); $l.Margin = New-Object System.Windows.Forms.Padding(0,8,0,2)
  $t = New-Object System.Windows.Forms.TextBox
  $t.Text = [Environment]::GetEnvironmentVariable("DT_V$i"); $t.Width = 460; $t.AccessibleName = $l.Text
  $t.UseSystemPasswordChar = [Environment]::GetEnvironmentVariable("DT_S$i") -eq '1'
  $t.Margin = New-Object System.Windows.Forms.Padding(0,0,0,2)
  $g.Controls.Add($l); $g.Controls.Add($t); $boxes += $t
}
$b = New-Object System.Windows.Forms.FlowLayoutPanel
$b.AutoSize = $true; $b.FlowDirection = 'RightToLeft'; $b.Anchor = 'Right'
$b.Margin = New-Object System.Windows.Forms.Padding(0,12,0,0)
$ca = New-Object System.Windows.Forms.Button
$ca.Text = 'Cancel'; $ca.DialogResult = 'Cancel'; $ca.TabIndex = 1
$ok = New-Object System.Windows.Forms.Button
$ok.Text = 'Save'; $ok.DialogResult = 'OK'; $ok.TabIndex = 0
$b.Controls.Add($ca); $b.Controls.Add($ok); $g.Controls.Add($b)
$f.Controls.Add($g); $f.AcceptButton = $ok; $f.CancelButton = $ca
$f.Add_Shown({ $f.Activate(); $boxes[0].Focus() })
if ($f.ShowDialog() -ne 'OK') { exit 1 }
[Console]::OutputEncoding = New-Object System.Text.UTF8Encoding($false)
foreach ($t in $boxes) { [Console]::Out.Write($t.Text + "` + "`n" + `") }`

func form(ctx context.Context, title string, fields []Field) ([]string, error) {
	cmd := formCommand(ctx, editScript)
	cmd.Env = append(os.Environ(), "DT_TITLE="+title, "DT_COUNT="+strconv.Itoa(len(fields)))
	for i, f := range fields {
		n := strconv.Itoa(i)
		cmd.Env = append(cmd.Env, "DT_L"+n+"="+f.Label, "DT_V"+n+"="+f.Value)
		if f.Secret {
			cmd.Env = append(cmd.Env, "DT_S"+n+"=1")
		}
	}
	out, err := cmd.Output()
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, ErrCanceled
	}
	return splitForm(string(out), "\n", len(fields))
}

// chooseScript is a WinForms list. The items come on stdin, one per line,
// because they can be longer than environment variables may be.
const chooseScript = `Add-Type -AssemblyName System.Windows.Forms
Add-Type -AssemblyName System.Drawing
[System.Windows.Forms.Application]::EnableVisualStyles()
$in = New-Object System.IO.StreamReader([Console]::OpenStandardInput(), (New-Object System.Text.UTF8Encoding($false)))
$items = $in.ReadToEnd().Split([char]10)
$f = New-Object System.Windows.Forms.Form
$f.Text = $env:DT_TITLE; $f.TopMost = $true; $f.MaximizeBox = $false; $f.MinimizeBox = $false
$f.StartPosition = 'CenterScreen'; $f.ClientSize = New-Object System.Drawing.Size(640,480); $f.Padding = 12
$l = New-Object System.Windows.Forms.Label
$l.Text = $env:DT_PROMPT; $l.AutoSize = $true; $l.MaximumSize = New-Object System.Drawing.Size(610,0); $l.UseMnemonic = $false
$l.Dock = 'Top'; $l.Padding = New-Object System.Windows.Forms.Padding(0,0,0,8)
$x = New-Object System.Windows.Forms.ListBox
$x.Dock = 'Fill'; $x.IntegralHeight = $false; $x.HorizontalScrollbar = $true
$x.Items.AddRange($items)
if ($x.Items.Count) { $x.SelectedIndex = 0 }
$b = New-Object System.Windows.Forms.FlowLayoutPanel
$b.Dock = 'Bottom'; $b.FlowDirection = 'RightToLeft'; $b.AutoSize = $true; $b.Padding = New-Object System.Windows.Forms.Padding(0,8,0,0)
$ca = New-Object System.Windows.Forms.Button
$ca.Text = 'Cancel'; $ca.DialogResult = 'Cancel'
$ok = New-Object System.Windows.Forms.Button
$ok.Text = 'OK'; $ok.DialogResult = 'OK'
$b.Controls.Add($ca); $b.Controls.Add($ok)
$f.Controls.Add($x); $f.Controls.Add($l); $f.Controls.Add($b); $f.AcceptButton = $ok; $f.CancelButton = $ca
$x.Add_DoubleClick({ $f.DialogResult = 'OK' })
$f.Add_Shown({ $f.Activate(); $x.Focus() })
if ($f.ShowDialog() -ne 'OK') { exit 1 }
[Console]::Out.Write($x.SelectedIndex)`

func choose(ctx context.Context, title, msg string, items []string) (string, error) {
	cmd := formCommand(ctx, chooseScript)
	cmd.Env = append(os.Environ(), "DT_TITLE="+title, "DT_PROMPT="+msg)
	cmd.Stdin = strings.NewReader(strings.Join(items, "\n"))
	out, err := cmd.Output()
	if err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		return "", ErrCanceled
	}
	return string(out), nil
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

func warn(_ context.Context, title, msg string) bool {
	return messageBox(title, msg, windows.MB_YESNO|windows.MB_ICONWARNING|windows.MB_DEFBUTTON2) == 6 // IDYES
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
	cmd := formCommand(context.Background(), noticeScript)
	cmd.Env = append(os.Environ(), "DT_TITLE="+title, "DT_PROMPT="+msg)
	return startNotice(cmd)
}
