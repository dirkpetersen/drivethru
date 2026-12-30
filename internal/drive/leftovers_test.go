package drive

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestLeftovers(t *testing.T) {
	server := t.TempDir()
	for _, n := range []string{"d/.nfs.2005.04fc", "d/.nfs.2006.04fc", ".nfs.2007.04fc", "d/keep"} {
		file := filepath.Join(server, filepath.FromSlash(n))
		os.MkdirAll(filepath.Dir(file), 0o777)
		if err := os.WriteFile(file, []byte("x"), 0o666); err != nil {
			t.Fatal(err)
		}
	}
	v, _ := newTestDrive(t, server)
	var l leftovers
	l.renamed("/one/c/a", "/one/c/.nfs.2005.04fc")
	l.renamed("/one/c/b", "/one/c/.nfs.2006.04fc")
	l.renamed("/one/c/keep.tmp", "/one/c/keep")
	l.renamed("/one/c", "/one/d")
	l.removed("/one/d/.nfs.2006.04fc") // by macOS; here it stays, to see that nobody else does
	l.clean(v, 10*time.Second)
	for n, want := range map[string]bool{"d/.nfs.2005.04fc": false, "d/.nfs.2006.04fc": true, ".nfs.2007.04fc": true, "d/keep": true} {
		if _, err := os.Stat(filepath.Join(server, filepath.FromSlash(n))); (err == nil) != want {
			t.Errorf("%s: there %v, want %v", n, err == nil, want)
		}
	}
}
