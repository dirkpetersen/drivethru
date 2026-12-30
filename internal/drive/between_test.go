package drive

import (
	"context"
	"flag"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/pkg/sftp"
	"github.com/rclone/rclone/fs/operations"
)

// TestOwnServerProcess is one of the servers of twoServers, not a test. It
// knows only the files below its folder, as another computer would.
func TestOwnServerProcess(t *testing.T) {
	if os.Getenv("DRIVETHRU_OWN_SFTP") == "" {
		t.Skip("only for twoServers")
	}
	d := ownFiles(flag.Arg(0))
	sftp.NewRequestServer(struct {
		io.Reader
		io.WriteCloser
	}{os.Stdin, os.Stdout}, sftp.Handlers{FileGet: d, FilePut: d, FileCmd: d, FileList: d}).Serve()
	os.Exit(0)
}

type ownFiles string

func (d ownFiles) path(p string) string { return filepath.Join(string(d), filepath.FromSlash(p)) }

func (d ownFiles) Fileread(r *sftp.Request) (io.ReaderAt, error) { return os.Open(d.path(r.Filepath)) }

func (d ownFiles) Filewrite(r *sftp.Request) (io.WriterAt, error) {
	return os.Create(d.path(r.Filepath))
}

func (d ownFiles) PosixRename(r *sftp.Request) error {
	return os.Rename(d.path(r.Filepath), d.path(r.Target))
}

func (d ownFiles) Filecmd(r *sftp.Request) error {
	switch r.Method {
	case "Setstat":
		return nil
	case "Rename":
		return d.PosixRename(r)
	case "Mkdir":
		return os.Mkdir(d.path(r.Filepath), 0o755)
	case "Rmdir", "Remove":
		return os.Remove(d.path(r.Filepath))
	}
	return sftp.ErrSSHFxOpUnsupported
}

type fileInfos []os.FileInfo

func (l fileInfos) ListAt(to []os.FileInfo, at int64) (int, error) {
	if at >= int64(len(l)) {
		return 0, io.EOF
	}
	n := copy(to, l[at:])
	if n < len(to) {
		return n, io.EOF
	}
	return n, nil
}

func (d ownFiles) Filelist(r *sftp.Request) (sftp.ListerAt, error) {
	if r.Method != "List" {
		i, err := os.Stat(d.path(r.Filepath))
		return fileInfos{i}, err
	}
	entries, err := os.ReadDir(d.path(r.Filepath))
	var l fileInfos
	for _, e := range entries {
		if i, err := e.Info(); err == nil {
			l = append(l, i)
		}
	}
	return l, err
}

// twoServers are the services one and two on two SFTP servers, whose home
// folders are the local folders a and b.
func twoServers(t *testing.T) (f *guardedFs, a, b string) {
	t.Helper()
	t.Setenv("DRIVETHRU_OWN_SFTP", "1")
	if err := initRclone(); err != nil {
		t.Fatal(err)
	}
	a, b = t.TempDir(), t.TempDir()
	remotes := map[string]string{}
	for name, dir := range map[string]string{"one": a, "two": b} {
		r, err := sftpRemote(Service{Name: name}, []string{os.Args[0], "-test.run=^TestOwnServerProcess$", "--", dir})
		if err != nil {
			t.Fatal(err)
		}
		remotes[name] = r
	}
	c, err := combined(context.Background(), remotes)
	if err != nil {
		t.Fatal(err)
	}
	g, err := NewGuard(nil)
	if err != nil {
		t.Fatal(err)
	}
	f = g.wrap(c)
	f.servers = map[string]string{"one": "a", "two": "b"}
	t.Cleanup(f.close)
	return f, a, b
}

func write(t *testing.T, text string, name ...string) {
	t.Helper()
	p := filepath.Join(name...)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func holds(t *testing.T, want string, name ...string) {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(name...))
	if err != nil || string(b) != want {
		t.Errorf("%s: %q, %v, want %q", filepath.Join(name[1:]...), b, err, want)
	}
}

// TestMoveBetweenServers: rclone renames on the server of the new name, with
// the path that the file has on the old one. Another file there with that
// path must not move.
func TestMoveBetweenServers(t *testing.T) {
	f, a, b := twoServers(t)
	ctx := context.Background()
	write(t, "of server one", a, "notes.txt")
	write(t, "of server two", b, "notes.txt")
	write(t, "of server one", a, "dir", "x.txt")
	write(t, "of server two", b, "dir", "x.txt")

	o, err := f.NewObject(ctx, "one/notes.txt")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = operations.Move(ctx, f, nil, "two/moved.txt", o); err == nil {
		t.Error("moving a file to another server must fail")
	}
	if err := operations.DirMove(ctx, f, "one/dir", "two/moved"); err == nil {
		t.Error("moving a folder to another server must fail")
	}
	for _, n := range []string{"notes.txt", "dir/x.txt"} {
		holds(t, "of server one", a, n)
		holds(t, "of server two", b, n)
	}
	if f.apart("ONE/a", "one/b") || !f.apart("ONE/a", "Two/a") || f.apart("one/a", "one") {
		t.Error("the case of a service name matters")
	}
	// On the same server it works.
	if o, err = f.NewObject(ctx, "one/notes.txt"); err != nil {
		t.Fatal(err)
	}
	if _, err := operations.Move(ctx, f, nil, "one/new.txt", o); err != nil {
		t.Error(err)
	}
	if err := operations.DirMove(ctx, f, "one/dir", "one/new"); err != nil {
		t.Error(err)
	}
	holds(t, "of server one", a, "new.txt")
	holds(t, "of server one", a, "new", "x.txt")
}
