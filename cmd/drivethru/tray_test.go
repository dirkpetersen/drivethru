package main

import (
	"testing"

	"github.com/dirkpetersen/drivethru/internal/drive"
	"github.com/dirkpetersen/drivethru/internal/icon"
)

func TestState(t *testing.T) {
	type up = drive.Uploads
	for name, tc := range map[string]struct {
		on, held, problem bool
		u                 up
		left              int
		want              icon.Color
	}{
		"not connected":       {want: icon.Gray},
		"connected":           {on: true, want: icon.Blue},
		"just saved":          {on: true, u: up{Waiting: 2}, want: icon.Orange},
		"uploading":           {on: true, u: up{Active: 1, Waiting: 3}, want: icon.Green},
		"upload failed":       {on: true, u: up{Active: 1, Failing: 1}, want: icon.Red},
		"service lost":        {on: true, problem: true, u: up{Active: 1}, want: icon.Red},
		"connect failed":      {problem: true, want: icon.Red},
		"ransomware warning":  {on: true, held: true, u: up{Active: 4}, want: icon.Red},
		"closing, uploading":  {u: up{Active: 1}, want: icon.Green},
		"closed, not all up":  {left: 2, want: icon.Orange},
		"connected, all done": {on: true, left: 0, want: icon.Blue},
	} {
		if got, text := state(tc.on, tc.held, tc.problem, tc.u, tc.left); got != tc.want {
			t.Errorf("%s: %v %q", name, got, text)
		}
	}
}

func TestTypedYes(t *testing.T) {
	for s, want := range map[string]bool{"yes": true, "YES": true, " Yes ": true, "": false, "y": false, "no": false, "yes!": false, "yes yes": false} {
		if typedYes(s) != want {
			t.Errorf("%q: %v", s, !want)
		}
	}
}
