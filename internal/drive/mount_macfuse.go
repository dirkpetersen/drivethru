//go:build cmount && darwin && cgo

package drive

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/rclone/rclone/cmd/mountlib"
	rfs "github.com/rclone/rclone/fs"
	"github.com/rclone/rclone/vfs"
	"golang.org/x/sys/unix"
)

func init() { macFUSEFn = macFUSEMount }

// macFUSEWait is how long macFUSE may take. The kernel extension may have to
// be loaded first; when it is not allowed, the mount may never come.
const macFUSEWait = 30 * time.Second

// macFUSEMount mounts with an installed macFUSE: with its kernel extension, or
// through Apple's FSKit, which the user must have chosen.
func macFUSEMount(r *homeRule, fskit bool) mountlib.MountFn {
	return func(v *vfs.VFS, point string, opt *mountlib.Options) (<-chan error, func() error, string, error) {
		// Else cgofuse would also take OSXFUSE or FUSE-T, which uses NFS.
		if err := os.Setenv("CGOFUSE_LIBFUSE_PATH", macFUSELib); err != nil {
			return nil, nil, "", err
		}
		// Without allow_other the kernel lets only this user in.
		args := []string{
			"-o", fmt.Sprintf("attr_timeout=%g", time.Duration(opt.AttrTimeout).Seconds()),
			"-o", fmt.Sprintf("daemon_timeout=%d", int(time.Duration(opt.DaemonTimeout).Seconds())),
			"-o", fmt.Sprintf("max_readahead=%d", opt.MaxReadAhead),
			"-o", "atomic_o_trunc",
			"-o", "fsname=" + opt.VolumeName,
			"-o", "volname=" + opt.VolumeName,
			"-o", "quiet", // DriveThru has its own message
		}
		if opt.NoAppleDouble {
			args = append(args, "-o", "noappledouble")
		}
		if fskit {
			args = append(args, "-o", "backend=fskit")
		}
		f, host := newHost(r, v, opt)
		ended := serve(host, point, args, opt)
		unmount := func() error {
			select {
			case <-f.gone:
				return nil
			default:
			}
			if !host.Unmount() {
				return errors.New("macFUSE could not unmount the drive")
			}
			select {
			case <-f.gone:
			case <-time.After(10 * time.Second):
			}
			return nil
		}
		select {
		case err := <-ended:
			if err == nil {
				err = errors.New("the drive ended at once")
			}
			return nil, nil, "", err
		case <-f.ready:
		case <-time.After(macFUSEWait):
			go func() { // it must not appear later, over the NFS drive
				select {
				case <-f.ready:
					unmount()
				case <-ended:
				}
			}()
			return nil, nil, "", fmt.Errorf("no answer after %v", macFUSEWait)
		}
		kind, err := mountKind(point, ended)
		if err != nil {
			return nil, nil, "", err
		}
		rfs.Logf(nil, "the drive uses macFUSE (file system type %q)", kind)
		if !fskit && (strings.Contains(strings.ToLower(kind), "fskit") || strings.HasPrefix(kind, "macfuse-")) {
			unmount()
			return nil, nil, "", fmt.Errorf("macFUSE did not use its kernel extension but %q", kind)
		}
		return ended, unmount, point, nil
	}
}

// mountKind waits until macOS lists the drive at point, slightly after
// macFUSE is ready, and returns the type of its file system ("" if unknown).
// It asks for the list of mounts, not for the drive: that would call back
// into this process.
func mountKind(point string, ended <-chan error) (string, error) {
	want := point
	if dir, err := filepath.EvalSymlinks(filepath.Dir(point)); err == nil {
		want = filepath.Join(dir, filepath.Base(point))
	}
	for range 100 {
		n, err := unix.Getfsstat(nil, unix.MNT_NOWAIT)
		if err != nil {
			return "", nil
		}
		list := make([]unix.Statfs_t, n+8)
		if n, err = unix.Getfsstat(list, unix.MNT_NOWAIT); err != nil {
			return "", nil
		}
		for _, m := range list[:n] {
			kind := unix.ByteSliceToString(m.Fstypename[:])
			if unix.ByteSliceToString(m.Mntonname[:]) == want && kind != "nfs" {
				return kind, nil
			}
		}
		select {
		case err := <-ended:
			if err == nil {
				err = errors.New("the drive ended at once")
			}
			return "", err
		case <-time.After(100 * time.Millisecond):
		}
	}
	return "", nil
}
