package budget

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// fakeMem is the injected process-memory seam: the test moves it like
// the heap moves (the sampler and DoneGrowing read it).
type fakeMem struct{ v atomic.Uint64 }

func (f *fakeMem) install(b *Budget) {
	b.memory = func() uint64 { return f.v.Load() }
}

// heavyStarted reports whether a heavy acquire has completed within d.
func heavyStarted(ch <-chan *Heavy, d time.Duration) (*Heavy, bool) {
	select {
	case h := <-ch:
		return h, true
	case <-time.After(d):
		return nil, false
	}
}

// startHeavy runs AcquireHeavyNamed in a goroutine and returns its result channel.
func startHeavy(b *Budget, kind string) <-chan *Heavy {
	ch := make(chan *Heavy, 1)
	go func() { ch <- b.AcquireHeavyNamed(kind, "") }()
	return ch
}

// neverDuring is the negative assertion: nothing arrives within holdWindow.
func neverDuring(ch <-chan *Heavy) bool {
	select {
	case <-ch:
		return false
	case <-time.After(holdWindow):
		return true
	}
}

// TestHeavyOnlyOneGrowsAtATime pins rule 1: with many free tokens, a second
// heavy job waits while the first has not reported, and starts right
// after DoneGrowing while the first still holds its token.
func TestHeavyOnlyOneGrowsAtATime(t *testing.T) {
	var ram fakeRAM
	ram.v.Store(100 << 30)
	ram.install(t)
	b := New(8)
	var mem fakeMem
	mem.install(b)

	h1 := b.AcquireHeavyNamed("map", "")
	if h1 == nil {
		t.Fatal("the lone heavy job must be granted")
	}
	ch2 := startHeavy(b, "map")
	waitForParkers(t, b, 1, "second heavy job")
	if !neverDuring(ch2) {
		t.Fatal("a second heavy job started while the first was still growing")
	}
	if got := b.HoldCount(); got != 0 {
		t.Fatalf("HoldCount = %d, want 0: a heavy job queued behind a growing one is not held by memory", got)
	}
	h1.DoneGrowing()
	h2, ok := heavyStarted(ch2, arriveTimeout)
	if !ok || h2 == nil {
		t.Fatal("the second heavy job did not start after DoneGrowing")
	}
	if got := b.heldTokens(); got != 2 {
		t.Fatalf("held = %d, want 2: the first job keeps its token after reporting", got)
	}
	h1.Release()
	h2.Release()
	if got := b.heldTokens(); got != 0 {
		t.Fatalf("held after both releases = %d, want 0", got)
	}
}

// TestHeavyReleaseWithoutReportClears pins that Release clears an open
// growth: the next heavy job starts without any DoneGrowing.
func TestHeavyReleaseWithoutReportClears(t *testing.T) {
	var ram fakeRAM
	ram.v.Store(100 << 30)
	ram.install(t)
	b := New(4)
	var mem fakeMem
	mem.install(b)

	h1 := b.AcquireHeavyNamed("map", "")
	ch2 := startHeavy(b, "map")
	waitForParkers(t, b, 1, "second heavy job")
	h1.Release()
	h2, ok := heavyStarted(ch2, arriveTimeout)
	if !ok || h2 == nil {
		t.Fatal("releasing the growing job without a report must clear the growth")
	}
	h2.Release()
}

// TestHeavyPanicReleasesTokenAndGrowth is the panic path: the deferred
// Release of a panicking job returns the token and clears its growth.
func TestHeavyPanicReleasesTokenAndGrowth(t *testing.T) {
	var ram fakeRAM
	ram.v.Store(100 << 30)
	ram.install(t)
	b := New(4)
	var mem fakeMem
	mem.install(b)

	func() {
		defer func() { _ = recover() }()
		h := b.AcquireHeavyNamed("map", "")
		defer h.Release()
		panic("boom")
	}()
	if got := b.heldTokens(); got != 0 {
		t.Fatalf("held after the panic = %d, want 0", got)
	}
	h2 := b.AcquireHeavyNamed("map", "")
	if h2 == nil {
		t.Fatal("the next heavy job must start after the panic")
	}
	h2.Release()
}

// TestHeavyFirstJobReserveAndLargestGrowth pins rule 2 and 3's reserve:
// an unmeasured kind reserves FirstJobReserve; after a measurement the
// largest growth is the reserve, and a smaller later growth does not
// lower it.
func TestHeavyFirstJobReserveAndLargestGrowth(t *testing.T) {
	var ram fakeRAM
	ram.install(t)
	b := New(4)
	var mem fakeMem
	mem.install(b)
	mem.v.Store(1000)

	b.mu.Lock()
	if got := b.reserveLocked("map"); got != FirstJobReserve {
		t.Fatalf("unmeasured reserve = %d, want FirstJobReserve %d", got, FirstJobReserve)
	}
	b.mu.Unlock()

	ram.v.Store(100 << 30)
	h := b.AcquireHeavyNamed("map", "")
	mem.v.Store(1000 + 500) // the peak of the first job
	h.DoneGrowing()
	b.mu.Lock()
	if got := b.reserveLocked("map"); got != 500 {
		t.Fatalf("measured reserve = %d, want the largest growth 500", got)
	}
	b.mu.Unlock()
	h.Release()

	mem.v.Store(1000)
	h = b.AcquireHeavyNamed("map", "")
	mem.v.Store(1000 + 100) // a smaller growth
	h.DoneGrowing()
	h.Release()
	b.mu.Lock()
	if got := b.reserveLocked("map"); got != 500 {
		t.Fatalf("reserve after a smaller growth = %d, want 500 (kept)", got)
	}
	b.mu.Unlock()
}

// TestHeavyLoneJobGoesAheadWithTooLittleMemory pins rule 4: with no other
// heavy job running, a heavy job never waits for memory.
func TestHeavyLoneJobGoesAheadWithTooLittleMemory(t *testing.T) {
	var ram fakeRAM
	ram.v.Store(1 << 20) // far below headroom
	ram.install(t)
	b := New(4)
	var mem fakeMem
	mem.install(b)

	ch := startHeavy(b, "map")
	h, ok := heavyStarted(ch, arriveTimeout)
	if !ok || h == nil {
		t.Fatal("a lone heavy job must go ahead with too little memory")
	}
	if got := b.HoldCount(); got != 0 {
		t.Fatalf("HoldCount = %d, want 0 for the lone job", got)
	}
	h.Release()
}

// TestHeavyMemoryBlockedWaitsAndCounts pins the start rule's memory half:
// a second heavy job behind a running one waits for free memory above
// headroom + reserve, is counted as held, and starts when the gate reopens.
func TestHeavyMemoryBlockedWaitsAndCounts(t *testing.T) {
	var ram fakeRAM
	ram.v.Store(100 << 30)
	ram.install(t)
	b := New(4)
	var mem fakeMem
	mem.install(b)

	h1 := b.AcquireHeavyNamed("a", "") // "a" is measured below: reserve 0
	h1.DoneGrowing()
	ram.v.Store(DefaultHeadroom + FirstJobReserve/2) // above headroom, under the first-job reserve of "b"
	ch2 := startHeavy(b, "b")
	waitForParkers(t, b, 1, "heavy job b")
	if !neverDuring(ch2) {
		t.Fatal("heavy job b started with less than headroom + its reserve free")
	}
	if got := b.HoldCount(); got != 1 {
		t.Fatalf("HoldCount = %d, want 1: a heavy job held by memory is counted", got)
	}
	ram.v.Store(DefaultHeadroom + FirstJobReserve + 1)
	b.SetHeadroom(DefaultHeadroom) // a re-grant: the gate is evaluated afresh
	h2, ok := heavyStarted(ch2, arriveTimeout)
	if !ok || h2 == nil {
		t.Fatal("heavy job b did not start once memory cleared headroom + reserve")
	}
	h1.Release()
	h2.Release()
}

// TestHeavyCancelWhileQueued: a cancelled heavy wait takes no token and
// leaves the queue; the next heavy job is not affected.
func TestHeavyCancelWhileQueued(t *testing.T) {
	var ram fakeRAM
	ram.v.Store(100 << 30)
	ram.install(t)
	b := New(4)
	var mem fakeMem
	mem.install(b)

	h1 := b.AcquireHeavyNamed("map", "")
	done := make(chan struct{})
	res := make(chan *Heavy, 1)
	go func() { res <- b.acquireHeavy("map", "", done) }()
	waitForParkers(t, b, 1, "cancellable heavy job")
	close(done)
	if h, ok := heavyStarted(res, arriveTimeout); !ok || h != nil {
		t.Fatalf("a cancelled heavy wait returned %v, want nil", h)
	}
	if got := parkedWaiters(b); got != 0 {
		t.Fatalf("queue after cancel = %d, want 0", got)
	}
	h1.DoneGrowing()
	if got := b.heldTokens(); got != 1 {
		t.Fatalf("held = %d, want 1 (only h1): a cancelled wait must take no token", got)
	}
	h1.Release()
}

// TestHeavySizeAndHeadroomWhileQueued: resizing and changing the headroom
// while a heavy job is queued does not start it before its growing job reports.
func TestHeavySizeAndHeadroomWhileQueued(t *testing.T) {
	var ram fakeRAM
	ram.v.Store(100 << 30)
	ram.install(t)
	b := New(4)
	var mem fakeMem
	mem.install(b)

	h1 := b.AcquireHeavyNamed("map", "")
	ch2 := startHeavy(b, "map")
	waitForParkers(t, b, 1, "queued heavy job")
	b.SetSize(2)
	b.SetHeadroom(DefaultHeadroom / 2)
	b.SetHeadroom(0)
	if !neverDuring(ch2) {
		t.Fatal("resize or headroom change started a heavy job behind a growing one")
	}
	h1.DoneGrowing()
	h2, ok := heavyStarted(ch2, arriveTimeout)
	if !ok || h2 == nil {
		t.Fatal("the queued heavy job did not start after DoneGrowing")
	}
	h1.Release()
	h2.Release()
}

// TestHeavyNilIsUnbudgeted: a nil budget and a nil heavy are no-ops.
func TestHeavyNilIsUnbudgeted(t *testing.T) {
	var b *Budget
	h := b.AcquireHeavyNamed("map", "")
	if h != nil {
		t.Fatal("a nil budget must return a nil heavy")
	}
	h.DoneGrowing()
	h.Release()
	h.DoneGrowing()
}

// TestHeavySamplerTracksPeakAndEnds pins the growth rule: growth is the
// highest sample minus the value at the start, and the sampler ends at the
// report. The sampler is slowed so only the explicit samples count.
func TestHeavySamplerTracksPeakAndEnds(t *testing.T) {
	var ram fakeRAM
	ram.v.Store(100 << 30)
	ram.install(t)
	b := New(4)
	b.sampleEvery = time.Hour
	var mem fakeMem
	mem.install(b)

	mem.v.Store(100)
	h := b.AcquireHeavyNamed("map", "")
	mem.v.Store(300)
	b.mu.Lock()
	h.recordLocked(300)
	h.recordLocked(250)
	b.mu.Unlock()
	mem.v.Store(200)
	h.DoneGrowing()
	b.mu.Lock()
	if got := b.growth["map"]; got != 200 {
		t.Fatalf("growth = %d, want highest 300 minus start 100 = 200", got)
	}
	if !h.stopped {
		t.Fatal("the sampler must end at the report")
	}
	b.mu.Unlock()
	h.Release()
}

// TestHeavyManyGoroutinesOneGrowing hammers the rule: many heavy jobs, at
// most one between grant and report at any moment, and all of them finish.
func TestHeavyManyGoroutinesOneGrowing(t *testing.T) {
	var ram fakeRAM
	ram.v.Store(100 << 30)
	ram.install(t)
	b := New(8)
	var mem fakeMem
	mem.install(b)

	const n = 40
	var growing, maxGrowing atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			h := b.AcquireHeavyNamed("map", "")
			cur := growing.Add(1)
			for {
				m := maxGrowing.Load()
				if cur <= m || maxGrowing.CompareAndSwap(m, cur) {
					break
				}
			}
			growing.Add(-1)
			h.DoneGrowing()
			h.Release()
		}()
	}
	wg.Wait()
	if got := maxGrowing.Load(); got > 1 {
		t.Fatalf("%d heavy jobs were growing at once, want at most 1", got)
	}
	if got := b.heldTokens(); got != 0 {
		t.Fatalf("held after all jobs = %d, want 0", got)
	}
}

// TestMemoryShortIsTheStartRuleMemoryHalf pins the warning answer: short
// means free memory at or below headroom + the kind's reserve, the same
// number the start rule uses; a gate that is off and a nil budget never warn.
func TestMemoryShortIsTheStartRuleMemoryHalf(t *testing.T) {
	var ram fakeRAM
	ram.install(t)
	var nilB *Budget
	if nilB.MemoryShort("map") {
		t.Fatal("a nil budget never warns")
	}
	b := New(4)
	ram.v.Store(DefaultHeadroom + FirstJobReserve) // exactly headroom + reserve: short (<=)
	if !b.MemoryShort("map") {
		t.Fatal("free memory at headroom + reserve must warn")
	}
	ram.v.Store(DefaultHeadroom + FirstJobReserve + 1)
	if b.MemoryShort("map") {
		t.Fatal("free memory above headroom + reserve must not warn")
	}
	b.SetHeadroom(0)
	ram.v.Store(1)
	if b.MemoryShort("map") {
		t.Fatal("a gate that is off never warns")
	}
}

// TestFirstReserveSetterChangesTheStartRule pins the "First-job reserve"
// setting: with a reserve of 0 a second heavy job of an unmeasured kind
// starts with free memory that the default 4 GiB reserve holds back; a
// LOWERING starts the job already waiting, the hold count follows, and
// MemoryShort answers with the same number.
func TestFirstReserveSetterChangesTheStartRule(t *testing.T) {
	var ram fakeRAM
	ram.v.Store(100 << 30)
	ram.install(t)
	b := New(4)
	var mem fakeMem
	mem.install(b)

	h1 := b.AcquireHeavyNamed("a", "") // "a" is measured below
	h1.DoneGrowing()
	ram.v.Store(DefaultHeadroom + FirstJobReserve/2) // under the default reserve of "b"
	if !b.MemoryShort("b") {
		t.Fatal("with the default reserve, this free memory must warn")
	}
	ch2 := startHeavy(b, "b")
	waitForParkers(t, b, 1, "heavy job b")
	if !neverDuring(ch2) {
		t.Fatal("heavy job b started under the default reserve")
	}
	if got := b.HoldCount(); got != 1 {
		t.Fatalf("HoldCount = %d, want 1 before the lowering", got)
	}

	b.SetFirstReserve(0) // lowering: the waiting job is looked at again now
	h2, ok := heavyStarted(ch2, arriveTimeout)
	if !ok || h2 == nil {
		t.Fatal("lowering the first-job reserve to 0 did not start the waiting job")
	}
	if got := b.HoldCount(); got != 0 {
		t.Fatalf("HoldCount = %d after the job started, want 0", got)
	}
	if b.MemoryShort("b") {
		t.Fatal("with a reserve of 0 and headroom + 2 GiB free, nothing is short")
	}
	ram.v.Store(DefaultHeadroom + 1)
	if b.MemoryShort("b") {
		t.Fatal("with a reserve of 0, free memory at headroom + 1 must not warn")
	}
	h1.Release()
	h2.Release()
}

// TestFirstReserveRaisingHoldsAgain: a raised reserve applies to the next
// grant and holds a new heavy job that the lower reserve admitted.
func TestFirstReserveRaisingHoldsAgain(t *testing.T) {
	var ram fakeRAM
	ram.v.Store(100 << 30)
	ram.install(t)
	b := New(4)
	var mem fakeMem
	mem.install(b)
	b.SetFirstReserve(0)

	h1 := b.AcquireHeavyNamed("a", "")
	h1.DoneGrowing()
	ram.v.Store(DefaultHeadroom + 1<<30) // 1 GiB above headroom
	h2, ok := heavyStarted(startHeavy(b, "b"), arriveTimeout)
	if !ok || h2 == nil {
		t.Fatal("with a reserve of 0, heavy job b must start with 1 GiB above headroom")
	}
	h2.DoneGrowing()
	b.SetFirstReserve(2 << 30) // raised: 1 GiB above headroom is no longer enough
	ch3 := startHeavy(b, "c")
	waitForParkers(t, b, 1, "heavy job c")
	if !neverDuring(ch3) {
		t.Fatal("heavy job c started under a raised first-job reserve")
	}
	if got := b.HoldCount(); got != 1 {
		t.Fatalf("HoldCount = %d, want 1: the raised reserve holds c", got)
	}
	ram.v.Store(DefaultHeadroom + 3<<30)
	b.SetFirstReserve(FirstJobReserve) // the default (4 GiB) is still above 3 GiB
	if !neverDuring(ch3) {
		t.Fatal("heavy job c started under the default reserve")
	}
	h1.Release()
	h2.Release()
	h3, ok := heavyStarted(ch3, arriveTimeout)
	if !ok || h3 == nil {
		t.Fatal("heavy job c did not start once the others released")
	}
	h3.Release()
}

// TestFirstReserveMeasuredKindUnaffected: a measured kind keeps its
// measured growth whatever the first-job reserve is.
func TestFirstReserveMeasuredKindUnaffected(t *testing.T) {
	var ram fakeRAM
	ram.v.Store(100 << 30)
	ram.install(t)
	b := New(4)
	var mem fakeMem
	mem.install(b)
	mem.v.Store(1000)

	h := b.AcquireHeavyNamed("map", "")
	mem.v.Store(1000 + 500)
	h.DoneGrowing()
	h.Release()
	for _, v := range []int64{0, 10 << 30} {
		b.SetFirstReserve(v)
		b.mu.Lock()
		if got := b.reserveLocked("map"); got != 500 {
			t.Fatalf("measured reserve with first-job reserve %d = %d, want 500", v, got)
		}
		b.mu.Unlock()
	}
}

// TestFirstReserveGetterDefaultClampAndNil: the default is FirstJobReserve,
// a negative value reads back as 0, and a nil budget is nil-safe.
func TestFirstReserveGetterDefaultClampAndNil(t *testing.T) {
	b := New(4)
	if got := b.FirstReserve(); got != FirstJobReserve {
		t.Fatalf("default FirstReserve = %d, want %d", got, FirstJobReserve)
	}
	b.SetFirstReserve(-5)
	if got := b.FirstReserve(); got != 0 {
		t.Fatalf("FirstReserve after -5 = %d, want 0", got)
	}
	b.SetFirstReserve(3 << 30)
	if got := b.FirstReserve(); got != 3<<30 {
		t.Fatalf("FirstReserve = %d, want 3 GiB", got)
	}
	var nilB *Budget
	nilB.SetFirstReserve(7)
	if got := nilB.FirstReserve(); got != FirstJobReserve {
		t.Fatalf("nil FirstReserve = %d, want the default", got)
	}
}
