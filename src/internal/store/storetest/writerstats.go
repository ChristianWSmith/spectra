package storetest

import (
	"github.com/ChristianWSmith/spectra/internal/store"
	"github.com/ChristianWSmith/spectra/internal/writeback"
)

// WriterStats is the ordered writer's counters — applied, pending,
// discarded and RejectedClosing (the admissions the seal refused) — for
// a store another package's test opened. The quit test reads it to pin
// the shutdown boundary: a quit under load refused no admission and
// left nothing queued (internal/store/drain.go holds the method; this
// package is where other packages' tests reach store internals from).
func WriterStats(st *store.Store) writeback.Stats { return st.WriterStats() }
