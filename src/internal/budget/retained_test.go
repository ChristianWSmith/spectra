package budget

// Pins for the accounting of memory that Go holds free but has not returned to
// the OS (owner's allowance rule, 2026-12-30): it is available to the next job,
// it is not the job's memory, and a finished job's leftovers never raise a
// survivor's recorded peak.

import (
	"testing"
	"time"
)

// retainedSetup is setup with the free-heap seam injected too.
func retainedSetup(t *testing.T, size int, avail int64, idle uint64) (*Budget, *fakeMem, *fakeRAM, *fakeMem) {
	t.Helper()
	b, mem, ram := setup(t, size, avail, idle)
	var free fakeMem
	b.retained = func() uint64 { return free.v.Load() }
	return b, mem, ram, &free
}

// TestRetainedFreeHeapIsAvailableToTheNextJob: a finished job left 2 GiB of free
// heap that Go still holds. MemAvailable is 2 GiB, so a 2.2 GiB job does not fit
// on the platform figure alone, but the free heap is reused without new memory.
// The job starts while another job runs.
func TestRetainedFreeHeapIsAvailableToTheNextJob(t *testing.T) {
	b, mem, _, free := retainedSetup(t, 4, 2*gib, uint64(gib))
	b.peaks[kindX] = 2*gib + gib/5
	free.v.Store(uint64(2 * gib))
	mem.v.Store(uint64(gib))
	j, ok := b.Acquire(nil, kindY, "")
	if !ok {
		t.Fatal("first job must start")
	}
	defer j.Release()
	ch := startGoroutine(b, kindX, "")
	select {
	case got := <-ch:
		if got == nil {
			t.Fatal("job not admitted")
		}
		got.Release()
	case <-time.After(settle):
		t.Fatal("a 2.2 GiB job was held although 2 GiB of free heap plus 2 GiB available covers it")
	}
}

// TestFinishedJobsFreeHeapNotChargedToSurvivors: two jobs of one kind run; one
// finishes and leaves 2 GiB of free heap; the survivor grows 0.5 GiB. The
// recorded peak of the kind must be the survivor's growth, not the leftovers
// split over it.
func TestFinishedJobsFreeHeapNotChargedToSurvivors(t *testing.T) {
	b, mem, _, free := retainedSetup(t, 4, 12*gib, uint64(gib))
	a, _ := b.Acquire(nil, kindX, "")
	c, _ := b.Acquire(nil, kindX, "")
	mem.v.Store(uint64(gib + 3*gib)) // both jobs took 3 GiB together
	a.Release()                      // A's 2 GiB become free heap, not in use
	free.v.Store(uint64(2 * gib))
	mem.v.Store(uint64(gib + gib/2)) // in use: idle + the survivor's 0.5 GiB
	b.mu.Lock()
	b.observeLocked(b.read()) // the survivor's sample, as the sampler takes it
	b.mu.Unlock()
	c.Release()
	// The survivor's reading is after a release, so it is not recorded at all
	// (the contaminated window); a recorded value must still not carry the leftovers.
	p, ok := b.peakOf(kindX)
	if ok && p > gib {
		t.Fatalf("peak of %s = %d bytes: the finished job's free heap was charged to the survivor", kindX, p)
	}
}

// TestCleanMeasurementReplacesAnOverlappedReading: a reading taken while jobs
// overlapped (only raised) was too high. A job that then held the machine alone
// is the clean measure and replaces it, so the recorded peak corrects itself.
func TestCleanMeasurementReplacesAnOverlappedReading(t *testing.T) {
	b, mem, _, _ := retainedSetup(t, 4, 12*gib, uint64(gib))
	b.mu.Lock()
	b.peaks[kindX] = 3 * gib // an earlier overlapped reading, too high
	b.mu.Unlock()
	j, _ := b.Acquire(nil, kindX, "")
	mem.v.Store(uint64(gib + gib))
	j.Release()
	waitPeak(t, b, kindX, gib)
}

// TestNoSampleRecordedAfterARelease: a survivor of a release carries the
// finished job's live caches, so its readings are not recorded until idle is
// resampled. The clean window before the release is kept; a job that then runs
// alone from the fresh baseline records its own growth.
func TestNoSampleRecordedAfterARelease(t *testing.T) {
	b, mem, _, _ := retainedSetup(t, 4, 12*gib, uint64(gib))
	a, _ := b.Acquire(nil, kindX, "")
	mem.v.Store(uint64(gib + gib)) // clean window: 1 GiB growth alone
	b.mu.Lock()
	b.observeLocked(b.read())
	b.mu.Unlock()
	if p, _ := b.peakOf(kindX); p != gib {
		t.Fatalf("clean window peak = %d, want 1 GiB", p)
	}
	c, _ := b.Acquire(nil, kindX, "")
	a.Release() // dirty: the survivor now carries a's caches
	mem.v.Store(uint64(gib + 3*gib))
	b.mu.Lock()
	b.observeLocked(b.read())
	b.mu.Unlock()
	if p, _ := b.peakOf(kindX); p != gib {
		t.Fatalf("contaminated reading recorded: peak = %d, want 1 GiB kept", p)
	}
	mem.v.Store(uint64(gib)) // idle back to baseline before the last release samples it
	c.Release()
	d, _ := b.Acquire(nil, kindX, "") // fresh baseline: alone again
	mem.v.Store(uint64(gib + gib/2))
	d.Release()
	waitPeak(t, b, kindX, gib/2)
}
