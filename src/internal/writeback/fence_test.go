package writeback

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

// The fence tests (plan 4.3, 4.8; step 2.4). Manual mode drives them:
// nothing applies until a fence asks, so every interleaving is pinned by
// the test rather than by timing.

// A fence on tables no pending op writes returns at once, without
// applying anything.
func TestFenceUnrelatedTablesReturnsAtOnce(t *testing.T) {
	h := newHarness(t, Options{Mode: Manual})
	h.enqueue(derived(1, "t", "a", payload{ID: 1, Row: true}))
	if err := h.w.Fence(context.Background(), []string{"other-table"}, nil); err != nil {
		t.Fatalf("fence on unrelated tables = %v, want nil", err)
	}
	if got := rec.startLog(); len(got) != 0 {
		t.Fatalf("unrelated fence applied ops: %v", got)
	}
	// The overlapping fence applies them.
	if err := h.w.Fence(context.Background(), []string{"ops"}, nil); err != nil {
		t.Fatalf("fence on ops = %v, want nil", err)
	}
	if rows := h.rows(); !rows[1] {
		t.Fatalf("rows = %v, want op 1 applied", rows)
	}
}

// A fence waits for the op it overlaps AND for everything queued before
// it — an op that writes another table still has to apply first.
func TestFenceWaitsForEverythingBeforeNewest(t *testing.T) {
	h := newHarness(t, Options{Mode: Manual})
	h.enqueue(derived(1, "t", "a", payload{ID: 1, Row: true}))
	h.enqueue(derived(2, "t", "b", payload{ID: 2, Row: true}))
	// Declare a different table and write ONLY that table: it does not
	// overlap the fence, but it is queued before the newest overlapping
	// op. The Writes audit checks a declaration against what the apply
	// actually changes (step 2.9), so the declaration and the write have
	// to agree for this op to stay honest.
	h.enqueue(Op{
		Tenant: "t", Key: "c", Class: ClassDerived,
		Writes:  []string{"other"},
		Payload: payload{ID: 3, Row: true},
		Apply:   applyOtherRow,
	})
	h.enqueue(derived(4, "t", "d", payload{ID: 4, Row: true}))

	if err := h.w.Fence(context.Background(), []string{"ops"}, nil); err != nil {
		t.Fatalf("fence: %v", err)
	}
	rows := h.rows()
	for _, id := range []uint64{1, 2, 4} {
		if !rows[id] {
			t.Fatalf("rows = %v: op %d queued before the newest overlapping op did not apply", rows, id)
		}
	}
	var other3 int
	if err := h.reader.QueryRow(`SELECT COUNT(*) FROM other WHERE id = 3`).Scan(&other3); err != nil || other3 != 1 {
		t.Fatalf("other rows for op 3 = %d (err %v): the op queued before the newest overlapping op did not apply", other3, err)
	}
}

// applyOtherRow is the fence test's hand-built op apply: it writes only
// the `other` table, the table that op declares.
func applyOtherRow(tx *sql.Tx, p any) error {
	if _, err := tx.Exec(`INSERT INTO other(id) VALUES (?)`, p.(payload).ID); err != nil {
		return err
	}
	return nil
}

// skip excludes ops from the wait set: a fence whose skip excludes every
// overlapping op returns without applying anything.
func TestFenceSkipExcludes(t *testing.T) {
	h := newHarness(t, Options{Mode: Manual})
	h.enqueue(derived(1, "t", "skipme", payload{ID: 1, Row: true}))
	skip := func(op Op) bool { return op.Key == "skipme" }
	if err := h.w.Fence(context.Background(), []string{"ops"}, skip); err != nil {
		t.Fatalf("skipping fence = %v, want nil", err)
	}
	if got := rec.startLog(); len(got) != 0 {
		t.Fatalf("skipping fence applied ops: %v", got)
	}
	if err := h.w.Fence(context.Background(), []string{"ops"}, nil); err != nil {
		t.Fatalf("fence = %v, want nil", err)
	}
	if rows := h.rows(); !rows[1] {
		t.Fatalf("rows = %v, want op 1 applied by the unskipped fence", rows)
	}
}

// Supersede while waiting: the fence waits on A, B supersedes A while it
// waits, and the fence returns only after B applies — A never applies.
func TestFenceSupersedeWhileWaiting(t *testing.T) {
	h := newHarness(t, Options{Mode: Manual})
	// Seed the gate tenant's moving average with a slow op, so the next
	// op from that tenant is predicted over budget and runs alone —
	// which keeps A unstarted while the blocked op holds the batch.
	seed := h.enqueue(derived(1, "gate", "seed", payload{ID: 1, Row: true, Sleep: 60 * time.Millisecond}))
	if err := h.w.Fence(context.Background(), []string{"ops"}, nil); err != nil {
		t.Fatalf("seed fence: %v", err)
	}
	if err := seed.Wait(); err != nil {
		t.Fatalf("seed wait: %v", err)
	}

	started, release := rec.hold(2)
	defer release()
	h.enqueue(derived(2, "gate", "x", payload{ID: 2, Row: true}))
	h.enqueue(derived(3, "waiter", "k", payload{ID: 3, Row: true}))

	fenceDone := make(chan error, 1)
	go func() { fenceDone <- h.w.Fence(context.Background(), []string{"ops"}, nil) }()
	<-started // only the fence triggers Manual mode: A was collected

	b := h.enqueue(derived(4, "waiter", "k", payload{ID: 4, Row: true}))
	if st := h.w.Stats(); st.Superseded != 1 {
		t.Fatalf("superseded = %d, want 1 (A replaced while the fence waited)", st.Superseded)
	}
	release()

	select {
	case err := <-fenceDone:
		if err != nil {
			t.Fatalf("fence = %v, want nil", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("fence did not follow the supersede chain to B")
	}
	rows := h.rows()
	if rows[3] {
		t.Fatal("superseded op A applied")
	}
	if !rows[4] {
		t.Fatalf("rows = %v, want B applied before the fence returned", rows)
	}
	if err := b.Wait(); err != nil {
		t.Fatalf("wait B: %v, want nil (applied)", err)
	}
	if st := h.w.Stats(); st.Superseded != 1 {
		t.Fatalf("superseded = %d, want 1", st.Superseded)
	}
}

// Already running: A has started when B arrives, so A is not superseded;
// the fence on A returns when A commits, and B — queued after the
// fence's call — is still pending then.
func TestFenceOnRunningOpDoesNotWaitForLaterOnes(t *testing.T) {
	h := newHarness(t, Options{Mode: Manual})
	started, release := rec.hold(1)
	defer release()
	a := h.enqueue(derived(1, "t", "k", payload{ID: 1, Row: true}))

	fenceDone := make(chan error, 1)
	go func() { fenceDone <- h.w.Fence(context.Background(), []string{"ops"}, nil) }()
	<-started // the fence collected A and asked for it

	h.enqueue(derived(2, "t", "k", payload{ID: 2, Row: true}))
	// <-started above proves A is inside its apply; B's arrival must
	// not supersede it, and B must not have applied yet.
	if st := h.w.Stats(); st.Superseded != 0 {
		t.Fatalf("superseded = %d, want 0 (the running A was not superseded)", st.Superseded)
	}
	if h.rows()[2] {
		t.Fatal("B applied while A holds the batch")
	}
	release()

	select {
	case err := <-fenceDone:
		if err != nil {
			t.Fatalf("fence = %v, want nil", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("fence did not return when A committed")
	}
	if err := a.Wait(); err != nil {
		t.Fatalf("wait A: %v, want nil (applied)", err)
	}
	// B was enqueued after the fence's call: the fence need not have
	// waited for it, and in Manual mode it has not been asked for.
	if h.rows()[2] {
		t.Fatal("B applied when the fence returned (it was queued after the call)")
	}
	// The stats prove the writer did not supersede the running A.
	if st := h.w.Stats(); st.Superseded != 0 {
		t.Fatalf("superseded = %d, want 0", st.Superseded)
	}
}

// A fence returns after a dropped op instead of waiting for a retry that
// will never come; the plain table fence reports nil (the tables are as
// they were before the attempt).
func TestFenceReturnsAfterDrop(t *testing.T) {
	h := newHarness(t, Options{Mode: Manual})
	tk := h.enqueue(derived(1, "t", "doomed", payload{ID: 1, Row: true, Fail: 99}))
	if err := h.w.Fence(context.Background(), []string{"ops"}, nil); err != nil {
		t.Fatalf("fence over a dropped op = %v, want nil", err)
	}
	if err := tk.Wait(); !errors.Is(err, ErrDropped) {
		t.Fatalf("wait = %v, want ErrDropped", err)
	}
	if st := h.w.Stats(); st.Dropped != 1 || st.Pending != 0 {
		t.Fatalf("stats = %+v, want Dropped=1 Pending=0", st)
	}
}

// No starvation: a fence returns while a producer keeps enqueueing
// overlapping ops in a loop — ops enqueued after the call are never
// added to its wait set.
func TestFenceNoStarvation(t *testing.T) {
	h := newHarness(t, Options{Mode: Deferred})
	const n = 500
	done := make(chan struct{})
	go func() {
		defer close(done)
		for i := 1; i <= n; i++ {
			if _, err := h.w.Enqueue(derived(uint64(i), "churn", fmt.Sprintf("k%d", i%5), payload{ID: uint64(i), Row: true})); err != nil {
				return
			}
			if i%50 == 0 {
				time.Sleep(time.Millisecond)
			}
		}
	}()

	fences := 0
	for {
		if err := h.w.Fence(context.Background(), []string{"ops"}, nil); err != nil {
			t.Fatalf("fence %d: %v", fences, err)
		}
		fences++
		select {
		case <-done:
			// The producer is finished; one more fence drains the tail.
			if err := h.w.Fence(context.Background(), []string{"ops"}, nil); err != nil {
				t.Fatalf("final fence: %v", err)
			}
			if st := h.w.Stats(); st.Pending != 0 {
				t.Fatalf("Pending = %d after the producer finished", st.Pending)
			}
			if st := h.w.Stats(); st.Superseded == 0 {
				t.Fatal("the churn produced no supersedes; the test proves nothing")
			}
			return
		default:
		}
	}
}

// Cancelling the context returns its error instead of waiting for the
// pending op.
func TestFenceContextCancel(t *testing.T) {
	h := newHarness(t, Options{Mode: Manual})
	started, release := rec.hold(1)
	defer release()
	tk := h.enqueue(derived(1, "t", "slow", payload{ID: 1, Row: true}))

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		<-started
		cancel()
	}()
	err := h.w.Fence(ctx, []string{"ops"}, nil)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("fence = %v, want context.Canceled", err)
	}
	release()
	if err := tk.Wait(); err != nil {
		t.Fatalf("wait: %v", err)
	}
}

// A fence from inside an apply panics: the apply would otherwise
// deadlock the writer on its own op. The apply recovers the panic and
// the test asserts it named the rule.
func TestFenceFromInsideApplyPanics(t *testing.T) {
	h := newHarness(t, Options{Mode: Deferred})
	fenceProbeW = h.w
	fenceProbeResult = "no-panic"
	t.Cleanup(func() { fenceProbeW = nil })

	tk := h.enqueue(Derived("probe", "k", []string{"ops"}, payload{ID: 1, Row: true}, applyFenceProbe))
	if err := tk.Wait(); err != nil {
		t.Fatalf("wait: %v", err)
	}
	msg, ok := fenceProbeResult.(string)
	if !ok || !strings.Contains(msg, "inside an op's Apply") {
		t.Fatalf("in-apply fence reported %v, want the in-apply panic", fenceProbeResult)
	}
	if !strings.Contains(msg, "fence ran inside") {
		t.Fatalf("panic message %q does not name the rule", msg)
	}
}

// Package state for the in-apply probe: the apply must be a named
// function (the analyzer), so it reaches the writer and the recovered
// value through the package.
var (
	fenceProbeW      *Writer
	fenceProbeResult any
)

func applyFenceProbe(tx *sql.Tx, pl payload) (err error) {
	defer func() { fenceProbeResult = recover() }()
	_ = fenceProbeW.Fence(context.Background(), []string{"ops"}, nil)
	return nil
}

// The in-apply marker itself: a marked context is honored by the
// accessor, and AssertNotInApply panics on it from any goroutine.
func TestInApplyMarker(t *testing.T) {
	if InApply(context.Background()) {
		t.Fatal("InApply(Background) = true")
	}
	marked := withInApply(context.Background())
	if !InApply(marked) {
		t.Fatal("InApply(marked) = false")
	}
	h := newHarness(t, Options{Mode: Deferred})
	func() {
		defer func() {
			r := recover()
			if r == nil {
				t.Fatal("AssertNotInApply(marked) did not panic")
			}
			if msg, ok := r.(string); !ok || !strings.Contains(msg, "inside an op's Apply") {
				t.Fatalf("panic = %v, want the in-apply message", r)
			}
		}()
		h.w.AssertNotInApply(marked)
	}()
	// A plain context is fine.
	h.w.AssertNotInApply(context.Background())
}

// The AllTables sentinel makes a fence wait on every pending op, whatever
// the query's tables turned out to be — the fail-closed fallback for an
// unresolvable statement.
func TestFenceAllTablesWaitsOnEverything(t *testing.T) {
	h := newHarness(t, Options{Mode: Manual})
	h.enqueue(derived(1, "t", "a", payload{ID: 1, Row: true}))
	h.enqueue(Op{
		Tenant: "t", Key: "b", Class: ClassDerived,
		Writes:  []string{"other"},
		Payload: payload{ID: 2, Row: true},
		Apply:   applyOtherRow,
	})
	if err := h.w.Fence(context.Background(), []string{"unrelated", AllTables}, nil); err != nil {
		t.Fatalf("fence = %v, want nil", err)
	}
	rows := h.rows()
	if !rows[1] {
		t.Fatalf("rows = %v: op 1 did not apply under the wildcard fence", rows)
	}
	// Op 2 writes only the `other` table - the table it declares; the
	// Writes audit checks the two agree (step 2.9).
	var other2 int
	if err := h.reader.QueryRow(`SELECT COUNT(*) FROM other WHERE id = 2`).Scan(&other2); err != nil || other2 != 1 {
		t.Fatalf("other rows for op 2 = %d (err %v): the wildcard fence did not apply it", other2, err)
	}
	// With nothing pending the wildcard resolves at once.
	if err := h.w.Fence(context.Background(), []string{AllTables}, nil); err != nil {
		t.Fatalf("empty wildcard fence = %v, want nil", err)
	}
}

// A fence over a queue of only started-then-halted ops reports the
// halt. Admission unindexes an op as it marks it started, and
// haltLocked moves a started op's state to StateHalted — so once every
// remaining queue entry is in that state, the fence's table index
// holds nothing and its fallback must still find them: the read must
// fail visibly (ErrHalted), never pass as settled. Found by the
// journal prefix property test as a nil fence over a halted queue.
func TestFenceReportsHaltOverStartedOps(t *testing.T) {
	h := newHarness(t, Options{Mode: Manual})
	d1 := h.enqueue(durable(1, "t", "", payload{ID: 1, Row: true, Fail: 2}))
	h.enqueue(derived(2, "t", "", payload{ID: 2, Row: true}))
	// Driving op 1 admits both into one batch (both still below the
	// apply target); op 1 fails its savepoint, fails its solo retry,
	// and halts the writer with both entries started-then-halted and
	// unindexed from the table index.
	if err := d1.Wait(); !errors.Is(err, ErrHalted) {
		t.Fatalf("wait = %v, want ErrHalted", err)
	}
	if err := h.w.Fence(context.Background(), []string{"ops"}, nil); !errors.Is(err, ErrHalted) {
		t.Fatalf("fence over the halted queue = %v, want ErrHalted", err)
	}
}
