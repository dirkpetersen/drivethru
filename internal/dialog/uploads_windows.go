package dialog

import (
	"context"
	"os"
)

// talkScript lets a WinForms script ask DriveThru with lines on stdout. It
// looks for the answer with a timer, so the window never freezes. DriveThru
// can also send a line by itself: $st.read is always waiting for one.
const talkScript = `Add-Type -AssemblyName System.Windows.Forms
Add-Type -AssemblyName System.Drawing
[System.Windows.Forms.Application]::EnableVisualStyles()
$utf = New-Object System.Text.UTF8Encoding($false)
$reader = New-Object System.IO.StreamReader([Console]::OpenStandardInput(), $utf)
$writer = New-Object System.IO.StreamWriter([Console]::OpenStandardOutput(), $utf)
$writer.AutoFlush = $true; $writer.NewLine = "` + "`n" + `"
`

const uploadsScript = talkScript + `$st = @{ read = $reader.ReadLineAsync(); task = $false; wait = 0; shown = '' }
$f = New-Object System.Windows.Forms.Form
$f.Text = $env:DT_TITLE; $f.StartPosition = 'CenterScreen'; $f.Padding = 10
$f.ClientSize = New-Object System.Drawing.Size(860,420); $f.MinimumSize = New-Object System.Drawing.Size(560,300)
$note = New-Object System.Windows.Forms.Label
$note.Dock = 'Top'; $note.Height = 44; $note.UseMnemonic = $false; $note.Text = 'Looking for waiting files...'
$files = New-Object System.Windows.Forms.ListView
$files.Dock = 'Fill'; $files.View = 'Details'; $files.FullRowSelect = $true; $files.ShowItemToolTips = $true; $files.AccessibleName = 'Waiting files'
[void]$files.Columns.Add('File', 380); [void]$files.Columns.Add('Size', 90); [void]$files.Columns.Add('State', 350)
$b = New-Object System.Windows.Forms.FlowLayoutPanel
$b.Dock = 'Bottom'; $b.FlowDirection = 'RightToLeft'; $b.AutoSize = $true; $b.Padding = New-Object System.Windows.Forms.Padding(0,8,0,0)
$close = New-Object System.Windows.Forms.Button
$close.Text = 'Close'; $close.AutoSize = $true
$now = New-Object System.Windows.Forms.Button
$now.Text = '&Upload now'; $now.AutoSize = $true; $now.Enabled = $false
$b.Controls.Add($close); $b.Controls.Add($now)
$f.Controls.Add($files); $f.Controls.Add($note); $f.Controls.Add($b); $f.CancelButton = $close
function Send-Request($line) { $st.task = $true; $writer.WriteLine($line) }
function Show-Queue($line) {
  if ($line -eq $st.shown) { return }
  $st.shown = $line
  $r = $line.Split([char]30)
  $note.Text = $r[0]; $now.Enabled = $r[1] -eq '1'
  $top = 0; if ($files.TopItem) { $top = $files.TopItem.Index }
  $files.BeginUpdate(); $files.Items.Clear()
  for ($i = 2; $i -lt $r.Length; $i++) {
    $e = $r[$i].Split([char]31)
    $it = New-Object System.Windows.Forms.ListViewItem(,[string[]]@($e[0], $e[1], $e[2])); $it.ToolTipText = $e[2]
    if ($e[3] -eq '1') { $it.ForeColor = [System.Drawing.Color]::Firebrick }
    [void]$files.Items.Add($it)
  }
  $files.EndUpdate()
  if ($top -gt 0 -and $files.Items.Count) { $files.TopItem = $files.Items[[Math]::Min($top, $files.Items.Count - 1)] }
}
$now.Add_Click({ if (-not $st.task) { Send-Request 'now' } })
$close.Add_Click({ $f.Close() })
$timer = New-Object System.Windows.Forms.Timer
$timer.Interval = 50
$timer.Add_Tick({
  if ($st.read.IsCompleted) {
    $t = $st.read
    if ($t.IsFaulted -or $null -eq $t.Result) { $f.Close(); return }
    $st.read = $reader.ReadLineAsync(); $st.task = $false; $st.wait = 20
    Show-Queue $t.Result
    return
  }
  if (-not $st.task) { $st.wait--; if ($st.wait -le 0) { Send-Request 'list' } }
})
$f.Add_Shown({ $f.TopMost = $true; $f.Activate(); $f.TopMost = $false; $timer.Start() })
`

func uploads(ctx context.Context, win *Window, title string, answer Answer) error {
	return uploadsWith(ctx, win, uploadsScript+browseRun, title, answer)
}

func uploadsWith(ctx context.Context, win *Window, script, title string, answer Answer) error {
	cmd := formCommand(ctx, script)
	cmd.Env = append(os.Environ(), "DT_TITLE="+title)
	return converse(ctx, win, cmd, answer)
}
