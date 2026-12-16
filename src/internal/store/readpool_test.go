package store

import (
	"context"
	"testing"
	"time"

	"github.com/ChristianWSmith/spectra/internal/writeback"
)

// TestReadPoolServesDuringWrite pins why the read pool exists: the write
// handle is capped at ONE connection (single-writer design), so a write
// transaction held open on it blocks every non-transactional read that
// still ran there. The reads the frontend leans on must come back anyway,
// promptly, on the pool's own connections — WAL readers neither queue
// behind the writer nor block it.
//
// Each read runs in a goroutine so a regression reports a slow read
// instead of hanging the suite on the held transaction.
func TestReadPoolServesDuringWrite(t *testing.T) {
	s, _ := openFileStore(t)
	id, err := s.CreateMatchRow("readpool.dem", "deadbeef", 42)
	if err != nil {
		t.Fatalf("CreateMatchRow: %v", err)
	}
	// CreateMatchRow is ack-only: settle it (Manual mode) so the reads'
	// fences below have no pending op to wait on — the point of the
	// test is that reads never queue behind the held transaction, not
	// that they wait for a seed the held transaction blocks.
	if err := s.Fence(context.Background(), writeback.AllTables); err != nil {
		t.Fatalf("settle the seed: %v", err)
	}

	tx, err := s.db.Begin()
	if err != nil {
		t.Fatalf("begin the write transaction: %v", err)
	}
	defer func() { _ = tx.Rollback() }()
	// A real write, left uncommitted: the handle is busy for as long as
	// this transaction lives.
	if _, err := tx.Exec(`UPDATE matches SET size = size WHERE id = ?`, id); err != nil {
		t.Fatalf("write in the held transaction: %v", err)
	}

	serve := func(name string, fn func() error) {
		t.Helper()
		done := make(chan error, 1)
		go func() { done <- fn() }()
		select {
		case err := <-done:
			if err != nil {
				t.Errorf("%s: %v", name, err)
			}
		case <-time.After(100 * time.Millisecond):
			t.Errorf("%s: still blocked after 100 ms with a write transaction held open", name)
		}
	}

	serve("GetMatch", func() error {
		m, err := s.GetMatch(id)
		if err != nil {
			return err
		}
		if m == nil || m.ID != id {
			t.Errorf("GetMatch: got %+v, want match %d", m, id)
		}
		return nil
	})
	serve("ListMatches", func() error {
		listed, err := s.ListMatches("", "", false)
		if err != nil {
			return err
		}
		if len(listed) == 0 {
			t.Error("ListMatches: the seeded match is missing")
		}
		return nil
	})
	serve("GetMetricValuesForMatch", func() error {
		// No read gate installed: the value read runs as stored.
		_, err := s.GetMetricValuesForMatch(id, nil)
		return err
	})
}
