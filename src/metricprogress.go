package main

import (
	"sync"
	"time"

	"github.com/ChristianWSmith/spectra/internal/metrics"
	"github.com/wailsapp/wails/v3/pkg/application"
)

// The metric progress events (internal/metrics ProgressSink, reported by the
// read gate while a value read computes a metric's units):
//
//	metric-progress — progress ONLY: {metricId, stage, done, total}, the
//	  units a metric has settled over the units the read planned for it.
//	  It changes no row, so services.js never flushes the read cache on it.
//	metric-done     — the DATA change and the close: {metricIds} names the
//	  metrics whose progress the read reported. services.js flushes the read
//	  cache on it and clears only those ids' progress entries.
const (
	eventMetricProgress = "spectra:metric-progress"
	eventMetricDone     = "spectra:metric-done"
)

// metricProgressMinInterval throttles spectra:metric-progress to at most one
// per metric per 100 ms, the cadence of heatmapProgressMinInterval.
const metricProgressMinInterval = 100 * time.Millisecond

// MetricProgressEvent is the payload of spectra:metric-progress.
type MetricProgressEvent struct {
	MetricID int64  `json:"metricId"`
	Stage    string `json:"stage"`
	Done     int    `json:"done"`
	Total    int    `json:"total"`
}

// MetricDoneEvent is the payload of spectra:metric-done.
type MetricDoneEvent struct {
	MetricIDs []int64 `json:"metricIds"`
}

// metricProgressThrottle is the one emitter behind the metric progress sink.
// Per metric it passes at most one progress event per window, with two
// never-throttled exemptions: a stage change (the chip must switch phases at
// once) and the closing report (total > 0 && done >= total, so the bar lands on
// the end). A dropped report is kept as the metric's pending event and flushed
// when the window ends, so the last figure is never lost. done flushes a
// metric's pending event before it names the metric as finished.
type metricProgressThrottle struct {
	window time.Duration
	emit   func(name string, payload any)
	// after schedules f once d has passed; production uses time.AfterFunc.
	// The tests inject their own scheduler and clock.
	after func(d time.Duration, f func())
	now   func() time.Time

	mu    sync.Mutex
	state map[int64]*metricProgressState
}

type metricProgressState struct {
	emitted bool
	at      time.Time
	stage   string
	armed   bool
	pending *MetricProgressEvent
}

func newMetricProgressThrottle(window time.Duration, emit func(name string, payload any)) *metricProgressThrottle {
	return &metricProgressThrottle{
		window: window,
		emit:   emit,
		after:  func(d time.Duration, f func()) { time.AfterFunc(d, f) },
		now:    time.Now,
		state:  map[int64]*metricProgressState{},
	}
}

// progress takes one report from the read gate.
func (t *metricProgressThrottle) progress(ev MetricProgressEvent) {
	t.mu.Lock()
	defer t.mu.Unlock()
	now := t.now()
	st := t.state[ev.MetricID]
	if st == nil {
		st = &metricProgressState{}
		t.state[ev.MetricID] = st
	}
	complete := ev.Total > 0 && ev.Done >= ev.Total
	if st.emitted && st.stage == ev.Stage && !complete && now.Sub(st.at) < t.window {
		held := ev
		st.pending = &held
		if !st.armed {
			st.armed = true
			id := ev.MetricID
			t.after(t.window-now.Sub(st.at), func() { t.flush(id) })
		}
		return
	}
	st.pending = nil
	st.emitted, st.at, st.stage = true, now, ev.Stage
	t.emit(eventMetricProgress, ev)
}

// flush emits a metric's pending report when its window ends.
func (t *metricProgressThrottle) flush(id int64) {
	t.mu.Lock()
	defer t.mu.Unlock()
	st, ok := t.state[id]
	if !ok {
		return
	}
	st.armed = false
	t.emitPendingLocked(id, st)
}

// emitPendingLocked emits a metric's held report, if any. t.mu is held.
func (t *metricProgressThrottle) emitPendingLocked(id int64, st *metricProgressState) {
	if st.pending == nil {
		return
	}
	st.at = t.now()
	t.emit(eventMetricProgress, *st.pending)
	st.pending = nil
}

// done flushes the named metrics' held reports, then emits the closing
// spectra:metric-done that names them, and forgets their throttle state.
func (t *metricProgressThrottle) done(ids []int64) {
	t.mu.Lock()
	defer t.mu.Unlock()
	for _, id := range ids {
		if st, ok := t.state[id]; ok {
			t.emitPendingLocked(id, st)
			delete(t.state, id)
		}
	}
	t.emit(eventMetricDone, MetricDoneEvent{MetricIDs: ids})
}

// metricProgressSink is the read gate's progress sink for the app: the
// throttled emitter over app.Event. A nil app (no window) reports nothing.
func metricProgressSink(app *application.App) metrics.ProgressSink {
	if app == nil {
		return metrics.ProgressSink{}
	}
	t := newMetricProgressThrottle(metricProgressMinInterval, func(name string, payload any) {
		app.Event.Emit(name, payload)
	})
	return metrics.ProgressSink{
		Progress: func(id int64, stage string, done, total int) {
			t.progress(MetricProgressEvent{MetricID: id, Stage: stage, Done: done, Total: total})
		},
		Done: t.done,
	}
}
