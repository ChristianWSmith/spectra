package main

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ChristianWSmith/spectra/internal/budget"
)

// The recompute batch's ADMISSION BOUND: a bulk batch (RecomputeAll, the
// startup reconciliation) spawns one goroutine per behind match, and the
// machine-wide work-token queue is strictly FIFO with no barging — so an
// unbounded spawn parks one waiter per match ahead of every later acquirer.
// The user's first import, an asset-extraction map job and floorlearn all
// draw from the same pool (main.go), and behind a N-match boot batch they
// could not start until the batch drained. The bound keeps at most
// budget.Size of the batch's runs inside the token wait, so a later
// acquirer is granted as soon as the first batch token comes back — within
// Size releases, however many matches the batch holds.
func TestRecomputeBatchNeverBlocksALaterAcquirerOnItsWholeQueue(t *testing.T) {
	const size = 3
	const batch = 20 // far above the bound: unbounded, this parks batch-size waiters

	b := budget.New(size)
	b.SetHeadroom(0) // memory gate off — this pin is about the queue, not the gate
	r := &recomputeRunner{}
	r.useComputeLock(&sync.Mutex{})
	r.useBudget(b)

	// The compute gate: the first member that gets a token and the slot
	// parks INSIDE its compute, holding both, so the pool stays full and
	// the batch keeps asking for tokens.
	gate := make(chan struct{})
	var started atomic.Int64
	ids := make([]int64, batch)
	for i := range ids {
		ids[i] = int64(i + 1)
	}
	submitted, _ := r.submitBatch(ids,
		func(string, any) {},
		func(int64) error {
			started.Add(1)
			<-gate
			// Hold the slot long enough that the grant below is observed
			// while the batch is still mid-flight (the slot serializes the
			// members, so only a couple can have started by then).
			time.Sleep(50 * time.Millisecond)
			return nil
		}, nil)
	if submitted != batch {
		t.Fatalf("submitted = %d, want %d", submitted, batch)
	}

	// Wait for the batch to fill the pool: `size` members hold a token (one
	// computing, the rest queued on the slot), the rest wait at the admission
	// bound — never in the shared FIFO.
	deadline := time.Now().Add(10 * time.Second)
	for {
		r.mu.Lock()
		admitted := r.admit
		r.mu.Unlock()
		if admitted >= size {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("batch admitted %d runs, want the bound %d", admitted, size)
		}
		time.Sleep(time.Millisecond)
	}
	// Nothing beyond the bound may enter the token wait.
	time.Sleep(50 * time.Millisecond)
	r.mu.Lock()
	admitted := r.admit
	r.mu.Unlock()
	if admitted > size {
		t.Fatalf("%d runs inside the token wait, want at most %d", admitted, size)
	}

	// A later acquirer — the importer's first job — queues behind whatever
	// the batch parked. It must be granted on the FIRST token release, not
	// after the batch's whole queue drains.
	granted := make(chan struct{})
	var startedAtGrant, doneAtGrant atomic.Int64
	go func() {
		b.Acquire()
		startedAtGrant.Store(started.Load())
		doneAtGrant.Store(int64(batch) - int64(r.inFlight()))
		close(granted)
	}()
	select {
	case <-granted:
		t.Fatal("the later acquirer took a token while the batch held the pool")
	case <-time.After(50 * time.Millisecond):
	}
	close(gate)
	select {
	case <-granted:
	case <-time.After(10 * time.Second):
		t.Fatal("the later acquirer was never granted a token")
	}
	// At most Size of the batch's runs could have been ahead of it, so no
	// more than Size of them can have started their compute before the grant
	// (unbounded, this would be batch-size), and no more than Size of the
	// batch's runs can have finished — the grant comes from the FIRST token
	// release, not from a drained queue.
	if n := startedAtGrant.Load(); n > size {
		t.Errorf("%d batch runs started before the later acquirer was granted, want at most %d (the admission bound)", n, size)
	}
	if n := doneAtGrant.Load(); n > size {
		t.Errorf("%d batch runs finished before the later acquirer was granted, want at most %d (the admission bound)", n, size)
	}

	// Drain: the rest of the batch must still finish (the bound queues it,
	// it never strands it).
	deadline = time.Now().Add(10 * time.Second)
	wait := func() bool {
		for time.Now().Before(deadline) {
			if r.inFlight() == 0 {
				return true
			}
			time.Sleep(time.Millisecond)
		}
		return false
	}
	if !wait() {
		t.Fatalf("the batch did not drain: %d run(s) still in flight", r.inFlight())
	}
}
