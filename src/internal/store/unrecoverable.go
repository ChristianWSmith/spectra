package store

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

// ErrLibraryUnrecoverable marks an Open refusal that means the library
// files themselves are damaged or disagree with each other (a garbage
// database header, a journal whose records the markers cannot account
// for, a missing or unreadable marker row). The refusal leaves every file
// byte-for-byte unchanged, and the app answers it with a degraded start
// (main.go runDegraded) instead of exiting. Every other Open error —
// permissions, a full disk, an I/O fault, a schema op failing after it
// wrote — stays a plain fatal error: those are not a state a reset of the
// library files can fix, and a degraded start would hide them.
var ErrLibraryUnrecoverable = errors.New("library is unrecoverable")

// unrecoverable classifies a refusal as ErrLibraryUnrecoverable, unless
// the underlying cause is an environmental fault (permission, full disk,
// I/O error, read-only filesystem), which is returned unchanged.
func unrecoverable(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, fs.ErrPermission) || errors.Is(err, syscall.ENOSPC) ||
		errors.Is(err, syscall.EIO) || errors.Is(err, syscall.EROFS) {
		return err
	}
	return fmt.Errorf("%w: %w", ErrLibraryUnrecoverable, err)
}

// isCorruptDatabaseErr reports whether a SQLite error says the file is not
// a database or its pages are malformed — the header-garbage case.
func isCorruptDatabaseErr(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	return strings.Contains(msg, "not a database") || strings.Contains(msg, "malformed")
}

// RenameLibraryAside moves the library's files out of the way so a fresh
// library can be created beside them: the database, its WAL and shared-
// memory files, the journal and its spill directory. Each one is renamed
// to "<name>.corrupt-YYYYMMDD-HHMMSS" (with a "-N" suffix when that name
// is taken), never removed, so the damaged bytes stay recoverable. A
// missing file is skipped. The matches and demos directories are not
// touched. It returns the new paths in the order they were moved; on a
// failed rename it stops and returns the error with the moved list so far.
// The caller must hold no open handle on the library.
func RenameLibraryAside(dbPath string, now time.Time) ([]string, error) {
	stamp := "corrupt-" + now.Format("20060102-150405")
	journal := journalPath(dbPath)
	sources := []string{
		dbPath,
		dbPath + "-wal",
		dbPath + "-shm",
		journal,
		filepath.Join(filepath.Dir(journal), "wbj"),
	}
	var moved []string
	for _, src := range sources {
		if _, err := os.Lstat(src); errors.Is(err, fs.ErrNotExist) {
			continue
		} else if err != nil {
			return moved, fmt.Errorf("couldn't inspect %s: %w", src, err)
		}
		dst, err := asideName(src, stamp)
		if err != nil {
			return moved, err
		}
		if err := os.Rename(src, dst); err != nil {
			return moved, fmt.Errorf("couldn't move %s aside: %w", src, err)
		}
		moved = append(moved, dst)
	}
	return moved, nil
}

// asideName picks the first free "<src>.<stamp>[-N]" name.
func asideName(src, stamp string) (string, error) {
	dst := src + "." + stamp
	for n := 2; ; n++ {
		_, err := os.Lstat(dst)
		if errors.Is(err, fs.ErrNotExist) {
			return dst, nil
		}
		if err != nil {
			return "", fmt.Errorf("couldn't inspect %s: %w", dst, err)
		}
		dst = fmt.Sprintf("%s.%s-%d", src, stamp, n)
		if n > 1000 {
			return "", fmt.Errorf("no free name beside %s", src)
		}
	}
}
