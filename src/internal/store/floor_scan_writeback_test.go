package store

import (
	"testing"
)

// The per-tenant Manual-mode reader tests (write-back plan 6): each
// Derived tenant's write no longer waits for its commit, so each test
// shows that tenant's reader SEEING the write through the read fence —
// in Manual mode nothing applies until a fence drives it, and the
// reader's fence is what drives it here.

// TestSaveFloorScanReadsThroughFence: the floor readers (the scan check
// and the elevation build) see one combined spots+hash scan write that
// returned before its commit.
func TestSaveFloorScanReadsThroughFence(t *testing.T) {
	ManualWriteback(t)
	s := mustOpenMemory(t)
	spot := FloorSpot{Map: "de_fence", X: 8, Y: 8, Z: 0, MatchID: 7}
	if err := s.SaveFloorScan(7, "scan-fence", []FloorSpot{spot}); err != nil {
		t.Fatalf("SaveFloorScan: %v", err)
	}
	spots, err := s.FloorSpots("de_fence")
	if err != nil {
		t.Fatalf("FloorSpots: %v", err)
	}
	if len(spots) != 1 || spots[0] != spot {
		t.Fatalf("spots = %+v, want the one stored", spots)
	}
	hash, ok, err := s.FloorScanHash(7)
	if err != nil || !ok || hash != "scan-fence" {
		t.Fatalf("scan hash = %q ok=%v err=%v, want scan-fence", hash, ok, err)
	}
}
