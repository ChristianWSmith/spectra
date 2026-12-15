package store

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/writeback"
)

// The store's shutdown drain: pending Derived writes are discarded
// (safe to lose), pending Durable writes are applied, and a Durable
// apply that keeps failing halts the writer — the drain then returns
// that first failure, the one that stopped it, and nothing behind it
// applies.

// The two failing applies of the halt test: distinct sentinels so the
// drain's error can be checked to carry the FIRST failure only.
var (
	errDrainFirstFailure  = errors.New("first durable apply failed")
	errDrainSecondFailure = errors.New("second durable apply failed")
)

// drainTestKind is this file's Durable record kind. Every Durable op
// carries a registered Record.Kind (a journal record must name the
// decoder that rebuilds it), and these ops are built by hand to drive
// the writer's drain directly rather than through a store create, so
// they register their own kind here instead of taking one from
// kinds.go. The decoder only has to return a Durable op — this kind is
// never written to a journal and never replayed.
const drainTestKind = "store-test.drain"

func drainTestDecode(payload []byte) (writeback.Op, error) {
	return writeback.Op{Class: writeback.ClassDurable}, nil
}

func init() { writeback.RegisterKind(drainTestKind, 1, drainTestDecode) }

func TestDrainDiscardsPendingDerivedAndAppliesDurable(t *testing.T) {
	ManualWriteback(t)
	st, err := Open(filepath.Join(t.TempDir(), "drain.db"))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if _, err := st.db.Exec(`CREATE TABLE drain_probe (kind TEXT PRIMARY KEY)`); err != nil {
		t.Fatalf("create probe: %v", err)
	}

	// A pending Derived write: queued, never waited on, so Manual mode
	// holds it for the drain to find.
	if _, err := st.enqueue(writeback.Op{
		Tenant: "drain-test",
		Class:  writeback.ClassDerived,
		Writes: []string{"drain_probe"},
		Apply: func(tx *sql.Tx, _ any) error {
			_, err := tx.Exec(`INSERT INTO drain_probe(kind) VALUES ('derived')`)
			return err
		},
	}); err != nil {
		t.Fatalf("enqueue derived: %v", err)
	}
	if n := st.DurablePending(); n != 0 {
		t.Fatalf("DurablePending = %d with only a Derived write pending, want 0", n)
	}

	// A pending Durable write: acknowledged, not yet applied — the
	// count the quit fast path decides on.
	if _, err := st.enqueue(writeback.Op{
		Tenant: "drain-test",
		Key:    "durable-1",
		Class:  writeback.ClassDurable,
		Record: &writeback.Record{Kind: drainTestKind, Key: "durable-1"},
		Writes: []string{"drain_probe"},
		Apply: func(tx *sql.Tx, _ any) error {
			_, err := tx.Exec(`INSERT INTO drain_probe(kind) VALUES ('durable')`)
			return err
		},
	}); err != nil {
		t.Fatalf("enqueue durable: %v", err)
	}
	if n := st.DurablePending(); n != 1 {
		t.Fatalf("DurablePending = %d with one Durable write pending, want 1", n)
	}

	// Seal is exposed for the quit gate: later writes are refused, the
	// two already acknowledged stay drainable.
	st.Seal()
	if _, err := st.enqueue(writeback.Op{
		Tenant: "drain-test",
		Class:  writeback.ClassDerived,
		Apply:  func(tx *sql.Tx, _ any) error { return nil },
	}); !errors.Is(err, writeback.ErrClosing) {
		t.Fatalf("enqueue after Seal error = %v, want ErrClosing", err)
	}

	if err := st.Drain(context.Background()); err != nil {
		t.Fatalf("drain: %v", err)
	}
	if n := st.DurablePending(); n != 0 {
		t.Fatalf("DurablePending = %d after the drain, want 0", n)
	}

	var derived, durable int
	if err := st.queryRow(`SELECT COUNT(*) FROM drain_probe WHERE kind = 'derived'`).Scan(&derived); err != nil {
		t.Fatalf("count derived: %v", err)
	}
	if err := st.queryRow(`SELECT COUNT(*) FROM drain_probe WHERE kind = 'durable'`).Scan(&durable); err != nil {
		t.Fatalf("count durable: %v", err)
	}
	if derived != 0 {
		t.Fatalf("the pending Derived write applied (%d rows), want it discarded", derived)
	}
	if durable != 1 {
		t.Fatalf("the pending Durable write did not apply (%d rows), want 1", durable)
	}
	if !st.TrySeal() {
		t.Fatal("TrySeal = false on an already-sealed writer, want true")
	}
}

func TestDrainReturnsTheFirstHaltFailure(t *testing.T) {
	ManualWriteback(t)
	st, err := Open(filepath.Join(t.TempDir(), "drain-halt.db"))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	enqueueFailing := func(tenant, key string, fail error) {
		t.Helper()
		if _, err := st.enqueue(writeback.Op{
			Tenant: tenant,
			Key:    key,
			Class:  writeback.ClassDurable,
			Record: &writeback.Record{Kind: drainTestKind, Key: key},
			Apply:  func(tx *sql.Tx, _ any) error { return fail },
		}); err != nil {
			t.Fatalf("enqueue %s: %v", tenant, err)
		}
	}
	enqueueFailing("halt-first", "a", errDrainFirstFailure)
	enqueueFailing("halt-second", "b", errDrainSecondFailure)

	err = st.Drain(context.Background())
	if err == nil {
		t.Fatal("drain = nil with failing Durable writes, want the halt error")
	}
	if !errors.Is(err, errDrainFirstFailure) {
		t.Fatalf("drain error %q does not carry the first apply failure", err)
	}
	if errors.Is(err, errDrainSecondFailure) {
		t.Fatalf("drain error %q carries a failure behind the first: only the first halts the writer", err)
	}
	if !strings.Contains(err.Error(), "halt-first") {
		t.Fatalf("drain error %q does not name the first op", err)
	}
	if strings.Contains(err.Error(), "halt-second") {
		t.Fatalf("drain error %q names an op that never ran", err)
	}
}

// blockingMarshal is a Durable payload whose JSON encoding blocks until
// released: Enqueue encodes the payload inside the admission critical
// section, so an admission carrying one stays in flight — the admission
// read lock held — for as long as the marshal runs. That is the window
// the quit fast path's TrySeal must fail in instead of waiting.
type blockingMarshal struct {
	entered chan struct{}
	release chan struct{}
}

func (b blockingMarshal) MarshalJSON() ([]byte, error) {
	close(b.entered)
	<-b.release
	return []byte(`{}`), nil
}

// An admission in flight when the fast path runs makes TrySeal fail
// rather than wait for it; the slow path then seals (waiting for that
// admission), drains it — the op it admitted is applied — and refuses
// every write behind the seal.
func TestTrySealFailsWhileAnAdmissionIsInFlight(t *testing.T) {
	ManualWriteback(t)
	st, err := Open(filepath.Join(t.TempDir(), "seal-admission.db"))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if _, err := st.db.Exec(`CREATE TABLE drain_probe (kind TEXT PRIMARY KEY)`); err != nil {
		t.Fatalf("create probe: %v", err)
	}

	entered := make(chan struct{})
	release := make(chan struct{})
	admitted := make(chan error, 1)
	go func() {
		_, err := st.enqueue(writeback.Op{
			Tenant:  "seal-admission",
			Key:     "blocked",
			Class:   writeback.ClassDurable,
			Record:  &writeback.Record{Kind: drainTestKind, Key: "blocked"},
			Writes:  []string{"drain_probe"},
			Payload: blockingMarshal{entered: entered, release: release},
			Apply: func(tx *sql.Tx, _ any) error {
				_, err := tx.Exec(`INSERT INTO drain_probe(kind) VALUES ('admitted')`)
				return err
			},
		})
		admitted <- err
	}()
	<-entered // the admission holds the read lock inside Enqueue

	if st.TrySeal() {
		t.Fatal("TrySeal = true while an admission was in flight, want false")
	}

	close(release)
	if err := <-admitted; err != nil {
		t.Fatalf("the in-flight admission was refused: %v", err)
	}
	// The slow path: Drain seals (nothing in flight now), applies the
	// op admitted before the seal, and refuses everything after it.
	if err := st.Drain(context.Background()); err != nil {
		t.Fatalf("drain: %v", err)
	}
	var n int
	if err := st.queryRow(`SELECT COUNT(*) FROM drain_probe`).Scan(&n); err != nil {
		t.Fatalf("count: %v", err)
	}
	if n != 1 {
		t.Fatalf("rows = %d, want 1 — the admitted op was not drained", n)
	}
	if _, err := st.enqueue(writeback.Op{
		Tenant: "seal-admission",
		Class:  writeback.ClassDerived,
		Apply:  func(tx *sql.Tx, _ any) error { return nil },
	}); !errors.Is(err, writeback.ErrClosing) {
		t.Fatalf("enqueue after the drain error = %v, want ErrClosing", err)
	}
}
