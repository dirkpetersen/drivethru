//go:build !windows

package autostart

import (
	"os"
	"strings"
	"testing"
)

func TestSet(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", "")
	if Enabled() {
		t.Fatal("on before Set")
	}
	if err := Set(true, "/home/me/.local/bin/drive thru"); err != nil || !Enabled() {
		t.Fatalf("Set(true): %v", err)
	}
	f, _ := file()
	b, _ := os.ReadFile(f)
	if !strings.Contains(string(b), "drive thru") {
		t.Fatalf("file: %s", b)
	}
	if err := Set(false, ""); err != nil || Enabled() {
		t.Fatalf("Set(false): %v", err)
	}
	if err := Set(false, ""); err != nil {
		t.Fatalf("second Set(false): %v", err)
	}
}

func TestPlistEscapes(t *testing.T) {
	if c := content("darwin", "/a&b/<x>"); !strings.Contains(c, "/a&amp;b/&lt;x&gt;") {
		t.Fatal(c)
	}
}
