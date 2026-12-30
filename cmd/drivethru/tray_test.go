package main

import (
	"strings"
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
		paused            bool
		text              string // "" for any
	}{
		"paused":                  {on: true, paused: true, want: icon.Blue, text: "Uploads paused"},
		"paused, 1 waits":         {on: true, paused: true, u: up{Waiting: 1}, want: icon.Orange, text: "Uploads paused: 1 file waits"},
		"paused, 3 wait":          {on: true, paused: true, u: up{Waiting: 3}, want: icon.Orange, text: "Uploads paused: 3 files wait"},
		"paused, one finishes":    {on: true, paused: true, u: up{Active: 1, Waiting: 2}, want: icon.Green, text: "Uploads paused: finishing 1 file, 2 files wait"},
		"paused, last finishes":   {on: true, paused: true, u: up{Active: 2}, want: icon.Green, text: "Uploads paused: finishing 2 files"},
		"paused, service lost":    {on: true, paused: true, problem: true, u: up{Waiting: 2}, want: icon.Red},
		"paused, ransomware":      {on: true, paused: true, held: true, u: up{Waiting: 2}, want: icon.Red, text: "Changes stopped: files look encrypted"},
		"paused, closing":         {paused: true, u: up{Active: 1}, want: icon.Green},
		"paused, closed, waiting": {paused: true, left: 2, want: icon.Orange, text: "Not connected, not uploaded yet: 2 files"},
		"paused, not connected":   {paused: true, want: icon.Gray},
		"not connected":           {want: icon.Gray},
		"connected":               {on: true, want: icon.Blue},
		"just saved":              {on: true, u: up{Waiting: 2}, want: icon.Orange},
		"uploading":               {on: true, u: up{Active: 1, Waiting: 3}, want: icon.Green},
		"upload failed":           {on: true, u: up{Active: 1, Failing: 1}, want: icon.Red},
		"service lost":            {on: true, problem: true, u: up{Active: 1}, want: icon.Red},
		"connect failed":          {problem: true, want: icon.Red},
		"ransomware warning":      {on: true, held: true, u: up{Active: 4}, want: icon.Red},
		"closing, uploading":      {u: up{Active: 1}, want: icon.Green},
		"closed, not all up":      {left: 2, want: icon.Orange},
		"connected, all done":     {on: true, left: 0, want: icon.Blue},
	} {
		if got, text := state(tc.on, tc.held, tc.paused, tc.problem, tc.u, tc.left); got != tc.want || tc.text != "" && text != tc.text {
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

func TestTooltip(t *testing.T) {
	for want, tc := range map[string]struct {
		l look
		u drive.Uploads
	}{
		"DriveThru: Uploading 3 files, 50%, 12.3 MiB/s":                                  {look{color: icon.Green, text: "Uploading 3 files"}, drive.Uploads{Active: 1, Waiting: 2, Percent: 50, Speed: 12.3 * (1 << 20)}},
		"DriveThru: Uploading 1 file, 0%":                                                {look{color: icon.Green, text: "Uploading 1 file"}, drive.Uploads{Active: 1}},
		"DriveThru: Disconnecting… takes up to 1 min":                                    {look{color: icon.Gray, text: disconnecting}, drive.Uploads{}},
		"DriveThru: Disconnecting: uploading 3 files, 50%, 2.0 MiB/s, takes up to 1 min": {look{color: icon.Green, text: "Disconnecting: uploading 3 files"}, drive.Uploads{Active: 3, Percent: 50, Speed: 2 << 20}},
		"DriveThru: Waiting to upload 1 file":                                            {look{color: icon.Orange, text: "Waiting to upload 1 file"}, drive.Uploads{Waiting: 1}},
	} {
		if got := tooltip(tc.l, tc.u); got != want {
			t.Errorf("%q, want %q", got, want)
		}
	}
	if got := tooltip(look{text: strings.Repeat("ä", 300)}, drive.Uploads{}); len([]rune(got)) != 127 {
		t.Errorf("%d characters", len([]rune(got)))
	}
}

func TestEditingText(t *testing.T) {
	if s := editingText([]string{"lab/a.docx"}); !strings.Contains(s, "\nlab/a.docx\n") || strings.Contains(s, "more") {
		t.Error(s)
	}
	many := strings.Split(strings.Repeat("x ", 12), " ")[:12]
	if s := editingText(many); strings.Count(s, "\nx") != 10 || !strings.Contains(s, "and 2 more") {
		t.Error(s)
	}
}

func TestFSKitQuestion(t *testing.T) {
	if s := fskitQuestion("5.5.0"); !strings.Contains(s, "may not be mature") || !strings.Contains(s, "NFS") || strings.Contains(s, "upgrade") || strings.Contains(s, "damage") {
		t.Error(s)
	}
	if s := fskitQuestion("5.3.1"); !strings.Contains(s, "version 5.3.1") || !strings.Contains(s, "5.5.0 or newer") || !strings.Contains(s, "damage") {
		t.Error(s)
	}
	if s := oldMacFUSE(""); s != "" {
		t.Error(s)
	}
}
