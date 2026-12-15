package store

import (
	"testing"

	"github.com/ChristianWSmith/spectra/internal/models"
)

// The per-tenant Manual-mode reader tests (write-back plan 6): each
// Derived tenant's write no longer waits for its commit, so each test
// shows that tenant's reader SEEING the write through the read fence —
// in Manual mode nothing applies until a fence drives it, and the
// reader's fence is what drives it here.

// TestWriteDerivationReadsThroughFence: the stamp reader (and the metric
// freshness SQL behind it) sees a derivation write that returned before
// its commit.
func TestWriteDerivationReadsThroughFence(t *testing.T) {
	ManualWriteback(t)
	s := mustOpenMemory(t)
	id, err := s.CreateMatchRow("/d/fence-deriv.dem", "sha-fence-deriv", 1)
	if err != nil {
		t.Fatalf("CreateMatchRow: %v", err)
	}
	rows := []models.KillTag{{Tick: 10, Round: 1}}
	if err := s.WriteDerivation(id, "KillTags", "hash-fence", rows, Stamped(ReplaceKillTagsTx)); err != nil {
		t.Fatalf("WriteDerivation: %v", err)
	}
	hash, ok, err := s.DerivationStamp(id, "KillTags") // fences match_derivation_stamps
	if err != nil || !ok || hash != "hash-fence" {
		t.Fatalf("stamp = %q ok=%v err=%v, want hash-fence", hash, ok, err)
	}
	if n := countRows(t, s, "kill_tags", id); n != 1 {
		t.Fatalf("kill_tags rows = %d, want 1", n)
	}
}
