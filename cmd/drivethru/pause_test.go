package main

import (
	"io"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/dirkpetersen/drivethru/internal/drive"
)

func TestUploadLimitOption(t *testing.T) {
	d := drive.Drive{UploadLimit: 7}
	for _, tc := range []struct {
		args []string
		want int64
	}{
		{[]string{"--unattended"}, 7}, // not given: as it was
		{[]string{"--unattended", "--upload-limit", "2"}, 2 << 20},
		{[]string{"--upload-limit", "500K"}, 500 << 10},
		{[]string{"--upload-limit=0.5"}, 512 << 10},
		{[]string{"--upload-limit", "off"}, 0},
		{[]string{"--upload-limit", ""}, 0},
	} {
		o, err := parseSetup(tc.args, io.Discard)
		if err != nil {
			t.Errorf("%q: %v", tc.args, err)
			continue
		}
		got := d
		o.options(&got)
		if got.UploadLimit != tc.want {
			t.Errorf("%q: %d, want %d", tc.args, got.UploadLimit, tc.want)
		}
	}
	for _, bad := range []string{"fast", "2 Mbit", "-3"} {
		if _, err := parseSetup([]string{"--upload-limit", bad}, io.Discard); err == nil {
			t.Errorf("--upload-limit %q: no error", bad)
		}
	}
}

func TestPauseTexts(t *testing.T) {
	if got := pausedQuestion(1); !strings.HasPrefix(got, "Uploads are paused. 1 saved file is not on the server yet.") {
		t.Error(got)
	}
	if got := pausedQuestion(3); !strings.HasPrefix(got, "Uploads are paused. 3 saved files are not on the server yet.") {
		t.Error(got)
	}
	for _, quitting := range []bool{false, true} {
		first, later := pausedChoices(quitting)
		if !strings.HasPrefix(first, "Upload first") || strings.Contains(later, "quit") || strings.Contains(first, "quit") != quitting || strings.HasPrefix(later, "Quit now") != quitting {
			t.Errorf("quitting %v: %q, %q", quitting, first, later)
		}
	}
	for limit, want := range map[int64]string{0: "Limit upload speed…", 2 << 20: "Limit upload speed… (2 MiB/s)", 500 << 10: "Limit upload speed… (500 KiB/s)"} {
		if got := limitItem(limit); got != want {
			t.Errorf("%d: %q, want %q", limit, got, want)
		}
	}
}

// A pause ends by itself, but not one that the user ended before.
func TestPauseEndsByItself(t *testing.T) {
	defer func(d time.Duration) { pauseFor = d; endPauseAfter(false, nil) }(pauseFor)
	pauseFor = 50 * time.Millisecond
	var first, second atomic.Int32
	endPauseAfter(true, func() { first.Add(1) })
	endPauseAfter(false, nil) // Resume uploads
	endPauseAfter(true, func() { second.Add(1) })
	time.Sleep(400 * time.Millisecond)
	if first.Load() != 0 || second.Load() != 1 {
		t.Errorf("the ended pause was ended again %d times, the running one %d times; want 0 and 1", first.Load(), second.Load())
	}
	if got := pauseOverText(1); !strings.Contains(got, "1 saved file is uploading now") {
		t.Error(got)
	}
	if got := pauseOverText(3); !strings.Contains(got, "3 saved files are uploading now") {
		t.Error(got)
	}
}
