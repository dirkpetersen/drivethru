package drive

import (
	"testing"
	"time"
)

func TestHomeRule(t *testing.T) {
	var refused []string
	r := &homeRule{
		inHome: func(dir string) bool {
			return within("/"+dir, "/hpc") && !within("/"+dir, "/hpc/scratch")
		},
		refused: func(n string) { refused = append(refused, n) },
	}
	for name, want := range map[string]bool{
		"/hpc/a.docx":              false,
		"hpc/sub/a.docx":           false,
		"hpc/Report.crdownload":    false,
		"hpc/scratch/a.docx":       true,
		"lab/a.docx":               true,
		"hpc/~$a.docx":             true,
		"hpc/~WRD0001.tmp":         true,
		"hpc/1A2B3C4D":             true,
		"hpc/.~lock.a.odt#":        true,
		"hpc/.a.txt.swp":           true,
		"hpc/a.sb-12ab-x/a.docx":   true,
		"hpc/desktop.ini":          false,
		"1a2b3c4d/not-a-temp-file": true, // a service with such a name
	} {
		if got := r.create(name); got != want {
			t.Errorf("create %s: %v", name, got)
		}
	}
	if len(refused) != 3 {
		t.Errorf("told the user about %q", refused)
	}
	for _, c := range []struct {
		from, to string
		want     bool
	}{
		{"hpc/a.txt", "hpc/b.txt", true},         // in the home directory already
		{"hpc/x.tmp", "hpc/new.txt", false},      // a new file through a temporary one
		{"hpc/scratch/a", "hpc/c.txt", false},    // moved in
		{"lab/a", "hpc/c.txt", false},            // moved in
		{"hpc/a.docx", "hpc/~WRL0001.tmp", true}, // Word saves ...
		{"hpc/~WRD0002.tmp", "hpc/a.docx", true}, // ... an existing file
		{"hpc/a.docx", "lab/a.docx", true},
	} {
		if got := r.rename(c.from, c.to); got != c.want {
			t.Errorf("rename %s to %s: %v", c.from, c.to, got)
		}
	}
	r.remove("hpc/old.txt")
	if !r.create("hpc/old.txt") {
		t.Error("a file that was deleted a moment ago cannot be written again")
	}
	r.gone["hpc/old.txt"] = time.Now().Add(-time.Hour)
	if r.create("hpc/old.txt") {
		t.Error("a file that was deleted long ago can be stored")
	}
	if none := (*homeRule)(nil); !none.create("hpc/a") || !none.rename("lab/a", "hpc/b") {
		t.Error("without a rule everything is allowed")
	}
}

func TestWithin(t *testing.T) {
	for _, c := range []struct {
		p, home string
		want    bool
	}{
		{"/home/a", "/home/a", true}, {"/home/a/b", "/home/a", true},
		{"/home/ab", "/home/a", false}, {"/scratch", "/home/a", false}, {"/data", "/", false},
	} {
		if within(c.p, c.home) != c.want {
			t.Errorf("%+v", c)
		}
	}
}
