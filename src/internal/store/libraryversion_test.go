package store

import (
	"bytes"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"testing"

	_ "modernc.org/sqlite"
)

// setUserVersion writes the library's user_version through a raw handle,
// the way a newer or older Spectra would have left it. The handle is closed
// before it returns, so the file holds the version and nothing else.
func setUserVersion(t *testing.T, path string, v int) {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("raw open: %v", err)
	}
	defer func() { _ = db.Close() }()
	if _, err := db.Exec(fmt.Sprintf(`PRAGMA user_version = %d`, v)); err != nil {
		t.Fatalf("set user_version=%d: %v", v, err)
	}
}

func readUserVersion(t *testing.T, path string) int {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("raw open: %v", err)
	}
	defer func() { _ = db.Close() }()
	var v int
	if err := db.QueryRow(`PRAGMA user_version`).Scan(&v); err != nil {
		t.Fatalf("read user_version: %v", err)
	}
	return v
}

// dirSnapshot maps every file in dir to its bytes, so a refusal can be
// shown to have left the library folder exactly as it found it.
func dirSnapshot(t *testing.T, dir string) map[string][]byte {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("ReadDir: %v", err)
	}
	out := map[string][]byte{}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		b, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			t.Fatalf("ReadFile: %v", err)
		}
		out[e.Name()] = b
	}
	return out
}

func sameSnapshot(a, b map[string][]byte) bool {
	if len(a) != len(b) {
		return false
	}
	names := make([]string, 0, len(a))
	for n := range a {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		bv, ok := b[n]
		if !ok || !bytes.Equal(a[n], bv) {
			return false
		}
	}
	return true
}

// tableCount counts the library's tables through a raw handle.
func tableCount(t *testing.T, path string) int {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("raw open: %v", err)
	}
	defer func() { _ = db.Close() }()
	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type = 'table'`).Scan(&n); err != nil {
		t.Fatalf("count tables: %v", err)
	}
	return n
}

// A new library is written at LibraryVersion, and the file itself carries
// the number (the library export streams this file unchanged).
func TestLibraryVersionWrittenOnNewLibrary(t *testing.T) {
	path := filepath.Join(t.TempDir(), "spectra.db")
	s, err := Open(path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	if err := s.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if got := readUserVersion(t, path); got != LibraryVersion {
		t.Fatalf("user_version = %d, want %d", got, LibraryVersion)
	}
	// user_version is the 32-bit big-endian field at header offset 60.
	hdr, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	if got := int(hdr[60])<<24 | int(hdr[61])<<16 | int(hdr[62])<<8 | int(hdr[63]); got != LibraryVersion {
		t.Fatalf("file header user_version = %d, want %d", got, LibraryVersion)
	}
}

// A library at 0 (missing, from before versioning) reads as the baseline:
// it opens, its data is kept, and it is set to LibraryVersion.
func TestLibraryVersionMissingReadsAsBaseline(t *testing.T) {
	path := filepath.Join(t.TempDir(), "spectra.db")
	s, err := Open(path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	if err := s.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	setUserVersion(t, path, 0)
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("raw open: %v", err)
	}
	if _, err := raw.Exec(`CREATE TABLE keep_me (x INTEGER); INSERT INTO keep_me VALUES (7)`); err != nil {
		t.Fatalf("seed: %v", err)
	}
	_ = raw.Close()

	s2, err := Open(path)
	if err != nil {
		t.Fatalf("Open of a version-0 library: %v", err)
	}
	if err := s2.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if got := readUserVersion(t, path); got != LibraryVersion {
		t.Fatalf("user_version after open = %d, want %d", got, LibraryVersion)
	}
	raw, err = sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("raw open: %v", err)
	}
	defer func() { _ = raw.Close() }()
	var x int
	if err := raw.QueryRow(`SELECT x FROM keep_me`).Scan(&x); err != nil || x != 7 {
		t.Fatalf("data was not kept: x=%d err=%v", x, err)
	}
}

// Another number is refused with ErrLibraryVersion, before anything is
// written: the files stay byte-identical, no table is created, and the
// refusal is not classed as a damaged library.
func TestLibraryVersionOtherNumberRefused(t *testing.T) {
	for _, v := range []int{2, 99} {
		dir := t.TempDir()
		path := filepath.Join(dir, "spectra.db")
		s, err := Open(path)
		if err != nil {
			t.Fatalf("Open: %v", err)
		}
		if err := s.Close(); err != nil {
			t.Fatalf("Close: %v", err)
		}
		setUserVersion(t, path, v)
		// A journal beside the library, so a replay or a rewrite would show.
		if err := os.WriteFile(journalPath(path), []byte("journal bytes"), 0o644); err != nil {
			t.Fatalf("write probe: %v", err)
		}
		before := dirSnapshot(t, dir)
		tables := tableCount(t, path)

		s2, err := Open(path)
		if err == nil {
			_ = s2.Close()
			t.Fatalf("Open of a version-%d library succeeded, want a refusal", v)
		}
		if !errors.Is(err, ErrLibraryVersion) {
			t.Fatalf("Open error = %v, want ErrLibraryVersion", err)
		}
		if errors.Is(err, ErrLibraryUnrecoverable) {
			t.Fatalf("a newer library was classed as damaged: %v", err)
		}
		if got := readUserVersion(t, path); got != v {
			t.Fatalf("user_version changed to %d, want %d kept", got, v)
		}
		if after := dirSnapshot(t, dir); !sameSnapshot(before, after) {
			t.Fatalf("version-%d refusal changed the library folder", v)
		}
		if got := tableCount(t, path); got != tables {
			t.Fatalf("table count %d -> %d: the schema was applied", tables, got)
		}
	}
}
