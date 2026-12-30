package dialog

import (
	"context"
	"os"
)

// HasBrowse says that Browse works on this system.
const HasBrowse = true

// browseScript is a WinForms window. It sends a request as a line on stdout
// and looks for the answer with a timer, so it never freezes. Names from the
// server are only shown: requests have numbers in their place.
const browseScript = `Add-Type -AssemblyName System.Windows.Forms
Add-Type -AssemblyName System.Drawing
[System.Windows.Forms.Application]::EnableVisualStyles()
$utf = New-Object System.Text.UTF8Encoding($false)
$reader = New-Object System.IO.StreamReader([Console]::OpenStandardInput(), $utf)
$writer = New-Object System.IO.StreamWriter([Console]::OpenStandardOutput(), $utf)
$writer.AutoFlush = $true; $writer.NewLine = "` + "`n" + `"
$st = @{ task = $null; next = $null; path = @(); file = ''; note = ''; versions = @(); want = $null }

$f = New-Object System.Windows.Forms.Form
$f.Text = $env:DT_TITLE; $f.StartPosition = 'CenterScreen'; $f.Padding = 10
$f.ClientSize = New-Object System.Drawing.Size(900,600); $f.MinimumSize = New-Object System.Drawing.Size(700,450)

$top = New-Object System.Windows.Forms.TableLayoutPanel
$top.Dock = 'Top'; $top.AutoSize = $true; $top.ColumnCount = 3
[void]$top.ColumnStyles.Add((New-Object System.Windows.Forms.ColumnStyle('AutoSize')))
[void]$top.ColumnStyles.Add((New-Object System.Windows.Forms.ColumnStyle('Percent', 100)))
[void]$top.ColumnStyles.Add((New-Object System.Windows.Forms.ColumnStyle('AutoSize')))
$pl = New-Object System.Windows.Forms.Label
$pl.Text = '&Path of a file or folder:'; $pl.AutoSize = $true; $pl.Anchor = 'Left'
$path = New-Object System.Windows.Forms.TextBox
$path.Dock = 'Fill'; $path.AccessibleName = 'Path of a file or folder'
$open = New-Object System.Windows.Forms.Button
$open.Text = '&Open'
$top.Controls.Add($pl, 0, 0); $top.Controls.Add($path, 1, 0); $top.Controls.Add($open, 2, 0)

$split = New-Object System.Windows.Forms.SplitContainer
$split.Dock = 'Fill'; $split.Size = New-Object System.Drawing.Size(880,480); $split.SplitterDistance = 300
$tree = New-Object System.Windows.Forms.TreeView
$tree.Dock = 'Fill'; $tree.HideSelection = $false; $tree.AccessibleName = 'Folders'
$split.Panel1.Controls.Add($tree)
$right = New-Object System.Windows.Forms.SplitContainer
$right.Dock = 'Fill'; $right.Orientation = 'Horizontal'; $right.Size = New-Object System.Drawing.Size(570,480); $right.SplitterDistance = 270
$files = New-Object System.Windows.Forms.ListView
$files.Dock = 'Fill'; $files.View = 'Details'; $files.FullRowSelect = $true; $files.HideSelection = $false
$files.MultiSelect = $false; $files.AccessibleName = 'Files with earlier versions'
[void]$files.Columns.Add('File with earlier versions', 380); [void]$files.Columns.Add('Versions', 70); [void]$files.Columns.Add('Now', 90)
$right.Panel1.Controls.Add($files)
$vl = New-Object System.Windows.Forms.Label
$vl.Text = 'Earlier versions, the newest first:'; $vl.Dock = 'Top'; $vl.AutoSize = $true; $vl.UseMnemonic = $false
$vl.Padding = New-Object System.Windows.Forms.Padding(0,4,0,4)
$versions = New-Object System.Windows.Forms.ListBox
$versions.Dock = 'Fill'; $versions.IntegralHeight = $false; $versions.HorizontalScrollbar = $true; $versions.AccessibleName = 'Earlier versions'
$right.Panel2.Controls.Add($versions); $right.Panel2.Controls.Add($vl)
$split.Panel2.Controls.Add($right)

$status = New-Object System.Windows.Forms.Label
$status.Dock = 'Bottom'; $status.AutoSize = $false; $status.Height = 36; $status.TextAlign = 'MiddleLeft'; $status.UseMnemonic = $false; $status.AutoEllipsis = $true
$b = New-Object System.Windows.Forms.FlowLayoutPanel
$b.Dock = 'Bottom'; $b.FlowDirection = 'RightToLeft'; $b.AutoSize = $true
function New-Button($text) {
  $n = New-Object System.Windows.Forms.Button
  $n.Text = $text; $n.AutoSize = $true; $n.Padding = New-Object System.Windows.Forms.Padding(6,2,6,2)
  $n
}
$close = New-Button 'Close'; $down = New-Button 'Save in &Downloads'; $replace = New-Button '&Replace the current file'; $copy = New-Button 'Save a &copy next to it'
$b.Controls.Add($close); $b.Controls.Add($down); $b.Controls.Add($replace); $b.Controls.Add($copy)
$f.Controls.Add($split); $f.Controls.Add($top); $f.Controls.Add($status); $f.Controls.Add($b)
$f.AcceptButton = $open; $f.CancelButton = $close

function Set-Buttons {
  $i = $versions.SelectedIndex; $how = ''
  if ($i -ge 0 -and -not $st.task) { $how = $st.versions[$i] }
  $copy.Enabled = $how.Contains('c'); $replace.Enabled = $how.Contains('r') -or $how.Contains('b'); $down.Enabled = $how.Contains('d')
  if ($how.Contains('b')) { $replace.Text = 'Put it &back' } else { $replace.Text = '&Replace the current file' }
}
function Send-Request($line, $wait, $next) {
  $st.next = $next; $st.task = $reader.ReadLineAsync(); $status.Text = $wait
  $f.UseWaitCursor = $true; $open.Enabled = $false; Set-Buttons
  $writer.WriteLine($line)
}
function New-Folder($id, $text) {
  $n = New-Object System.Windows.Forms.TreeNode($text)
  $n.Tag = @{ id = $id; loaded = $false; files = @(); note = '' }
  [void]$n.Nodes.Add('')
  $n
}
# Read-Folder fills $node and then runs $st.want.
function Read-Folder($node, $want) {
  $st.want = $want; $st.node = $node
  if ($node.Tag.loaded) { & $want $node; return }
  Send-Request ('folder ' + $node.Tag.id) 'Looking for earlier versions...' {
    param($r)
    $node = $st.node
    $node.Tag.loaded = $r[0] -ne 'error'; $node.Tag.note = $r[1]; $node.Tag.files = @()
    $tree.BeginUpdate(); $node.Nodes.Clear()
    for ($i = 2; $i -lt $r.Length; $i++) {
      $e = $r[$i].Split([char]31)
      if ($e[0] -eq 'D') { [void]$node.Nodes.Add((New-Folder $e[1] $e[2])) } else { $node.Tag.files += ,$e }
    }
    $tree.EndUpdate()
    & $st.want $node
  }
}
function Show-Files($node) {
  $files.BeginUpdate(); $files.Items.Clear(); $versions.Items.Clear(); $st.versions = @()
  foreach ($e in $node.Tag.files) {
    $it = New-Object System.Windows.Forms.ListViewItem(,[string[]]@($e[2], $e[3], $e[4])); $it.Tag = $e[1]
    [void]$files.Items.Add($it)
  }
  $files.EndUpdate(); $status.Text = $node.Tag.note; Set-Buttons
}
# Step-Path opens the folders of $st.path one after the other.
function Step-Path($node) {
  Read-Folder $node {
    param($node)
    if ($st.path.Count -gt 0) {
      $id = $st.path[0]; $st.path = @($st.path | Select-Object -Skip 1)
      $child = $null
      foreach ($c in $node.Nodes) { if ($c.Tag -and $c.Tag.id -eq $id) { $child = $c; break } }
      if ($child) { $node.Expand(); Step-Path $child; return }
    }
    if ($tree.SelectedNode -eq $node) { Show-Files $node } else { $tree.SelectedNode = $node }
    $node.EnsureVisible()
    if ($st.note) { $status.Text = $st.note; $st.note = '' }
    if ($st.file) {
      foreach ($it in $files.Items) { if ($it.Tag -eq $st.file) { $it.Selected = $true; $it.EnsureVisible(); [void]$files.Focus(); break } }
      $st.file = ''
    }
  }
}
function Restore-File($how) {
  $id = $files.SelectedItems[0].Tag
  Send-Request ('restore ' + $id + ' ' + $versions.SelectedIndex + ' ' + $how) 'Restoring...' {
    param($r)
    $status.Text = $r[1]; Set-Buttons
    if ($r[0] -eq 'error') { [void][System.Windows.Forms.MessageBox]::Show($f, $r[1], $f.Text, 'OK', 'Warning') }
  }
}

$tree.Add_BeforeExpand({
  if ($_.Node.Tag.loaded) { return }
  $_.Cancel = $true
  if (-not $st.task) { Read-Folder $_.Node { param($node) $status.Text = $node.Tag.note; $node.Expand(); if ($tree.SelectedNode -eq $node) { Show-Files $node } } }
})
$tree.Add_BeforeSelect({ if ($st.task) { $_.Cancel = $true } })
$tree.Add_AfterSelect({ Read-Folder $_.Node { param($node) Show-Files $node } })
$files.Add_SelectedIndexChanged({
  $versions.Items.Clear(); $st.versions = @(); Set-Buttons
  if ($files.SelectedItems.Count -eq 0 -or $st.task) { return }
  Send-Request ('file ' + $files.SelectedItems[0].Tag) 'Reading the versions...' {
    param($r)
    $status.Text = $r[1]; $how = @()
    for ($i = 2; $i -lt $r.Length; $i++) { $e = $r[$i].Split([char]31); $how += $e[0]; [void]$versions.Items.Add($e[1]) }
    $st.versions = $how
    if ($versions.Items.Count) { $versions.SelectedIndex = 0 }
    Set-Buttons
  }
})
$versions.Add_SelectedIndexChanged({ Set-Buttons })
$open.Add_Click({
  if ($st.task -or -not $path.Text.Trim()) { return }
  Send-Request ('goto ' + ($path.Text -replace '[\x00-\x1f]', ' ')) 'Looking for this path...' {
    param($r)
    $status.Text = $r[1]
    if ($r[0] -eq 'error') { [void][System.Windows.Forms.MessageBox]::Show($f, $r[1], $f.Text, 'OK', 'Information'); return }
    $st.note = $r[1]; $st.file = $r[2]; $st.path = @($r | Select-Object -Skip 3)
    Step-Path $tree.Nodes[0]
  }
})
$copy.Add_Click({ Restore-File 'copy' })
$down.Add_Click({ Restore-File 'download' })
$replace.Add_Click({
  $q = $files.SelectedItems[0].Text + "` + "`n`n" + `" + $versions.SelectedItem + "` + "`n`n" + `"
  if ($replace.Text -like 'Put*') { $q += 'Put this file back?' } else { $q += 'Replace the current file with this version?' }
  if ([System.Windows.Forms.MessageBox]::Show($f, $q, $f.Text, 'YesNo', 'Question') -eq 'Yes') { Restore-File 'replace' }
})
$close.Add_Click({ $f.Close() })

$timer = New-Object System.Windows.Forms.Timer
$timer.Interval = 40
$timer.Add_Tick({
  if (-not $st.task -or -not $st.task.IsCompleted) { return }
  $t = $st.task; $next = $st.next; $st.task = $null; $f.UseWaitCursor = $false; $open.Enabled = $true
  if ($t.IsFaulted -or $null -eq $t.Result) { $f.Close(); return }
  & $next $t.Result.Split([char]30)
})
$f.Add_Shown({
  $f.TopMost = $true; $f.Activate(); $f.TopMost = $false; [void]$path.Focus()
  [void]$tree.Nodes.Add((New-Folder '0' $env:DT_ROOT)); $timer.Start()
  Step-Path $tree.Nodes[0]
})
Set-Buttons
`

const browseRun = `[void]$f.ShowDialog()
exit 0`

func browse(ctx context.Context, title, root string, answer func(string) string) error {
	return browseWith(ctx, browseScript+browseRun, title, root, answer)
}

func browseWith(ctx context.Context, script, title, root string, answer func(string) string) error {
	cmd := formCommand(ctx, script)
	cmd.Env = append(os.Environ(), "DT_TITLE="+title, "DT_ROOT="+root)
	return converse(ctx, cmd, answer)
}
