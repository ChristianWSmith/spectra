package store

import (
	"errors"
	"fmt"
	"io/fs"
	"strings"
	"syscall"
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
