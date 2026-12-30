//go:build !no_s3

package drive

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	_ "github.com/rclone/rclone/cmd/serve/s3" // the server of these tests
	rfs "github.com/rclone/rclone/fs"
	"github.com/rclone/rclone/fs/cache"
	"github.com/rclone/rclone/fs/config/configstruct"
	"github.com/rclone/rclone/fs/rc"
	"github.com/rclone/rclone/vfs"
	"github.com/rclone/rclone/vfs/vfscommon"

	"github.com/dirkpetersen/drivethru/internal/awsconf"
)

// s3Server is an S3 service whose buckets are the folders of dir.
type s3Server struct {
	dir     string
	profile awsconf.Profile

	mu   sync.Mutex
	fail bool     // refuse uploads
	seen []string // the requests, as "PUT /bucket/key" and "COPY /bucket/key"
}

func (s *s3Server) requests(prefix string) (out []string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, r := range s.seen {
		if strings.HasPrefix(r, prefix) {
			out = append(out, r)
		}
	}
	return out
}

func (s *s3Server) forget() {
	s.mu.Lock()
	s.seen = nil
	s.mu.Unlock()
}

const testAccess, testSecret = "TESTACCESS", "testsecret"

// startS3 starts the service and writes a profile for it.
func startS3(t *testing.T) *s3Server {
	t.Helper()
	if err := initRclone(); err != nil {
		t.Fatal(err)
	}
	s := &s3Server{dir: t.TempDir()}
	for _, b := range []string{"lab-data", "other"} {
		if err := os.Mkdir(filepath.Join(s.dir, b), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	out, err := rc.Calls.Get("serve/start").Fn(context.Background(), rc.Params{
		"type": "s3", "fs": s.dir, "addr": "127.0.0.1:0", "auth_key": `"` + testAccess + "," + testSecret + `"`,
		"etag_hash": "MD5", "dir_cache_time": "0s", "directory_markers": true,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := rc.Calls.Get("serve/stop").Fn(context.Background(), rc.Params{"id": out["id"]}); err != nil {
			t.Error(err)
		}
	})
	to, err := url.Parse("http://" + out["addr"].(string))
	if err != nil {
		t.Fatal(err)
	}
	pass := httputil.NewSingleHostReverseProxy(to) // keeps the Host, which is signed
	front := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		what := r.Method
		if r.Header.Get("X-Amz-Copy-Source") != "" {
			what = "COPY"
		}
		s.mu.Lock()
		s.seen = append(s.seen, what+" "+r.URL.Path)
		fail := s.fail && r.Method == http.MethodPut
		s.mu.Unlock()
		if fail {
			http.Error(w, "no", http.StatusServiceUnavailable)
			return
		}
		pass.ServeHTTP(w, r)
	}))
	t.Cleanup(front.Close)
	home := t.TempDir()
	t.Setenv("AWS_SHARED_CREDENTIALS_FILE", filepath.Join(home, "credentials"))
	t.Setenv("AWS_CONFIG_FILE", filepath.Join(home, "config"))
	s.profile = awsconf.Profile{Name: awsconf.Local, Region: awsconf.DefaultRegion, Endpoint: front.URL, Style: "virtual"}
	if err := awsconf.Write(s.profile, testAccess, testSecret); err != nil {
		t.Fatal(err)
	}
	return s
}

func TestS3Account(t *testing.T) {
	s := startS3(t)
	ctx := context.Background()
	write(t, "x", s.dir, "lab-data", "folder", "x.txt")
	good := &S3Keys{testAccess, testSecret}
	for name, keys := range map[string]*S3Keys{"from the file": nil, "typed": good} {
		if got, err := Buckets(ctx, s.profile, keys); err != nil || !slices.Equal(got, []string{"lab-data", "other"}) {
			t.Errorf("%s: %v, %v", name, got, err)
		}
		for _, b := range []struct {
			bucket, folder string
			want           error
		}{{"lab-data", "", nil}, {"lab-data", "folder", nil}, {"other", "", nil}, {"nothing", "", ErrS3NoBucket}, {"other", "nothing", ErrS3NoBucket}} {
			if err := CheckBucket(ctx, s.profile, keys, b.bucket, b.folder); !errors.Is(err, b.want) || (err == nil) != (b.want == nil) {
				t.Errorf("%s: %s/%s: %v", name, b.bucket, b.folder, err)
			}
		}
	}
	for _, keys := range []*S3Keys{{testAccess, "wrong"}, {"WRONG", testSecret}} {
		_, err := Buckets(ctx, s.profile, keys)
		if !errors.Is(err, ErrS3Keys) || strings.Contains(err.Error(), testSecret) {
			t.Errorf("wrong keys: %v", err)
		}
	}
	gone := s.profile
	gone.Endpoint = "http://127.0.0.1:9" // nothing listens there
	start := time.Now()
	if _, err := Buckets(ctx, gone, good); err == nil || errors.Is(err, ErrS3Keys) || strings.Contains(err.Error(), testSecret) {
		t.Errorf("no server: %v", err)
	} else if d := time.Since(start); d > 20*time.Second {
		t.Errorf("no server: took %v", d)
	}
}

// mixed is a drive with a bucket and a folder on an SSH server.
type mixed struct {
	*testing.T
	s   *s3Server
	ssh string // the local folder of the SSH server
	f   *guardedFs
	v   *vfs.VFS
}

func newMixed(t *testing.T) *mixed {
	t.Helper()
	s := startS3(t)
	x := &mixed{T: t, s: s, ssh: t.TempDir()}
	t.Setenv("DRIVETHRU_OWN_SFTP", "1")
	r1, err := s3Remote(s.profile, Service{Bucket: "lab-data"})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(r1, testSecret) || strings.Contains(r1, testAccess) {
		t.Error("the keys are in the remote's name, which rclone logs")
	}
	if _, err := cacheGet(r1); err != nil {
		t.Fatal(err)
	}
	r2, err := sftpRemote(Service{Name: "ssh"}, []string{os.Args[0], "-test.run=^TestOwnServerProcess$", "--", x.ssh})
	if err != nil {
		t.Fatal(err)
	}
	c, err := combined(context.Background(), map[string]string{"bucket": r1, "ssh": r2})
	if err != nil {
		t.Fatal(err)
	}
	g, err := NewGuard(nil)
	if err != nil {
		t.Fatal(err)
	}
	x.f = g.wrapMixed(c, map[string]bool{"bucket": true, "ssh": false})
	x.f.servers = map[string]string{"bucket": "s3 bucket", "ssh": "a"}
	set := CacheLimits{}.settings()
	set["vfs_write_back"] = "100ms"
	var opt vfscommon.Options
	if err := configstruct.Set(defaults(vfscommon.OptionsInfo, set), &opt); err != nil {
		t.Fatal(err)
	}
	x.v = vfs.New(context.Background(), x.f, &opt)
	t.Cleanup(func() {
		x.f.close()
		x.v.Shutdown()
	})
	return x
}

func (x *mixed) save(name, text string) {
	x.Helper()
	if err := x.v.MkdirAll(path.Dir(name), 0o700); err != nil {
		x.Fatal(err)
	}
	if err := x.v.WriteFile(name, []byte(text), 0o600); err != nil {
		x.Fatal(err)
	}
	x.uploaded()
}

func (x *mixed) uploaded() {
	x.Helper()
	for end := time.Now().Add(20 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		if u := uploads(x.v, x.f); u.Waiting+u.Active+u.Failing == 0 {
			return
		}
		if time.Now().After(end) {
			x.Fatalf("not uploaded: %+v", uploads(x.v, x.f))
		}
	}
}

func (x *mixed) text(name string) string {
	x.Helper()
	b, err := x.v.ReadFile(name)
	if err != nil {
		x.Errorf("reading %s: %v", name, err)
	}
	return string(b)
}

// TestBucketNextToSSH: a bucket works, and does not make the SSH service
// next to it less safe or slower.
func TestBucketNextToSSH(t *testing.T) {
	x := newMixed(t)
	bucket := filepath.Join(x.s.dir, "lab-data")

	// SSH: an upload goes to a temporary name, a folder is renamed at once.
	ft := x.f.Features()
	if !ft.PartialUploads || ft.Move == nil || ft.DirMove == nil || ft.About == nil || ft.SlowModTime {
		t.Errorf("features: %+v", ft)
	}
	x.save("ssh/dir/a.txt", "one")
	x.save("ssh/dir/a.txt", "two")
	holds(t, "two", x.ssh, "dir", "a.txt")
	if err := x.v.Rename("ssh/dir", "ssh/new"); err != nil {
		t.Error(err)
	}
	holds(t, "two", x.ssh, "new", "a.txt")

	// The bucket: saving is one upload under the right name, no copy.
	x.s.forget()
	x.save("bucket/sub/a.txt", "one")
	holds(t, "one", bucket, "sub", "a.txt")
	x.save("bucket/sub/a.txt", "two")
	holds(t, "two", bucket, "sub", "a.txt")
	long := strings.Repeat("long", 30) + ".txt"
	x.save("bucket/"+long, "long name")
	holds(t, "long name", bucket, long)
	if c := x.s.requests("COPY"); len(c) > 0 {
		t.Errorf("saving copied: %v", c)
	}
	for _, r := range x.s.requests("PUT") {
		if strings.Contains(r, ".partial") {
			t.Error(r)
		}
	}

	// What is in the cache is not loaded again, also after a new listing.
	x.s.forget()
	x.v.FlushDirCache()
	if got := x.text("bucket/sub/a.txt"); got != "two" {
		t.Errorf("read %q", got)
	}
	if g := x.s.requests("GET /lab-data/sub/a.txt"); len(g) > 0 {
		t.Errorf("loaded again: %v", g)
	}
	// A change by somebody else is seen, also with the same size.
	write(t, "TWO", bucket, "sub", "a.txt")
	if err := os.Chtimes(filepath.Join(bucket, "sub", "a.txt"), time.Now(), time.Now().Add(5*time.Second)); err != nil {
		t.Fatal(err)
	}
	x.v.FlushDirCache()
	if got := x.text("bucket/sub/a.txt"); got != "TWO" {
		t.Errorf("after a change on the server: %q", got)
	}

	// A program sets the time of a file: that must not copy it.
	x.s.forget()
	if n, err := x.v.Stat("bucket/sub/a.txt"); err != nil {
		t.Error(err)
	} else if err := n.SetModTime(time.Unix(1e9, 0)); err != nil {
		t.Error(err)
	}
	if c := x.s.requests("COPY"); len(c) > 0 {
		t.Errorf("setting the time copied: %v", c)
	}

	// Saving through a temporary file, as Office does.
	x.save("bucket/sub/~tmp.tmp", "three")
	if err := renameFile(x.v, "bucket/sub/~tmp.tmp", "bucket/sub/a.txt", func() error { return x.v.Rename("bucket/sub/~tmp.tmp", "bucket/sub/a.txt") }); err != nil {
		t.Error(err)
	}
	x.uploaded()
	holds(t, "three", bucket, "sub", "a.txt")

	// Folders: a new, empty one stays; renaming moves everything.
	if err := x.v.Mkdir("bucket/empty", 0o700); err != nil {
		t.Error(err)
	}
	x.v.FlushDirCache()
	if n, err := x.v.Stat("bucket/empty"); err != nil || !n.IsDir() {
		t.Errorf("a new folder: %v, %v", n, err)
	}
	x.save("bucket/sub/deep/b.txt", "b")
	if err := x.v.Rename("bucket/sub", "bucket/moved"); err != nil {
		t.Error(err)
	}
	x.v.FlushDirCache()
	if got := x.text("bucket/moved/a.txt") + x.text("bucket/moved/deep/b.txt"); got != "threeb" {
		t.Errorf("after renaming the folder: %q", got)
	}
	if _, err := x.v.Stat("bucket/sub"); !errors.Is(err, vfs.ENOENT) {
		t.Errorf("the old folder: %v", err)
	}
	if err := x.v.Remove("bucket/moved/a.txt"); err != nil {
		t.Error(err)
	}
	if _, err := os.Stat(filepath.Join(bucket, "moved", "a.txt")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("deleted file: %v", err)
	}

	// No request for snapshot folders, and nothing moves to the other service.
	if x.f.readOnly(x.v, "bucket/.snap/x") || len(x.s.requests("GET /lab-data/.snap")) > 0 {
		t.Error("looked for snapshots in a bucket")
	}
	if !x.f.apart("bucket/a", "ssh/a") || x.f.apart("bucket/a", "bucket/b") {
		t.Error("apart")
	}
	if fsUsage, err := ft.About(context.Background()); err == nil && fsUsage.Total != nil && *fsUsage.Total == 0 {
		t.Error("the disk seems to have no space")
	}
}

// TestBucketOffline: a file saved while the service does not answer waits,
// and the one in the bucket stays as it is.
func TestBucketOffline(t *testing.T) {
	x := newMixed(t)
	x.save("bucket/a.txt", "old")
	fail := func(on bool) { x.s.mu.Lock(); x.s.fail = on; x.s.mu.Unlock() }
	fail(true)
	if err := x.v.WriteFile("bucket/a.txt", []byte("new"), 0o600); err != nil {
		t.Fatal(err)
	}
	for end := time.Now().Add(30 * time.Second); uploads(x.v, x.f).Failing == 0; time.Sleep(50 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("the upload did not fail")
		}
	}
	holds(t, "old", x.s.dir, "lab-data", "a.txt")
	if got := x.text("bucket/a.txt"); got != "new" {
		t.Errorf("on the drive: %q", got)
	}
	fail(false)
	if err := uploadNow(x.v, x.f); err != nil {
		t.Error(err)
	}
	x.uploaded()
	holds(t, "new", x.s.dir, "lab-data", "a.txt")
}

func TestS3Settings(t *testing.T) {
	local, amazon := awsconf.Profile{Endpoint: "https://S3.example.edu:8443"}, awsconf.Profile{}
	for typed, want := range map[string][2]bool{"": {true, true}, "any": {true, true}, "aws": {false, true}, "https://s3.example.edu": {true, false}, "s3.example.edu, aws": {true, true}, "other.edu": {false, false}} {
		l, err := CleanS3Allow(typed)
		d := Drive{S3Allow: l}
		if err != nil || d.S3Allowed(local) != want[0] || d.S3Allowed(amazon) != want[1] {
			t.Errorf("%q: %v, %v, %v, %v", typed, l, err, d.S3Allowed(local), d.S3Allowed(amazon))
		}
	}
	for typed, want := range map[string]string{"lab": "lab|", " s3://lab/a/b/ ": "lab|a/b", "t:lab/x": "t:lab|x", "": "|"} {
		if b, f := SplitBucket(typed); b+"|"+f != want {
			t.Errorf("%q: %s|%s", typed, b, f)
		}
	}
	s := Service{Bucket: "tenant:lab.data", Profile: "p", Root: "/a/"}
	if err := s.Clean(); err != nil || s.Name != "tenant-lab.data" || s.Root != "a" {
		t.Errorf("%+v, %v", s, err)
	}
	for _, bad := range []Service{{Bucket: "a b", Profile: "p"}, {Bucket: "a"}, {Bucket: "..", Profile: "p"}, {Bucket: "a", Profile: "p", Name: "x/y"}} {
		if bad.Clean() == nil {
			t.Errorf("accepted %+v", bad)
		}
	}
}

func cacheGet(remote string) (rfs.Fs, error) {
	return cache.Get(s3Context(context.Background()), remote)
}
