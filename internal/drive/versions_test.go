//go:build !no_s3

package drive

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/rclone/gofakes3"
	"github.com/rclone/gofakes3/s3mem"
	"github.com/rclone/rclone/cmd/mountlib"
	"github.com/rclone/rclone/fs/config/configstruct"
	"github.com/rclone/rclone/vfs"
	"github.com/rclone/rclone/vfs/vfscommon"

	"github.com/dirkpetersen/drivethru/internal/awsconf"
)

// versioned is an S3 service in memory with the buckets "kept", which has
// versioning, and "plain", which has not. rclone's own server (startS3) has
// no versions; this one is the test server of the same library.
type versioned struct {
	profile awsconf.Profile

	mu   sync.Mutex
	deny string   // refuse requests with this in the query: "versions" or "versioning"
	seen []string // the queries of the requests for versions
}

func startVersioned(t *testing.T) *versioned {
	t.Helper()
	if err := initRclone(); err != nil {
		t.Fatal(err)
	}
	back := s3mem.New()
	for _, b := range []string{"kept", "plain"} {
		if err := back.CreateBucket(context.Background(), b); err != nil {
			t.Fatal(err)
		}
	}
	if err := back.SetVersioningConfiguration("kept", gofakes3.VersioningConfiguration{Status: gofakes3.VersioningEnabled}); err != nil {
		t.Fatal(err)
	}
	s := &versioned{}
	fake := gofakes3.New(back).Server()
	front := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		s.mu.Lock()
		if q.Has("versions") {
			s.seen = append(s.seen, r.URL.Path+" prefix="+q.Get("prefix")+" delimiter="+q.Get("delimiter"))
		}
		deny := s.deny != "" && q.Has(s.deny)
		s.mu.Unlock()
		if deny {
			w.Header().Set("Content-Type", "application/xml")
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`<?xml version="1.0" encoding="UTF-8"?><Error><Code>AccessDenied</Code><Message>Access Denied</Message></Error>`))
			return
		}
		fake.ServeHTTP(w, r)
	}))
	t.Cleanup(front.Close)
	home := t.TempDir()
	t.Setenv("AWS_SHARED_CREDENTIALS_FILE", filepath.Join(home, "credentials"))
	t.Setenv("AWS_CONFIG_FILE", filepath.Join(home, "config"))
	s.profile = awsconf.Profile{Name: awsconf.Local, Region: awsconf.DefaultRegion, Endpoint: front.URL, Style: "path"}
	if err := awsconf.Write(s.profile, testAccess, testSecret); err != nil {
		t.Fatal(err)
	}
	return s
}

func (s *versioned) refuse(what string) {
	s.mu.Lock()
	s.deny, s.seen = what, nil
	s.mu.Unlock()
}

// bucketDrive is a drive with the service "bucket" alone, as Mount makes it,
// but without a mount point.
func bucketDrive(t *testing.T, p awsconf.Profile, bucket string) *Mounted {
	t.Helper()
	r, err := s3Remote(p, Service{Bucket: bucket})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := cacheGet(r); err != nil {
		t.Fatal(err)
	}
	c, err := combined(context.Background(), map[string]string{"bucket": r})
	if err != nil {
		t.Fatal(err)
	}
	g, err := NewGuard(nil)
	if err != nil {
		t.Fatal(err)
	}
	w := g.wrapMixed(c, map[string]bool{"bucket": true})
	w.servers = map[string]string{"bucket": "s3 bucket"}
	w.logins, w.why.tell = map[string]string{"bucket": p.Login}, w.signInReason
	set := CacheLimits{}.settings()
	set["vfs_write_back"] = "100ms"
	var opt vfscommon.Options
	if err := configstruct.Set(defaults(vfscommon.OptionsInfo, set), &opt); err != nil {
		t.Fatal(err)
	}
	v := vfs.New(context.Background(), w, &opt)
	t.Cleanup(func() {
		w.close()
		v.Shutdown()
	})
	return &Mounted{mp: &mountlib.MountPoint{VFS: v}, f: w}
}

func (m *Mounted) testSave(t *testing.T, name, text string) {
	t.Helper()
	v := m.mp.VFS
	if err := v.MkdirAll(filepath.ToSlash(filepath.Dir(name)), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := v.WriteFile(name, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	m.testUploaded(t)
	time.Sleep(5 * time.Millisecond) // versions have the time of their upload, in ms
}

func (m *Mounted) testUploaded(t *testing.T) {
	t.Helper()
	waitUploads(m.mp.VFS, m.f)
	if u := uploads(m.mp.VFS, m.f); u != (Uploads{}) {
		t.Fatalf("not uploaded: %+v", u)
	}
}

// TestS3Versions: the earlier versions and the deleted files of a bucket with
// versioning are found with one request for the folder, read, and restored
// through the drive.
func TestS3Versions(t *testing.T) {
	s := startVersioned(t)
	ctx := context.Background()
	m := bucketDrive(t, s.profile, "kept")
	v := m.mp.VFS
	for _, text := range []string{"one", "second", "the third"} {
		m.testSave(t, "bucket/lab/a.txt", text)
	}
	m.testSave(t, "bucket/lab/gone.txt", "gone")
	m.testSave(t, "bucket/lab/same.txt", "same")
	m.testSave(t, "bucket/lab/sub/deep.txt", "deep")
	m.testSave(t, "bucket/lab/sub/deep.txt", "deeper")
	m.testSave(t, "bucket/lab/x-v2026-01-02-030405-678.txt", "a name like rclone's for versions")
	m.testSave(t, "bucket/elsewhere/b.txt", "1")
	m.testSave(t, "bucket/elsewhere/b.txt", "2")
	if err := v.Remove("bucket/lab/gone.txt"); err != nil {
		t.Fatal(err)
	}

	h, err := OpenS3History(ctx, s.profile, Service{Bucket: "kept"})
	if err != nil {
		t.Fatal(err)
	}
	defer h.Close()
	if h.Base() != "/kept" {
		t.Error(h.Base())
	}
	s.refuse("")
	list, snaps, err := h.Folder("lab")
	if err != nil || len(snaps) != 0 {
		t.Fatal(list, snaps, err)
	}
	var got []string
	for _, e := range list {
		line := fmt.Sprintf("%s dir=%v deleted=%v", e.Name, e.Dir, e.Deleted)
		for _, o := range e.Versions {
			line += fmt.Sprint(" ", o.Size)
			if o.Snapshot != "" || o.Time.IsZero() || time.Since(o.Time) > time.Minute {
				t.Errorf("%s: %+v", e.Name, o)
			}
		}
		got = append(got, line)
	}
	want := []string{"sub dir=true deleted=false", "a.txt dir=false deleted=false 6 3", "gone.txt dir=false deleted=true 4",
		"same.txt dir=false deleted=false", "x-v2026-01-02-030405-678.txt dir=false deleted=false"}
	if !slices.Equal(got, want) {
		t.Errorf("lab:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if !slices.Equal(s.seen, []string{"/kept prefix=lab/ delimiter=/"}) {
		t.Errorf("requests for versions: %q", s.seen)
	}
	if t.Failed() {
		t.FailNow()
	}

	// Read an old version, and one of a deleted file.
	tmp := t.TempDir()
	fetch := func(e HistoryEntry, n int, want string) string {
		t.Helper()
		file := filepath.Join(tmp, fmt.Sprint(e.Name, n))
		if err := h.Fetch(ctx, e.Versions[n], file); err != nil {
			t.Fatal(err)
		}
		if b, _ := os.ReadFile(file); string(b) != want {
			t.Errorf("%s version %d: %q, want %q", e.Name, n, b, want)
		}
		return file
	}
	fetch(list[1], 0, "second")
	one := fetch(list[1], 1, "one")
	gone := fetch(list[2], 0, "gone")

	// Restore them through the drive, as the restore window does.
	if !m.MayStore("bucket/lab/a.txt") || m.Exists("bucket/lab/gone.txt") {
		t.Error("before the restore")
	}
	if err := m.Store(one, "bucket/lab/a.txt"); err != nil {
		t.Fatal(err)
	}
	if err := m.Store(gone, "bucket/lab/gone.txt"); err != nil {
		t.Fatal(err)
	}
	m.testUploaded(t)
	for name, want := range map[string]string{"bucket/lab/a.txt": "one", "bucket/lab/gone.txt": "gone"} {
		if b, err := v.ReadFile(name); err != nil || string(b) != want {
			t.Errorf("%s after the restore: %q, %v", name, b, err)
		}
	}
	// Nothing is lost by a restore: what was current is a version now.
	list, _, err = h.Folder("lab")
	if err != nil || len(list) != 5 || len(list[1].Versions) != 3 || list[1].Versions[0].Size != 9 || list[2].Deleted || len(list[2].Versions) != 1 {
		t.Errorf("after the restore: %+v, %v", list, err)
	}
	if list, _, err = h.Folder("lab/sub"); err != nil || len(list) != 1 || len(list[0].Versions) != 1 {
		t.Errorf("sub: %+v, %v", list, err)
	}
	if list, _, err = h.Folder("nothing/here"); err != nil || len(list) != 0 {
		t.Errorf("no such folder: %+v, %v", list, err)
	}
	if _, err := h.Tree(ctx, Snapshot{}); err == nil {
		t.Error("a bucket has no snapshot to restore a folder from")
	}

	// The drive itself shows no versions.
	names, err := v.ReadDir("bucket/lab")
	if err != nil || len(names) != 5 {
		t.Errorf("the drive shows %d names in lab, %v", len(names), err)
	}

	// A folder below the bucket as the service.
	sub, err := OpenS3History(ctx, s.profile, Service{Bucket: "kept", Root: "lab"})
	if err != nil {
		t.Fatal(err)
	}
	if list, _, err = sub.Folder(""); err != nil || len(list) != 5 || sub.Base() != "/kept/lab" {
		t.Errorf("service lab: %+v, %v", list, err)
	}

	// Keys that may not ask whether there are versions still show them ...
	s.refuse("versioning")
	if h2, err := OpenS3History(ctx, s.profile, Service{Bucket: "kept"}); err != nil {
		t.Errorf("without the right to ask for versioning: %v", err)
	} else if list, _, err := h2.Folder("lab"); err != nil || len(list) != 5 {
		t.Errorf("without the right to ask for versioning: %+v, %v", list, err)
	}
	// ... and keys that may not list versions get a reason.
	s.refuse("versions")
	if _, _, err := h.Folder("lab"); !errors.Is(err, ErrS3VersionsDenied) {
		t.Errorf("without the right to list versions: %v", err)
	}
	s.refuse("")

	// A bucket without versioning.
	if _, err := OpenS3History(ctx, s.profile, Service{Bucket: "plain"}); !errors.Is(err, ErrS3NoVersions) {
		t.Errorf("no versioning: %v", err)
	}
	if _, err := OpenS3History(ctx, s.profile, Service{Bucket: "nothing"}); !errors.Is(err, ErrS3NoBucket) {
		t.Errorf("no bucket: %v", err)
	}
}

// signOn is what "aws sso login" leaves on a computer, and the service that
// turns it into access keys. The real sign-in in a browser is not part of
// it.
type signOn struct {
	token string // the file of the sign-in
	mu    sync.Mutex
	asked int
}

const ssoToken = "token-of-the-test"

// startSignOn adds the profile "work" for the service of s: it signs in with
// the session "corp".
func startSignOn(t *testing.T, s *s3Server) (*signOn, awsconf.Profile) {
	t.Helper()
	o := &signOn{}
	portal := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		o.mu.Lock()
		o.asked++
		o.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path != "/federation/credentials" || r.Header.Get("x-amz-sso_bearer_token") != ssoToken {
			w.Header().Set("x-amzn-ErrorType", "UnauthorizedException")
			w.WriteHeader(http.StatusUnauthorized)
			fmt.Fprint(w, `{"message":"Session token not found or invalid"}`)
			return
		}
		// Keys for two seconds, so that the test need not wait long for their end.
		fmt.Fprintf(w, `{"roleCredentials":{"accessKeyId":%q,"secretAccessKey":%q,"sessionToken":"session","expiration":%d}}`,
			testAccess, testSecret, time.Now().Add(2*time.Second).UnixMilli())
	}))
	t.Cleanup(portal.Close)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	conf := os.Getenv("AWS_CONFIG_FILE")
	old, err := os.ReadFile(conf)
	if err != nil {
		t.Fatal(err)
	}
	text := string(old) + "[profile work]\nsso_session = corp\nsso_account_id = 123456789012\nsso_role_name = Lab\nregion = us-east-1\nservices = test\n" +
		"[sso-session corp]\nsso_start_url = https://example.awsapps.com/start\nsso_region = us-east-1\n" +
		"[services test]\ns3 =\n  endpoint_url = " + s.profile.Endpoint + "\nsso =\n  endpoint_url = " + portal.URL + "\n" +
		// The older way to write it, without a session.
		"[profile legacy]\nsso_start_url = https://example.awsapps.com/start\nsso_region = us-east-1\nsso_account_id = 123456789012\nsso_role_name = Lab\nservices = test\n"
	if err := os.WriteFile(conf, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	sum := sha1.Sum([]byte("corp"))
	o.token = filepath.Join(home, ".aws", "sso", "cache", hex.EncodeToString(sum[:])+".json")
	if err := os.MkdirAll(filepath.Dir(o.token), 0o700); err != nil {
		t.Fatal(err)
	}
	p, err := awsconf.Find("work")
	if err != nil || p.Login != "work" || p.Endpoint != s.profile.Endpoint {
		t.Fatalf("%+v, %v", p, err)
	}
	p.Style = "virtual" // as startS3
	return o, p
}

// signIn writes the file of a sign-in that is good until the time until.
func (o *signOn) signIn(t *testing.T, token string, until time.Time) {
	t.Helper()
	text := fmt.Sprintf(`{"accessToken":%q,"expiresAt":%q}`, token, until.UTC().Format(time.RFC3339))
	if err := os.WriteFile(o.token, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

// TestS3SignIn: a profile with single sign-on works while the sign-in is
// good. Without it the reason is known, a saved file waits in the cache, and
// it is uploaded when the user has signed in again.
func TestS3SignIn(t *testing.T) {
	s := startS3(t)
	o, p := startSignOn(t, s)
	ctx := context.Background()
	hour := time.Now().Add(time.Hour)

	start := time.Now()
	if err := CheckBucket(ctx, p, nil, "lab-data", ""); !errors.Is(err, ErrS3SignIn) {
		t.Errorf("never signed in: %v", err)
	}
	if d := time.Since(start); d > 20*time.Second {
		t.Errorf("never signed in: the answer took %v", d)
	}
	// The drive still connects then, so checkBuckets can say what to do, and
	// the same remote works after the sign-in.
	if r, err := s3Remote(p, Service{Bucket: "lab-data"}); err != nil {
		t.Fatal(err)
	} else if _, err := cacheGet(r); err != nil {
		t.Errorf("connecting without a sign-in: %v", err)
	}
	if old, err := awsconf.Find("legacy"); err != nil || old.Login != "legacy" {
		t.Errorf("%+v, %v", old, err)
	} else if err := CheckBucket(ctx, old, nil, "lab-data", ""); !errors.Is(err, ErrS3SignIn) {
		t.Errorf("never signed in, without a session: %v", err)
	}
	o.signIn(t, ssoToken, time.Now().Add(-time.Hour))
	if err := CheckBucket(ctx, p, nil, "lab-data", ""); !errors.Is(err, ErrS3SignIn) {
		t.Errorf("sign-in of yesterday: %v", err)
	}
	o.signIn(t, "ended-by-the-service", hour)
	if _, err := Buckets(ctx, p, nil); !errors.Is(err, ErrS3SignIn) {
		t.Errorf("sign-in that the service has ended: %v", err)
	}
	o.signIn(t, ssoToken, hour)
	if err := CheckBucket(ctx, p, nil, "lab-data", ""); err != nil {
		t.Fatalf("signed in: %v", err)
	}
	if got, err := Buckets(ctx, p, nil); err != nil || len(got) != 2 {
		t.Errorf("signed in: %v, %v", got, err)
	}

	m := bucketDrive(t, p, "lab-data")
	v := m.mp.VFS
	m.testSave(t, "bucket/a.txt", "saved while signed in")
	sameOnServer(t, filepath.Join(s.dir, "lab-data", "a.txt"), []byte("saved while signed in"))

	// The sign-in ends while the drive is connected.
	if err := os.Remove(o.token); err != nil {
		t.Fatal(err)
	}
	time.Sleep(2500 * time.Millisecond) // the keys end
	if err := v.WriteFile("bucket/b.txt", []byte("saved after the sign-in ended"), 0o600); err != nil {
		t.Fatalf("saving without a sign-in: %v", err)
	}
	var q []Upload
	for end := time.Now().Add(40 * time.Second); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
		if q = m.Queue(); len(q) == 1 && q[0].Failing {
			break
		}
	}
	if len(q) != 1 || !q[0].Failing || !strings.Contains(q[0].Error, "aws sso login --profile work") {
		t.Fatalf("waiting uploads without a sign-in: %+v", q)
	}
	t.Log(q[0].Error)
	if _, err := os.Stat(filepath.Join(s.dir, "lab-data", "b.txt")); err == nil {
		t.Error("uploaded without a sign-in")
	}
	if b, err := v.ReadFile("bucket/b.txt"); err != nil || string(b) != "saved after the sign-in ended" {
		t.Errorf("the saved file on the drive: %q, %v", b, err)
	}

	// The user signs in again: nothing else is needed.
	o.signIn(t, ssoToken, hour)
	if err := m.UploadNow(); err != nil {
		t.Fatal(err)
	}
	m.testUploaded(t)
	sameOnServer(t, filepath.Join(s.dir, "lab-data", "b.txt"), []byte("saved after the sign-in ended"))
	if o.asked < 2 {
		t.Errorf("the sign-in service was asked %d times for keys", o.asked)
	}
	if q := m.Queue(); len(q) != 0 {
		t.Errorf("still waiting: %+v", q)
	}
}
