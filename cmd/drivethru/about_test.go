package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func repoFile(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// WinFsp may be used under its FLOSS exception only with this notice and
// link in the user interface and the documentation.
func TestCredits(t *testing.T) {
	for where, text := range map[string]string{"About": aboutText(), "README": repoFile(t, "README.md")} {
		for _, want := range []string{
			"WinFsp - Windows File System Proxy, Copyright (C) Bill Zissimopoulos", "https://github.com/winfsp/winfsp",
			"Nick Craig-Wood", "https://github.com/rclone/rclone",
		} {
			if !strings.Contains(text, want) {
				t.Errorf("%s does not have %q", where, want)
			}
		}
	}
}

// The upgrade looks for the files that the Makefile builds.
func TestReleaseFile(t *testing.T) {
	mk := repoFile(t, "Makefile")
	for _, p := range [][2]string{{"windows", "amd64"}, {"windows", "arm64"}, {"linux", "amd64"}, {"linux", "arm64"}, {"darwin", "arm64"}} {
		n := strings.Replace(releaseFile(p[0], p[1]), "drivethru", "dist/$(NAME)", 1)
		if !strings.Contains(mk, "-o "+n+" ") && !strings.Contains(mk, "-output "+n+" ") {
			t.Errorf("the Makefile does not build %s", n)
		}
	}
}
