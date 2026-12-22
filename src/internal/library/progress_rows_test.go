package library

import (
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ChristianWSmith/spectra/internal/models"
)

// jobProgressRecorder returns an Emit hook that records every
// spectra:job-progress payload, and a snapshot function for the test to read.
func jobProgressRecorder() (func(name string, data any), func() []JobProgressEvent) {
	var mu sync.Mutex
	var seen []JobProgressEvent
	emit := func(name string, data any) {
		if ev, ok := data.(JobProgressEvent); ok && name == EventJobProgress {
			mu.Lock()
			seen = append(seen, ev)
			mu.Unlock()
		}
	}
	snap := func() []JobProgressEvent {
		mu.Lock()
		defer mu.Unlock()
		return append([]JobProgressEvent(nil), seen...)
	}
	return emit, snap
}

// TestAnalyzeFinalPointOnce pins that an import writes exactly one 100% analyze
// point: the compute pass's final point, sent before the post-analysis work
// (the "finishing" dwell), never a second one after it.
func TestAnalyzeFinalPointOnce(t *testing.T) {
	emit, snap := jobProgressRecorder()
	im, st := newTestImporterEmit(t, fakeParse, emit)
	jobID := im.Enqueue([]string{writeDemo(t, "finalonce.dem", strings.Repeat("demo-bytes ", 4096))})[0]
	waitStatus(t, st, jobID, models.JobDone)

	var finals int
	for _, ev := range snap() {
		if ev.JobID == jobID && ev.Stage == models.StageAnalyze && ev.StagePoint == 1 {
			finals++
		}
	}
	if finals != 1 {
		t.Errorf("analyze wrote %d points at 100%%, want exactly 1", finals)
	}
}

// TestProgressCarriesMatchIDAfterCreate pins that once the import's match row
// exists, every later point of the job carries its match id (the job id stays
// the row key). Points before the match row (queued, hash, copy) carry 0.
func TestProgressCarriesMatchIDAfterCreate(t *testing.T) {
	emit, snap := jobProgressRecorder()
	im, st := newTestImporterEmit(t, fakeParse, emit)
	jobID := im.Enqueue([]string{writeDemo(t, "matchid.dem", strings.Repeat("demo-bytes ", 4096))})[0]
	job := waitStatus(t, st, jobID, models.JobDone)
	if job.MatchID == 0 {
		t.Fatal("finished import has no match id")
	}

	after := map[string]bool{models.StageParse: true, models.StageSidecar: true, models.StageStore: true, models.StageDetails: true, models.StageAnalyze: true}
	var checked int
	for _, ev := range snap() {
		if ev.JobID != jobID || !after[ev.Stage] {
			continue
		}
		checked++
		if ev.MatchID != job.MatchID {
			t.Errorf("stage %q point carries match %d, want %d", ev.Stage, ev.MatchID, job.MatchID)
		}
	}
	if checked == 0 {
		t.Fatal("no post-create progress points to check")
	}
}

// TestTrailingWriteDeliversLastThrottledPoint pins the throttle's trailing
// write: a byte point dropped inside the interval is not lost. The last dropped
// value reaches the bar after the interval, values never go backward, and a
// stage's 0 or 1 point goes out at once instead of waiting for the interval.
func TestTrailingWriteDeliversLastThrottledPoint(t *testing.T) {
	var mu sync.Mutex
	var points []JobProgressEvent
	count := func() int {
		mu.Lock()
		defer mu.Unlock()
		return len(points)
	}
	lastStagePoint := func() float64 {
		mu.Lock()
		defer mu.Unlock()
		return points[len(points)-1].StagePoint
	}
	im, _ := newTestImporterEmit(t, fakeParse, func(name string, data any) {
		if ev, ok := data.(JobProgressEvent); ok && name == EventJobProgress && ev.Stage == models.StageParse {
			mu.Lock()
			points = append(points, ev)
			mu.Unlock()
		}
	})
	const interval = 30 * time.Millisecond
	rep := &progressReporter{im: im, plan: models.StageRanges(false), interval: interval}
	defer rep.close()
	rep.emit(models.StageParse, 0)
	rep.progress(models.StageParse, 0.2)  // first tick of the stage: written
	rep.progress(models.StageParse, 0.5)  // inside the interval: dropped
	rep.progress(models.StageParse, 0.78) // dropped; the latest dropped value

	deadline := time.Now().Add(2 * time.Second)
	for count() < 3 && time.Now().Before(deadline) {
		time.Sleep(2 * time.Millisecond)
	}
	if got := lastStagePoint(); got != 0.78 {
		t.Fatalf("last parse point = %v, want the latest dropped value 0.78 delivered", got)
	}

	mu.Lock()
	var last float64
	for _, ev := range points {
		if ev.Progress < last {
			t.Errorf("progress walked back: %v -> %v", last, ev.Progress)
		}
		last = ev.Progress
		if ev.StagePoint == 0.5 {
			t.Errorf("dropped value 0.5 was delivered; only the latest dropped value should land")
		}
	}
	mu.Unlock()

	// A stage's final point is never delayed by a waiting trailing value.
	rep.progress(models.StageParse, 0.9) // dropped, waits for the interval
	rep.emit(models.StageParse, 1)       // the final point goes straight out
	if got := lastStagePoint(); got != 1 {
		t.Errorf("final point = %v, want 1 written at once", got)
	}
	n := count()

	// After close, a waiting point is dropped and nothing fires later.
	rep.progress(models.StageParse, 0.95)
	rep.close()
	time.Sleep(3 * interval)
	if count() != n {
		t.Errorf("a point was written after close: %d -> %d events", n, count())
	}
}
