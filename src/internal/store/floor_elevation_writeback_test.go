package store

import (
	"testing"
)

// The per-tenant Manual-mode reader tests (write-back plan 6): each
// Derived tenant's write no longer waits for its commit, so each test
// shows that tenant's reader SEEING the write through the read fence —
// in Manual mode nothing applies until a fence drives it, and the
// reader's fence is what drives it here.

// TestSetFloorElevationReadsThroughFence: the elevation reader (the
// replay route and the stream) sees a document that returned before its
// commit.
func TestSetFloorElevationReadsThroughFence(t *testing.T) {
	ManualWriteback(t)
	s := mustOpenMemory(t)
	doc := []byte(`{"cell":16,"columns":[]}`)
	if err := s.SetFloorElevation("de_fence", "key-fence", doc); err != nil {
		t.Fatalf("SetFloorElevation: %v", err)
	}
	got, ok, err := s.FloorElevation("de_fence", "key-fence")
	if err != nil || !ok || string(got) != string(doc) {
		t.Fatalf("elevation doc = %q ok=%v err=%v, want the stored one", got, ok, err)
	}
}
