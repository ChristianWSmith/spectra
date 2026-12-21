package store

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"io/fs"
	"os"
	"syscall"
	"testing"
)

func digest(t *testing.T, path string) [32]byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return [32]byte{}
	}
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return sha256.Sum256(b)
}

// TestOpenUnrecoverableRefusalsLeaveFilesUntouched: every damage shape
// that makes the library unrecoverable refuses with the sentinel, and the
// database, its WAL and the journal keep their exact bytes (the degraded
// start and the reset both rely on the files being as they were).
func TestOpenUnrecoverableRefusalsLeaveFilesUntouched(t *testing.T) {
	cases := map[string]func(t *testing.T, dbPath, journal string){
		"missing marker row with journal records": func(t *testing.T, dbPath, journal string) {
			s, err := Open(dbPath)
			if err != nil {
				t.Fatalf("open: %v", err)
			}
			if _, err := s.CreateJob("import", "/demos/a.dem"); err != nil {
				t.Fatalf("create job: %v", err)
			}
			if err := s.Close(); err != nil {
				t.Fatalf("close: %v", err)
			}
			execRaw(t, dbPath, `DELETE FROM writeback_applied`)
		},
		"garbage database header": func(t *testing.T, dbPath, journal string) {
			garbage := bytes.Repeat([]byte("this is not sqlite "), 512)
			if err := os.WriteFile(dbPath, garbage, 0o644); err != nil {
				t.Fatal(err)
			}
		},
		"garbage journal header": func(t *testing.T, dbPath, journal string) {
			garbage := bytes.Repeat([]byte{0xAB, 0x12, 0x00, 0xFF}, 256)
			if err := os.WriteFile(journal, garbage, 0o644); err != nil {
				t.Fatal(err)
			}
		},
	}
	for name, damage := range cases {
		t.Run(name, func(t *testing.T) {
			dbPath, journal := markerTestStore(t)
			damage(t, dbPath, journal)
			wal := dbPath + "-wal"
			dbBefore, walBefore, jBefore := digest(t, dbPath), digest(t, wal), digest(t, journal)
			s, err := Open(dbPath)
			if err == nil {
				_ = s.Close()
				t.Fatal("Open succeeded; want an unrecoverable refusal")
			}
			if !errors.Is(err, ErrLibraryUnrecoverable) {
				t.Fatalf("Open error %v does not wrap ErrLibraryUnrecoverable", err)
			}
			if digest(t, dbPath) != dbBefore {
				t.Error("the database file changed across the refusal")
			}
			if digest(t, wal) != walBefore {
				t.Error("the WAL file changed across the refusal")
			}
			if digest(t, journal) != jBefore {
				t.Error("the journal changed across the refusal")
			}
		})
	}
}

// TestUnrecoverableKeepsEnvironmentalFaultsFatal: a permission or disk
// fault is not damage to the library, so it must not enter degraded mode.
func TestUnrecoverableKeepsEnvironmentalFaultsFatal(t *testing.T) {
	for _, cause := range []error{fs.ErrPermission, syscall.ENOSPC} {
		if err := unrecoverable(cause); errors.Is(err, ErrLibraryUnrecoverable) {
			t.Errorf("%v classified as unrecoverable", cause)
		}
	}
	if err := unrecoverable(errors.New("damage")); !errors.Is(err, ErrLibraryUnrecoverable) {
		t.Error("plain damage not classified as unrecoverable")
	}
}
