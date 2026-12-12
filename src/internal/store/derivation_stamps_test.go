package store

import (
	"database/sql"
	"errors"
	"slices"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/models"
)

// TestWriteDerivationStampsWithItsRows: a successful derivation write leaves
// its rows AND its stamp; a failing one (rows written, then an error) leaves
// neither the new rows nor a new stamp: the previous stamp and rows stay.
func TestWriteDerivationStampsWithItsRows(t *testing.T) {
	s := mustOpenMemory(t)
	id, err := s.CreateMatchRow("/d/stamp.dem", "sha-stamp", 1)
	if err != nil {
		t.Fatalf("CreateMatchRow: %v", err)
	}
	if _, ok, err := s.DerivationStamp(id, "KillTags"); err != nil || ok {
		t.Fatalf("a fresh match has a KillTags stamp (ok=%v, err=%v)", ok, err)
	}

	one := []models.KillTag{{Tick: 10, Round: 1}}
	if err := s.WriteDerivation(id, "KillTags", "hash-1", func(tx *sql.Tx) error {
		return ReplaceKillTagsTx(tx, id, one)
	}); err != nil {
		t.Fatalf("WriteDerivation: %v", err)
	}
	hash, ok, err := s.DerivationStamp(id, "KillTags")
	if err != nil || !ok || hash != "hash-1" {
		t.Fatalf("stamp = %q ok=%v err=%v, want hash-1", hash, ok, err)
	}
	if n := countRows(t, s, "kill_tags", id); n != 1 {
		t.Fatalf("kill_tags rows = %d, want 1", n)
	}

	two := []models.KillTag{{Tick: 10, Round: 1}, {Tick: 20, Round: 2}}
	boom := errors.New("boom after the rows")
	err = s.WriteDerivation(id, "KillTags", "hash-2", func(tx *sql.Tx) error {
		if err := ReplaceKillTagsTx(tx, id, two); err != nil {
			return err
		}
		return boom
	})
	if !errors.Is(err, boom) {
		t.Fatalf("WriteDerivation error = %v, want the write's own error", err)
	}
	hash, _, _ = s.DerivationStamp(id, "KillTags")
	if hash != "hash-1" {
		t.Fatalf("a failed write moved the stamp to %q, want hash-1", hash)
	}
	if n := countRows(t, s, "kill_tags", id); n != 1 {
		t.Fatalf("a failed write left %d kill_tags rows, want the committed 1", n)
	}
}

// TestDerivationStampsClearWithTheMatch: a reprocess (SaveExtracted) and a
// delete clear a match's stamps with its other child rows.
func TestDerivationStampsClearWithTheMatch(t *testing.T) {
	if !slices.Contains(childTables, "match_derivation_stamps") {
		t.Fatal("match_derivation_stamps is not a child table: a reprocess would keep stale stamps")
	}
}

func countRows(t *testing.T, s *Store, table string, matchID int64) int {
	t.Helper()
	var n int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM `+table+` WHERE match_id = ?`, matchID).Scan(&n); err != nil {
		t.Fatalf("count %s: %v", table, err)
	}
	return n
}
