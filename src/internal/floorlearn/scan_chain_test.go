package floorlearn

// The §4.4 floor chain (write-back plan 6.8): the elevation document is
// built from the spots a pass's scan writes, and a plain read fence
// waits for those writes without failing on them — a document built on a
// dropped one would silently lack its spots. The pass fences its own
// scan writes first (FenceFloorScans) and stops the document instead.

import (
	"context"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/store"
	"github.com/ChristianWSmith/spectra/internal/store/storetest"
)

// TestPassStopsElevationWhenScanWriteDrops: an injected drop of one
// match's scan (spots + hash, one op) leaves no scan record AND stamps
// no elevation document from the spots it never replaced — the next pass
// rescans the match and rebuilds the document then.
func TestPassStopsElevationWhenScanWriteDrops(t *testing.T) {
	storetest.ManualWriteback(t)
	st := openStore(t)
	floorDir := t.TempDir()
	matchDir := t.TempDir()
	id := addMatch(t, st, "m", "de_test")
	writeFloors(t, floorDir, "de_test", deckFile(2, 0))
	writeOneFrameSidecar(t, filepath.Join(matchDir, strconv.FormatInt(id, 10)), 8)
	storetest.DropOps(t, store.FloorScanOp+":match:"+strconv.FormatInt(id, 10))

	s := &Service{o: Options{Store: st, MatchesDir: matchDir, FloorsDir: floorDir}}
	if _, err := s.Pass(context.Background()); err != nil {
		t.Fatalf("Pass: %v", err)
	}
	// The scan write was dropped: no record, so the match is rescanned.
	if _, ok, _ := st.FloorScanHash(id); ok {
		t.Fatal("a dropped scan left a scan record")
	}
	// ... and no document was stamped from the spots it never replaced.
	// The document's key covers the stored spot set, so this is the exact
	// row a fence-less build would have written (its read would see the
	// same empty set the drop left behind).
	_, hash, err := LoadFloors(filepath.Join(floorDir, "de_test.floors"))
	if err != nil {
		t.Fatalf("LoadFloors: %v", err)
	}
	spots, err := st.FloorSpots("de_test")
	if err != nil {
		t.Fatalf("FloorSpots: %v", err)
	}
	if len(spots) != 0 {
		t.Fatalf("spots after a dropped scan = %d, want 0", len(spots))
	}
	if _, ok, err := st.FloorElevation("de_test", ElevationKey(hash, spots)); err != nil || ok {
		t.Fatalf("elevation document after a dropped scan = ok=%v err=%v, want none", ok, err)
	}
}
