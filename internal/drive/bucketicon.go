//go:build cmount && (windows || (darwin && cgo))

package drive

import (
	"encoding/binary"
	"os"
	"strings"
	"unicode/utf16"

	"github.com/winfsp/cgofuse/fuse"
)

// BucketIcon is the .ico file that Explorer shows for the folders that are S3
// buckets, or "". Set it before Mount.
var BucketIcon string

// iniHandle is the open desktop.ini of iconFile. rclone counts up from 0.
const iniHandle = ^uint64(0) - 1

// iconFile returns the text of name when that is the desktop.ini which gives
// a bucket its icon. No listing has it, and nothing is stored in the bucket. One that is there comes first.
func (f *fuseFS) iconFile(name string) []byte {
	if BucketIcon == "" || !strings.EqualFold(name[strings.LastIndex(name, "/")+1:], "desktop.ini") || !f.snaps.inS3(name) {
		return nil
	}
	name = cleanName(name)
	if strings.Count(name, "/") != 1 {
		return nil
	}
	if _, err := f.VFS.Stat(name); err == nil {
		return nil
	}
	b := []byte{0xff, 0xfe}
	for _, u := range utf16.Encode([]rune("[.ShellClassInfo]\r\nIconResource=" + BucketIcon + ",0\r\n")) {
		b = binary.LittleEndian.AppendUint16(b, u)
	}
	return b
}

// iconStat marks the folder of a bucket: Explorer looks for a desktop.ini only
// in folders that are "read-only", which has no other effect on a folder.
func (f *fuseFS) iconStat(name string, stat *fuse.Stat_t) {
	if BucketIcon != "" && stat != nil && !strings.Contains(cleanName(name), "/") && f.snaps.inS3(name) {
		stat.Flags |= fuse.UF_READONLY
	}
}

func iniStat(stat *fuse.Stat_t, size int) {
	now := fuse.Now()
	*stat = fuse.Stat_t{Mode: fuse.S_IFREG | 0o444, Nlink: 1, Size: int64(size), Flags: fuse.UF_HIDDEN | fuse.UF_SYSTEM,
		Uid: uint32(os.Getuid()), Gid: uint32(os.Getgid()), Mtim: now, Atim: now, Ctim: now, Birthtim: now}
}

func (f *fuseFS) Flush(name string, fh uint64) int {
	if fh == iniHandle {
		return 0
	}
	return f.FS.Flush(name, fh)
}
