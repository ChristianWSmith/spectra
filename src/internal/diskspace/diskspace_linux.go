//go:build linux

package diskspace

import "golang.org/x/sys/unix"

// Free returns the bytes available to unprivileged writers on the file system holding dir.
func Free(dir string) (uint64, error) {
	var st unix.Statfs_t
	if err := unix.Statfs(dir, &st); err != nil {
		return 0, err
	}
	return st.Bavail * uint64(st.Bsize), nil
}
