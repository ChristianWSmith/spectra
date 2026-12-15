package store

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/writeback"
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
	if err := s.WriteDerivation(id, "KillTags", "hash-1", one, Stamped(ReplaceKillTagsTx)); err != nil {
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
	if err := s.WriteDerivation(id, "KillTags", "hash-2", two, StampedWith(failAfterRows)); err != nil {
		t.Fatalf("WriteDerivation: %v", err)
	}
	// The failing apply drops the write (write-back plan §4.4): the error no
	// longer reaches the caller, so the chain fence reports it — ErrDropped,
	// exactly as the write's own failure did — and neither the rows nor the
	// stamp moved.
	if err := s.FenceDerivations(context.Background(), id, "KillTags"); !errors.Is(err, writeback.ErrDropped) {
		t.Fatalf("fence after a failed write = %v, want ErrDropped", err)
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
	if err := s.queryRow(`SELECT COUNT(*) FROM `+table+` WHERE match_id = ?`, matchID).Scan(&n); err != nil {
		t.Fatalf("count %s: %v", table, err)
	}
	return n
}

// errBoomAfterRows is the deliberate failure TestWriteDerivationStampsWithItsRows
// drives: the rows commit-then-fail inside one transaction, so neither the
// rows nor the stamp may move.
var errBoomAfterRows = errors.New("boom after the rows")

// failAfterRows writes the rows and then fails — the failure case's named
// apply: the op payload carries the rows, never a function (plan 4.4).
func failAfterRows(tx *sql.Tx, p StampedRows[[]models.KillTag]) error {
	if err := ReplaceKillTagsTx(tx, p.MatchID, p.Rows); err != nil {
		return err
	}
	return errBoomAfterRows
}
