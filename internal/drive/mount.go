package drive

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"time"

	_ "github.com/rclone/rclone/backend/local" // the VFS cache stores files through it
	_ "github.com/rclone/rclone/backend/sftp"  // registers the sftp backend
	"github.com/rclone/rclone/cmd/mountlib"
	rfs "github.com/rclone/rclone/fs"
	"github.com/rclone/rclone/fs/config"
	"github.com/rclone/rclone/fs/config/configmap"
	"github.com/rclone/rclone/fs/config/configstruct"
	rlog "github.com/rclone/rclone/fs/log"
	"github.com/rclone/rclone/vfs/vfscommon"
)

// Settings from the rclone mount and VFS docs (v1.76), chosen so Office and
// other apps work and opening files feels local:
//   - vfs_cache_mode full: Office opens files read/write, seeks and saves
//     through temp files and renames; "full" supports all of that and also
//     keeps read data on disk (sparse files), so a second open is local.
//   - vfs_fast_fingerprint: sftp hashes need a full read of the file.
//   - dir_cache_time 1m: sftp cannot report changes, so new files on the
//     server show up within a minute.
//   - cache keeps files 24h, up to 10 GiB, and leaves 2 GiB free on the disk.
//   - vfs_write_back 5s: saves go to the server 5 s after the file is closed.
//   - Windows network_mode with volname \\service\share: Explorer treats the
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
}

// mountMethod is rclone's mount for each OS: WinFsp (cmount) on Windows,
// its NFS server on macOS (no kernel extension), FUSE on Linux.
func mountMethod() string {
	switch runtime.GOOS {
	case "windows":
		return "cmount"
	case "darwin":
		return "nfsmount"
	}
	return "mount"
}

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
		err = config.SetCacheDir(filepath.Join(dir, "DriveThru"))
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
	mp    *mountlib.MountPoint
	Point string // where it appears, e.g. T:
}

// Mount shows d at its mount point. sshCmd is the command rclone runs to
// reach the server (it appends "-s sftp"): DriveThru's own ssh-exec, which
// uses the login the helper holds.
func Mount(ctx context.Context, d Drive, sshCmd []string) (*Mounted, error) {
	if err := initRclone(); err != nil {
		return nil, fmt.Errorf("setting up rclone: %w", err)
	}
	info, err := rfs.Find("sftp")
	if err != nil {
		return nil, err
	}
	f, err := info.NewFs(ctx, "drivethru", d.Root, defaults(info.Options, map[string]string{
		"ssh":               rfs.SpaceSepList(sshCmd).String(),
		"disable_hashcheck": "true", // sftp hashes read whole files on the server
		"shell_type":        "none", // run nothing on the server but sftp
		"known_hosts_file":  "none", // the helper checks host keys, not rclone
	}))
	if err != nil {
		return nil, fmt.Errorf("opening %s on %s: %w", d.Root, d.Host, err)
	}
	var vopt vfscommon.Options
	if err := configstruct.Set(defaults(vfscommon.OptionsInfo, vfsSettings), &vopt); err != nil {
		return nil, err
	}
	mset := map[string]string{}
	if runtime.GOOS == "windows" {
		mset["volname"] = d.UNC()
		mset["network_mode"] = "true"
	} else {
		mset["volname"] = d.ServiceName()
	}
	var mopt mountlib.Options
	if err := configstruct.Set(defaults(mountlib.OptionsInfo, mset), &mopt); err != nil {
		return nil, err
	}
	name, fn := mountlib.ResolveMountMethod(mountMethod())
	if fn == nil {
		return nil, fmt.Errorf("this build of DriveThru cannot mount drives (%s missing)", mountMethod())
	}
	point, err := d.MountPoint()
	if err != nil {
		return nil, err
	}
	mp := mountlib.NewMountPoint(fn, point, f, &mopt, &vopt)
	if _, err := mp.Mount(); err != nil {
		return nil, fmt.Errorf("showing the drive at %s (%s): %w", point, name, err)
	}
	return &Mounted{mp: mp, Point: point}, nil
}

// Unmount first waits up to a minute for saved files to reach the server
// (as rclone mount does at exit), then removes the drive. Uploads still
// waiting after that stay in the cache and go up at the next connect.
func (m *Mounted) Unmount() error {
	if m.mp.VFS != nil {
		m.mp.VFS.WaitForWriters(time.Minute)
	}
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
	return nil
}
