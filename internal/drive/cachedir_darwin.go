package drive

import "golang.org/x/sys/unix"

// onNetwork reports whether dir is on a network file system.
func onNetwork(dir string) bool {
	var s unix.Statfs_t
	return unix.Statfs(dir, &s) == nil && s.Flags&unix.MNT_LOCAL == 0
}
