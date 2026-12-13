//go:build !unix

package encounter

import "os"

// inodeOf reports no inode on platforms without one; mtime and size still
// identify a version.
func inodeOf(os.FileInfo) (dev, ino uint64) { return 0, 0 }
