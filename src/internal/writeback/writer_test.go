package writeback

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math/rand"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

// The writer tests run against a temp-file SQLite (never :memory:, which
// has no file a second connection could open) with the DSN the store
// will use: WAL, a busy timeout and `_txlock=immediate` so BEGIN takes
// the write lock up front.

func newTestDB(t *testing.T) (*sql.DB, string) {
	t.Helper()
	dsn := fmt.Sprintf("file:%s?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_txlock=immediate",
		filepath.Join(t.TempDir(), "wb.db"))
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		t.Fatalf("open test db: %v", err)
	}
	// One writer connection, like the store's handle.
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(`CREATE TABLE ops (id INTEGER PRIMARY KEY)`); err != nil {
		t.Fatalf("create ops: %v", err)
	}
	// `other` is the second table a hand-built op can declare and write
	// (the fence tests' non-overlapping declaration must be truthful
	// for the Writes audit, step 2.9).
	if _, err := db.Exec(`CREATE TABLE other (id INTEGER PRIMARY KEY)`); err != nil {
		t.Fatalf("create other: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db, dsn
}

// newReader opens a second handle on the same file: WAL lets it read
// while a batch holds the writer's only connection.
func newReader(t *testing.T, dsn string) *sql.DB {
	t.Helper()
	r, err := sql.Open("sqlite", dsn)
	if err != nil {
		t.Fatalf("open reader: %v", err)
	}
	t.Cleanup(func() { _ = r.Close() })
	return r
}

// payload is the test op's data: plain, copyable values so the mutation
// detector's snapshot works. Fail is the number of attempts that fail
// (tracked in rec, never by mutating the payload), Row inserts a row
// before failing so a broken savepoint would leave it behind, and Sleep
// stretches the apply for the admission tests.
type payload struct {
	ID    uint64
	Fail  int
	Row   bool
	Sleep time.Duration
}

// rec records applies. It is package state because the analyzer requires
// applies to be named functions, which can only reach package-level
// state.
type applyRecorder struct {
	mu       sync.Mutex
	starts   []uint64 // payload IDs in first-attempt start order
	attempts map[uint64]int
	holds    map[uint64]*applyHold
}

type applyHold struct {
	started   chan struct{}
	release   chan struct{}
	startOnce sync.Once
	relOnce   sync.Once
}

func newApplyRecorder() *applyRecorder {
	return &applyRecorder{attempts: map[uint64]int{}, holds: map[uint64]*applyHold{}}
}

var rec = newApplyRecorder()

func (r *applyRecorder) reset() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.starts = nil
	r.attempts = map[uint64]int{}
	r.holds = map[uint64]*applyHold{}
}

// hold registers a gate on op id: the apply signals started and blocks
// until release.
func (r *applyRecorder) hold(id uint64) (started <-chan struct{}, release func()) {
	r.mu.Lock()
	defer r.mu.Unlock()
	h := &applyHold{started: make(chan struct{}), release: make(chan struct{})}
	r.holds[id] = h
	return h.started, func() {
		h.relOnce.Do(func() { close(h.release) })
	}
}

func (r *applyRecorder) enter(id uint64) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.attempts[id]++
	n := r.attempts[id]
	// Every attempt is logged, so a retry shows up in the start order
	// and the batch-end-at-failure rule is observable.
	r.starts = append(r.starts, id)
	return n
}

func (r *applyRecorder) waitHold(id uint64) {
	r.mu.Lock()
	h := r.holds[id]
	r.mu.Unlock()
	if h == nil {
		return
	}
	h.startOnce.Do(func() { close(h.started) })
	<-h.release
}

func (r *applyRecorder) startLog() []uint64 {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]uint64(nil), r.starts...)
}

// applyPayload is the one test apply: it records the start, waits on a
// registered gate, sleeps, inserts the op's row and then fails the first
// Fail attempts. It never mutates the payload.
func applyPayload(tx *sql.Tx, pl payload) error {
	n := rec.enter(pl.ID)
	rec.waitHold(pl.ID)
	if pl.Sleep > 0 {
		time.Sleep(pl.Sleep)
	}
	if pl.Row {
		if _, err := tx.Exec(`INSERT INTO ops(id) VALUES (?)`, pl.ID); err != nil {
			return err
		}
	}
	if n <= pl.Fail {
		return fmt.Errorf("injected failure for op %d (attempt %d)", pl.ID, n)
	}
	return nil
}

// harness wires a writer with recording callbacks and an assertion
// reader.
type harness struct {
	t      *testing.T
	db     *sql.DB
	reader *sql.DB
	w      *Writer

	mu       sync.Mutex
	applied  []uint64
	drops    []uint64
	dropErrs []error
	errored  []uint64
	errErrs  []error
}

func newHarness(t *testing.T, opts Options) *harness {
	t.Helper()
	rec.reset()
	h := &harness{t: t}
	var dsn string
	h.db, dsn = newTestDB(t)
	h.reader = newReader(t, dsn)
	base := opts
	opts.OnApplied = func(op Op, seq uint64, err error) {
		if base.OnApplied != nil {
			base.OnApplied(op, seq, err)
		}
		h.mu.Lock()
		h.applied = append(h.applied, seq)
		h.mu.Unlock()
	}
	opts.OnDrop = func(op Op, seq uint64, err error) {
		if base.OnDrop != nil {
			base.OnDrop(op, seq, err)
		}
		h.mu.Lock()
		h.drops = append(h.drops, seq)
		h.dropErrs = append(h.dropErrs, err)
		h.mu.Unlock()
	}
	opts.OnError = func(op Op, seq uint64, err error) {
		if base.OnError != nil {
			base.OnError(op, seq, err)
		}
		h.mu.Lock()
		h.errored = append(h.errored, seq)
		h.errErrs = append(h.errErrs, err)
		h.mu.Unlock()
	}
	h.w = New(h.db, opts)
	t.Cleanup(func() { _ = h.w.Close() })
	return h
}

func (h *harness) appliedSeqs() []uint64 {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]uint64(nil), h.applied...)
}

func (h *harness) dropCount() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.drops)
}

func (h *harness) errorCount() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.errored)
}

// dropErrors returns the errors OnDrop fired with (locked; only safe to
// read after the writer stopped, but taken under the lock either way).
func (h *harness) dropErrors() []error {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]error(nil), h.dropErrs...)
}

// rows returns the ids present in the ops table, read on the second
// handle so it works while the writer's connection is busy.
func (h *harness) rows() map[uint64]bool {
	h.t.Helper()
	out := map[uint64]bool{}
	rs, err := h.reader.Query(`SELECT id FROM ops`)
	if err != nil {
		h.t.Fatalf("read rows: %v", err)
	}
	defer rs.Close()
	for rs.Next() {
		var id uint64
		if err := rs.Scan(&id); err != nil {
			h.t.Fatalf("scan row: %v", err)
		}
		out[id] = true
	}
	if err := rs.Err(); err != nil {
		h.t.Fatalf("rows: %v", err)
	}
	return out
}

func (h *harness) enqueue(op Op) Ticket {
	h.t.Helper()
	tk, err := h.w.Enqueue(op)
	if err != nil {
		h.t.Fatalf("enqueue: %v", err)
	}
	return tk
}

// derived builds a Derived test op over the ops table.
func derived(id uint64, tenant, key string, pl payload) Op {
	return Derived(tenant, key, []string{"ops"}, pl, applyPayload)
}

// durable builds a Durable test op over the ops table.
func durable(id uint64, tenant, key string, pl payload) Op {
	return Durable("test-op", tenant, key, []string{"ops"}, pl, applyPayload)
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(2 * time.Millisecond)
	}
}

// ---- ordering and coalescing ----

// FIFO order holds across tenants, and every op reaches applied.
func TestFIFOOrderAcrossTenants(t *testing.T) {
	h := newHarness(t, Options{Mode: Deferred})
	var tickets []Ticket
	want := []uint64{}
	for i := uint64(1); i <= 30; i++ {
		tenant := fmt.Sprintf("t%d", i%3)
		tk := h.enqueue(derived(i, tenant, fmt.Sprintf("k%d", i), payload{ID: i, Row: true}))
		tickets = append(tickets, tk)
		want = append(want, i)
	}
	for _, tk := range tickets {
		if err := tk.Wait(); err != nil {
			t.Fatalf("wait: %v", err)
		}
	}
	got := rec.startLog()
	if len(got) != len(want) {
		t.Fatalf("applied %d ops, want %d (%v)", len(got), len(want), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("apply order %v, want %v", got, want)
		}
	}
	if st := h.w.Stats(); st.Applied != 30 || st.Pending != 0 {
		t.Fatalf("stats = %+v, want Applied=30 Pending=0", st)
	}
}

// A superseding op lands at the tail, never ahead of ops queued in
// between: A (key k) is replaced while B (another key) sits between
// them, so the order is B then C.
func TestSupersedeLandsAtTail(t *testing.T) {
	h := newHarness(t, Options{Mode: Manual})
	h.enqueue(derived(1, "t", "k", payload{ID: 1, Row: true}))
	h.enqueue(derived(2, "t", "other", payload{ID: 2, Row: true}))
	c := h.enqueue(derived(3, "t", "k", payload{ID: 3, Row: true}))

	if st := h.w.Stats(); st.Superseded != 1 {
		t.Fatalf("superseded = %d, want 1 (A replaced by C)", st.Superseded)
	}
	if err := h.w.Fence(context.Background(), []string{"ops"}, nil); err != nil {
		t.Fatalf("fence: %v", err)
	}
	got := rec.startLog()
	if len(got) != 2 || got[0] != 2 || got[1] != 3 {
		t.Fatalf("apply order = %v, want [2 3]", got)
	}
	if err := c.Wait(); err != nil {
		t.Fatalf("wait C: %v, want nil (applied)", err)
	}
	st := h.w.Stats()
	if st.Superseded != 1 || st.Applied != 2 {
		t.Fatalf("stats = %+v, want Superseded=1 Applied=2", st)
	}
}

// Superseding applies only to pending Derived ops: a Durable op with the
// same key is never superseded, and neither is an op that has started.
func TestSupersedeOnlyPendingDerived(t *testing.T) {
	t.Run("durable never superseded", func(t *testing.T) {
		h := newHarness(t, Options{Mode: Manual})
		h.enqueue(durable(1, "t", "k", payload{ID: 1, Row: true}))
		h.enqueue(derived(2, "t", "k", payload{ID: 2, Row: true}))
		if st := h.w.Stats(); st.Pending != 2 {
			t.Fatalf("pending = %d, want 2 (Manual mode applies nothing before the fence)", st.Pending)
		}
		if err := h.w.Fence(context.Background(), []string{"ops"}, nil); err != nil {
			t.Fatalf("fence: %v", err)
		}
		rows := h.rows()
		if !rows[1] || !rows[2] {
			t.Fatalf("rows = %v, want both ops applied", rows)
		}
		if st := h.w.Stats(); st.Superseded != 0 {
			t.Fatalf("superseded = %d, want 0", st.Superseded)
		}
	})

	t.Run("running op never superseded", func(t *testing.T) {
		h := newHarness(t, Options{Mode: Deferred})
		started, release := rec.hold(1)
		defer release()
		a := h.enqueue(derived(1, "t", "k", payload{ID: 1, Row: true}))
		<-started
		b := h.enqueue(derived(2, "t", "k", payload{ID: 2, Row: true}))
		// <-started above proves A is inside its apply; what matters
		// here is that B's arrival did not supersede it and B has not
		// applied while A holds the batch.
		if st := h.w.Stats(); st.Superseded != 0 {
			t.Fatalf("superseded = %d, want 0 (a running op is never superseded)", st.Superseded)
		}
		if h.rows()[2] {
			t.Fatal("B applied while A holds the batch")
		}
		release()
		if err := a.Wait(); err != nil {
			t.Fatalf("wait A: %v", err)
		}
		if err := b.Wait(); err != nil {
			t.Fatalf("wait B: %v", err)
		}
		if st := h.w.Stats(); st.Superseded != 0 {
			t.Fatalf("superseded = %d, want 0", st.Superseded)
		}
		rows := h.rows()
		if !rows[1] || !rows[2] {
			t.Fatalf("rows = %v, want both applied", rows)
		}
	})
}

// ---- admission ----

// Admission respects the budget: an op predicted over budget on its own
// runs in a transaction of its own, the count ceiling caps a batch, and
// the occupancy histogram's window reaches through the commit (occupancy
// ≥ apply + commit for a single-op batch).
func TestAdmissionBudgetAndCeiling(t *testing.T) {
	t.Run("over budget runs alone", func(t *testing.T) {
		h := newHarness(t, Options{Mode: Manual})
		// Seed the tenant's moving average with one slow op.
		seed := h.enqueue(derived(1, "slow", "k", payload{ID: 1, Row: true, Sleep: 60 * time.Millisecond}))
		if err := h.w.Fence(context.Background(), []string{"ops"}, nil); err != nil {
			t.Fatalf("fence seed: %v", err)
		}
		if err := seed.Wait(); err != nil {
			t.Fatalf("wait seed: %v", err)
		}
		afterSeed := h.w.Stats()
		if afterSeed.Occupancy.Max() < 60*time.Millisecond {
			t.Fatalf("occupancy max = %v, want ≥ 60ms apply", afterSeed.Occupancy.Max())
		}
		// The occupancy window must include the commit: it starts at
		// BEGIN and ends after COMMIT returned, so it is at least the
		// apply plus the commit call.
		if afterSeed.Occupancy.Max() < 60*time.Millisecond+afterSeed.Commit.Max() {
			t.Fatalf("occupancy max = %v does not cover apply 60ms + commit %v",
				afterSeed.Occupancy.Max(), afterSeed.Commit.Max())
		}
		if len(afterSeed.Occupancy.Counts()) != len(DurationBounds)+1 {
			t.Fatalf("occupancy buckets = %d, want %d", len(afterSeed.Occupancy.Counts()), len(DurationBounds)+1)
		}
		if afterSeed.Occupancy.Sum() < afterSeed.Occupancy.Max() {
			t.Fatalf("occupancy sum %v < max %v", afterSeed.Occupancy.Sum(), afterSeed.Occupancy.Max())
		}

		// Two fast ops from the same tenant are each predicted over the
		// 25 ms budget (their tenant average is ~60 ms), so each runs
		// alone: two more batches for two ops.
		batchesBefore := h.w.Stats().Batches
		x := h.enqueue(derived(2, "slow", "k2", payload{ID: 2, Row: true}))
		y := h.enqueue(derived(3, "slow", "k3", payload{ID: 3, Row: true}))
		if err := h.w.Fence(context.Background(), []string{"ops"}, nil); err != nil {
			t.Fatalf("fence: %v", err)
		}
		if err := x.Wait(); err != nil {
			t.Fatalf("wait x: %v", err)
		}
		if err := y.Wait(); err != nil {
			t.Fatalf("wait y: %v", err)
		}
		after := h.w.Stats()
		if got := after.Batches - batchesBefore; got != 2 {
			t.Fatalf("%d ops took %d batches, want 2 (each alone)", 2, got)
		}
	})

	t.Run("count ceiling caps a batch", func(t *testing.T) {
		h := newHarness(t, Options{Mode: Manual, BatchMaxOps: 4})
		for i := uint64(1); i <= 10; i++ {
			h.enqueue(derived(i, "fast", fmt.Sprintf("k%d", i), payload{ID: i, Row: true}))
		}
		before := h.w.Stats().Batches
		if err := h.w.Fence(context.Background(), []string{"ops"}, nil); err != nil {
			t.Fatalf("fence: %v", err)
		}
		after := h.w.Stats()
		if got := after.Batches - before; got != 3 {
			t.Fatalf("10 ops took %d batches, want 3 (4+4+2)", got)
		}
		if after.Applied != 10 {
			t.Fatalf("applied = %d, want 10", after.Applied)
		}
	})
}

// ---- savepoint failure semantics ----

// A failing op inside a batch rolls back only its own savepoint (its
// row is gone even though it wrote one), the ops before it commit, and
// the ops after it do not start until the failed op's retry has
// resolved. Apply starts stay ordered by seq in every run.
func TestSavepointFailureEndsBatchAtOp(t *testing.T) {
	h := newHarness(t, Options{Mode: Manual})
	// B writes a row, then fails both attempts: its savepoint must roll
	// the row back every time.
	h.enqueue(derived(1, "t", "a", payload{ID: 1, Row: true}))
	h.enqueue(derived(2, "t", "b", payload{ID: 2, Row: true, Fail: 2}))
	h.enqueue(derived(3, "t", "c", payload{ID: 3, Row: true}))
	h.enqueue(derived(4, "t", "d", payload{ID: 4, Row: true}))

	if err := h.w.Fence(context.Background(), []string{"ops"}, nil); err != nil {
		t.Fatalf("fence: %v", err)
	}
	waitFor(t, "the queue to drain", func() bool { return h.w.Stats().Pending == 0 })

	// The apply-start log is non-decreasing by seq: A, B, B (retry), C,
	// D — C never starts before B's retry resolved.
	wantOrder := []uint64{1, 2, 2, 3, 4}
	got := rec.startLog()
	if len(got) != len(wantOrder) {
		t.Fatalf("apply starts = %v, want %v", got, wantOrder)
	}
	for i := range wantOrder {
		if got[i] != wantOrder[i] {
			t.Fatalf("apply starts = %v, want %v", got, wantOrder)
		}
	}
	rows := h.rows()
	if !rows[1] || !rows[3] || !rows[4] {
		t.Fatalf("rows = %v, want the ops before and after the failure applied", rows)
	}
	if rows[2] {
		t.Fatalf("rows = %v: the failed op's row survived its savepoint rollback", rows)
	}
	st := h.w.Stats()
	if st.Dropped != 1 || st.Applied != 3 {
		t.Fatalf("stats = %+v, want Dropped=1 Applied=3", st)
	}
	if h.dropCount() != 1 {
		t.Fatalf("OnDrop calls = %d, want 1", h.dropCount())
	}
}

// A Derived op that fails its retry is dropped and the writer continues.
func TestDerivedRetryFailureDrops(t *testing.T) {
	h := newHarness(t, Options{Mode: Deferred})
	bad := h.enqueue(derived(1, "tenant", "key", payload{ID: 1, Row: true, Fail: 99}))
	good := h.enqueue(derived(2, "tenant", "other", payload{ID: 2, Row: true}))
	if err := bad.Wait(); !errors.Is(err, ErrDropped) {
		t.Fatalf("bad.Wait = %v, want ErrDropped", err)
	}
	if err := good.Wait(); err != nil {
		t.Fatalf("good.Wait = %v, want nil (writer continues)", err)
	}
	if st := h.w.Stats(); st.Dropped != 1 {
		t.Fatalf("dropped = %d, want 1", st.Dropped)
	}
	if h.dropCount() != 1 || h.errorCount() != 0 {
		t.Fatalf("drops = %d errors = %d, want 1/0", h.dropCount(), h.errorCount())
	}
	if _, err := h.w.Enqueue(derived(3, "t", "k", payload{ID: 3, Row: true})); err != nil {
		t.Fatalf("writer stopped accepting work after a drop: %v", err)
	}
}

// A Durable op that fails its retry halts the writer: nothing behind it
// applies, Enqueue returns ErrHalted, fences return ErrHalted, and
// Close reports the halt.
func TestDurableRetryFailureHalts(t *testing.T) {
	h := newHarness(t, Options{Mode: Manual})
	bad := h.enqueue(durable(1, "t", "bad", payload{ID: 1, Row: true, Fail: 99}))
	h.enqueue(derived(2, "t", "behind", payload{ID: 2, Row: true}))

	if err := h.w.Fence(context.Background(), []string{"ops"}, nil); !errors.Is(err, ErrHalted) {
		t.Fatalf("fence = %v, want ErrHalted", err)
	}
	if h.errorCount() != 1 {
		t.Fatalf("OnError calls = %d, want 1", h.errorCount())
	}
	if err := bad.Wait(); !errors.Is(err, ErrHalted) {
		t.Fatalf("bad.Wait = %v, want ErrHalted", err)
	}
	rows := h.rows()
	if rows[1] || rows[2] {
		t.Fatalf("rows = %v, want nothing applied behind the halt", rows)
	}
	if _, err := h.w.Enqueue(derived(3, "t", "k", payload{ID: 3})); !errors.Is(err, ErrHalted) {
		t.Fatalf("enqueue after halt = %v, want ErrHalted", err)
	}
	// A fence on a table with no pending op still returns: reads of
	// other tables keep working (plan 4.2).
	if err := h.w.Fence(context.Background(), []string{"nothing-pending"}, nil); err != nil {
		t.Fatalf("fence on unrelated table = %v, want nil", err)
	}
	// FenceOps on the halted op reports the halt.
	if err := h.w.FenceOps(context.Background(), "t", []string{"bad"}); !errors.Is(err, ErrHalted) {
		t.Fatalf("fenceops = %v, want ErrHalted", err)
	}
	if err := h.w.Close(); err == nil {
		t.Fatal("Close = nil on a halted writer, want the halt error")
	}
}

// FenceOps reports ErrDropped for one of its own dropped ops — the
// chaining producer's signal (plan 4.4).
func TestFenceOpsReportsDropped(t *testing.T) {
	h := newHarness(t, Options{Mode: Manual})
	h.enqueue(derived(1, "chain", "unit", payload{ID: 1, Row: true, Fail: 99}))
	err := h.w.FenceOps(context.Background(), "chain", []string{"unit"})
	if !errors.Is(err, ErrDropped) {
		t.Fatalf("fenceops = %v, want ErrDropped", err)
	}
	if h.w.Stats().Dropped != 1 {
		t.Fatalf("dropped = %d, want 1", h.w.Stats().Dropped)
	}
	// A key that was never enqueued fences nothing.
	if err := h.w.FenceOps(context.Background(), "chain", []string{"absent"}); err != nil {
		t.Fatalf("fenceops absent = %v, want nil", err)
	}
}

// ---- payload rules ----

// In test builds a payload mutated after enqueue fails the test, naming
// the tenant and key (plan 4.4's mutation detector).
func TestPayloadMutationDetected(t *testing.T) {
	orig := mutationFailure
	var reported []string
	mutationFailure = func(tenant, key string) {
		reported = append(reported, tenant+"/"+key)
	}
	t.Cleanup(func() { mutationFailure = orig })

	h := newHarness(t, Options{Mode: Manual})
	pl := payload{ID: 1, Row: true}
	// The slice's backing array is shared with the writer's payload by
	// value semantics — mutating it after enqueue is exactly the bug the
	// detector exists for.
	withSlice := struct {
		payload
		Rows []int
	}{payload: pl, Rows: []int{1, 2, 3}}
	op := Derived("mutate-me", "unit", []string{"ops"}, withSlice, applySlicePayload)
	h.enqueue(op)
	withSlice.Rows[0] = 99

	if err := h.w.Fence(context.Background(), []string{"ops"}, nil); err != nil {
		t.Fatalf("fence: %v", err)
	}
	if len(reported) != 1 || reported[0] != "mutate-me/unit" {
		t.Fatalf("mutation reports = %v, want [mutate-me/unit]", reported)
	}
}

// applySlicePayload applies the slice-carrying payload of the mutation
// test (a named function, like every test apply).
func applySlicePayload(tx *sql.Tx, pl struct {
	payload
	Rows []int
}) error {
	return applyPayload(tx, pl.payload)
}

// ---- sealing, Close and Manual mode ----

// Seal refuses later enqueues with ErrClosing; Close discards Derived
// ops, drains Durable ones and stops accepting work.
func TestSealAndClose(t *testing.T) {
	h := newHarness(t, Options{Mode: Manual})
	d1 := h.enqueue(derived(1, "t", "d1", payload{ID: 1, Row: true}))
	u1 := h.enqueue(durable(2, "t", "u1", payload{ID: 2, Row: true}))
	d2 := h.enqueue(derived(3, "t", "d2", payload{ID: 3, Row: true}))

	if err := h.w.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	// Derived discarded (dropped, but not as a failure: no OnDrop), the
	// Durable op drained through the normal loop.
	if err := d1.Wait(); !errors.Is(err, ErrDropped) {
		t.Fatalf("d1.Wait = %v, want ErrDropped (discarded at Close)", err)
	}
	if err := d2.Wait(); !errors.Is(err, ErrDropped) {
		t.Fatalf("d2.Wait = %v, want ErrDropped (discarded at Close)", err)
	}
	if err := u1.Wait(); err != nil {
		t.Fatalf("u1.Wait = %v, want nil (drained at Close)", err)
	}
	if h.dropCount() != 0 {
		t.Fatalf("OnDrop calls = %d, want 0 for discarded-at-close ops", h.dropCount())
	}
	rows := h.rows()
	if rows[1] || rows[3] || !rows[2] {
		t.Fatalf("rows = %v, want only the durable op applied", rows)
	}
	if _, err := h.w.Enqueue(derived(9, "t", "k", payload{ID: 9})); !errors.Is(err, ErrClosing) {
		t.Fatalf("enqueue after close = %v, want ErrClosing", err)
	}
	if st := h.w.Stats(); st.RejectedClosing != 1 {
		t.Fatalf("RejectedClosing = %d, want 1", st.RejectedClosing)
	}
}

func TestTrySeal(t *testing.T) {
	h := newHarness(t, Options{Mode: Deferred})
	if !h.w.TrySeal() {
		t.Fatal("TrySeal = false with no admission in flight")
	}
	if _, err := h.w.Enqueue(derived(1, "t", "k", payload{ID: 1})); !errors.Is(err, ErrClosing) {
		t.Fatalf("enqueue after TrySeal = %v, want ErrClosing", err)
	}
	// Seal is idempotent.
	h.w.Seal()
	if st := h.w.Stats(); st.RejectedClosing != 1 {
		t.Fatalf("RejectedClosing = %d, want 1", st.RejectedClosing)
	}
}

// Manual mode applies nothing until a fence asks.
func TestManualModeAppliesNothingUntilFence(t *testing.T) {
	h := newHarness(t, Options{Mode: Manual})
	h.enqueue(derived(1, "t", "a", payload{ID: 1, Row: true}))
	h.enqueue(derived(2, "t", "b", payload{ID: 2, Row: true}))
	time.Sleep(100 * time.Millisecond)
	if got := rec.startLog(); len(got) != 0 {
		t.Fatalf("applies started before any fence: %v", got)
	}
	if st := h.w.Stats(); st.Applied != 0 {
		t.Fatalf("applied = %d before any fence, want 0", st.Applied)
	}
	if rows := h.rows(); len(rows) != 0 {
		t.Fatalf("rows = %v before any fence, want none", rows)
	}
	if err := h.w.Fence(context.Background(), []string{"ops"}, nil); err != nil {
		t.Fatalf("fence: %v", err)
	}
	if rows := h.rows(); !rows[1] || !rows[2] {
		t.Fatalf("rows = %v after the fence, want both applied", rows)
	}
}

// ---- the randomized terminal-state property ----

// Random enqueues, supersedes, failures, seals and a Close at the end:
// every op ends in exactly one state, the counters balance, and applied
// seqs are strictly increasing (plan 4.8).
func TestTerminalStateAccounting(t *testing.T) {
	for seed := int64(0); seed < 25; seed++ {
		t.Run(fmt.Sprintf("seed%d", seed), func(t *testing.T) {
			runRandomScenario(t, seed)
		})
	}
}

func runRandomScenario(t *testing.T, seed int64) {
	rng := rand.New(rand.NewSource(seed)) //nolint:gosec // deterministic test data
	h := newHarness(t, Options{Mode: Deferred})

	var (
		tickets  []Ticket
		rejected int
		total    = 100
	)
	for i := 0; i < total; i++ {
		class := ClassDerived
		if rng.Float64() < 0.3 {
			class = ClassDurable
		}
		id := uint64(i + 1)
		fail := 0
		switch r := rng.Float64(); {
		case r < 0.15:
			fail = 1
		case r < 0.25:
			fail = 2 // a durable with fail=2 halts; a derived drops
		}
		pl := payload{ID: id, Row: rng.Float64() < 0.5}
		pl.Fail = fail
		tenant := fmt.Sprintf("t%d", rng.Intn(3))
		key := fmt.Sprintf("k%d", rng.Intn(6)) // shared keys make supersedes happen
		var op Op
		if class == ClassDerived {
			op = derived(id, tenant, key, pl)
		} else {
			op = durable(id, tenant, key, pl)
		}
		tk, err := h.w.Enqueue(op)
		if err != nil {
			if !errors.Is(err, ErrClosing) && !errors.Is(err, ErrHalted) {
				t.Fatalf("enqueue %d: %v", id, err)
			}
			rejected++
			continue
		}
		tickets = append(tickets, tk)
		if rng.Float64() < 0.3 {
			if err := tk.Wait(); err != nil && !errors.Is(err, ErrDropped) && !errors.Is(err, ErrHalted) {
				t.Fatalf("wait %d: %v", id, err)
			}
		}
		if rng.Float64() < 0.02 {
			h.w.Seal() // later enqueues are rejected
		}
	}

	closeErr := h.w.Close()

	// Every acknowledged op resolves to exactly one outcome; a rejected
	// enqueue never got a seq. Close has resolved everything, so each
	// Wait returns at once: nil for applied (and for a superseded ticket
	// whose replacement applied), ErrDropped, ErrHalted — anything else
	// means the op never reached a terminal state.
	var nilOut, droppedOut, haltedOut int
	for i, tk := range tickets {
		err := tk.Wait()
		switch {
		case err == nil:
			nilOut++
		case errors.Is(err, ErrDropped):
			droppedOut++
		case errors.Is(err, ErrHalted):
			haltedOut++
		default:
			t.Fatalf("op #%d (ticket seq %d) resolved with %v, want a terminal outcome", i, tk.Seq(), err)
		}
	}
	if len(tickets)+rejected != total {
		t.Fatalf("acknowledged %d + rejected %d != enqueued %d", len(tickets), rejected, total)
	}

	// Applied seqs are strictly increasing — the writer never applies an
	// op after a later one.
	applied := h.appliedSeqs()
	for i := 1; i < len(applied); i++ {
		if applied[i] <= applied[i-1] {
			t.Fatalf("applied seqs not increasing at %d: %v", i, applied)
		}
	}
	st := h.w.Stats()
	if int64(len(applied)) != st.Applied {
		t.Fatalf("OnApplied fired %d times, Stats.Applied = %d", len(applied), st.Applied)
	}
	// Every applied op's ticket resolves nil, and so does every
	// superseded ticket whose replacement applied (the wait follows the
	// chain), so the nil outcomes sit exactly between those two bounds.
	if int64(nilOut) < st.Applied || int64(nilOut) > st.Applied+st.Superseded {
		t.Fatalf("%d nil outcomes, want between %d (applied) and %d (applied+superseded)",
			nilOut, st.Applied, st.Applied+st.Superseded)
	}
	// Every dropped op's own ticket reports ErrDropped; a superseded
	// ticket whose replacement dropped reports it too, so ticket drops
	// are at least the stat.
	if int64(droppedOut) < st.Dropped {
		t.Fatalf("%d dropped outcomes, Stats.Dropped = %d", droppedOut, st.Dropped)
	}
	// OnDrop fires only for failure drops, which always carry the apply
	// error; ops discarded at Close are dropped without it.
	for _, err := range h.dropErrors() {
		if err == nil {
			t.Fatal("OnDrop fired with a nil error")
		}
	}
	if int64(h.dropCount()) > st.Dropped {
		t.Fatalf("OnDrop fired %d times for %d dropped ops", h.dropCount(), st.Dropped)
	}

	if closeErr == nil {
		if haltedOut != 0 {
			t.Fatalf("Close succeeded but %d ops are halted", haltedOut)
		}
		if st.Pending != 0 {
			t.Fatalf("Pending = %d after a clean Close, want 0", st.Pending)
		}
		if nilOut+droppedOut != len(tickets) {
			t.Fatalf("%d nil + %d dropped outcomes do not account for %d acknowledged ops",
				nilOut, droppedOut, len(tickets))
		}
	} else {
		if haltedOut == 0 {
			t.Fatalf("Close failed (%v) but no op is halted", closeErr)
		}
		if _, err := h.w.Enqueue(derived(9999, "t", "k", payload{ID: 9999})); !errors.Is(err, ErrHalted) {
			t.Fatalf("enqueue after halt = %v, want ErrHalted", err)
		}
	}
	_ = fmt.Sprintf("%s %s", StateApplied, ClassDerived) // String methods stay exercised
}
