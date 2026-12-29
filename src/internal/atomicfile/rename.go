// Package atomicfile holds the one rename the app uses to put a finished file
// or directory in place of an older one.
package atomicfile

import (
	"errors"
	"io/fs"
	"os"
	"runtime"
	"syscall"
	"time"
)

// errSharingViolation is Windows' ERROR_SHARING_VIOLATION (32): another
// process holds the file open without FILE_SHARE_DELETE, so a rename that
// moves or replaces it fails. Go does not map it to fs.ErrPermission.
const errSharingViolation = syscall.Errno(32)

// Rename moves oldpath to newpath, replacing newpath when it is a file. On
// Windows a rename onto or out of a name that another process has open (a
// reader, a virus scanner, the WebView asset server) fails at once with
// "Access is denied" or a sharing violation; the holder lets go within
// moments, so Windows retries for about 300 ms, doubling the wait. Elsewhere
// it is os.Rename with no retry. A failure that outlasts the retries is
// returned unchanged, and newpath keeps its old contents: the rename either
// happens or does not.
func Rename(oldpath, newpath string) error {
	err := os.Rename(oldpath, newpath)
	if runtime.GOOS != "windows" {
		return err
	}
	for wait := 5 * time.Millisecond; err != nil && busy(err) && wait <= 160*time.Millisecond; wait *= 2 {
		time.Sleep(wait)
		err = os.Rename(oldpath, newpath)
	}
	return err
}

// busy reports whether err is a Windows "file in use" failure that a retry
// can outwait.
func busy(err error) bool {
	return errors.Is(err, fs.ErrPermission) || errors.Is(err, errSharingViolation)
}
