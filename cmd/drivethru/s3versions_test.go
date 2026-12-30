package main

import (
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/dirkpetersen/drivethru/internal/awsconf"
	"github.com/dirkpetersen/drivethru/internal/drive"
)

// bucketHistory is what drive.OpenS3History gives the dialogs: versions
// without snapshots.
type bucketHistory map[string][]drive.HistoryEntry

func (h bucketHistory) Base() string { return "/kept/lab" }
func (h bucketHistory) Folder(dir string) ([]drive.HistoryEntry, []drive.Snapshot, error) {
	return h[dir], nil, nil
}

// TestBucketRestore: the restore dialogs say nothing about snapshots for a
// bucket, and offer no restore of a whole folder.
func TestBucketRestore(t *testing.T) {
	old := []drive.Version{{Size: 5, Time: time.Date(2026, 12, 27, 14, 3, 0, 0, time.Local)}}
	h := bucketHistory{
		"":      {{Name: "sub", Dir: true}, {Name: "a.txt", Versions: old}, {Name: "gone.txt", Deleted: true, Versions: old}, {Name: "new.txt"}},
		"sub":   {{Name: "only.txt"}},
		"empty": nil,
	}
	f := &finder{h: h, service: drive.Service{Name: "data", Bucket: "kept", Root: "lab", Profile: "p"}}
	for dir, want := range map[string]string{
		"":      "Files with earlier versions come first. Whole folders cannot be restored from a bucket.",
		"sub":   "No file directly in this folder has an earlier version.",
		"empty": "There are no files directly in this folder.",
	} {
		d, err := f.folder(dir)
		if got := d.about(); err != nil || got != want {
			t.Errorf("%q: %q, %v", dir, got, err)
		}
	}
	d, _ := f.folder("")
	if got := d.unchanged(d.list[3]); got != "The bucket has no earlier version of new.txt." {
		t.Error(got)
	}
	if got := versionLine(old[0]); got != "Changed 2026-12-27 14:03, 5 bytes" {
		t.Error(got)
	}
	for _, typed := range []string{"s3://kept/lab/sub/only.txt", "/kept/lab/sub/only.txt", "sub/only.txt"} {
		if dir, file, note, err := f.find(typed); err != nil || dir != "sub" || file == nil || file.Name != "only.txt" || note != "" {
			t.Errorf("%s: %q, %v, %q, %v", typed, dir, file, note, err)
		}
	}
	if _, _, _, err := f.find("s3://other/x"); err == nil {
		t.Error("found a path in another bucket")
	}

	// The window: no snapshots, so its button for a whole folder stays off.
	w := &restoreWindow{finder: f, dirs: []string{""}}
	w.may = func(string, drive.HistoryEntry, drive.Version) (bool, bool) { return true, true }
	r, err := w.showFolder("0")
	if err != nil || len(r) != 6 || r[1][1] != "0" || strings.Join(r[3], " ") != "F 0 a.txt 1 changed" || strings.Join(r[4], " ") != "F 1 gone.txt 1 deleted" || strings.Join(r[5], " ") != "F 2 new.txt 0 " {
		t.Errorf("folder: %q, %v", r, err)
	}
	if r, err = w.showFile("1"); err != nil || len(r) != 3 || strings.Join(r[2], "|") != "docb|Changed 2026-12-27 14:03, 5 bytes" {
		t.Errorf("deleted file: %q, %v", r, err)
	}
	if r, err = w.showFile("2"); err != nil || r[1][0] != "The bucket has no earlier version of new.txt." {
		t.Errorf("file without versions: %q, %v", r, err)
	}
}

// TestS3Problem: what the restore window says when a bucket cannot be read.
func TestS3Problem(t *testing.T) {
	sso := awsconf.Profile{Name: "role", Login: "work"}
	for _, c := range []struct {
		p    awsconf.Profile
		err  error
		want string
	}{
		{sso, drive.ErrS3SignIn, "aws sso login --profile work"},
		{sso, drive.ErrS3Keys, "aws sso login --profile work"},
		{cloudS3, drive.ErrS3Keys, "does not accept these access keys"},
		{cloudS3, drive.ErrS3NoVersions, "versioning is not turned on"},
		{cloudS3, drive.ErrS3VersionsDenied, "may not read the earlier versions"},
		{cloudS3, errors.New("other"), "other"},
	} {
		if got := s3Problem(c.p, c.err); got == nil || !strings.Contains(got.Error(), c.want) {
			t.Errorf("%v: %v", c.err, got)
		}
	}
	if s3Problem(sso, nil) != nil {
		t.Error("an error from nothing")
	}
}

// TestAddS3SignIn: a profile with single sign-on is offered, and when the
// sign-in is missing the user is told what to run.
func TestAddS3SignIn(t *testing.T) {
	u, s := s3World(t, nil, "Try again", "alpha", "")
	conf := "[profile work]\nsso_session = corp\nsso_account_id = 123456789012\nsso_role_name = Lab\nregion = us-west-2\n" +
		"[sso-session corp]\nsso_start_url = https://example.awsapps.com/start\nsso_region = us-east-1\n"
	if err := os.WriteFile(os.Getenv("AWS_CONFIG_FILE"), []byte(conf), 0o600); err != nil {
		t.Fatal(err)
	}
	tries := 0
	u.buckets = func(p awsconf.Profile, k *drive.S3Keys) ([]string, error) {
		if tries++; tries == 1 {
			return nil, drive.ErrS3SignIn
		}
		return []string{"alpha"}, nil
	}
	wantService(t, u, s, drive.Service{Name: "alpha", Bucket: "alpha", Profile: "work"})
	s.saw("The profile work  (Amazon AWS, single sign-on) does not work: you are not signed in to AWS, or the sign-in has expired. Open a terminal and run: aws sso login --profile work")
	if _, err := os.Stat(os.Getenv("AWS_SHARED_CREDENTIALS_FILE")); err == nil {
		t.Error("wrote access keys for a profile with single sign-on")
	}
}
