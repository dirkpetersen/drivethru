package main

import (
	"strings"
	"testing"
)

func TestHomeText(t *testing.T) {
	s := homeText("hpc/sub/my data.csv")
	for _, want := range []string{"“my data.csv”", "home directory (hpc)", "edit the files"} {
		if !strings.Contains(s, want) {
			t.Errorf("no %q in %q", want, s)
		}
	}
}
