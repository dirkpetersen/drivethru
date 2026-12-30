package drive

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	rfs "github.com/rclone/rclone/fs"
	"github.com/rclone/rclone/fs/config"
	"github.com/rclone/rclone/fs/hash"
	"github.com/rclone/rclone/lib/encoder"
	"golang.org/x/time/rate"
)

const (
	alarmFiles  = 5         // this many files that suddenly look encrypted ...
	alarmWindow = time.Hour // ... within this time stop all changes
	quietTime   = time.Hour // no new alarm after the user said that it was intended
)

// Guard watches what goes to the servers for ransomware. When alarmFiles
// files suddenly look encrypted it holds all changes: uploads wait in the
// cache, deleting and renaming fail, until Resume. The hold survives a restart.
type Guard struct {
	alarm func()

	// OnRefuse is called with the name of a file or folder that the user may
	// not store in the home directory. Set it before Mount; it must not block.
	OnRefuse func(name string)

	mu    sync.Mutex
	seen  map[string]time.Time // files that look encrypted
	held  []string             // the files of the alarm; nil when nothing is held
	freed chan struct{}        // closed by Resume
	quiet time.Time            // no alarm before this time

	pause pause                        // the user's, see pause.go
	limit atomic.Pointer[rate.Limiter] // of the upload speed; nil without one
}

// NewGuard returns a guard that calls alarm, in its own goroutine, when it
// starts to hold changes. A hold from before a restart is still in force.
func NewGuard(alarm func()) (*Guard, error) {
	if err := initRclone(); err != nil {
		return nil, err
	}
	g := &Guard{alarm: alarm, seen: map[string]time.Time{}}
	b, err := os.ReadFile(holdFile())
	if errors.Is(err, os.ErrNotExist) {
		return g, nil
	}
	if err == nil {
		err = json.Unmarshal(b, &g.held)
	}
	if err != nil || len(g.held) == 0 { // damaged: better hold than let go
		g.held = []string{"(unknown)"}
	}
	g.freed = make(chan struct{})
	return g, nil
}

func holdFile() string { return filepath.Join(cacheHome, "ransomware-hold.json") }

// Held returns the files that raised the alarm, or nil when changes flow.
func (g *Guard) Held() []string {
	g.mu.Lock()
	defer g.mu.Unlock()
	return slices.Clone(g.held)
}

// Resume lets changes through again. intended means that the user wanted
// them, so there is no new alarm for a while.
func (g *Guard) Resume(intended bool) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.held == nil {
		return nil
	}
	if err := os.Remove(holdFile()); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	g.held, g.seen = nil, map[string]time.Time{}
	if intended {
		g.quiet = time.Now().Add(quietTime)
	}
	close(g.freed)
	return nil
}

// mark notes that the file name looks encrypted.
func (g *Guard) mark(name string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	now := time.Now()
	if g.held != nil || now.Before(g.quiet) {
		return
	}
	g.seen[name] = now
	var files []string
	for n, t := range g.seen {
		if now.Sub(t) > alarmWindow {
			delete(g.seen, n)
			continue
		}
		files = append(files, n)
	}
	rfs.Logf(nil, "ransomware guard: %s suddenly looks encrypted (%d of %d)", name, len(files), alarmFiles)
	if len(files) < alarmFiles {
		return
	}
	slices.Sort(files)
	g.held, g.freed = files, make(chan struct{})
	b, err := json.Marshal(files)
	if err == nil {
		err = os.MkdirAll(filepath.Dir(holdFile()), 0o700)
	}
	if err == nil {
		err = os.WriteFile(holdFile(), b, 0o600)
	}
	if err != nil {
		rfs.Errorf(nil, "ransomware guard: the hold will not survive a restart: %v", err)
	}
	if g.alarm != nil {
		go g.alarm()
	}
}

// SetAside moves everything in the cache of d, with the changes that never
// reached the servers, to a new folder and returns it. The drive must be
// disconnected.
func SetAside(d Drive) (string, error) {
	if err := useCache(d); err != nil {
		return "", err
	}
	dir := filepath.Join(config.GetCacheDir(), "set-aside", time.Now().Format("2006-01-02 15.04.05"))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	// The metadata first: without it rclone uploads nothing from the cache.
	for _, name := range []string{"vfsMeta", "vfs"} {
		from := filepath.Join(config.GetCacheDir(), name)
		var err error
		for range 20 { // files can stay open for a moment after the disconnect
			if err = os.Rename(from, filepath.Join(dir, name)); err == nil || errors.Is(err, os.ErrNotExist) {
				err = nil
				break
			}
			time.Sleep(250 * time.Millisecond)
		}
		if err != nil {
			return "", fmt.Errorf("setting the waiting changes aside: %w", err)
		}
	}
	return dir, nil
}

// guardedFs is a remote whose changes pass the guard. The VFS makes all its
// changes through the methods and features below.
type guardedFs struct {
	rfs.Fs
	g        *Guard
	features *rfs.Features
	closed   chan struct{} // closed when the drive is disconnected
	home     *homeRule     // nil without one
	homes    map[string]*serverHome
	open     openFiles
	sent     atomic.Int64 // bytes uploaded so far
	underway underway     // the uploads that are past admit
	once     sync.Once
	names    names
	snaps    snapshots
	why      reasons
	servers  map[string]string // the ssh alias of each service, or "s3 " and its name
	buckets  map[string]bool   // see wrapMixed
	fresh    fresh
	logins   map[string]string // by service, the profile for "aws sso login"
}

var errApart = errors.New("the new name is on another server")

// apart reports whether the paths from and to are on different servers. rclone
// would then rename on the server of to, with the path that the file has on
// the other one: that can be a different file. The mounts answer that it is
// another disk, so programs copy the file and then delete it.
func (f *guardedFs) apart(from, to string) bool {
	if f == nil {
		return false
	}
	a, b := serviceIn(f.servers, from), serviceIn(f.servers, to)
	return a != b && f.servers[a] != f.servers[b]
}

// serviceIn returns the key of m that is the service of name, a path on the
// drive. Windows also asks for names in another case.
func serviceIn[T any](m map[string]T, name string) string {
	first, _, _ := strings.Cut(cleanName(name), "/")
	if _, ok := m[first]; !ok {
		for k := range m {
			if strings.EqualFold(k, first) {
				return k
			}
		}
	}
	return first
}

func (g *Guard) wrap(f rfs.Fs) *guardedFs { return g.wrapMixed(f, nil) }

// wrapMixed is wrap for services of which some are S3 buckets. buckets has
// all services, with true for a bucket; nil when there is none.
func (g *Guard) wrapMixed(f rfs.Fs, buckets map[string]bool) *guardedFs {
	w := &guardedFs{Fs: f, g: g, closed: make(chan struct{}), buckets: buckets}
	ft := *f.Features()
	if len(buckets) > 0 {
		mixFeatures(f, &ft, onlyBuckets(buckets))
	}
	// Other ways to write, which the VFS does without.
	ft.Copy, ft.Purge, ft.PutStream, ft.PutUnchecked, ft.OpenWriterAt, ft.OpenChunkWriter, ft.MergeDirs = nil, nil, nil, nil, nil, nil, nil
	ft.ListR, ft.ListP = nil, nil // would return objects without a guard
	ft.UnWrap = func() rfs.Fs { return f }
	if move := ft.Move; move != nil {
		ft.Move = func(ctx context.Context, src rfs.Object, remote string) (rfs.Object, error) {
			if src.Remote() == remote { // the end of an upload to a bucket
				return src, nil
			}
			if err := w.check(src.Remote()); err != nil {
				return nil, err
			}
			if w.snaps.inside(remote) {
				return nil, rfs.ErrorPermissionDenied
			}
			if w.apart(src.Remote(), remote) {
				return nil, errApart
			}
			if partial.MatchString(src.Remote()) {
				defer w.underway.add(remote)() // still that upload, see settle
			}
			o, err := move(ctx, unguarded(src), remote)
			if partial.MatchString(src.Remote()) { // the end of an upload
				w.why.note(remote, err)
				if err == nil {
					w.fresh.ended(remote, o)
				}
			}
			return w.object(o), err
		}
	}
	if move := ft.DirMove; move != nil {
		ft.DirMove = func(ctx context.Context, src rfs.Fs, from, to string) error {
			if err := w.check(from); err != nil {
				return err
			}
			if w.snaps.inside(to) {
				return rfs.ErrorPermissionDenied
			}
			if w.apart(from, to) {
				return errApart
			}
			if s, ok := src.(*guardedFs); ok {
				src = s.Fs
			}
			return move(ctx, src, from, to)
		}
	}
	w.features = &ft
	return w
}

// close ends the uploads that wait. They stay in the cache.
func (f *guardedFs) close() {
	f.names.close()
	f.once.Do(func() {
		close(f.closed)
		for _, h := range f.homes {
			h.close()
		}
	})
}

func (f *guardedFs) Features() *rfs.Features { return f.features }

// partial matches the end of the temporary name rclone uploads to.
var partial = regexp.MustCompile(`\.[0-9a-f]{8}\.partial$`)

// check refuses to delete or rename name in a snapshot, and while changes are
// held. The
// temporary files of uploads that were already running may finish.
func (f *guardedFs) check(name string) error {
	if f.snaps.inside(name) {
		return rfs.ErrorPermissionDenied
	}
	if f.g.Held() != nil && !partial.MatchString(name) {
		rfs.Errorf(nil, "ransomware guard: not changing %s", name)
		return rfs.ErrorPermissionDenied
	}
	return nil
}

// wait returns when changes are not held and uploads are not paused.
func (f *guardedFs) wait(ctx context.Context) error {
	for {
		f.g.mu.Lock()
		held, freed := f.g.held != nil, (<-chan struct{})(f.g.freed)
		f.g.mu.Unlock()
		stopped := errors.New("changes to the server are held")
		if !held {
			paused, resumed := f.g.pause.state()
			if !paused {
				return nil
			}
			freed, stopped = resumed, errPaused
		}
		select {
		case <-freed:
		case <-ctx.Done():
			return ctx.Err()
		case <-f.closed:
			return stopped
		}
	}
}

var errAside = errors.New("this file was replaced or deleted")

// admit looks at an upload and returns when it may go to the server.
func (f *guardedFs) admit(ctx context.Context, in io.Reader, src rfs.ObjectInfo) (io.Reader, error) {
	if f.names.isAside(src.Remote()) {
		return nil, errAside
	}
	if f.snaps.inside(src.Remote()) {
		return nil, rfs.ErrorPermissionDenied
	}
	if err := f.wait(ctx); err != nil {
		return nil, err
	}
	head, err := io.ReadAll(io.LimitReader(in, headSize))
	if err != nil {
		return nil, err
	}
	in = io.MultiReader(bytes.NewReader(head), in)
	if !looksEncrypted(head) {
		return in, nil
	}
	name := partial.ReplaceAllString(src.Remote(), "")
	if u, ok := src.(interface{ UnWrap() rfs.Object }); ok { // rclone shortens long names
		if o := u.UnWrap(); o != nil && strings.HasPrefix(o.Remote(), name) {
			name = o.Remote()
		}
	}
	if wasTyped(name) || f.wasReadable(ctx, name) {
		f.g.mark(name)
	}
	return in, f.wait(ctx)
}

// wasReadable reports whether the file on the server does not look encrypted.
func (f *guardedFs) wasReadable(ctx context.Context, name string) bool {
	o, err := f.Fs.NewObject(ctx, name)
	if err != nil {
		return false
	}
	r, err := o.Open(ctx, &rfs.RangeOption{Start: 0, End: headSize - 1})
	if err != nil {
		return false
	}
	defer r.Close()
	head, err := io.ReadAll(io.LimitReader(r, headSize))
	return err == nil && len(head) >= 256 && !looksEncrypted(head)
}

// checkCopies looks for a new encrypted copy (report.docx.locked or
// report.locked) of a file that is about to be deleted. It is still in the
// cache then, because uploads start a few seconds later.
func (f *guardedFs) checkCopies(name string) {
	osPath := func(p string) string { return filepath.FromSlash(encoder.OS.FromStandardPath(p)) }
	dir := filepath.Join(config.GetCacheDir(), "vfs", osPath(path.Join(f.Name(), f.Root(), path.Dir(name))))
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	base := osPath(path.Base(name))
	stem := strings.TrimSuffix(base, path.Ext(base))
	for _, e := range entries {
		if e.IsDir() || e.Name() == base || stem == "" || !strings.HasPrefix(e.Name(), stem+".") {
			continue
		}
		if i, err := e.Info(); err != nil || time.Since(i.ModTime()) > alarmWindow {
			continue
		}
		file, err := os.Open(filepath.Join(dir, e.Name()))
		if err != nil {
			continue
		}
		head, err := io.ReadAll(io.LimitReader(file, headSize))
		file.Close()
		if err == nil && looksEncrypted(head) {
			f.g.mark(path.Join(path.Dir(name), e.Name()))
		}
	}
}

func (f *guardedFs) Put(ctx context.Context, in io.Reader, src rfs.ObjectInfo, options ...rfs.OpenOption) (rfs.Object, error) {
	in, err := f.admit(ctx, in, src)
	if err != nil {
		return nil, err
	}
	defer f.underway.add(src.Remote())()
	in = f.upload(ctx, in)
	if f.inS3(src.Remote()) {
		return f.putS3(ctx, in, src, options...)
	}
	o, err := f.Fs.Put(ctx, in, src, options...)
	f.why.note(src.Remote(), err)
	if err == nil && !partial.MatchString(src.Remote()) { // else Move ends the upload
		f.fresh.ended(src.Remote(), o)
	}
	return f.object(o), err
}

func (f *guardedFs) Mkdir(ctx context.Context, dir string) error {
	if f.snaps.inside(dir) {
		return rfs.ErrorPermissionDenied
	}
	return f.Fs.Mkdir(ctx, dir)
}

func (f *guardedFs) Rmdir(ctx context.Context, dir string) error {
	if err := f.check(dir); err != nil {
		return err
	}
	return f.Fs.Rmdir(ctx, dir)
}

func (f *guardedFs) NewObject(ctx context.Context, remote string) (rfs.Object, error) {
	asked := f.fresh.now()
	o, err := f.Fs.NewObject(ctx, remote)
	if o == nil {
		return nil, err
	}
	return &guardedObject{Object: o, f: f, seq: asked}, err
}

func (f *guardedFs) List(ctx context.Context, dir string) (rfs.DirEntries, error) {
	asked := f.fresh.now()
	entries, err := f.Fs.List(ctx, dir)
	for i, e := range entries {
		if o, ok := e.(rfs.Object); ok {
			entries[i] = &guardedObject{Object: o, f: f, seq: asked}
		}
	}
	if err == nil {
		entries = f.snaps.add(dir, entries)
	}
	return entries, err
}

// guardedObject is a file of a guardedFs.
type guardedObject struct {
	rfs.Object // use cur, not this
	f          *guardedFs
	seq        uint64 // fresh.now when the server was asked
}

func (o *guardedObject) Size() int64    { return o.cur().Size() }
func (o *guardedObject) Storable() bool { return o.cur().Storable() }
func (o *guardedObject) String() string { return o.cur().String() }

func (o *guardedObject) Hash(ctx context.Context, t hash.Type) (string, error) {
	return o.cur().Hash(ctx, t)
}

func (o *guardedObject) Open(ctx context.Context, options ...rfs.OpenOption) (io.ReadCloser, error) {
	return o.cur().Open(ctx, options...)
}

func (f *guardedFs) object(o rfs.Object) rfs.Object {
	if o == nil {
		return nil
	}
	return &guardedObject{Object: o, f: f, seq: f.fresh.now()}
}

func unguarded(o rfs.Object) rfs.Object {
	if g, ok := o.(*guardedObject); ok {
		return g.cur()
	}
	return o
}

func (o *guardedObject) Fs() rfs.Info {
	if o.f.inS3(o.Remote()) {
		return s3Info{o.f}
	}
	return o.f
}

func (o *guardedObject) UnWrap() rfs.Object { return o.cur() }

func (o *guardedObject) Update(ctx context.Context, in io.Reader, src rfs.ObjectInfo, options ...rfs.OpenOption) error {
	in, err := o.f.admit(ctx, in, src)
	if err != nil {
		return err
	}
	defer o.f.underway.add(src.Remote())()
	cur := o.cur()
	err = cur.Update(ctx, o.f.upload(ctx, in), src, options...)
	o.f.why.note(src.Remote(), err)
	if err == nil {
		o.f.fresh.ended(src.Remote(), cur)
	}
	return err
}

func (o *guardedObject) Remove(ctx context.Context) error {
	if !partial.MatchString(o.Remote()) {
		o.f.checkCopies(o.Remote())
	}
	if err := o.f.check(o.Remote()); err != nil {
		return err
	}
	return o.cur().Remove(ctx)
}
