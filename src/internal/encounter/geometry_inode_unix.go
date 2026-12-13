//go:build unix

package encounter

import (
	"os"
	"syscall"
)

// inodeOf returns the file's device and inode, which change when an atomic
// rename replaces it.
func inodeOf(fi os.FileInfo) (dev, ino uint64) {
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok {
		return 0, 0
	}
	// Dev is int32 on some unixes and uint64 on others, so the conversion stays.
	return uint64(st.Dev), uint64(st.Ino) //nolint:unconvert // portable across unixes
}
