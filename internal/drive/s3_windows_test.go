//go:build cmount && !no_s3

package drive

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/dirkpetersen/drivethru/internal/winfsp"
)

// TestBucketDrive shows a bucket as a drive the way the tray does, saves like
// Word, and checks what is in the bucket, also after connecting again.
func TestBucketDrive(t *testing.T) {
	if !winfsp.Installed() {
		t.Skip("WinFsp is not installed")
	}
	s := startS3(t)
	t.Setenv("LocalAppData", t.TempDir()) // the cache; not the user's own
	g, err := NewGuard(nil)
	if err != nil {
		t.Fatal(err)
	}
	connect := func() (*Mounted, string) {
		t.Helper()
		mounted := testShare(t)
		defer mounted()
		m, err := Mount(context.Background(), Drive{Letter: FreeLetter()}, g, []Service{
			{Name: "lab", Bucket: "lab-data", Profile: s.profile.Name},
			{Name: "gone", Bucket: "x", Profile: "no-such-profile"},
		}, nil)
		if err != nil {
			t.Fatal(err)
		}
		if len(m.Services) != 1 || m.Failed["gone"] == nil {
			t.Errorf("services %v, failed %v", m.Services, m.Failed)
		}
		return m, filepath.Join(m.Point+`\`, "lab")
	}
	settle := func(m *Mounted) {
		t.Helper()
		for end := time.Now().Add(30 * time.Second); ; time.Sleep(50 * time.Millisecond) {
			if u := m.Uploads(); u.Waiting+u.Active+u.Failing == 0 {
				return
			}
			if time.Now().After(end) {
				t.Fatalf("not uploaded: %+v", m.Uploads())
			}
		}
	}
	m, lab := connect()
	unmount := func() {
		if m != nil {
			m.Unmount()
			m = nil
		}
	}
	defer unmount()

	// Word writes a new file, moves the old one away and the new one in place.
	doc := filepath.Join(lab, "folder", "report.docx")
	write(t, "first", doc)
	settle(m)
	for _, text := range []string{"second", "third version"} {
		write(t, text, lab, "folder", "~WRD0001.tmp")
		if err := os.Rename(doc, filepath.Join(lab, "folder", "~WRL0002.tmp")); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(filepath.Join(lab, "folder", "~WRD0001.tmp"), doc); err != nil {
			t.Fatal(err)
		}
		if err := os.Remove(filepath.Join(lab, "folder", "~WRL0002.tmp")); err != nil {
			t.Fatal(err)
		}
		holds(t, text, doc)
		settle(m)
		holds(t, text, s.dir, "lab-data", "folder", "report.docx")
	}
	if err := os.Rename(filepath.Join(lab, "folder"), filepath.Join(lab, "renamed")); err != nil {
		t.Fatal(err)
	}
	holds(t, "third version", lab, "renamed", "report.docx")
	settle(m)
	unmount()

	m, lab = connect()
	holds(t, "third version", lab, "renamed", "report.docx")
	all, err := os.ReadDir(filepath.Join(lab, "renamed"))
	if err != nil || len(all) != 1 {
		t.Errorf("in the bucket: %v, %v", all, err)
	}
	if _, err := os.Stat(filepath.Join(lab, "folder")); err == nil {
		t.Error("the old folder is still there")
	}
}
