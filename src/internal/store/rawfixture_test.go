package store

import (
	"context"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/writeback"
)

// settlePendingOps waits for every pending op before a fixture touches
// the raw write handle. The import-fact writes (CreateMatchRow,
// SaveExtracted, SetPositionMeta, ApplyExtraction) are ackOnly
// admissions now (plan 7 Phase 7): they return at their journal record's
// fsync, so a fixture that reads back or writes around them through
// `s.db` bypasses the fence and races the writer — a direct INSERT then
// hits the foreign key against a row that has not been applied yet, and
// a raw read comes back empty. Production paths never wait; only a test
// that bypasses the fenced helpers asks for the settle.
func settlePendingOps(t *testing.T, s *Store) {
	t.Helper()
	if err := s.Fence(context.Background(), writeback.AllTables); err != nil {
		t.Fatalf("fence pending ops: %v", err)
	}
}
