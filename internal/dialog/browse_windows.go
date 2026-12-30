package dialog

import (
	"context"
	"os"
)

// HasBrowse says that Browse works on this system.
const HasBrowse = true

// browseScript is a WinForms window. Names from the server are only shown:
// requests have numbers in their place.
const browseScript = talkScript + `$st = @{ read = $reader.ReadLineAsync(); task = $false; long = $false; quit = $false; show = ''; modal = $false; next = $null; path = @(); file = ''; note = ''; versions = @(); want = $null }

$f = New-Object System.Windows.Forms.Form
$f.Text = $env:DT_TITLE; $f.StartPosition = 'CenterScreen'; $f.Padding = 10
$f.ClientSize = New-Object System.Drawing.Size(920,600); $f.MinimumSize = New-Object System.Drawing.Size(880,450)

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
$files.MultiSelect = $false; $files.AccessibleName = 'Files'
[void]$files.Columns.Add('File', 380); [void]$files.Columns.Add('Earlier versions', 110); [void]$files.Columns.Add('State', 80)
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
$look = New-Button 'Open &this version'; $whole = New-Button 'Restore &folder...'
$b.Controls.Add($close); $b.Controls.Add($down); $b.Controls.Add($replace); $b.Controls.Add($copy); $b.Controls.Add($look); $b.Controls.Add($whole)
$f.Controls.Add($split); $f.Controls.Add($top); $f.Controls.Add($status); $f.Controls.Add($b)
$f.AcceptButton = $open; $f.CancelButton = $close

function Set-Buttons {
  $i = $versions.SelectedIndex; $how = ''
  if ($i -ge 0 -and -not $st.task) { $how = $st.versions[$i] }
  $look.Enabled = $how.Contains('o') -or $how.Contains('s')
  if ($files.SelectedItems.Count) { $look.Text = 'Open &this version' } else { $look.Text = 'Open &this snapshot' }
  $n = $tree.SelectedNode
  $whole.Enabled = -not $st.task -and $n -and $n.Parent -and $n.Tag.count -gt 0
  $copy.Enabled = $how.Contains('c'); $replace.Enabled = $how.Contains('r') -or $how.Contains('b'); $down.Enabled = $how.Contains('d')
  if ($how.Contains('b')) { $replace.Text = 'Put it &back' } else { $replace.Text = '&Replace the current file' }
}
function Send-Request($line, $wait, $next) {
  $st.next = $next; $st.task = $true; $status.Text = $wait
  $f.UseWaitCursor = $true; $open.Enabled = $false; Set-Buttons
  $writer.WriteLine($line)
}
function New-Folder($id, $text) {
  $n = New-Object System.Windows.Forms.TreeNode($text)
  $n.Tag = @{ id = $id; loaded = $false; files = @(); snaps = @(); count = 0; note = '' }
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
    $node.Tag.loaded = $r[0] -ne 'error'; $h = ($r[1] + [char]31 + '0').Split([char]31); $node.Tag.note = $h[0]; $node.Tag.count = [int]$h[1]; $node.Tag.files = @(); $node.Tag.snaps = @()
    $tree.BeginUpdate(); $node.Nodes.Clear()
    for ($i = 2; $i -lt $r.Length; $i++) {
      $e = $r[$i].Split([char]31)
      if ($e[0] -eq 'D') { [void]$node.Nodes.Add((New-Folder $e[1] $e[2])) } elseif ($e[0] -eq 'S') { $node.Tag.snaps += ,$e } else { $node.Tag.files += ,$e }
    }
    $tree.EndUpdate()
    & $st.want $node
  }
}
# Show-Snapshots lists the snapshots with earlier versions while no file is
# chosen.
function Show-Snapshots($node) {
  $versions.Items.Clear(); $st.versions = @()
  $vl.Text = 'Snapshots with earlier versions of these files, the newest first:'
  foreach ($s in $node.Tag.snaps) { [void]$versions.Items.Add($s[2]); $st.versions += $s[3] }
  Set-Buttons
}
function Show-Files($node) {
  $files.BeginUpdate(); $files.Items.Clear()
  foreach ($e in $node.Tag.files) {
    $it = New-Object System.Windows.Forms.ListViewItem(,[string[]]@($e[2], $e[3], $e[4])); $it.Tag = $e[1]
    if ($e[3] -eq '0') { $it.ForeColor = [System.Drawing.SystemColors]::GrayText }
    [void]$files.Items.Add($it)
  }
  $files.EndUpdate(); $status.Text = $node.Tag.note; Show-Snapshots $node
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
# Set-Long shows that the request can be stopped.
function Set-Long($on) {
  $st.long = $on
  if ($on) { $close.Text = 'Stop' } else { $close.Text = 'Close' }
}
# Select-Snapshot asks which snapshot of a folder to restore, and how.
function Select-Snapshot($r) {
  $st.modal = $true
  $d = New-Object System.Windows.Forms.Form
  $d.Text = 'Restore a folder'; $d.StartPosition = 'CenterParent'; $d.FormBorderStyle = 'FixedDialog'; $d.MaximizeBox = $false; $d.MinimizeBox = $false; $d.ShowInTaskbar = $false
  $d.ClientSize = New-Object System.Drawing.Size(560,420); $d.Padding = 12
  $l = New-Object System.Windows.Forms.Label
  $l.Text = $r[1]; $l.UseMnemonic = $false; $l.Dock = 'Top'; $l.Height = 44
  $x = New-Object System.Windows.Forms.ListBox
  $x.Dock = 'Fill'; $x.IntegralHeight = $false; $x.AccessibleName = 'Snapshots'
  $p = New-Object System.Windows.Forms.FlowLayoutPanel
  $p.Dock = 'Bottom'; $p.FlowDirection = 'TopDown'; $p.AutoSize = $true; $p.WrapContents = $false
  $how = $r[2].Split([char]31); $radios = @()
  foreach ($c in @(@('copy','As a &new folder next to it'), @('missing','Put back only files that are &missing now'), @('download','Into the &Downloads folder of this computer'))) {
    $o = New-Object System.Windows.Forms.RadioButton
    $o.Text = $c[1]; $o.Tag = $c[0]; $o.AutoSize = $true; $o.Enabled = $how -contains $c[0]
    if ($o.Enabled -and -not @($radios | Where-Object { $_.Checked }).Count) { $o.Checked = $true }
    $radios += $o; $p.Controls.Add($o)
  }
  for ($i = 3; $i -lt $r.Length; $i++) { [void]$x.Items.Add($r[$i].Split([char]31)[1]) }
  if ($x.Items.Count) { $x.SelectedIndex = 0 }
  $q = New-Object System.Windows.Forms.FlowLayoutPanel
  $q.Dock = 'Bottom'; $q.FlowDirection = 'RightToLeft'; $q.AutoSize = $true
  $ca = New-Button 'Cancel'; $ca.DialogResult = 'Cancel'; $ok = New-Button 'Continue'; $ok.DialogResult = 'OK'
  $q.Controls.Add($ca); $q.Controls.Add($ok)
  $d.Controls.Add($x); $d.Controls.Add($l); $d.Controls.Add($p); $d.Controls.Add($q); $d.AcceptButton = $ok; $d.CancelButton = $ca
  if ($st.auto) { & $st.auto $d }
  $yes = $d.ShowDialog($f) -eq 'OK' -and $x.SelectedIndex -ge 0
  $st.modal = $false
  if ($yes) { @($r[3 + $x.SelectedIndex].Split([char]31)[0], @($radios | Where-Object { $_.Checked })[0].Tag) }
}
function Show-Message($text, $buttons, $icon) {
  if ($st.auto) { return 'Yes' }
  $st.modal = $true
  $a = [System.Windows.Forms.MessageBox]::Show($f, $text, $f.Text, $buttons, $icon)
  $st.modal = $false
  $a
}
function Restore-Folder {
  Send-Request ('snaps ' + $tree.SelectedNode.Tag.id) 'Looking for snapshots...' {
    param($r)
    $status.Text = ''; Set-Buttons
    if ($r[0] -eq 'error') { $status.Text = $r[1]; [void](Show-Message $r[1] 'OK' 'Warning'); return }
    $c = Select-Snapshot $r
    if (-not $c) { return }
    $st.how = $c[1]
    Send-Request ('tree ' + $c[0] + ' ' + $c[1]) 'Counting the files...' {
      param($r)
      Set-Long $false; $status.Text = $r[1]; Set-Buttons
      if ($r[0] -eq 'error') { [void](Show-Message $r[1] 'OK' 'Warning'); return }
      if ((Show-Message $r[1] 'YesNo' 'Question') -ne 'Yes') { $status.Text = ''; return }
      Send-Request ('restoretree ' + $st.how) 'Restoring...' {
        param($r)
        Set-Long $false; $status.Text = $r[1]; Set-Buttons
        if ($r[0] -eq 'error') { [void](Show-Message $r[1] 'OK' 'Warning') } else { [void](Show-Message $r[1] 'OK' 'Information') }
      }
      Set-Long $true
    }
    Set-Long $true
  }
}
function Open-Selected {
  if (-not $look.Enabled) { return }
  if ($files.SelectedItems.Count) { Restore-File 'open'; return }
  Send-Request ('opensnap ' + $tree.SelectedNode.Tag.snaps[$versions.SelectedIndex][1]) 'Opening the snapshot...' {
    param($r)
    $status.Text = $r[1]; Set-Buttons
    if ($r[0] -eq 'error') { [void](Show-Message $r[1] 'OK' 'Warning') }
  }
}
function Restore-File($how) {
  $id = $files.SelectedItems[0].Tag
  Send-Request ('restore ' + $id + ' ' + $versions.SelectedIndex + ' ' + $how) 'Reading the file...' {
    param($r)
    Set-Long $false; $status.Text = $r[1]; Set-Buttons
    if ($r[0] -eq 'error') { [void][System.Windows.Forms.MessageBox]::Show($f, $r[1], $f.Text, 'OK', 'Warning') }
  }
  Set-Long $true
}

$tree.Add_BeforeExpand({
  if ($_.Node.Tag.loaded) { return }
  $_.Cancel = $true
  if (-not $st.task) { Read-Folder $_.Node { param($node) $status.Text = $node.Tag.note; $node.Expand(); if ($tree.SelectedNode -eq $node) { Show-Files $node } } }
})
$tree.Add_BeforeSelect({ if ($st.task) { $_.Cancel = $true } })
$tree.Add_AfterSelect({ Read-Folder $_.Node { param($node) Show-Files $node } })
$files.Add_SelectedIndexChanged({
  if ($files.SelectedItems.Count -eq 0 -or $st.task) { $versions.Items.Clear(); $st.versions = @(); Set-Buttons; return }
  $st.item = $files.SelectedItems[0].Tag; $versions.Items.Clear(); $st.versions = @(); $vl.Text = 'Earlier versions, the newest first:'; Set-Buttons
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
$versions.Add_DoubleClick({ Open-Selected })
$look.Add_Click({ Open-Selected })
$whole.Add_Click({ Restore-Folder })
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
$close.Add_Click({ if ($st.long) { $writer.WriteLine('stop'); $status.Text = 'Stopping...' } else { $f.Close() } })
$f.Add_FormClosing({
  if (-not $st.long -or $st.quit) { return }
  $_.Cancel = $true
  if ((Show-Message 'DriveThru is still working on this. Stop it and close the window?' 'YesNo' 'Question') -eq 'Yes') {
    $st.quit = $true
    if ($st.long) { $writer.WriteLine('stop') } else { $f.Close() }
  }
})

$timer = New-Object System.Windows.Forms.Timer
$timer.Interval = 40
$timer.Add_Tick({
  if (-not $st.read.IsCompleted) {
    if ($st.show -and -not $st.task -and -not $st.modal) { $path.Text = $st.show; $st.show = ''; $open.PerformClick() }
    return
  }
  $t = $st.read
  if ($t.IsFaulted -or $null -eq $t.Result) { $st.quit = $true; $f.Close(); return }
  $st.read = $reader.ReadLineAsync()
  $r = $t.Result.Split([char]30)
  if ($r[0] -eq 'show') { $st.show = $r[1]; return }
  if ($r[0] -eq 'progress') { if ($st.long) { $status.Text = $r[1] }; return }
  if (-not $st.task) { return }
  $st.task = $false; $f.UseWaitCursor = $false; $open.Enabled = $true
  if ($st.quit) { $f.Close(); return }
  & $st.next $r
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

func browse(ctx context.Context, win *Window, title, root string, answer Answer) error {
	return browseWith(ctx, win, browseScript+browseRun, title, root, answer)
}

func browseWith(ctx context.Context, win *Window, script, title, root string, answer Answer) error {
	cmd := formCommand(ctx, script)
	cmd.Env = append(os.Environ(), "DT_TITLE="+title, "DT_ROOT="+root)
	return converse(ctx, win, cmd, answer)
}
