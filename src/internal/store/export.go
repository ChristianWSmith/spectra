package store

import (
	"context"
	"database/sql"

	"github.com/ChristianWSmith/spectra/internal/writeback"
)

// The library-database export checkpoint (write-back plan §4.0's last
// bullet, step 2.12): the download handler no longer opens its own
// SQLite connection to checkpoint — the store prepares the file itself,
// on its own ordered writer, and the handler streams the file after
// CheckpointForExport returns.

// exportTenant is the writeback tenant of the export's checkpoint op.
const exportTenant = "export"

// exportCheckpointKey is the checkpoint op's coalescing key: exports
// racing each other collapse into the one checkpoint all of them need.
const exportCheckpointKey = "wal-checkpoint"

// CheckpointForExport prepares the library database file for streaming:
//
//  1. it fences on every table, so every op acknowledged before the call
//     has committed (plan 4.3: the export is a read of the file, and
//     reads fence),
//  2. it enqueues PRAGMA wal_checkpoint(TRUNCATE) as an outside-
//     transaction op — the checkpoint is not meaningful inside the
//     writer's batch transaction, so writer.go runs it outside one, on
//     the writer goroutine in queue position (fence-then-run), and
//  3. it waits for that op (FenceOps: the op plus everything queued
//     ahead of it).
//
// When it returns nil, every acknowledged write is in the database file
// itself with the WAL truncated, and the caller may stream the file.
// The op is Derived — a checkpoint is recomputed by the next one — and
// a checkpoint that fails (a reader holding the WAL) surfaces as an
// error the handler keeps its historical best-effort behavior on: log
// and stream anyway.
func (s *Store) CheckpointForExport(ctx context.Context) error {
	if s.w == nil {
		// Open is still running: no writer, hence no pending op to
		// fence and nothing of this process's to checkpoint (the same
		// edge Store.Fence takes). An export cannot arrive this early —
		// the HTTP server starts after Open — so this is a guard, not a
		// path.
		return nil
	}
	// 1. Everything acknowledged so far has committed when this returns.
	if err := s.Fence(ctx, writeback.AllTables); err != nil {
		return err
	}
	// 2. The checkpoint as an op. Writes is empty on purpose: the
	// checkpoint changes no table, so no read needs to fence on it —
	// this call waits for it by key instead.
	if _, err := s.enqueue(writeback.Op{
		Tenant:    exportTenant,
		Key:       exportCheckpointKey,
		Class:     writeback.ClassDerived,
		OutsideTx: true,
		ApplyDB:   applyExportCheckpoint,
	}); err != nil {
		return err
	}
	// 3. Wait for our checkpoint (and anything enqueued between the
	// fence above and this call, which the writer runs ahead of it
	// anyway).
	return s.w.FenceOps(ctx, exportTenant, []string{exportCheckpointKey})
}

// applyExportCheckpoint runs the export's checkpoint with the writer's
// own handle, outside any transaction — PRAGMA wal_checkpoint(TRUNCATE)
// is not meaningful inside one (writer.go runOutsideTx). It writes no
// tables; on success the WAL's frames are in the main database file and
// the WAL itself is zero-length.
func applyExportCheckpoint(db *sql.DB, _ any) error {
	_, err := db.Exec(`PRAGMA wal_checkpoint(TRUNCATE)`)
	return err
}
