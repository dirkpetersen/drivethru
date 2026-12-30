package dialog

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// browseAuto uses the window in place of a user, off the screen, and writes
// what it shows to a file.
const browseAuto = `
$f.StartPosition = 'Manual'; $f.Location = New-Object System.Drawing.Point(-4000,-4000); $f.ShowInTaskbar = $false
function Get-Shown {
  $n = @($tree.Nodes[0].Nodes | ForEach-Object { $_.Text }) -join ','
  $l = @($files.Items | ForEach-Object { @($_.SubItems | ForEach-Object { $_.Text }) -join ':' }) -join ','
  $w = @($copy, $replace, $down, $look, $whole | ForEach-Object { if ($_.Enabled) { $_.Text } }) -join ','
  "$n|$l|$($vl.Text.Split(' ')[0]) $($versions.Items.Count)|$w|$($status.Text)"
}
$st.auto = { param($d) $d.StartPosition = 'Manual'; $d.Location = New-Object System.Drawing.Point(-4000,-4000)
  $d.Add_Shown({ param($d) [IO.File]::AppendAllText($env:DT_LOG, "ask $($x.Items.Count) $(@($radios | Where-Object { $_.Enabled }).Count)` + "`n" + `"); $x.SelectedIndex = 1; $ok.PerformClick() }) }
$steps = @(
  { $path.Text = 'lab/a b/Report.docx'; $open.PerformClick() },
  { if ($env:DT_PICTURE) {
      $p = New-Object System.Drawing.Bitmap($f.Width, $f.Height); $f.DrawToBitmap($p, (New-Object System.Drawing.Rectangle(0,0,$f.Width,$f.Height))); $p.Save($env:DT_PICTURE) } },
  { $versions.SelectedIndex = 1; $down.PerformClick() },
  { $files.Items[1].Selected = $true },
  { $files.Items[2].Selected = $true },
  { $versions.SelectedIndex = 0; $look.PerformClick() },
  { $files.SelectedItems.Clear(); $tree.SelectedNode = $tree.Nodes[0] },
  { $tree.SelectedNode = $tree.Nodes[0].Nodes[0].Nodes[0] },
  { if ($env:DT_PICTURE2) {
      $p = New-Object System.Drawing.Bitmap($f.Width, $f.Height); $f.DrawToBitmap($p, (New-Object System.Drawing.Rectangle(0,0,$f.Width,$f.Height))); $p.Save($env:DT_PICTURE2) }
    $versions.SelectedIndex = 1; $look.PerformClick() },
  { $whole.PerformClick() },
  { $tree.SelectedNode = $tree.Nodes[0] },
  { $tree.Nodes[0].Nodes[1].Expand() },
  { $path.Text = 'lab/x'; $open.PerformClick() },
  { $f.Close() }
)
$run = @{ i = 0 }
$auto = New-Object System.Windows.Forms.Timer
$auto.Interval = 150
$auto.Add_Tick({
  if ($st.task -or $st.modal -or $st.show -or $tree.Nodes.Count -eq 0) { return }
  [IO.File]::AppendAllText($env:DT_LOG, (Get-Shown) + "` + "`n" + `")
  $i = $run.i; $run.i++
  & $steps[$i]
})
$f.Add_Shown({ $auto.Start() })
`

func TestBrowse(t *testing.T) {
	if os.Getenv("DRIVETHRU_DIALOGS") == "" {
		t.Skip("DRIVETHRU_DIALOGS is not set")
	}
	log := filepath.Join(t.TempDir(), "log")
	t.Setenv("DT_LOG", log)
	folders := map[string]string{
		"0": Reply([]string{"folder"}, []string{"root"}, []string{"D", "1", "lab"}, []string{"D", "2", "old   (deleted)"}, []string{"F", "0", "töp.txt", "2", ""}),
		"1": Reply([]string{"folder"}, []string{"lab"}, []string{"D", "3", "a b"}),
		"2": Reply([]string{"error"}, []string{"Permission denied"}),
		"3": Reply([]string{"folder"}, []string{"a b", "9"}, []string{"F", "1", "Report.docx", "2", ""}, []string{"F", "2", "$(exit) gone.txt", "1", "deleted"}, []string{"F", "3", "same.txt", "0", "unchanged"}, []string{"S", "0", "daily-28", "s"}, []string{"S", "1", "daily-27", "s"}),
	}
	var asked []string
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	win := &Window{}
	win.Show("lab/a b/Report.docx") // before it is open
	err := browseWith(ctx, win, browseScript+browseAuto+browseRun, "DriveThru: restore an earlier version", "storage", func(ctx context.Context, r string) string {
		asked = append(asked, r)
		time.Sleep(100 * time.Millisecond) // the server
		what, arg, _ := strings.Cut(r, " ")
		switch {
		case what == "folder":
			return folders[arg]
		case r == "goto lab/x":
			return Reply([]string{"goto"}, []string{"No earlier version of x"}, []string{""}, []string{"1"})
		case what == "goto":
			return Reply([]string{"goto"}, []string{""}, []string{"1"}, []string{"1"}, []string{"3"})
		case r == "file 1":
			return Reply([]string{"file"}, []string{"storage/lab/a b/Report.docx"},
				[]string{"dcro", "Changed 2026-12-28 09:12, 24.1 KiB   (snapshot daily-28)"}, []string{"dcro", "Changed 2026-12-27 14:03, 23.8 KiB   (snapshot daily-27)"})
		case r == "file 3":
			return Reply([]string{"file"}, []string{"same.txt has not changed"})
		case r == "snaps 3":
			return Reply([]string{"snaps"}, []string{"Restore a b"}, []string{"copy", "download"}, []string{"5", "daily-28"}, []string{"6", "daily-26"})
		case r == "restoretree copy":
			for range 4 {
				win.Progress("1 of 2 files")
				time.Sleep(260 * time.Millisecond)
			}
		case what == "file":
			return Reply([]string{"file"}, []string{"storage/lab/a b/gone.txt"}, []string{"dbo", "Changed 2026-12-27 14:03, 1.0 KiB   (snapshot daily-27)"})
		}
		return Reply([]string{"done"}, []string{"Saved"})
	})
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"folder 0", "goto lab/a b/Report.docx", "folder 1", "folder 3", "file 1", "goto lab/a b/Report.docx", "file 1", "restore 1 1 download", "file 2", "file 3", "opensnap 1", "snaps 3", "tree 6 copy", "restoretree copy", "folder 2", "goto lab/x"}; !slices.Equal(asked, want) {
		t.Errorf("asked %q\nwant  %q", asked, want)
	}
	b, _ := os.ReadFile(log)
	const all = "Save a &copy next to it,&Replace the current file,Save in &Downloads,Open &this version,Restore &folder..."
	const ab = "lab,old   (deleted)|Report.docx:2:,$(exit) gone.txt:1:deleted,same.txt:0:unchanged|"
	const root = "lab,old   (deleted)|töp.txt:2:|Snapshots 0||"
	const file = ab + "Earlier 2|" + all + "|"
	want := []string{
		file + "storage/lab/a b/Report.docx",
		file + "storage/lab/a b/Report.docx",
		file + "storage/lab/a b/Report.docx",
		file + "Saved",
		ab + "Earlier 1|Put it &back,Save in &Downloads,Open &this version,Restore &folder...|storage/lab/a b/gone.txt",
		ab + "Earlier 0|Restore &folder...|same.txt has not changed",
		ab + "Earlier 0|Restore &folder...|same.txt has not changed",
		root + "root",
		ab + "Snapshots 2|Restore &folder...|a b",
		ab + "Snapshots 2|Open &this snapshot,Restore &folder...|Saved",
		"ask 2 2",
		ab + "Snapshots 2|Open &this snapshot,Restore &folder...|Saved",
		root + "root",
		root + "Permission denied",
		"lab,old   (deleted)||Snapshots 0||No earlier version of x",
	}
	if got := strings.Split(strings.TrimSpace(string(b)), "\n"); !slices.Equal(got, want) {
		t.Errorf("shown:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// frontScript shows a minimized window and says when it is no longer.
const frontScript = `Add-Type -AssemblyName System.Windows.Forms
$f = New-Object System.Windows.Forms.Form
$f.Text = 'DriveThru test'; $f.StartPosition = 'Manual'; $f.Location = New-Object System.Drawing.Point(-4000,-4000)
$run = @{ i = 0 }
$t = New-Object System.Windows.Forms.Timer
$t.Interval = 50
$t.Add_Tick({
  $run.i++
  if ($run.i -eq 1) { $f.WindowState = 'Minimized'; [Console]::Out.WriteLine('minimized'); return }
  if ($f.WindowState -ne 'Minimized') { [Console]::Out.WriteLine('normal'); $f.Close() }
  if ($run.i -gt 200) { [Console]::Out.WriteLine('still minimized'); $f.Close() }
})
$f.Add_Shown({ $t.Start() })
[void]$f.ShowDialog()
exit 0`

func TestFront(t *testing.T) {
	if os.Getenv("DRIVETHRU_DIALOGS") == "" {
		t.Skip("DRIVETHRU_DIALOGS is not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	var win Window
	if win.Front() {
		t.Error("a window that is not open came to the front")
	}
	var said []string
	err := converse(ctx, &win, formCommand(ctx, frontScript), func(_ context.Context, l string) string {
		if said = append(said, l); l == "minimized" && !win.Front() {
			t.Error("no window found")
		}
		return ""
	})
	if err != nil || !slices.Equal(said, []string{"minimized", "normal"}) {
		t.Errorf("said %q, %v", said, err)
	}
	if win.Front() {
		t.Error("a closed window came to the front")
	}
}

const uploadsAuto = `
$f.StartPosition = 'Manual'; $f.Location = New-Object System.Drawing.Point(-4000,-4000); $f.ShowInTaskbar = $false
$run = @{ i = 0; at = '' }
$auto = New-Object System.Windows.Forms.Timer
$auto.Interval = 60
$auto.Add_Tick({
  if ($st.task -or -not $st.shown -or $st.shown -eq $run.at) { return }
  $run.at = $st.shown
  $l = @($files.Items | ForEach-Object { @($_.SubItems | ForEach-Object { $_.Text }) -join ':' }) -join ','
  [IO.File]::AppendAllText($env:DT_LOG, "$($note.Text)|$l|$($now.Enabled)` + "`n" + `")
  if ($env:DT_PICTURE3 -and $run.i -eq 0) {
    $p = New-Object System.Drawing.Bitmap($f.Width, $f.Height); $f.DrawToBitmap($p, (New-Object System.Drawing.Rectangle(0,0,$f.Width,$f.Height))); $p.Save($env:DT_PICTURE3) }
  $run.i++
  if ($run.i -eq 1) { $now.PerformClick() } else { $f.Close() }
})
$auto.Start()
`

func TestUploadsWindow(t *testing.T) {
	if os.Getenv("DRIVETHRU_DIALOGS") == "" {
		t.Skip("DRIVETHRU_DIALOGS is not set")
	}
	log := filepath.Join(t.TempDir(), "log")
	t.Setenv("DT_LOG", log)
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	var asked []string
	err := uploadsWith(ctx, &Window{}, uploadsScript+uploadsAuto+browseRun, "DriveThru: waiting uploads", func(_ context.Context, r string) string {
		if asked = append(asked, r); r == "now" {
			return Reply([]string{"All there"}, []string{"0"})
		}
		return Reply([]string{"2 saved files"}, []string{"1"}, []string{"s/a.txt", "4 bytes", "Failed", "1"}, []string{"s/b.txt", "1.0 MiB", "Waiting", "0"})
	})
	b, _ := os.ReadFile(log)
	want := "2 saved files|s/a.txt:4 bytes:Failed,s/b.txt:1.0 MiB:Waiting|True\nAll there||False\n"
	if err != nil || strings.ReplaceAll(string(b), "\r", "") != want || len(asked) < 2 || asked[0] != "list" || asked[1] != "now" {
		t.Errorf("shown %q, asked %q, %v", b, asked, err)
	}
}
