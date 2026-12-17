package writeback

import (
	"context"
	"sync"
	"testing"
	"time"
)

// Callback ordering (the read-your-writes half of a resolution): the
// tenant's recording callback — OnApplied for a commit, OnDrop for a
// failure drop — runs BEFORE the resolved op's waiters are released.
// A fence (and therefore Settle) is the primitive a caller uses to
// observe its own write; if it returned while the tenant had not yet
// recorded the outcome, a store reading its own bookkeeping right after
// a settle would race the callback (the store-failure read does exactly
// that: plan 5.10 records a dropped store in the overlay, and the unit's
// next read settles FAILED from that record).
//
// The old ordering closed done under the lock inside resolveLocked and
// ran the callbacks after the unlock — every test here fails on it, and
// deterministically: each assertion sits INSIDE the callback, or holds a
// fence whose completion condition the old code had already met.

// queuedBySeq returns the queued entry with the given seq, or nil. The
// writer's queue is writer state: read it under the writer's lock.
func queuedBySeq(w *Writer, seq uint64) *entry {
	for _, e := range w.queue {
		if e.seq == seq {
			return e
		}
	}
	return nil
}

// entryReleaseState describes what a callback observed of its own op's
// release while it ran.
func entryReleaseState(w *Writer, seq uint64) string {
	w.mu.Lock()
	defer w.mu.Unlock()
	e := queuedBySeq(w, seq)
	switch {
	case e == nil:
		return "already out of the queue"
	case e.closed:
		return "done already closed"
	default:
		return "still queued with done open"
	}
}

// TestDropCallbackPrecedesWaiterRelease pins the drop path: while OnDrop
// runs, the dropped entry is still queued with its done channel open, so
// no fence can return before the callback recorded the drop. On the old
// ordering the entry is already out of the queue and closed when the
// callback runs, and this fails with that observation.
func TestDropCallbackPrecedesWaiterRelease(t *testing.T) {
	var saw string
	var h *harness // assigned before anything can apply (Manual mode)
	h = newHarness(t, Options{
		Mode: Manual,
		OnDrop: func(_ Op, seq uint64, _ error) {
			saw = entryReleaseState(h.w, seq)
		},
	})
	// Manual mode: nothing applies until the fence below asks for it, so
	// the callback cannot run before h is assigned.
	h.enqueue(derived(1, "t", "k", payload{ID: 1, Row: true, Fail: 99}))
	if err := h.w.Fence(context.Background(), []string{"ops"}, nil); err != nil {
		t.Fatalf("fence: %v", err)
	}
	waitFor(t, "the drop callback", func() bool { return h.dropCount() == 1 })
	if saw != "still queued with done open" {
		t.Fatalf("OnDrop observed the entry %q; want it still queued with done open — waiters release only after the callback returns", saw)
	}
	// The fence returned, so the release has run: the entry is gone and
	// the stats recorded the drop.
	if h.w.Stats().Dropped != 1 {
		t.Fatalf("dropped = %d, want 1", h.w.Stats().Dropped)
	}
}

// TestAppliedCallbackPrecedesWaiterRelease pins the commit path with the
// same shape: while OnApplied runs, the applied entry is still queued
// with its done channel open. The store's overlay clears the unit's
// recorded failure in that callback, and a fence followed by a failure
// read (TestStoreFailureSurfaces' "after a successful store") relies on
// the clear having landed before the fence it waited on returned.
func TestAppliedCallbackPrecedesWaiterRelease(t *testing.T) {
	var saw string
	var h *harness // assigned before anything can apply (Manual mode)
	h = newHarness(t, Options{
		Mode: Manual,
		OnApplied: func(_ Op, seq uint64, _ error) {
			saw = entryReleaseState(h.w, seq)
		},
	})
	h.enqueue(derived(1, "t", "k", payload{ID: 1, Row: true}))
	if err := h.w.Fence(context.Background(), []string{"ops"}, nil); err != nil {
		t.Fatalf("fence: %v", err)
	}
	waitFor(t, "the applied callback", func() bool { return len(h.appliedSeqs()) == 1 })
	if saw != "still queued with done open" {
		t.Fatalf("OnApplied observed the entry %q; want it still queued with done open — waiters release only after the callback returns", saw)
	}
	if h.w.Stats().Applied != 1 {
		t.Fatalf("applied = %d, want 1", h.w.Stats().Applied)
	}
}

// TestFenceWaitsForDropCallback pins the consumer-visible half: a fence
// taken BEFORE the drop waits the drop's callback out, and a fence taken
// WHILE that callback runs — the window where the entry is marked
// StateDropped but not yet released, still queued and still owed the
// wait — must find it and wait too. Both return once the callback
// returns. On the old ordering the first fence returns the moment done
// closes (before the callback), and the second finds nothing queued;
// either observation fails here.
func TestFenceWaitsForDropCallback(t *testing.T) {
	entered := make(chan struct{})
	proceed := make(chan struct{})
	var once sync.Once
	release := func() { once.Do(func() { close(proceed) }) }
	defer release() // unblock the callback if the test fails first

	h := newHarness(t, Options{
		Mode: Manual,
		OnDrop: func(_ Op, _ uint64, _ error) {
			close(entered)
			<-proceed
		},
	})
	h.enqueue(derived(1, "t", "k", payload{ID: 1, Row: true, Fail: 99}))

	// The first fence drives the apply (Manual mode) and waits on the
	// op; the drop's callback then runs and is held below.
	first := make(chan error, 1)
	go func() { first <- h.w.Fence(context.Background(), []string{"ops"}, nil) }()
	<-entered

	// A fence taken inside the callback window: the entry is marked but
	// not released, so it must still be visible and waitable.
	second := make(chan error, 1)
	go func() { second <- h.w.Fence(context.Background(), []string{"ops"}, nil) }()

	held := func(what string, ch chan error) {
		t.Helper()
		select {
		case err := <-ch:
			t.Fatalf("%s returned (%v) while the drop callback was still running", what, err)
		case <-time.After(time.Second):
		}
	}
	held("the fence taken before the drop", first)
	held("the fence taken during the callback", second)

	release()
	for _, c := range []chan error{first, second} {
		select {
		case err := <-c:
			if err != nil {
				t.Fatalf("fence after the callback returned: %v", err)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("fence did not return after the drop callback finished")
		}
	}
}
