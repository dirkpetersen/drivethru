//go:build cmount

package drive

import (
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/rclone/rclone/cmd/mountlib"
	"github.com/rclone/rclone/vfs"
)

func init() { mountFn = winMount }

// winMount mounts like rclone's cmount, but with r, and it reports a drive
// that does not appear.
func winMount(r *homeRule) mountlib.MountFn {
	return func(v *vfs.VFS, point string, opt *mountlib.Options) (<-chan error, func() error, string, error) {
		if _, err := os.Stat(point + `\`); err == nil {
			return nil, nil, "", errors.New("the drive letter is in use")
		}
		f, host := newHost(r, v, opt)
		args := []string{
			"-o", fmt.Sprintf("attr_timeout=%g", time.Duration(opt.AttrTimeout).Seconds()),
			"-o", "uid=-1", "-o", "gid=-1", "--FileSystemName=rclone",
			"--VolumePrefix=" + opt.VolumeName[1:], // WinFsp wants one backslash in front
		}
		ended := serve(host, point, args, opt)
		unmount := func() error {
			select {
			case <-f.gone:
			default:
				if !host.Unmount() {
					return errors.New("host unmount failed")
				}
			}
			for range 1000 {
				if _, err := os.Stat(point + `\`); err != nil {
					break
				}
				time.Sleep(10 * time.Millisecond)
			}
			return nil
		}
		// Windows shows the drive slightly after Init, or it fails after it.
		for i, ready := 0, f.ready; ; {
			select {
			case err := <-ended:
				if err == nil {
					err = errors.New("the drive ended at once")
				}
				return nil, nil, "", err
			case <-ready:
				ready = nil
			case <-time.After(10 * time.Millisecond):
				if ready != nil {
					continue
				}
				if _, err := os.Stat(point + `\`); err == nil {
					return ended, unmount, point, nil
				}
				if i++; i == 1000 {
					unmount()
					return nil, nil, "", errors.New("the drive did not appear")
				}
			}
		}
	}
}
