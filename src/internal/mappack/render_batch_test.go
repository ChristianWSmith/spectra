package mappack

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ChristianWSmith/spectra/internal/budget"
)

// TestMultiMapRenderHasMoreThanOneMapInFlight: a run of several maps with ample free memory and a recorded
// render peak draws more than one map at once. Each map's planning is held in renderHook until two are in
// it, so the test fails (after the timeout) when the maps run one after the other.
func TestMultiMapRenderHasMoreThanOneMapInFlight(t *testing.T) {
	if poolSize() < 2 {
		t.Skip("two renders at once need two workers")
	}
	restore := budget.FakeFreeMemoryForTest(40 << 30)
	t.Cleanup(restore)
	b := budget.New(4)
	b.RecordPeakForTest(budget.KindMapDrawing, 1<<30)

	var inFlight, maxInFlight atomic.Int32
	two := make(chan struct{})
	var once sync.Once
	renderHook = func(string) {
		n := inFlight.Add(1)
		for {
			m := maxInFlight.Load()
			if n <= m || maxInFlight.CompareAndSwap(m, n) {
				break
			}
		}
		if n >= 2 {
			once.Do(func() { close(two) })
		}
		select {
		case <-two:
		case <-time.After(10 * time.Second):
		}
		inFlight.Add(-1)
	}
	t.Cleanup(func() { renderHook = nil })

	RenderTiles("", t.TempDir(), []string{"de_a", "de_b", "de_c"}, 0.70, WithBudget(b))
	if got := maxInFlight.Load(); got < 2 {
		t.Fatalf("maps in flight at once = %d, want more than one: the run drew them one after the other", got)
	}
}

// TestMapCancelTakesAWaitingMapOut: a map cancelled before it gets its token is not drawn, and the others
// of the run go on. A started map cannot be cancelled.
func TestMapCancelTakesAWaitingMapOut(t *testing.T) {
	restore := budget.FakeFreeMemoryForTest(40 << 30)
	t.Cleanup(restore)
	b := budget.New(1)
	cancels := NewMapCancels()
	if cancels.Cancel("de_never") {
		t.Fatal("a map that is not in the run cannot be cancelled")
	}
	var drawn sync.Map
	renderHook = func(m string) {
		drawn.Store(m, true)
		if m == "de_a" {
			// de_b is still waiting for the only token: take it out while de_a draws.
			if !cancels.Cancel("de_b") {
				t.Error("a waiting map must be cancellable")
			}
			if cancels.Cancel("de_a") {
				t.Error("a started map must not be cancellable")
			}
		}
	}
	t.Cleanup(func() { renderHook = nil })

	failed := RenderTiles("", t.TempDir(), []string{"de_a", "de_b"}, 0.70, WithBudget(b), WithMapCancels(cancels))
	if _, ok := drawn.Load("de_b"); ok {
		t.Fatal("the cancelled map was drawn")
	}
	if len(failed) != 1 || failed[0].Map != "de_b" || !failed[0].Cancelled {
		t.Fatalf("failures = %+v, want only de_b, cancelled", failed)
	}
}
