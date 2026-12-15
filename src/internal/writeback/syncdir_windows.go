//go:build windows

package writeback

// syncDir is a no-op on Windows (plan 4.5 item 3): there is no reliable
// directory flush — FlushFileBuffers on a directory handle does not
// deliver what fsync(2) does on POSIX — so a new spill file's directory
// entry rests on NTFS's metadata journaling instead. That is the same
// assumption SQLite makes: its winSync flushes file handles and never
// directories, so the library database already depends on exactly this
// guarantee and the journal adds no weaker link. Skipping a rename (the
// one operation whose directory update Windows' behavior is least
// certain about) is why spill files are written directly under their
// final name — see spill.go. path is unused here by design; the Unix
// twin takes the same signature so call sites are platform-neutral.
func syncDir(path string) error { return nil }
