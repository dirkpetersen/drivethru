package drive

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/rand"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/rclone/rclone/fs/config"
	"github.com/rclone/rclone/fs/config/configstruct"
	"github.com/rclone/rclone/vfs"
	"github.com/rclone/rclone/vfs/vfscommon"
)

// TestMain keeps the tests away from the user's own cache.
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "drivethru-test-")
	if err != nil {
		panic(err)
	}
	for _, k := range []string{"LocalAppData", "XDG_CACHE_HOME", "HOME"} {
		os.Setenv(k, dir)
	}
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

func random(n int) []byte {
	b := make([]byte, n)
	rand.Read(b)
	return b
}

func TestLooksEncrypted(t *testing.T) {
	text := []byte(strings.Repeat("The quick brown fox, 42 jumps; über den Zaun.\n", 3000))
	var gz bytes.Buffer
	w := gzip.NewWriter(&gz)
	w.Write(random(5000))
	w.Close()
	for name, tc := range map[string]struct {
		head []byte
		want bool
	}{
		"text": {text, false}, "short text": {text[:300], false}, "gzip": {gz.Bytes(), false},
		"docx": {append([]byte("PK\x03\x04"), random(9000)...), false}, "tiny": {random(100), false}, "empty": {nil, false},
		"zeros": {make([]byte, 4096), false}, "half": {append(random(4000), make([]byte, 4000)...), false},
	} {
		if got := looksEncrypted(tc.head); got != tc.want {
			t.Errorf("%s: %v", name, got)
		}
	}
	for _, n := range []int{256, 300, 512, 1000, 4096, headSize} {
		missed := 0 // up to 1 in 10000 short samples look less random by chance
		for range 200 {
			b := random(n)
			b[0] = 0 // no magic by chance
			if !looksEncrypted(b) {
				missed++
			}
		}
		if missed > 2 {
			t.Errorf("%d random bytes not recognized %d times of 200", n, missed)
		}
	}
	for name, want := range map[string]bool{"a/Report.DOCX": true, "a.docx.locked": true, "a.txt": true, "a.bin": false, "docx": false, "a.b.q": false} {
		if wasTyped(name) != want {
			t.Errorf("wasTyped(%s) = %v", name, !want)
		}
	}
}

// guarded is the service "one" (a local folder) behind a guard, used through
// the VFS with DriveThru's settings, like the mounted drive.
type guarded struct {
	*testing.T
	dir   string // the "server"
	g     *Guard
	f     *guardedFs
	v     *vfs.VFS
	alarm chan struct{}
}

func newGuarded(t *testing.T, files int) *guarded {
	t.Helper()
	if err := initRclone(); err != nil {
		t.Fatal(err)
	}
	old := cacheHome
	cacheHome = t.TempDir()
	if err := config.SetCacheDir(cacheHome); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cacheHome = old; config.SetCacheDir(old) })
	x := &guarded{T: t, dir: t.TempDir()}
	for i := range files {
		if err := os.WriteFile(filepath.Join(x.dir, x.name(i)), original(i), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	x.connect()
	t.Cleanup(func() { x.disconnect() })
	return x
}

func (x *guarded) name(i int) string { return fmt.Sprintf("f%d.txt", i) }

func original(i int) []byte {
	return []byte(strings.Repeat(fmt.Sprintf("line of file %d\n", i), 200))
}

func (x *guarded) connect() {
	x.Helper()
	x.alarm = make(chan struct{}, 9)
	alarm := x.alarm
	var err error
	if x.g, err = NewGuard(func() { alarm <- struct{}{} }); err != nil {
		x.Fatal(err)
	}
	f, err := combined(context.Background(), map[string]string{"one": x.dir})
	if err != nil {
		x.Fatal(err)
	}
	x.f = x.g.wrap(f)
	set := map[string]string{}
	for k, v := range vfsSettings {
		set[k] = v
	}
	set["vfs_write_back"] = "300ms"
	var opt vfscommon.Options
	if err := configstruct.Set(defaults(vfscommon.OptionsInfo, set), &opt); err != nil {
		x.Fatal(err)
	}
	x.v = vfs.New(context.Background(), x.f, &opt)
}

func (x *guarded) disconnect() {
	x.f.close()
	x.v.WaitForWriters(100 * time.Millisecond)
	x.v.Shutdown()
}

func (x *guarded) write(name string, b []byte) {
	x.Helper()
	if err := x.v.WriteFile("one/"+name, b, 0o600); err != nil {
		x.Fatal(err)
	}
}

func (x *guarded) waitAlarm() {
	x.Helper()
	select {
	case <-x.alarm:
	case <-time.After(20 * time.Second):
		x.Fatal("no alarm")
	}
}

// intact counts the original files on the server.
func (x *guarded) intact(files int) (n int) {
	for i := range files {
		if b, err := os.ReadFile(filepath.Join(x.dir, x.name(i))); err == nil && bytes.Equal(b, original(i)) {
			n++
		}
	}
	return n
}

func (x *guarded) eventually(what string, ok func() bool) {
	x.Helper()
	for end := time.Now().Add(20 * time.Second); !ok(); time.Sleep(50 * time.Millisecond) {
		if time.Now().After(end) {
			x.Fatal("not in time: " + what)
		}
	}
}

// Files encrypted in place: all but the first few stay as they were on the
// server, also after a restart, until the user says that it was intended.
func TestGuardEncryptInPlace(t *testing.T) {
	const n = 20
	x := newGuarded(t, n)
	for i := range n {
		x.write(x.name(i), random(3000))
	}
	x.waitAlarm()
	time.Sleep(time.Second) // more uploads would have gone through by now
	if got := x.intact(n); got < n-alarmFiles+1 {
		t.Fatalf("%d of %d files intact", got, n)
	}
	if h := x.g.Held(); len(h) != alarmFiles || !strings.HasPrefix(h[0], "one/f") {
		t.Errorf("held: %q", h)
	}
	x.v.Remove("one/" + x.name(n-1)) // reports success for a file with a waiting change
	if b, err := os.ReadFile(filepath.Join(x.dir, x.name(n-1))); err != nil || !bytes.Equal(b, original(n-1)) {
		t.Error("deleted a file while changes are held")
	}
	if err := x.v.Rename("one/"+x.name(n-2), "one/x.txt"); err == nil {
		t.Error("renamed a file while changes are held")
	}

	x.disconnect()
	x.connect()
	time.Sleep(time.Second)
	if x.g.Held() == nil || x.intact(n) < n-alarmFiles+1 {
		t.Fatalf("after a restart: held %q, %d intact", x.g.Held(), x.intact(n))
	}
	if err := x.g.Resume(true); err != nil {
		t.Fatal(err)
	}
	// All but the one whose waiting change went with the refused delete.
	x.eventually("uploads after Resume", func() bool { return x.intact(n) <= 1 })
	if x.g.Held() != nil || len(x.alarm) != 0 {
		t.Error("a new alarm right after the user said it was intended")
	}
}

// Encrypted copies are written and the originals deleted at once, without
// waiting for the uploads.
func TestGuardEncryptCopyAndDelete(t *testing.T) {
	const n = 20
	x := newGuarded(t, n)
	refused := 0
	for i := range n {
		x.write(x.name(i)+".locked", random(3000))
		if x.v.Remove("one/"+x.name(i)) != nil {
			refused++
		}
	}
	x.waitAlarm()
	if got := x.intact(n); got != n-alarmFiles+1 || refused != got {
		t.Errorf("%d of %d files intact, %d deletes refused", got, n, refused)
	}

	// Throw the waiting changes away: the server keeps what it has.
	x.disconnect()
	dir, err := SetAside(Drive{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "vfs", "services", "one", x.name(n-1)+".locked")); err != nil {
		t.Error(err)
	}
	if err := x.g.Resume(false); err != nil {
		t.Fatal(err)
	}
	x.connect()
	x.write("new.txt", original(0))
	x.eventually("normal work afterwards", func() bool { _, err := os.Stat(filepath.Join(x.dir, "new.txt")); return err == nil })
	if m, _ := filepath.Glob(filepath.Join(x.dir, "*.locked")); len(m) >= alarmFiles || x.g.Held() != nil {
		t.Errorf("on the server: %q, held %q", m, x.g.Held())
	}
}

// Normal work raises no alarm: Office saves, archives, unknown binary files.
func TestGuardNormalWork(t *testing.T) {
	const n = 12
	x := newGuarded(t, n)
	for i := range n {
		x.write(x.name(i), append(original(i), "more\n"...))
		doc := fmt.Sprintf("d%d.docx", i)
		x.write(doc, append([]byte("PK\x03\x04"), random(5000)...))
		x.write("~tmp", append([]byte("PK\x03\x04"), random(5000)...))
		if err := x.v.Rename("one/~tmp", "one/"+doc); err != nil {
			t.Fatal(err)
		}
		x.write(fmt.Sprintf("model%d.bin", i), random(5000))
	}
	x.eventually("uploads", func() bool {
		m, _ := filepath.Glob(filepath.Join(x.dir, "model*.bin"))
		return len(m) == n && x.intact(n) == 0
	})
	if err := x.v.Remove("one/" + x.name(0)); err != nil {
		t.Error(err)
	}
	if h := x.g.Held(); h != nil {
		t.Errorf("held: %q", h)
	}
	x.g.mu.Lock()
	defer x.g.mu.Unlock()
	if len(x.g.seen) > 0 {
		t.Errorf("suspected: %v", x.g.seen)
	}
}

// The counts behind the color of the tray icon.
func TestUploads(t *testing.T) {
	x := newGuarded(t, 0)
	now := func() Uploads { return uploads(x.v, x.f) }
	x.write("a.txt", original(1))
	if u := now(); u != (Uploads{Waiting: 1}) {
		t.Errorf("just saved: %+v", u)
	}
	x.eventually("upload", func() bool { return now() == Uploads{} })

	// The server's folder is gone: a file is in its place.
	aside := x.dir + "-aside"
	if err := os.Rename(x.dir, aside); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(x.dir, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	x.write("b.txt", original(2))
	x.eventually("failing upload", func() bool { return now() == Uploads{Failing: 1} })
	if err := os.Remove(x.dir); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(aside, x.dir); err != nil {
		t.Fatal(err)
	}
	x.eventually("upload after the failure", func() bool { return now() == Uploads{} })

	// Uploads the guard holds are under way for rclone.
	for i := range alarmFiles {
		x.write(x.name(i), random(3000))
	}
	x.waitAlarm()
	if u := now(); u.Active == 0 {
		t.Errorf("held: %+v", u)
	}
	x.disconnect()
	if u := now(); u != (Uploads{}) {
		t.Errorf("disconnected: %+v", u)
	}
	x.connect()
}
