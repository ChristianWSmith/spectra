// Package datalock holds the one-process-per-data-folder lock. The app and
// every command that opens the library or writes the data folder take it
// before anything in the folder is touched, and keep it until the process
// ends. It is an operating-system file lock (flock on Unix, LockFileEx on
// Windows), so it vanishes with a crashed process: there is no pid file and
// no stale lock to clean up. The lock file is never deleted.
package datalock

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// FileName is the lock file inside the data folder.
const FileName = "spectra.lock"

// ErrHeld means another live process holds the data folder's lock.
var ErrHeld = errors.New("the data folder is held by another Spectra process")

// held keeps every acquired file reachable: an *os.File closes its
// descriptor when it is garbage collected, which would drop the lock.
var held []*os.File

// Acquire takes the lock of dir (the data folder) until the process ends. It returns ErrHeld when
// another process holds it. Any other error means the file system could
// not lock; the caller may start anyway and log it.
func Acquire(dir string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("datalock: %w", err)
	}
	f, err := os.OpenFile(filepath.Join(dir, FileName), os.O_RDWR|os.O_CREATE, 0o644)
	if err != nil {
		return fmt.Errorf("datalock: %w", err)
	}
	if err := lockFile(f); err != nil {
		_ = f.Close()
		return err
	}
	held = append(held, f)
	return nil
}
