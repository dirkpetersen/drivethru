package drive

import (
	"slices"

	"golang.org/x/sys/unix"
)

// onNetwork reports whether dir is on a network file system.
func onNetwork(dir string) bool {
	var s unix.Statfs_t
	if unix.Statfs(dir, &s) != nil {
		return false
	}
	return slices.Contains([]uint32{
		unix.NFS_SUPER_MAGIC, unix.SMB_SUPER_MAGIC, unix.CIFS_SUPER_MAGIC, unix.SMB2_SUPER_MAGIC,
		unix.CEPH_SUPER_MAGIC, unix.AFS_SUPER_MAGIC, unix.AFS_FS_MAGIC, unix.V9FS_MAGIC,
		unix.FUSE_SUPER_MAGIC, // sshfs and the like
		0x0bd00bd0,            // Lustre
		0x47504653,            // GPFS
		0x19830326,            // BeeGFS
	}, uint32(s.Type))
}
