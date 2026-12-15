package store

import (
	"testing"
)

// The per-tenant Manual-mode reader tests (write-back plan 6): each
// Derived tenant's write no longer waits for its commit, so each test
// shows that tenant's reader SEEING the write through the read fence —
// in Manual mode nothing applies until a fence drives it, and the
// reader's fence is what drives it here.

// TestPublishMapGeometryHashReadsThroughFence: the freshness join over
// map_geometry_hashes sees a publish that returned before its commit.
func TestPublishMapGeometryHashReadsThroughFence(t *testing.T) {
	ManualWriteback(t)
	s := mustOpenMemory(t)
	if err := s.PublishMapGeometryHash("de_fence", "geo-1"); err != nil {
		t.Fatalf("PublishMapGeometryHash: %v", err)
	}
	var h string
	if err := s.queryRow(`SELECT hash FROM map_geometry_hashes WHERE map = 'de_fence'`).Scan(&h); err != nil {
		t.Fatalf("map_geometry_hashes: %v", err)
	}
	if h != "geo-1" {
		t.Fatalf("published hash = %q, want geo-1", h)
	}
}
