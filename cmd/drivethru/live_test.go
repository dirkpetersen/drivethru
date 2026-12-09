package main

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/dirkpetersen/drivethru/internal/drive"
	"github.com/dirkpetersen/drivethru/internal/sshconfig"
	"github.com/dirkpetersen/drivethru/internal/sshx"
	"github.com/rclone/rclone/fs/config"
)

// The live tests mount a real SSH server end to end: helper, sign-in with
// the SSH agent, rclone mount, file work, disconnect, check on the server.
// They run only with DRIVETHRU_LIVE=user@host (Linux or macOS, agent login,
// no questions but the host key). The home folder is a temp folder, so
// ~/.ssh is untouched; on the server they use a new folder in the home
// folder and remove it at the end.

// live is one mounted test drive.
type live struct {
	home   string              // the temp home folder
	root   string              // the test folder on the server, relative to its home
	m      *drive.Mounted      // the drive
	remote func(string) string // runs a command on the server
}

func startLive(t *testing.T) *live {
	target := os.Getenv("DRIVETHRU_LIVE")
	if target == "" || runtime.GOOS == "windows" {
		t.Skip("set DRIVETHRU_LIVE=user@host to run")
	}
	user, host, _ := cutLast(target, "@")
	bin := filepath.Join(t.TempDir(), "drivethru")
	if out, err := exec.Command("go", "build", "-o", bin, ".").CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_RUNTIME_DIR", "")
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	t.Cleanup(cancel) // registered first, so it runs after the remote clean-up

	p, _ := sshconfig.DefaultPaths()
	sock, _ := sshx.SocketPath()
	go sshx.Serve(ctx, sshx.HelperOptions{SocketPath: sock, Paths: p})

	root := fmt.Sprintf("drivethru-live-%d", time.Now().UnixNano())
	d := drive.Drive{Host: host, User: user, Service: "live", Root: root}
	if err := d.Clean(); err != nil {
		t.Fatal(err)
	}
	d, err := drive.SetupSSH(p, d)
	if err != nil {
		t.Fatal(err)
	}
	remote := func(cmd string) string {
		t.Helper()
		cl, err := sshx.Connect(ctx, d.Alias, yesPrompter{}, sshx.ConnectOptions{Spawn: func() error { return nil }})
		if err != nil {
			t.Fatal(err)
		}
		defer cl.Close()
		s, err := cl.NewSession()
		if err != nil {
			t.Fatal(err)
		}
		defer s.Close()
		out, err := s.CombinedOutput(cmd)
		if err != nil {
			t.Fatalf("%s: %v\n%s", cmd, err, out)
		}
		return string(out)
	}
	remote("mkdir " + root)
	t.Cleanup(func() { remote("rm -rf " + root) })

	m, err := drive.Mount(ctx, d, []string{bin, "ssh-exec", d.Alias})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { m.Unmount() })
	return &live{home: home, root: root, m: m, remote: remote}
}

// inCache reports whether a file named name is in the VFS cache (Office
// needs the cache on). rclone sets its cache folder once per process, so
// ask rclone where it is.
func (l *live) inCache(name string) bool {
	found := false
	filepath.Walk(filepath.Join(config.GetCacheDir(), "vfs"), func(p string, _ os.FileInfo, _ error) error {
		found = found || filepath.Base(p) == name
		return nil
	})
	return found
}

// TestLiveMount: write, write in place, save through a temp file and a
// rename, then check the result on the server after disconnect.
func TestLiveMount(t *testing.T) {
	l := startLive(t)
	doc := filepath.Join(l.m.Point, "notes.txt")
	if err := os.WriteFile(doc, []byte("version 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// Office opens files read/write and writes in place: needs the cache.
	f, err := os.OpenFile(doc, os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteAt([]byte("2"), 8); err != nil {
		t.Fatal(err)
	}
	f.Close()
	want := "version 3\n"
	tmp := filepath.Join(l.m.Point, "~WRL0001.tmp")
	if err := os.WriteFile(tmp, []byte(want), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(tmp, doc); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(doc); err != nil || string(got) != want {
		t.Fatalf("through the drive: %q, %v", got, err)
	}
	if !l.inCache("notes.txt") {
		t.Fatal("notes.txt is not in the VFS cache")
	}
	if err := l.m.Unmount(); err != nil {
		t.Fatal(err)
	}
	if got := l.remote("cat " + l.root + "/notes.txt; ls -a " + l.root); got != want+".\n..\nnotes.txt\n" {
		t.Fatalf("on the server: %q", got)
	}
}

// TestLiveWordFile saves a real Word file over the drive the way Word does
// (owner lock file ~$name.docx, temp file, rename, lock removed), opens it
// again from the drive, has LibreOffice (when installed) open and convert it
// straight from the drive, and checks the server has the same bytes.
func TestLiveWordFile(t *testing.T) {
	l := startLive(t)
	const text = "DriveThru Word test: grab your files to go."
	docx := makeDocx(t, text)
	doc := filepath.Join(l.m.Point, "Report.docx")
	lock := filepath.Join(l.m.Point, "~$Report.docx")
	tmp := filepath.Join(l.m.Point, "~WRD0001.tmp")

	if err := os.WriteFile(lock, []byte("owner lock"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(tmp, docx, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(tmp, doc); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(lock); err != nil {
		t.Fatal(err)
	}

	// Open it from the drive as a Word file (a zip with word/document.xml).
	zr, err := zip.OpenReader(doc)
	if err != nil {
		t.Fatalf("opening the .docx from the drive: %v", err)
	}
	if body := zipFile(t, &zr.Reader, "word/document.xml"); !strings.Contains(body, text) {
		t.Fatalf("document.xml from the drive has no text: %q", body)
	}
	zr.Close()

	if soffice, err := exec.LookPath("soffice"); err != nil {
		t.Log("LibreOffice not installed: skipped opening the file in an office app")
	} else {
		out := filepath.Join(l.m.Point, "out")
		profile := "file://" + filepath.Join(l.home, "lo-profile")
		cmd := exec.Command(soffice, "-env:UserInstallation="+profile, "--headless", "--convert-to", "txt:Text", "--outdir", out, doc)
		if b, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("LibreOffice could not open the file on the drive: %v\n%s", err, b)
		}
		got, err := os.ReadFile(filepath.Join(out, "Report.txt"))
		if err != nil || !strings.Contains(string(got), text) {
			t.Fatalf("LibreOffice read %q, %v", got, err)
		}
	}
	if !l.inCache("Report.docx") {
		t.Fatal("Report.docx is not in the VFS cache")
	}
	if err := l.m.Unmount(); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(docx)
	got := l.remote("sha256sum " + l.root + "/Report.docx; ls -a " + l.root)
	if want := hex.EncodeToString(sum[:]) + "  " + l.root + "/Report.docx\n"; !strings.HasPrefix(got, want) {
		t.Fatalf("on the server: %q, want prefix %q", got, want)
	}
	if strings.Contains(got, "~$") || strings.Contains(got, ".tmp") {
		t.Fatalf("lock or temp file left on the server: %q", got)
	}
}

// makeDocx builds a minimal valid Word document holding text.
func makeDocx(t *testing.T, text string) []byte {
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	for _, f := range []struct{ name, body string }{
		{"[Content_Types].xml", `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="xml" ContentType="application/xml"/><Override PartName="/word/document.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml"/></Types>`},
		{"_rels/.rels", `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="word/document.xml"/></Relationships>`},
		{"word/document.xml", `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:body><w:p><w:r><w:t>` + text + `</w:t></w:r></w:p></w:body></w:document>`},
	} {
		w, err := z.Create(f.name)
		if err != nil {
			t.Fatal(err)
		}
		io.WriteString(w, f.body)
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func zipFile(t *testing.T, z *zip.Reader, name string) string {
	f, err := z.Open(name)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	b, _ := io.ReadAll(f)
	return string(b)
}

func cutLast(s, sep string) (string, string, bool) {
	for i := len(s) - len(sep); i >= 0; i-- {
		if s[i:i+len(sep)] == sep {
			return s[:i], s[i+len(sep):], true
		}
	}
	return "", s, false
}

type yesPrompter struct{}

func (yesPrompter) Ask(_ context.Context, q sshx.Question) (string, error) {
	if q.Kind == sshx.AskHostKey {
		return "yes", nil
	}
	return "", fmt.Errorf("unexpected question %d: %s", q.Kind, q.Prompt)
}
func (yesPrompter) Notify(string) {}
