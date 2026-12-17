package store

import (
	"testing"
)

// The per-tenant Manual-mode reader tests (write-back plan 6): each
// Derived tenant's write no longer waits for its commit, so each test
// shows that tenant's reader SEEING the write through the read fence —
// in Manual mode nothing applies until a fence drives it, and the
// reader's fence is what drives it here.

// TestRebuildCareerReadsThroughFence: a career reader sees the rollup a
// rebuild that returned before its commit.
func TestRebuildCareerReadsThroughFence(t *testing.T) {
	ManualWriteback(t)
	s := mustOpenMemory(t)
	id, err := s.CreateMatchRow("/d/fence-career.dem", "sha-fence-career", 1)
	if err != nil {
		t.Fatalf("CreateMatchRow: %v", err)
	}
	// The row's save ends at the acknowledgement; these direct INSERTs bypass the
	// writer's queue, so settle it first (the FK needs the row to exist).
	settlePendingOps(t, s)
	if _, err := s.db.Exec(`INSERT INTO player_stats (match_id, steam_id, won) VALUES (?, 'F1', 1)`, id); err != nil {
		t.Fatalf("player_stats: %v", err)
	}
	if _, err := s.db.Exec(`INSERT INTO players (match_id, steam_id, name) VALUES (?, 'F1', 'f1')`, id); err != nil {
		t.Fatalf("players: %v", err)
	}
	if err := s.RebuildCareerFor([]string{"F1"}); err != nil {
		t.Fatalf("RebuildCareerFor: %v", err)
	}
	// The rollup's reader: any read of player_career takes the fence.
	var n int
	if err := s.queryRow(`SELECT COUNT(*) FROM player_career WHERE steam_id = 'F1'`).Scan(&n); err != nil {
		t.Fatalf("player_career: %v", err)
	}
	if n != 1 {
		t.Fatalf("career rows for F1 = %d, want 1 (the rebuild landed)", n)
	}
}
