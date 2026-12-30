package drive

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"time"

	_ "github.com/rclone/rclone/backend/combine" // one folder per service
	_ "github.com/rclone/rclone/backend/local"   // the VFS cache stores files through it
	_ "github.com/rclone/rclone/backend/sftp"    // registers the sftp backend
	"github.com/rclone/rclone/cmd/mountlib"
	rfs "github.com/rclone/rclone/fs"
	"github.com/rclone/rclone/fs/cache"
	"github.com/rclone/rclone/fs/config"
	"github.com/rclone/rclone/fs/config/configmap"
	"github.com/rclone/rclone/fs/config/configstruct"
	rlog "github.com/rclone/rclone/fs/log"
	"github.com/rclone/rclone/fs/rc"
	"github.com/rclone/rclone/vfs"
	"github.com/rclone/rclone/vfs/vfscache/writeback"
	"github.com/rclone/rclone/vfs/vfscommon"

	"github.com/dirkpetersen/drivethru/internal/awsconf"
)

// Settings from the rclone mount and VFS docs (v1.76), chosen so Office and
// other apps work and opening files feels local:
//   - vfs_cache_mode full: Office opens files read/write, seeks and saves
//     through temp files and renames; "full" supports all of that and also
//     keeps read data on disk (sparse files), so a second open is local.
//   - vfs_fast_fingerprint: sftp hashes need a full read of the file.
//   - dir_cache_time 1m: sftp cannot report changes, so new files on the
//     server show up within a minute.
//   - cache keeps files 24h, and leaves 2 GiB free on the disk. Its size is half
//     of the free disk space (autoCacheSize); 10 GiB is for when that is unknown.
//     The user can set all three (CacheLimits).
//   - vfs_write_back 5s: saves go to the server 5 s after the file is closed.
//   - vfs_handle_caching 0: with rclone's default a file stays open for 5 s
//     after a program closed it, and on Windows a file that is saved by a
//     rename in that time ends up empty (see renameFile).
//   - Windows network_mode with volname \\rclone\DriveThru: Explorer treats the
//     drive as a network drive (no thumbnails of large remote files).
var vfsSettings = map[string]string{
	"vfs_cache_mode":           "full",
	"vfs_fast_fingerprint":     "true",
	"dir_cache_time":           "1m",
	"vfs_cache_max_age":        "24h",
	"vfs_cache_max_size":       "10Gi",
	"vfs_cache_min_free_space": "2Gi",
	"vfs_write_back":           "5s",
	"vfs_read_ahead":           "16Mi",
	"vfs_handle_caching":       "0",
	"umask":                    "007", // as sshx.Exec sets on the server: nothing for others
}

// mountFn returns the mount for this OS, which asks the home rule: WinFsp
// (cmount) on Windows, rclone's NFS server on macOS (macFUSE, see macfuse.go,
// comes before it), FUSE on Linux. It is nil in a Windows build without the tag cmount.
var mountFn func(*homeRule) mountlib.MountFn

var initOnce sync.Once

// initRclone points rclone at no config file and at DriveThru's own cache
// folder (rclone never reads or writes a user's rclone.conf).
func initRclone() error {
	var err error
	initOnce.Do(func() {
		if err = config.SetConfigPath(os.DevNull); err != nil {
			return
		}
		var dir string
		if dir, err = os.UserCacheDir(); err != nil {
			return
		}
		cacheHome = filepath.Join(dir, "DriveThru")
		err = config.SetCacheDir(cacheHome)
	})
	return err
}

// defaults returns every option's default value (not the environment's)
// with overrides on top, so RCLONE_* variables change nothing.
func defaults(opts rfs.Options, overrides map[string]string) configmap.Simple {
	m := configmap.Simple{}
	for _, o := range opts {
		o.Value = nil // o is a copy; use the default
		m[o.Name] = o.String()
	}
	for k, v := range overrides {
		m[k] = v
	}
	return m
}

// Mounted is a live drive.
type Mounted struct {
	mp       *mountlib.MountPoint
	f        *guardedFs
	Point    string           // where it appears, e.g. T:
	Services []Service        // the services it shows
	Failed   map[string]error // by name, the services that could not be opened
	Left     int              // files still waiting for their upload after Unmount
	MacFUSE  bool             // it uses macFUSE, not NFS
	FSKit    bool             // macFUSE works through FSKit

	progress progress
}

// Uploads counts the saved files that are not on the servers yet.
type Uploads struct {
	Waiting int // saved, and uploaded in a few seconds; during a pause, when it ends
	Active  int // uploading now
	Failing int // the last try failed; rclone tries again. Never during a pause

	// Only from Mounted.Uploads:
	Percent int     // of all bytes since the queue was last empty
	Speed   float64 // in bytes per second; 0 when not known yet
}

// Uploads returns the current state of the upload queue.
func (m *Mounted) Uploads() Uploads {
	queue := uploadQueue(m.mp.VFS, m.f)
	u := counted(m.mp.VFS, m.f, queue)
	var sent map[string]int64
	if u.Active > 0 {
		sent = sentBytes()
	}
	u.Percent, u.Speed = m.progress.update(queue, sent, m.f.sent.Load(), time.Now())
	return u
}

func uploads(v *vfs.VFS, f rfs.Fs) Uploads { return countUploads(v, uploadQueue(v, f)) }

func uploadQueue(v *vfs.VFS, f rfs.Fs) []writeback.QueueInfo {
	call := rc.Calls.Get("vfs/queue") // the VFS has no other way to ask
	if v == nil || call == nil {
		return nil
	}
	out, err := call.Fn(context.Background(), rc.Params{"fs": rfs.ConfigString(f)})
	if err != nil {
		return nil // not mounted (any more)
	}
	queue, _ := out["queue"].([]writeback.QueueInfo)
	return queue
}

func countUploads(v *vfs.VFS, queue []writeback.QueueInfo) (u Uploads) {
	for _, q := range queue {
		switch {
		case uploadFails(v, q):
			u.Failing++
		case q.Uploading:
			u.Active++
		default:
			u.Waiting++
		}
	}
	return u
}

// sftpRemote is s as an rclone connection string. It sets every option, so
// neither RCLONE_* variables nor an rclone.conf change anything. sshCmd is the command rclone
// runs to reach the server (it appends "-s sftp").
func sftpRemote(s Service, sshCmd []string) (string, error) {
	info, err := rfs.Find("sftp")
	if err != nil {
		return "", err
	}
	return ":sftp," + defaults(info.Options, map[string]string{
		"ssh":               rfs.SpaceSepList(sshCmd).String(),
		"disable_hashcheck": "true", // sftp hashes read whole files on the server
		"shell_type":        "none", // run nothing on the server but sftp
		"known_hosts_file":  "none", // the helper checks host keys, not rclone
	}).String() + ":" + s.Root, nil
}

// cacheName is the name of the combined remote, and so of its folder in vfs
// and vfsMeta in the cache.
const cacheName = "services"

// combined shows each remote (an rclone path) as the folder it is keyed by.
func combined(ctx context.Context, remotes map[string]string) (rfs.Fs, error) {
	info, err := rfs.Find("combine")
	if err != nil {
		return nil, err
	}
	var up rfs.SpaceSepList
	for name, r := range remotes {
		up = append(up, name+"="+r)
	}
	// The name is also the VFS cache folder. It and the service names must
	// stay the same, so that waiting uploads continue at the next connect.
	return info.NewFs(ctx, cacheName, "", defaults(info.Options, map[string]string{"upstreams": up.String()}))
}

// Mount shows services as folders of the drive d. sshCmd returns the command
// rclone runs to reach an SSH alias: DriveThru's own ssh-exec, which uses
// the login the helper holds. A service that cannot be opened is left out
// and reported in Failed; Mount fails when none can. All changes pass g.
func Mount(ctx context.Context, d Drive, g *Guard, services []Service, sshCmd func(alias string) []string) (*Mounted, error) {
	if err := useCache(d); err != nil {
		return nil, fmt.Errorf("setting up rclone: %w", err)
	}
	var (
		mu      sync.Mutex
		wg      sync.WaitGroup
		remote  = map[string]string{}
		homes   = map[string]*serverHome{}
		buckets = map[string]bool{}
		logins  = map[string]string{}
		failed  = map[string]error{}
	)
	for _, s := range services {
		wg.Go(func() {
			if s.S3() { // no request: a bucket needs no connection
				p, err := awsconf.Find(s.Profile)
				r := ""
				if err == nil {
					r, err = s3Remote(p, s)
				}
				if err == nil {
					_, err = cache.Get(s3Context(ctx), r) // combine takes it from this cache
				}
				mu.Lock()
				defer mu.Unlock()
				if err != nil {
					failed[s.Name] = err
					return
				}
				remote[s.Name], buckets[s.Name], logins[s.Name] = r, true, p.Login
				return
			}
			r, err := sftpRemote(s, sshCmd(s.Alias))
			if err == nil {
				_, err = cache.Get(ctx, r) // combine takes it from this cache
			}
			var home *serverHome
			if err == nil && HomeNoUpload {
				home, err = newServerHome(sshCmd(s.Alias), s.Root)
			}
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				failed[s.Name] = fmt.Errorf("opening %s on %s: %w", s.Root, s.Host, err)
				return
			}
			remote[s.Name] = r
			if home != nil {
				homes[s.Name] = home
			}
		})
	}
	wg.Wait()
	if len(remote) == 0 {
		var errs []error
		for _, err := range failed {
			errs = append(errs, err)
		}
		return nil, errors.Join(errs...)
	}
	f, err := combined(ctx, remote)
	if err != nil {
		return nil, fmt.Errorf("putting the services together: %w", err)
	}
	if len(buckets) == 0 {
		buckets = nil
	} else {
		for name := range remote {
			buckets[name] = buckets[name]
		}
	}
	g.SetUploadLimit(d.UploadLimit)
	w := g.wrapMixed(f, buckets)
	w.logins, w.why.tell = logins, w.signInReason
	w.servers = map[string]string{}
	for _, s := range services {
		w.servers[s.Name] = s.Alias
		if s.S3() {
			w.servers[s.Name] = "s3 " + s.Name
		}
	}
	if HomeNoUpload {
		w.home, w.homes = newHomeRule(homes, g.OnRefuse), homes
	}
	m, err := mountFs(d, w)
	if err != nil {
		return nil, err
	}
	m.Failed = failed
	for _, s := range services {
		if remote[s.Name] != "" {
			m.Services = append(m.Services, s)
		}
	}
	return m, nil
}

// share is the Windows share name. Tests use another one, because a running
// DriveThru already has UNC and Windows allows each name only once.
var share = UNC

// mountFs shows the files of f at d's mount point.
func mountFs(d Drive, f *guardedFs) (*Mounted, error) {
	var vopt vfscommon.Options
	if err := configstruct.Set(defaults(vfscommon.OptionsInfo, d.Cache.settings()), &vopt); err != nil {
		return nil, err
	}
	mset := map[string]string{}
	if runtime.GOOS == "windows" {
		mset["volname"] = share
		mset["network_mode"] = "true"
	} else {
		mset["volname"] = "drivethru"
	}
	var mopt mountlib.Options
	if err := configstruct.Set(defaults(mountlib.OptionsInfo, mset), &mopt); err != nil {
		return nil, err
	}
	extra, err := fuseOptions()
	if err != nil {
		return nil, err
	}
	mopt.ExtraOptions = append(mopt.ExtraOptions, extra...)
	if mountFn == nil {
		return nil, errors.New("this build of DriveThru cannot mount drives (build tag cmount missing)")
	}
	point, err := d.MountPoint()
	if err != nil {
		return nil, err
	}
	if fskit := d.MacMount == MacFSKit; (fskit || d.MacMount == MacFUSE) && MacFUSEInstalled() {
		mp, err := mountCached(macFUSEFn(f.home, fskit), point, f, &mopt, &vopt)
		if err == nil {
			return &Mounted{mp: mp, f: f, Point: point, MacFUSE: true, FSKit: fskit}, nil
		}
		if errors.Is(err, errNoCache) {
			f.close()
			return nil, err
		}
		rfs.Errorf(nil, "macFUSE does not work, using NFS: %v", err)
		if point, err = d.MountPoint(); err != nil { // the folder may be gone
			return nil, err
		}
	}
	for try := 1; ; try++ {
		var mp *mountlib.MountPoint
		if mp, err = mountCached(mountFn(f.home), point, f, &mopt, &vopt); err == nil {
			return &Mounted{mp: mp, f: f, Point: point}, nil
		}
		if errors.Is(err, errNoCache) {
			f.close()
			return nil, err
		}
		// Windows keeps the share name while a program (Office, Explorer, a
		// virus scanner) still has a file of the last drive open.
		if runtime.GOOS != "windows" || try == mountTries {
			break
		}
		rfs.Logf(nil, "showing the drive at %s failed, trying again: %v", point, err)
		time.Sleep(time.Second)
	}
	f.close()
	err = fmt.Errorf("showing the drive at %s: %w", point, err)
	if runtime.GOOS == "windows" {
		err = fmt.Errorf("%w\n\nIf the drive was connected before, close the files and windows that still use it, then choose Connect", err)
	}
	return nil, err
}

var errNoCache = errors.New("the cache does not work")

// mountCached mounts f with fn, but never without the cache. When rclone
// cannot open the cache it goes on without one: programs cannot save as usual
// then, and files that wait for their upload stay behind. That happens when
// the last drive still removes a file from the cache, so try again.
func mountCached(fn mountlib.MountFn, point string, f rfs.Fs, mopt *mountlib.Options, vopt *vfscommon.Options) (*mountlib.MountPoint, error) {
	cached := func(v *vfs.VFS, point string, opt *mountlib.Options) (<-chan error, func() error, string, error) {
		if v.Opt.CacheMode == vfscommon.CacheModeOff {
			return nil, nil, "", errNoCache
		}
		return fn(v, point, opt)
	}
	for try := 1; ; try++ {
		mp := mountlib.NewMountPoint(cached, point, f, mopt, vopt)
		_, err := mp.Mount()
		if !errors.Is(err, errNoCache) {
			return mp, err
		}
		if try == cacheTries {
			return nil, fmt.Errorf("%w. Look at the folder %s: is the disk full, or does the folder belong to another user? The log has the reason", errNoCache, config.GetCacheDir())
		}
		time.Sleep(cachePause)
	}
}

const (
	cacheTries = 20
	cachePause = 250 * time.Millisecond
)

// mountTries is how often, once a second.
const mountTries = 30

// Unmount first waits up to a minute for saved files to reach the server
// (see settle), then removes the drive. Uploads still
// waiting after that stay in the cache and go up at the next connect. It
// does not wait while the guard holds changes. While the user pauses the
// uploads it waits only for those that are running.
func (m *Mounted) Unmount() error {
	if m.mp.VFS != nil && m.f.g.Held() == nil {
		m.settle()
	}
	defer m.f.close()
	u := m.Uploads()
	m.Left = u.Waiting + u.Active + u.Failing
	return m.mp.Unmount()
}

// Errors reports when the mount ends by itself (for example unmounted from
// outside).
func (m *Mounted) Errors() <-chan error { return m.mp.ErrChan }

// InitLog sends rclone's log (and DriveThru's) to path, rotated at 10 MiB
// with 3 old files kept. A tray app has no console to write to.
func InitLog(path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	if err := configstruct.Set(defaults(rlog.OptionsInfo, map[string]string{
		"log_file": path, "log_file_max_size": "10Mi", "log_file_max_backups": "3",
	}), &rlog.Opt); err != nil {
		return err
	}
	rlog.InitLogging()
	h := quiet{rlog.Handler}
	rfs.SetLogger(h)
	slog.SetDefault(slog.New(h))
	return nil
}
