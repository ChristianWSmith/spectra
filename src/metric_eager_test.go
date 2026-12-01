package main

import (
	"testing"

	"github.com/ChristianWSmith/spectra/internal/metrics/eagertest"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// eagerCompute computes every stale unit of every enabled metric, dependencies
// first, through the sweep-era reference (eagertest.All). Tests that need
// every stored value present before they assert call it; production never
// does (values are computed by the read gate when a read asks for them).
func eagerCompute(t *testing.T, st *store.Store) {
	t.Helper()
	if err := eagertest.All(t.Context(), st); err != nil {
		t.Fatalf("eagertest.All: %v", err)
	}
}
