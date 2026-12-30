package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/windows/registry"
)

// TestExplorerEntry asks Windows for the menu of files and folders: the entry
// is there on the drive and nowhere else. Another folder plays the drive, and
// the key has another name, so a DriveThru that is running keeps its own.
func TestExplorerEntry(t *testing.T) {
	if os.Getenv("DRIVETHRU_DIALOGS") == "" { // other programs in that menu can take a minute
		t.Skip("DRIVETHRU_DIALOGS is not set")
	}
	old := verb
	verb = "DriveThru.Test"
	t.Cleanup(func() { clearExplorer(); verb = old })
	on, off := t.TempDir(), t.TempDir()
	for _, d := range []string{on, off} {
		if err := os.MkdirAll(filepath.Join(d, "folder"), 0o755); err != nil {
			t.Fatal(err)
		}
		for _, n := range []string{"a b.docx"} {
			if err := os.WriteFile(filepath.Join(d, n), nil, 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := setExplorer(on); err != nil {
		t.Fatal(err)
	}
	k, err := registry.OpenKey(registry.CURRENT_USER, verbClasses[0]+verb+`\command`, registry.QUERY_VALUE)
	if err != nil {
		t.Fatal(err)
	}
	c, _, err := k.GetStringValue("")
	k.Close()
	if err != nil || !strings.HasSuffix(c, `.exe" restore "%1"`) {
		t.Errorf("command %q, %v", c, err)
	}
	cmd := exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-Command",
		`foreach ($d in $env:DT_ON, $env:DT_OFF) { (New-Object -ComObject Shell.Application).NameSpace($d).Items() | ForEach-Object { 'item ' + @($_.Verbs() | Where-Object { $_.Name -like 'Restore earlier version*' }).Count + ' ' + $_.Path } }`)
	cmd.Env = append(os.Environ(), "DT_ON="+on, "DT_OFF="+off)
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	seen := 0
	for _, l := range strings.Split(string(out), "\n") {
		if l = strings.TrimSpace(l); !strings.HasPrefix(l, "item ") {
			continue
		}
		seen++
		if want := strings.Contains(l, on+`\`); strings.HasPrefix(l, "item 1 ") != want {
			t.Errorf("%s: want the entry: %v", l, want)
		}
	}
	if seen < 4 {
		t.Errorf("saw %d items: %s", seen, out)
	}
	clearExplorer()
	for _, c := range verbClasses {
		if k, err := registry.OpenKey(registry.CURRENT_USER, c+verb, registry.QUERY_VALUE); err == nil {
			k.Close()
			t.Errorf("%s is still there", c)
		}
	}
}
