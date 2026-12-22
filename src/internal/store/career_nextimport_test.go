package store

import (
	"context"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/models"
)

// playerCareerRows counts the rollup's rows straight from the database, with
// no fence: it observes whether a rebuild has APPLIED, not what a fenced read
// would serve.
func playerCareerRows(t *testing.T, s *Store) int {
	t.Helper()
	var n int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM player_career`).Scan(&n); err != nil {
		t.Fatalf("count player_career: %v", err)
	}
	return n
}

// TestNextImportDoesNotWaitForDeferredRebuild is the fail-before proof for
// the blocking this change removes. Import 1 publishes (its rollup is owed).
// Import 2 then writes a derivation and its own fence waits for that write.
// The writer is FIFO, so on the eager code the rebuild import 1 queued sits
// ahead of import 2's derivation and the fence drives it to apply: the rollup
// is built by the time the fence returns. On the deferred code nothing is
// queued, the fence applies only import 2's derivation, and the rollup is
// still unbuilt. Run against the pre-change code, this test fails with
// player_career rows = 2 (the rebuild applied inside import 2's fence).
func TestNextImportDoesNotWaitForDeferredRebuild(t *testing.T) {
	ManualWriteback(t)
	s := openMem(t)
	ctx := context.Background()

	id1 := saveCoalesceMatch(t, s, 0, coalesceLibrary[0])
	if err := s.SetMatchStatusAnalyzed(id1, models.StatusReady, ""); err != nil {
		t.Fatalf("import 1 publish: %v", err)
	}

	id2 := saveCoalesceMatch(t, s, 1, coalesceLibrary[1])
	rows := []models.KillTag{{Tick: 10, Round: 1}}
	if err := s.WriteDerivation(id2, "KillTags", "hash-next-import", rows, Stamped(ReplaceKillTagsTx)); err != nil {
		t.Fatalf("import 2 derivation: %v", err)
	}
	if err := s.FenceDerivations(ctx, id2, "KillTags"); err != nil {
		t.Fatalf("import 2 fence: %v", err)
	}
	if n := playerCareerRows(t, s); n != 0 {
		t.Fatalf("import 2's fence applied the career rebuild (player_career rows = %d); want 0: the rollup is owed, not queued", n)
	}
}
