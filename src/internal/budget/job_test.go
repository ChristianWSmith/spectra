package budget

// Pins for the memory allowance (job.go, owner's rule 2026-12-30): the
// no-double-count identity as a job grows, two starts in one grant pass,
// three renders on 12.5 GB free, low memory running one at a time, growth
// above the recorded peak for one type and for mixed types, the recording
// of a lone run, the starting values, the idle figure, setting lowered
// mid-run, cancel while waiting, release idempotence, and the running set.

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

const (
	gib     = int64(1 << 30)
	render  = KindMapDrawing
	kindX   = "x"
	kindY   = "y"
	settle  = 2 * time.Second
	pollGap = time.Millisecond
)

// fakeMem is the injected process-memory seam: the test moves it the way
// the heap moves (the sampler and the allowance read it).
type fakeMem struct{ v atomic.Uint64 }

func (f *fakeMem) install(b *Budget) {
	b.memory = func() uint64 { return f.v.Load() }
}

// allowance is available minus outstanding, under the mutex (the figure the
// start rule compares with headroom + placeholder).
func (b *Budget) allowance() int64 {
	b.mu.Lock()
	defer b.mu.Unlock()
	avail, _ := availableRAM()
	return avail - b.outstandingLocked()
}

// peakOf reads a kind's measured peak under the mutex.
func (b *Budget) peakOf(kind string) (int64, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	p, ok := b.peaks[kind]
	return p, ok
}

// waitPeak polls until kind's peak is want (or the watchdog fails).
func waitPeak(t *testing.T, b *Budget, kind string, want int64) {
	t.Helper()
	deadline := time.Now().Add(settle)
	for {
		if p, ok := b.peakOf(kind); ok && p == want {
			return
		}
		if time.Now().After(deadline) {
			p, ok := b.peakOf(kind)
			t.Fatalf("peak of %s = %d (set=%v), want %d", kind, p, ok, want)
		}
		time.Sleep(pollGap)
	}
}

// startGoroutine runs Acquire in a goroutine and returns its job channel.
func startGoroutine(b *Budget, kind, name string) <-chan *Job {
	ch := make(chan *Job, 1)
	go func() {
		j := mustAcquire(b, kind, name)
		ch <- j
	}()
	return ch
}

// jobWithin waits up to settle for a parked acquire to be granted.
func jobWithin(t *testing.T, ch <-chan *Job, what string) *Job {
	t.Helper()
	select {
	case j := <-ch:
		return j
	case <-time.After(settle):
		t.Fatalf("%s did not start", what)
	}
	return nil
}

// setup gives a budget with a fixed free memory and a pinned idle heap.
func setup(t *testing.T, size int, avail int64, idle uint64) (*Budget, *fakeMem, *fakeRAM) {
	t.Helper()
	ram := &fakeRAM{}
	ram.install(t)
	ram.v.Store(avail)
	var mem fakeMem
	mem.v.Store(idle)
	b := New(size)
	mem.install(b)
	b.interval = tick
	b.SetHeadroom(gib)
	return b, &mem, ram
}

// TestAllowanceIdentityAsJobGrows pins the no-double-count identity: as a
// render grows from idle to its placeholder, free memory falls by exactly the
// growth and the outstanding term falls by the same amount, so the allowance
// stays where the job was admitted.
func TestAllowanceIdentityAsJobGrows(t *testing.T) {
	b, mem, ram := setup(t, 4, 12*gib+gib/2, uint64(gib))
	j, ok := tryAcquireNil(b, render, "")
	if !ok {
		t.Fatal("the first render must start")
	}
	want := b.allowance()
	if want != 8*gib+gib/2 {
		t.Fatalf("allowance after the first start = %d, want 8.5 GiB (12.5 free - 4 GiB outstanding)", want)
	}
	for g := int64(0); g <= 4; g++ {
		mem.v.Store(uint64(gib + g*gib))
		ram.v.Store(12*gib + gib/2 - g*gib)
		if got := b.allowance(); got != want {
			t.Errorf("growth %d GiB: allowance = %d, want %d — the job's memory is counted twice", g, got, want)
		}
	}
	mem.v.Store(uint64(gib)) // give the memory back before the release, so no growth is recorded
	j.Release()
}

// TestTwoStartsInOnePass: two parked renders are granted in one pass, and the
// second sees the first's placeholder. With 9.5 GiB allowance both start; with
// 8.5 GiB only the first does, because the second's 4 GiB is already counted.
func TestTwoStartsInOnePass(t *testing.T) {
	for _, tc := range []struct {
		name     string
		avail    int64
		measured bool // a render peak is on record (4 GiB, the starting value's size)
		started  int
	}{
		{"unmeasured, 9.5 GiB: the first runs alone to be measured", 9*gib + gib/2, false, 1},
		{"unmeasured, 8.5 GiB: only the first", 8*gib + gib/2, false, 1},
		{"measured 4 GiB, 9.5 GiB allows both", 9*gib + gib/2, true, 2},
		{"measured 4 GiB, 8.5 GiB allows only the first", 8*gib + gib/2, true, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b, _, ram := setup(t, 4, gib/2, uint64(gib)) // low: the holder below is the only job
			if tc.measured {
				b.peaks[render] = 4 * gib
			}
			holder := mustAcquire(b, kindX, "")
			c1 := startGoroutine(b, render, "a")
			c2 := startGoroutine(b, render, "b")
			waitForParkers(t, b, 2, "two renders behind low memory")

			ram.v.Store(tc.avail) // the machine frees memory
			b.SetHeadroom(gib)    // one grant pass over both waiters
			got := 0
			deadline := time.After(holdWindow)
			var js []*Job
		wait:
			for {
				select {
				case j := <-c1:
					js = append(js, j)
					got++
				case j := <-c2:
					js = append(js, j)
					got++
				case <-deadline:
					break wait
				}
			}
			if got != tc.started {
				t.Fatalf("%d renders started in the pass, want %d", got, tc.started)
			}
			for _, j := range js {
				j.Release()
			}
			holder.Release()
		})
	}
}

// TestThreeRendersOnTwelveGiBFree: with a measured 4 GiB render peak and 12.5 GB free,
// two renders start at once and the third waits; it starts when one releases.
func TestThreeRendersOnTwelveGiBFree(t *testing.T) {
	b, _, _ := setup(t, 4, 12*gib+gib/2, uint64(gib))
	b.peaks[render] = 4 * gib // measured: renders start against their peak, not one at a time
	r1 := mustAcquire(b, render, "a")
	r2 := mustAcquire(b, render, "b")
	c3 := startGoroutine(b, render, "c")
	waitForParkers(t, b, 1, "the third render")
	if got := b.heldTokens(); got != 2 {
		t.Fatalf("held = %d, want 2 renders running", got)
	}
	r1.Release()
	r3 := jobWithin(t, c3, "the third render after one release")
	r2.Release()
	r3.Release()
}

// TestLowMemoryRunsOneAtATime: with free memory at the headroom, one job runs at
// a time, the next starts when the one before releases, and nothing deadlocks.
func TestLowMemoryRunsOneAtATime(t *testing.T) {
	b, _, _ := setup(t, 4, gib/2, uint64(gib))
	const n = 4
	var active, maxActive atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			j := mustAcquire(b, kindX, "")
			trackMax(&maxActive, active.Add(1))
			time.Sleep(5 * time.Millisecond)
			active.Add(-1)
			j.Release()
		}()
	}
	done := make(chan struct{})
	go func() { wg.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(settle * 5):
		t.Fatal("low memory deadlocked the jobs")
	}
	if got := maxActive.Load(); got != 1 {
		t.Errorf("max running at low memory = %d, want 1", got)
	}
}

// TestGrowthAboveRecordedPeakOneType: a lone job's growth is recorded for its
// kind while it runs (the raise rule) and at its release (the lone record).
func TestGrowthAboveRecordedPeakOneType(t *testing.T) {
	b, mem, _ := setup(t, 2, 12*gib, uint64(gib))
	j := mustAcquire(b, kindX, "")
	mem.v.Store(uint64(4 * gib)) // grew 3 GiB over idle
	waitPeak(t, b, kindX, 3*gib)
	mem.v.Store(uint64(5 * gib)) // above the recorded peak
	waitPeak(t, b, kindX, 4*gib)
	j.Release()
	waitPeak(t, b, kindX, 4*gib)
}

// TestGrowthMixedTypesRecordNothing: while two different kinds run, the growth
// is not recorded for either.
func TestGrowthMixedTypesRecordNothing(t *testing.T) {
	b, mem, _ := setup(t, 4, 12*gib, uint64(gib))
	x := mustAcquire(b, kindX, "")
	y := mustAcquire(b, kindY, "")
	mem.v.Store(uint64(7 * gib))
	time.Sleep(3 * sampleInterval)
	if _, ok := b.peakOf(kindX); ok {
		t.Error("kind x recorded a peak from a mixed run")
	}
	if _, ok := b.peakOf(kindY); ok {
		t.Error("kind y recorded a peak from a mixed run")
	}
	mem.v.Store(uint64(gib)) // the memory is back before the first release leaves y alone
	x.Release()
	y.Release()
}

// TestGrowthSameTypeSplitsOverCount: two jobs of one kind that grow together
// raise the kind's peak to the growth divided by the count, and the overlap
// records nothing more at release.
func TestGrowthSameTypeSplitsOverCount(t *testing.T) {
	b, mem, _ := setup(t, 4, 12*gib, uint64(gib))
	x1 := mustAcquire(b, kindX, "")
	x2 := mustAcquire(b, kindX, "")
	mem.v.Store(uint64(7 * gib)) // 6 GiB over idle, shared by two
	waitPeak(t, b, kindX, 3*gib)
	mem.v.Store(uint64(gib)) // back to idle before the first release leaves one job alone
	x1.Release()
	x2.Release()
	waitPeak(t, b, kindX, 3*gib)
}

// TestLoneRunRecordsOverIdle: a job that ran alone records its growth over idle,
// and a later first measurement replaces the starting value.
func TestLoneRunRecordsOverIdle(t *testing.T) {
	b, mem, _ := setup(t, 2, 12*gib, uint64(gib))
	j := mustAcquire(b, render, "de_dust2")
	mem.v.Store(uint64(3 * gib)) // 2 GiB over idle
	j.Release()
	if got := b.reserveLocked0(render); got != 2*gib {
		t.Errorf("render reserve after a 2 GiB lone run = %d, want 2 GiB (the measurement replaces the 4 GiB start)", got)
	}
}

// reserveLocked0 is the reserve read under the mutex, for the tests.
func (b *Budget) reserveLocked0(kind string) int64 {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.reserveLocked(kind)
}

// TestStartingValues pins the placeholders before any measurement: renders use
// the first-job reserve setting, demo imports and visibility their measured
// figures, any other kind none.
func TestStartingValues(t *testing.T) {
	b := New(1)
	if got := b.reserveLocked0(render); got != FirstJobReserve {
		t.Errorf("render start = %d, want FirstJobReserve %d", got, FirstJobReserve)
	}
	if got := b.reserveLocked0(KindDemoImport); got != 2*gib {
		t.Errorf("import start = %d, want 2 GiB", got)
	}
	if got := b.reserveLocked0(KindVisibility); got != 1717986918 {
		t.Errorf("visibility start = %d, want 1.6 GiB", got)
	}
	if got := b.reserveLocked0("other"); got != 0 {
		t.Errorf("unmeasured other kind start = %d, want 0", got)
	}
	b.SetFirstReserve(gib)
	if got := b.reserveLocked0(render); got != gib {
		t.Errorf("render start after SetFirstReserve(1 GiB) = %d, want 1 GiB", got)
	}
}

// TestIdleIsTheLowerOfTheLastSampleAndNow pins the idle figure: when the last
// job ends the memory is sampled, and the next first start uses the lower of
// that sample and the current reading.
func TestIdleIsTheLowerOfTheLastSampleAndNow(t *testing.T) {
	b, mem, _ := setup(t, 2, 12*gib, uint64(gib))
	j := mustAcquire(b, kindX, "")
	j.Release() // the last job ends: idle is sampled at 1 GiB
	mem.v.Store(uint64(2 * gib))
	k := mustAcquire(b, kindX, "")
	b.mu.Lock()
	idle := b.idle
	b.mu.Unlock()
	if idle != gib {
		t.Errorf("idle at the next start = %d, want the lower sample 1 GiB", idle)
	}
	k.Release()
}

// TestSettingLoweredMidRunStartsTheWaiter: a render held by its reserve starts
// when the setting drops, without any release.
func TestSettingLoweredMidRunStartsTheWaiter(t *testing.T) {
	b, _, _ := setup(t, 4, 4*gib+gib/2, uint64(gib))
	holder := mustAcquire(b, kindX, "")
	c := startGoroutine(b, render, "waiting")
	waitForParkers(t, b, 1, "the render behind its 4 GiB reserve")
	b.SetFirstReserve(0)
	j := jobWithin(t, c, "the render after the setting dropped")
	j.Release()
	holder.Release()
}

// TestCancelWhileWaitingGivesUp: a parked render whose done fires gives the wait
// up, holds no token, and leaves no entry in the queue.
func TestCancelWhileWaitingGivesUp(t *testing.T) {
	b, _, _ := setup(t, 4, 4*gib+gib/2, uint64(gib))
	holder := mustAcquire(b, kindX, "")
	done := make(chan struct{})
	res := make(chan bool, 1)
	go func() {
		_, ok := b.Acquire(done, render, "waiting")
		res <- ok
	}()
	waitForParkers(t, b, 1, "the cancellable render")
	close(done)
	select {
	case ok := <-res:
		if ok {
			t.Error("a cancelled wait reported a grant")
		}
	case <-time.After(settle):
		t.Fatal("the cancelled wait never returned")
	}
	if got := b.heldTokens(); got != 1 {
		t.Errorf("held = %d after the cancel, want 1 (the holder only)", got)
	}
	if got := parkedWaiters(b); got != 0 {
		t.Errorf("parked = %d after the cancel, want 0", got)
	}
	if got := b.HoldCount(); got != 0 {
		t.Errorf("HoldCount() = %d after the cancel, want 0", got)
	}
	holder.Release()
}

// TestReleaseIsIdempotent: a second Release of the same job gives back no extra
// token and does not start a waiter twice.
func TestReleaseIsIdempotent(t *testing.T) {
	b, _, _ := setup(t, 1, 12*gib, uint64(gib))
	a := mustAcquire(b, kindX, "")
	c := startGoroutine(b, kindX, "")
	waitForParkers(t, b, 1, "the second job")
	a.Release()
	a.Release()
	w := jobWithin(t, c, "the waiter")
	if got := b.heldTokens(); got != 1 {
		t.Errorf("held = %d after a double release, want 1 (the waiter only)", got)
	}
	w.Release()
	w.Release()
	if got := b.heldTokens(); got != 0 {
		t.Errorf("held = %d after all releases, want 0", got)
	}
	var nilJob *Job
	nilJob.Release()
}

// TestMemoryShortUsesTheAllowance: the warning reads the allowance, so with a
// render already running its placeholder counts too.
func TestMemoryShortUsesTheAllowance(t *testing.T) {
	b, _, ram := setup(t, 4, 4*gib, uint64(gib))
	if !b.MemoryShort(render) {
		t.Error("4 GiB free with nothing running: short for a 4 GiB render (4 <= 1 + 4)")
	}
	ram.v.Store(6 * gib)
	if b.MemoryShort(render) {
		t.Error("6 GiB free with nothing running: not short")
	}
	j := mustAcquire(b, render, "a")
	if !b.MemoryShort(render) {
		t.Error("6 GiB free with a render running: its 4 GiB placeholder leaves 2 GiB, which is short")
	}
	j.Release()
}
