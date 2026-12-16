package store

import (
	"bytes"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/writeback"
)

// The marker refusals (plan 3.5's list): every one leaves the database
// file and the journal byte-for-byte as they were — the row is created
// exactly once with the schema (plan 3.4) and never re-seeded, so a
// library missing it cannot be healed by opening it.

// markerTestStore opens a fresh file store once (schema, marker row and
// the Open-time repair records) and returns its paths for the tests to
// damage before the next Open.
func markerTestStore(t *testing.T) (dbPath, journal string) {
	t.Helper()
	dir := t.TempDir()
	dbPath = filepath.Join(dir, "spectra.db")
	s, err := Open(dbPath)
	if err != nil {
		t.Fatalf("baseline open: %v", err)
	}
	if err := s.Close(); err != nil {
		t.Fatalf("baseline close: %v", err)
	}
	return dbPath, journalPath(dbPath)
}

// execRaw runs one statement against the closed database through a plain
// connection (no store machinery — the tests damage the marker row the
// way an outside writer would).
func execRaw(t *testing.T, dbPath, query string) {
	t.Helper()
	db, err := openRaw(dbPath)
	if err != nil {
		t.Fatalf("raw open: %v", err)
	}
	defer func() { _ = db.Close() }()
	if _, err := db.Exec(query); err != nil {
		t.Fatalf("raw exec %q: %v", query, err)
	}
}

// openRaw opens the library database through a bare connection (no
// writer, no fence — the store is closed; the sqlite driver is already
// registered by the package's own import).
func openRaw(dbPath string) (*sql.DB, error) {
	// synchronous(NORMAL): skips the per-commit fsync but still writes the
	// WAL, so SIGKILL stays recoverable (the next open replays it); only
	// power loss loses the last commits, and no test survives that.
	return sql.Open("sqlite", dbPath+"?_pragma=synchronous(NORMAL)")
}

// fileBytes reads a file for the byte-for-byte comparisons; a missing
// file reads as nil (and the refusal must not create it).
func fileBytes(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		t.Fatalf("read %s: %v", path, err)
	}
	return b
}

// assertUntouched re-reads both files after a refusing Open.
func assertUntouched(t *testing.T, dbPath, journal string, dbBefore, journalBefore []byte) {
	t.Helper()
	if got := fileBytes(t, dbPath); !bytes.Equal(got, dbBefore) {
		t.Error("the database file changed across the refusing open")
	}
	if got := fileBytes(t, journal); !bytes.Equal(got, journalBefore) {
		t.Error("the journal changed across the refusing open")
	}
}

// refuseOpen opens the store expecting an error, with both files
// captured before and after.
func refuseOpen(t *testing.T, dbPath, journal string, want string) {
	t.Helper()
	dbBefore := fileBytes(t, dbPath)
	journalBefore := fileBytes(t, journal)
	s, err := Open(dbPath)
	if err == nil {
		_ = s.Close()
		t.Fatalf("Open succeeded; want a refusal containing %q", want)
	}
	if !strings.Contains(err.Error(), want) {
		t.Errorf("Open error = %q, want it to contain %q", err, want)
	}
	assertUntouched(t, dbPath, journal, dbBefore, journalBefore)
}

// TestOpenCreatesMarkerRowWithTheSchema pins plan 3.4's once-only row: a
// new library gets the table and (1, 0, 0) from the SAME schema
// transaction, and reopening never inserts a second row or moves the
// markers by itself (the Open-time repair ops do, as batches — that is
// the markers' job, not the schema's).
func TestOpenCreatesMarkerRowWithTheSchema(t *testing.T) {
	dbPath, _ := markerTestStore(t)
	db, err := openRaw(dbPath)
	if err != nil {
		t.Fatalf("raw open: %v", err)
	}
	defer func() { _ = db.Close() }()
	var id, durable, batch int
	if err := db.QueryRow(`SELECT id, durable_seq, batch_seq FROM writeback_applied`).Scan(&id, &durable, &batch); err != nil {
		t.Fatalf("marker row: %v", err)
	}
	if id != 1 {
		t.Errorf("marker id = %d, want 1", id)
	}
	if durable < 0 || batch < durable {
		t.Errorf("markers durable=%d batch=%d are not the ordered pair the Open-time batches write", durable, batch)
	}
	// Exactly one row: the CHECK (id = 1) primary key makes a second
	// impossible, and the row count proves the insert ran once.
	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM writeback_applied`).Scan(&n); err != nil {
		t.Fatalf("count: %v", err)
	}
	if n != 1 {
		t.Errorf("%d marker rows, want exactly 1", n)
	}
}

// TestOpenRefusesMissingMarkerRowWhateverTheJournalHolds: a table whose
// row is gone refuses whether the journal is empty or holds records —
// Open never re-seeds (plan 3.4), because the row is the only record of
// which seqs exist.
func TestOpenRefusesMissingMarkerRowWhateverTheJournalHolds(t *testing.T) {
	t.Run("empty journal", func(t *testing.T) {
		dbPath, journal := markerTestStore(t)
		execRaw(t, dbPath, `DELETE FROM writeback_applied`)
		refuseOpen(t, dbPath, journal, "write-back marker")
	})
	t.Run("journal with records", func(t *testing.T) {
		dbPath, journal := markerTestStore(t)
		// A Durable op stages its record through the attached journal…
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
		if !journalHasRecords(t, journal) {
			t.Fatal("the durable op left no journal record")
		}
		execRaw(t, dbPath, `DELETE FROM writeback_applied`)
		refuseOpen(t, dbPath, journal, "write-back marker")
	})
}

// TestOpenRefusesUnreadableMarker: an injected read failure (the column
// renamed out from under the reader) refuses with the same wording
// family — nothing is written, so nothing can be half-recorded.
func TestOpenRefusesUnreadableMarker(t *testing.T) {
	dbPath, journal := markerTestStore(t)
	execRaw(t, dbPath, `ALTER TABLE writeback_applied RENAME COLUMN durable_seq TO durable_seq_gone`)
	refuseOpen(t, dbPath, journal, "write-back markers")
}

// TestOpenRefusesJournalWithoutMarkerTable is plan 3.4's guard: a
// journal can only have been written by a version that had the marker
// table, so records over a database without it refuse BEFORE the schema
// op runs — both files byte-for-byte unchanged.
func TestOpenRefusesJournalWithoutMarkerTable(t *testing.T) {
	dbPath, journal := markerTestStore(t)
	// A record in the journal (the store's own repair op stages one)…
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
	if !journalHasRecords(t, journal) {
		t.Fatal("the durable op left no journal record")
	}
	// …and the table gone from under it.
	execRaw(t, dbPath, `DROP TABLE writeback_applied`)
	refuseOpen(t, dbPath, journal, "journal holds records")
}

// TestSchemaSeedsMarkerRowOnlyWhenItCreatesTheTable pins the probe: the
// row is inserted only in the transaction that creates the table, so an
// existing table keeps its (damaged) row and the reader — not the
// schema — decides what a missing row means.
func TestSchemaSeedsMarkerRowOnlyWhenItCreatesTheTable(t *testing.T) {
	dbPath, _ := markerTestStore(t)
	// Move the markers to a value the schema must NOT reset.
	execRaw(t, dbPath, `UPDATE writeback_applied SET durable_seq = 7, batch_seq = 9`)
	s, err := Open(dbPath)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	// The Open-time batches move the markers forward from 9 — never
	// back to (0, 0), which is what a re-seed would produce.
	var durable, batch uint64
	if err := s.db.QueryRow(`SELECT durable_seq, batch_seq FROM writeback_applied`).Scan(&durable, &batch); err != nil {
		t.Fatalf("markers: %v", err)
	}
	if err := s.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	if durable < 7 || batch < 9 {
		t.Errorf("markers durable=%d batch=%d — the schema re-seeded them", durable, batch)
	}
}

// journalHasRecords reports whether the journal file holds at least one
// valid record (writeback's read-only peek — it creates and changes
// nothing).
func journalHasRecords(t *testing.T, journal string) bool {
	t.Helper()
	has, err := writeback.PeekJournal(journal)
	if err != nil {
		t.Fatalf("peek journal: %v", err)
	}
	return has
}

// writeJournalRecords appends records of a registered kind directly
// through the journal API — how the tests forge crash states the store
// itself would never write (a record above the markers, a record whose
// kind decodes to a Derived op, a torn tail).
func writeJournalRecords(t *testing.T, journal string, durableSeq uint64, seqs []uint64, kind string, payload []byte) {
	t.Helper()
	// The version travels from the registry, the same way the writer's
	// Enqueue fills it into every record it stages.
	version, ok := writeback.KindVersion(kind)
	if !ok {
		t.Fatalf("kind %q is not registered", kind)
	}
	j, err := writeback.OpenJournal(writeback.JournalOptions{Path: journal, DurableSeq: durableSeq})
	if err != nil {
		t.Fatalf("open journal for crafting: %v", err)
	}
	for _, seq := range seqs {
		wait, err := j.Queue(seq, "forge", writeback.Record{Kind: kind, Version: version, Payload: payload})
		if err != nil {
			t.Fatalf("forge record %d: %v", seq, err)
		}
		if err := wait(); err != nil {
			t.Fatalf("durable record %d: %v", seq, err)
		}
	}
	if err := j.Close(); err != nil {
		t.Fatalf("close journal: %v", err)
	}
}

// setMarkersRaw writes both markers directly — the forged crash states
// (a mid-replay kill, a fully applied untrimmed journal) are marker
// values the store would only produce across a crash.
func setMarkersRaw(t *testing.T, dbPath string, durable, batch uint64) {
	t.Helper()
	execRaw(t, dbPath, fmt.Sprintf(`UPDATE writeback_applied SET durable_seq = %d, batch_seq = %d`, durable, batch))
}
