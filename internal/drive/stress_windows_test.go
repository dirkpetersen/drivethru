//go:build cmount

package drive

import (
	"path/filepath"
	"testing"
)

func TestStress(t *testing.T) {
	root := mountLocal(t)
	m := lastMounted
	stressDrive(t, filepath.Join(root, "one"), localOne, func() { waitUploads(m.mp.VFS, m.f) })
}
