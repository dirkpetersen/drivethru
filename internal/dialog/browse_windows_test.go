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
  $w = @($copy, $replace, $down | ForEach-Object { if ($_.Enabled) { $_.Text } }) -join ','
  "$n|$l|$($versions.Items.Count)|$w|$($status.Text)"
}
$steps = @(
  { $path.Text = 'lab/a b/Report.docx'; $open.PerformClick() },
  { if ($env:DT_PICTURE) {
      $p = New-Object System.Drawing.Bitmap($f.Width, $f.Height); $f.DrawToBitmap($p, (New-Object System.Drawing.Rectangle(0,0,$f.Width,$f.Height))); $p.Save($env:DT_PICTURE) } },
  { $versions.SelectedIndex = 1; $down.PerformClick() },
  { $files.Items[1].Selected = $true },
  { $tree.SelectedNode = $tree.Nodes[0] },
  { $tree.Nodes[0].Nodes[1].Expand() },
  { $path.Text = 'lab/x'; $open.PerformClick() },
  { $f.Close() }
)
$run = @{ i = 0 }
$auto = New-Object System.Windows.Forms.Timer
$auto.Interval = 150
$auto.Add_Tick({
  if ($st.task -or $tree.Nodes.Count -eq 0) { return }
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
		"3": Reply([]string{"folder"}, []string{"a b"}, []string{"F", "1", "Report.docx", "2", ""}, []string{"F", "2", "$(exit) gone.txt", "1", "deleted"}),
	}
	var asked []string
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	err := browseWith(ctx, browseScript+browseAuto+browseRun, "DriveThru: restore an earlier version", "storage", func(r string) string {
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
				[]string{"dcr", "Changed 2026-12-28 09:12, 24.1 KiB   (snapshot daily-28)"}, []string{"dcr", "Changed 2026-12-27 14:03, 23.8 KiB   (snapshot daily-27)"})
		case what == "file":
			return Reply([]string{"file"}, []string{"storage/lab/a b/gone.txt"}, []string{"db", "Changed 2026-12-27 14:03, 1.0 KiB   (snapshot daily-27)"})
		}
		return Reply([]string{"done"}, []string{"Saved"})
	})
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"folder 0", "goto lab/a b/Report.docx", "folder 1", "folder 3", "file 1", "restore 1 1 download", "file 2", "folder 2", "goto lab/x"}; !slices.Equal(asked, want) {
		t.Errorf("asked %q\nwant  %q", asked, want)
	}
	b, _ := os.ReadFile(log)
	const all = "Save a &copy next to it,&Replace the current file,Save in &Downloads"
	want := []string{
		"lab,old   (deleted)|töp.txt:2:|0||root",
		"lab,old   (deleted)|Report.docx:2:,$(exit) gone.txt:1:deleted|2|" + all + "|storage/lab/a b/Report.docx",
		"lab,old   (deleted)|Report.docx:2:,$(exit) gone.txt:1:deleted|2|" + all + "|storage/lab/a b/Report.docx",
		"lab,old   (deleted)|Report.docx:2:,$(exit) gone.txt:1:deleted|2|" + all + "|Saved",
		"lab,old   (deleted)|Report.docx:2:,$(exit) gone.txt:1:deleted|1|Put it &back,Save in &Downloads|storage/lab/a b/gone.txt",
		"lab,old   (deleted)|töp.txt:2:|0||root",
		"lab,old   (deleted)|töp.txt:2:|0||Permission denied",
		"lab,old   (deleted)||0||No earlier version of x",
	}
	if got := strings.Split(strings.TrimSpace(string(b)), "\n"); !slices.Equal(got, want) {
		t.Errorf("shown:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}
