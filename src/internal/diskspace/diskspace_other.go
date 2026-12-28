//go:build !linux && !windows

package diskspace

import "errors"

// Free is not known on this platform: the caller proceeds without the check.
func Free(string) (uint64, error) { return 0, errors.New("free space is not known on this platform") }
