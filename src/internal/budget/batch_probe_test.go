package budget

// A batch of map renders, all unmeasured, must measure its first render alone: the next
// renders are admitted against that reading, not against the 4 GiB starting value forever.

import (
	"sync"
	"testing"
	"time"
)

// TestBatchMeasuresFirstRenderAlone: four renders queued at once on 10.5 GiB free. Each
// render grows by 2 GiB while it holds its token. The batch must record a peak for the
// render kind (from the first render, which ran alone), so later renders are not stuck on
// the 4 GiB starting value.
func TestBatchMeasuresFirstRenderAlone(t *testing.T) {
	b, mem, _ := setup(t, 4, 10*gib+gib/2, uint64(gib))
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			j := mustAcquire(b, render, "")
			mem.v.Add(uint64(2 * gib))
			time.Sleep(3 * sampleInterval) // long enough for the sampler to see the growth
			j.Release()
			mem.v.Add(^uint64(2*gib - 1))
		}()
	}
	wg.Wait()
	if _, ok := b.peakOf(render); !ok {
		t.Fatal("no peak recorded for the render kind after a batch of four: every render overlapped another, so none was measured alone")
	}
}

// TestUnmeasuredRendersRunOneAtATime: until a render kind has a measured peak, a second
// render of that kind waits for the first to finish (the first runs alone to be measured).
func TestUnmeasuredRendersRunOneAtATime(t *testing.T) {
	b, _, _ := setup(t, 4, 10*gib+gib/2, uint64(gib))
	r1 := mustAcquire(b, render, "a")
	c2 := startGoroutine(b, render, "b")
	waitForParkers(t, b, 1, "the second unmeasured render")
	if got := b.heldTokens(); got != 1 {
		t.Fatalf("held = %d, want 1 unmeasured render running", got)
	}
	r1.Release()
	jobWithin(t, c2, "the second render once the first has been measured").Release()
}
