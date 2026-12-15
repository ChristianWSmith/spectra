package store

import (
	"database/sql"
	"path/filepath"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/writeback"
)

// A fenced read waits for the pending op that writes its table — and in
// Manual mode the fence itself is what applies it — while a read of an
// unrelated table runs at once with the op still queued.
func TestFencedReadAppliesPendingOpFirst(t *testing.T) {
	ManualWriteback(t)
	st, err := Open(filepath.Join(t.TempDir(), "fence.db"))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if _, err := st.db.Exec(`CREATE TABLE fence_probe (id INTEGER PRIMARY KEY, v TEXT)`); err != nil {
		t.Fatalf("create probe: %v", err)
	}

	applied := make(chan struct{}, 1)
	if _, err := st.enqueue(writeback.Op{
		Tenant: "fence-test",
		Class:  writeback.ClassDerived,
		Writes: []string{"fence_probe"},
		Apply: func(tx *sql.Tx, _ any) error {
			if _, err := tx.Exec(`INSERT INTO fence_probe(v) VALUES ('applied')`); err != nil {
				return err
			}
			applied <- struct{}{}
			return nil
		},
	}); err != nil {
		t.Fatalf("enqueue: %v", err)
	}

	// A read of an unrelated table does not overlap the pending op:
	// Manual mode keeps it queued (the fence only waits on its tables).
	var matches int
	if err := st.queryRow(`SELECT COUNT(*) FROM matches`).Scan(&matches); err != nil {
		t.Fatalf("unrelated read: %v", err)
	}
	if n := st.w.Stats().Pending; n != 1 {
		t.Fatalf("pending = %d after an unrelated read, want 1", n)
	}
	select {
	case <-applied:
		t.Fatal("the unrelated read applied the pending op")
	default:
	}

	// The overlapping read fences on fence_probe: the fence applies the
	// op (Manual mode drives the queue) and the read sees its row.
	rows, err := st.query(`SELECT v FROM fence_probe`)
	if err != nil {
		t.Fatalf("fenced read: %v", err)
	}
	defer rows.Close()
	if !rows.Next() {
		t.Fatalf("fenced read returned no rows (err %v): the pending op never applied", rows.Err())
	}
	var v string
	if err := rows.Scan(&v); err != nil {
		t.Fatalf("scan: %v", err)
	}
	if v != "applied" {
		t.Fatalf("v = %q, want %q", v, "applied")
	}
	if n := st.w.Stats().Pending; n != 0 {
		t.Fatalf("pending = %d after the fenced read, want 0", n)
	}
}

// The console and metric paths fence on their own handles: runRO's
// fence applies a pending op before the statement reads it, exactly
// like the pool helpers.
func TestRunReadOnlyFencesBeforeReading(t *testing.T) {
	ManualWriteback(t)
	st, err := Open(filepath.Join(t.TempDir(), "rofence.db"))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if _, err := st.db.Exec(`CREATE TABLE fence_probe (id INTEGER PRIMARY KEY, v TEXT)`); err != nil {
		t.Fatalf("create probe: %v", err)
	}
	if _, err := st.enqueue(writeback.Op{
		Tenant: "fence-test",
		Class:  writeback.ClassDerived,
		Writes: []string{"fence_probe"},
		Apply: func(tx *sql.Tx, _ any) error {
			_, err := tx.Exec(`INSERT INTO fence_probe(v) VALUES ('console')`)
			return err
		},
	}); err != nil {
		t.Fatalf("enqueue: %v", err)
	}
	res, err := st.RunReadOnly(`SELECT v FROM fence_probe`, nil, 0, 0)
	if err != nil {
		t.Fatalf("runReadOnly: %v", err)
	}
	if len(res.Rows) != 1 || res.Rows[0][0] != "console" {
		t.Fatalf("rows = %v, want the pending op's row", res.Rows)
	}
}
