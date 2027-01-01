package main

import (
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ChristianWSmith/spectra/internal/budget/budgettest"
)

// A bulk batch (RecomputeAll, the startup reconciliation) queues one run
// per behind match. Analysis is light work: the runs take the shared
// compute slot only, never a machine work token, and they are drained FIFO
// by ONE runner goroutine rather than one goroutine per match. These pins
// hold that contract.

// TestRecomputeBatchNeverOverlapsComputes pins the compute-slot invariant
// over a large batch: at most one analytics compute is ever inside its
// body at a time (RebuildCareer must never interleave two Computes), every
// match runs exactly once, and the batch does not park a goroutine per
// match while the first run is held.
func TestRecomputeBatchNeverOverlapsComputes(t *testing.T) {
	const batch = 200
	r := &recomputeRunner{}
	r.useComputeLock(&sync.Mutex{})

	var inside, maxInside, ran atomic.Int64
	gate := make(chan struct{})
	ids := make([]int64, batch)
	for i := range ids {
		ids[i] = int64(i + 1)
	}

	before := runtime.NumGoroutine()
	submitted, _ := r.submitBatch(ids, nil,
		func(string, any) {},
		func(int64) error {
			n := inside.Add(1)
			if n > maxInside.Load() {
				maxInside.Store(n)
			}
			<-gate
			ran.Add(1)
			inside.Add(-1)
			return nil
		}, nil)
	if submitted != batch {
		t.Fatalf("submitted = %d, want %d", submitted, batch)
	}
	// The first run is parked inside compute; the other 199 must be waiting
	// in the queue, not as goroutines. Allow a little slack for the runtime.
	deadline := time.Now().Add(10 * time.Second)
	for inside.Load() != 1 {
		if time.Now().After(deadline) {
			t.Fatal("the first run never started")
		}
		time.Sleep(time.Millisecond)
	}
	if grown := runtime.NumGoroutine() - before; grown > 4 {
		t.Errorf("batch of %d added %d goroutines while parked, want O(1)", batch, grown)
	}
	close(gate)

	deadline = time.Now().Add(30 * time.Second)
	for r.inFlight() > 0 {
		if time.Now().After(deadline) {
			t.Fatalf("batch did not drain: %d run(s) still in flight", r.inFlight())
		}
		time.Sleep(time.Millisecond)
	}
	if m := maxInside.Load(); m != 1 {
		t.Errorf("up to %d computes overlapped, want at most 1", m)
	}
	if n := ran.Load(); n != batch {
		t.Errorf("%d computes ran, want %d (one per match)", n, batch)
	}
}

// TestRecomputeTakesNoBudgetToken pins that a run with NO visibility work
// is not budgeted: a machine work-token pool of size 1, fully held by a
// fake import, does not stop a recompute batch from completing. The
// import's token is never released during the batch (the pool is wired
// into the runner, so this pins the token-less path, not an unbudgeted
// test seam).
func TestRecomputeTakesNoBudgetToken(t *testing.T) {
	b := budgettest.New(1)
	b.SetHeadroom(0)
	hold, _ := b.Acquire(nil, "test", "") // the fake import holds the only token
	defer hold.Release()

	r := &recomputeRunner{}
	r.useBudget(b)
	r.useComputeLock(&sync.Mutex{})

	var ran atomic.Int64
	ids := []int64{1, 2, 3, 4, 5}
	r.submitBatch(ids, nil,
		func(string, any) {},
		func(int64) error { ran.Add(1); return nil }, nil)

	deadline := time.Now().Add(10 * time.Second)
	for r.inFlight() > 0 || ran.Load() != int64(len(ids)) {
		if time.Now().After(deadline) {
			t.Fatalf("recompute blocked behind a held budget token: %d/%d ran", ran.Load(), len(ids))
		}
		time.Sleep(time.Millisecond)
	}
}
