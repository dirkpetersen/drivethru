package release

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDownload(t *testing.T) {
	const body = "program"
	sum := sha256.Sum256([]byte(body))
	good := "sha256:" + hex.EncodeToString(sum[:])
	downloads := 0
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/repos/o/p/releases/latest" {
			downloads++
			fmt.Fprint(w, body)
			return
		}
		fmt.Fprintf(w, `{"tag_name":"v1.2.0","assets":[
			{"name":"good","browser_download_url":"%[1]s/o/p/releases/download/v1.2.0/good","digest":"%[2]s"},
			{"name":"damaged","browser_download_url":"%[1]s/o/p/releases/download/v1.2.0/damaged","digest":"sha256:%[3]s"},
			{"name":"nosum","browser_download_url":"%[1]s/o/p/releases/download/v1.2.0/nosum","digest":null},
			{"name":"elsewhere","browser_download_url":"%[1]s/evil/p/releases/download/v1.2.0/good","digest":"%[2]s"}]}`,
			srv.URL, good, strings.Repeat("0", 64))
	}))
	defer srv.Close()
	oldAPI, oldDL := apiURL, downloadURL
	apiURL, downloadURL = srv.URL+"/repos/", srv.URL+"/"
	defer func() { apiURL, downloadURL = oldAPI, oldDL }()

	r, err := Latest(context.Background(), "o/p")
	if err != nil || r.Tag != "v1.2.0" {
		t.Fatalf("%+v %v", r, err)
	}
	for name, ok := range map[string]bool{"good": true, "damaged": false, "nosum": false, "elsewhere": false, "missing": false} {
		dir := t.TempDir()
		p, err := r.Download(context.Background(), dir, func(n string) bool { return n == name })
		if (err == nil) != ok {
			t.Errorf("%s: %v", name, err)
		}
		if ok {
			if b, _ := os.ReadFile(p); string(b) != body {
				t.Errorf("%s: %q", name, b)
			}
		} else if e, _ := os.ReadDir(dir); len(e) > 0 {
			t.Errorf("%s left %v", name, e)
		}
	}
	// A complete file is used again, a damaged one is not.
	dir := t.TempDir()
	good1 := func(n string) bool { return n == "good" }
	for i, want := range []int{1, 1, 2} {
		if i == 0 {
			downloads = 0
		}
		if i == 2 {
			if err := os.WriteFile(filepath.Join(dir, "good"), []byte("prog"), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		p, err := r.Download(context.Background(), dir, good1)
		if b, _ := os.ReadFile(p); err != nil || string(b) != body || downloads != want {
			t.Errorf("%d: %q, %v, %d downloads, want %d", i, b, err, downloads, want)
		}
	}
	if _, err := Latest(context.Background(), "o/other"); err == nil {
		t.Error("no error for an answer that is not a release")
	}
}

func TestNewer(t *testing.T) {
	for _, tc := range []struct {
		tag, current string
		want         bool
	}{
		{"v0.0.2", "v0.0.1", true}, {"v0.1.0", "v0.0.9", true}, {"v0.0.10", "v0.0.9", true}, {"v1", "v0.9.9", true},
		{"v0.0.1", "v0.0.1", false}, {"v0.0.1", "v0.0.1-dirty", false}, {"v0.0.1", "v0.0.1-4-gabc-dirty", false},
		{"v0.0.2", "v0.0.1-4-gabc", true}, {"v0.0.1", "v0.0.2", false}, {"v9.0.0", "dev", false}, {"latest", "v0.0.1", false},
	} {
		if got := Newer(tc.tag, tc.current); got != tc.want {
			t.Errorf("Newer(%s, %s) = %v", tc.tag, tc.current, got)
		}
	}
}
