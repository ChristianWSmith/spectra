//go:build unix

package writeback

import "os"

// syncDir makes a directory entry durable: fsync on the directory
// itself is the documented POSIX point for "this name exists" (plan 4.5
// item 3, the Linux half of the per-platform durability rules). The
// journal calls it once at open (for its own new file) and once per
// spill file, never per journal record — an acknowledgement only appends
// to a file whose entry is already durable.
func syncDir(path string) error {
	d, err := os.Open(path)
	if err != nil {
		return err
	}
	defer func() { _ = d.Close() }()
	return d.Sync()
}
