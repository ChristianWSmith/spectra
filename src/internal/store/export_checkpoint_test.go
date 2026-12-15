package store

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/writeback"
)

// CheckpointForExport settles every acknowledged write into the database
// file before the export streams it. In Manual mode the store's write is
// still queued when the call starts: the call's fence on every table
// applies it, and the checkpoint — run as the writer's outside-
// transaction op — truncates the WAL, so the streamed file alone carries
// every commit (a checkpoint attempted inside the batch transaction
// would leave the WAL holding those frames and fail this).
func TestCheckpointForExportSettlesPendingWrites(t *testing.T) {
	ManualWriteback(t)
	path := filepath.Join(t.TempDir(), "export.db")
	st, err := Open(path)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if _, err := st.db.Exec(`CREATE TABLE export_probe (id INTEGER PRIMARY KEY, v TEXT)`); err != nil {
		t.Fatalf("create probe: %v", err)
	}

	applied := make(chan struct{})
	if _, err := st.enqueue(writeback.Op{
		Tenant: "export-test",
		Class:  writeback.ClassDerived,
		Writes: []string{"export_probe"},
		Apply: func(tx *sql.Tx, _ any) error {
			if _, err := tx.Exec(`INSERT INTO export_probe(v) VALUES ('settled')`); err != nil {
				return err
			}
			close(applied)
			return nil
		},
	}); err != nil {
		t.Fatalf("enqueue: %v", err)
	}
	if n := st.w.Stats().Pending; n != 1 {
		t.Fatalf("pending = %d before the export, want 1", n)
	}

	if err := st.CheckpointForExport(context.Background()); err != nil {
		t.Fatalf("checkpoint: %v", err)
	}
	select {
	case <-applied:
	default:
		t.Fatal("the export returned with the write still pending")
	}
	if n := st.w.Stats().Pending; n != 0 {
		t.Fatalf("pending = %d after the export, want 0", n)
	}

	// The WAL is zero-length: the streamed file alone carries every
	// commit. (An absent WAL is the same guarantee — its frames are in
	// the database file — so only a non-empty one fails.)
	info, err := os.Stat(path + "-wal")
	if err == nil && info.Size() != 0 {
		t.Fatalf("wal size = %d after the checkpoint, want 0", info.Size())
	}
	if err != nil && !os.IsNotExist(err) {
		t.Fatalf("stat wal: %v", err)
	}
}
