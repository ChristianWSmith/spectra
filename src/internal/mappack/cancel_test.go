package mappack

import (
	"context"
	"testing"
	"time"

	"github.com/ChristianWSmith/spectra/internal/budget"
	"github.com/ChristianWSmith/spectra/internal/budget/budgettest"
)

// waitResult runs fn in its own goroutine and returns its answer, failing the test when it does not
// answer within a few seconds (a cancelled wait that never gives up).
func waitResult(t *testing.T, fn func() bool) bool {
	t.Helper()
	got := make(chan bool, 1)
	go func() { got <- fn() }()
	select {
	case ok := <-got:
		return ok
	case <-time.After(5 * time.Second):
		t.Fatal("a cancelled token wait did not give up")
		return false
	}
}

// TestCancelledWaitForWorkTokenGivesUp: a map job still waiting for its ordinary work token is released by the
// cancel: it takes no token, and the token it waited for is free once its holder lets go.
func TestCancelledWaitForWorkTokenGivesUp(t *testing.T) {
	b := budgettest.New(1)
	b.SetHeadroom(0)                      // hermetic: the real free-memory gate must not decide these tests
	hold, _ := b.Acquire(nil, "test", "") // another job holds the only token
	ctx, cancel := context.WithCancel(context.Background())
	c := extractConfig{budget: b, ctx: ctx}
	cancel()
	ok := waitResult(t, func() bool {
		release, ok := c.takeMapToken()
		release()
		return ok
	})
	if ok {
		t.Fatal("a cancelled job got a token")
	}
	hold.Release()
	if !workTokenFree(b) {
		t.Error("the token is not free after a cancelled waiter gave up")
	}
}

// TestCancelledWaitForSharedTokenGivesUp: the icon, sound and weapon jobs give up their shared token wait the
// same way.
func TestCancelledWaitForSharedTokenGivesUp(t *testing.T) {
	b := budgettest.New(1)
	b.SetHeadroom(0) // hermetic: the real free-memory gate must not decide these tests
	hold, _ := b.Acquire(nil, "test", "")
	ctx, cancel := context.WithCancel(context.Background())
	c := extractConfig{budget: b, ctx: ctx}
	cancel()
	ok := waitResult(t, func() bool {
		release, ok := c.acquireSharedToken("icons")
		release()
		return ok
	})
	if ok {
		t.Fatal("a cancelled shared job got a token")
	}
	hold.Release()
	if !workTokenFree(b) {
		t.Error("the token is not free after a cancelled shared waiter gave up")
	}
}

// TestCancelledRenderWaitGivesUp: a render waiting for its budget job is released by the cancel and takes
// no job; the job it waited for is free once its holder lets go.
func TestCancelledRenderWaitGivesUp(t *testing.T) {
	b := budgettest.New(1)
	b.SetHeadroom(0) // hermetic: the real free-memory gate must not decide these tests
	holder, ok := b.Acquire(nil, budget.KindMapDrawing, "de_holder")
	if !ok || holder == nil {
		t.Fatal("the first render did not start")
	}
	done := make(chan struct{})
	close(done)
	got := waitResult(t, func() bool {
		j, ok := b.Acquire(done, budget.KindMapDrawing, "de_waiting")
		j.Release()
		return ok
	})
	if got {
		t.Fatal("a cancelled render got a budget job while the only token was held")
	}
	holder.Release()
	again := waitResult(t, func() bool {
		j, ok := b.Acquire(nil, budget.KindMapDrawing, "de_next")
		j.Release()
		return ok
	})
	if !again {
		t.Fatal("the next render did not start after the holder released")
	}
}
