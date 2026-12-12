package main

import (
	"testing"
	"time"
)

// metricProgressRec is a throttle wired to a recorder, a fake clock and a
// scheduler the test fires by hand, so the window is pinned without the real
// clock.
type metricProgressRec struct {
	t         *testing.T
	now       time.Time
	events    []recordedEvent
	scheduled []func()
	th        *metricProgressThrottle
}

type recordedEvent struct {
	name    string
	payload any
}

func newMetricProgressRec(t *testing.T, window time.Duration) *metricProgressRec {
	r := &metricProgressRec{t: t, now: time.Unix(1000, 0)}
	r.th = newMetricProgressThrottle(window, func(name string, payload any) {
		r.events = append(r.events, recordedEvent{name, payload})
	})
	r.th.now = func() time.Time { return r.now }
	r.th.after = func(_ time.Duration, f func()) { r.scheduled = append(r.scheduled, f) }
	return r
}

// fireScheduled runs the scheduled flushes, as the window ending would.
func (r *metricProgressRec) fireScheduled() {
	pending := r.scheduled
	r.scheduled = nil
	for _, f := range pending {
		f()
	}
}

func (r *metricProgressRec) progressEvents() []MetricProgressEvent {
	var out []MetricProgressEvent
	for _, e := range r.events {
		if e.name == eventMetricProgress {
			out = append(out, e.payload.(MetricProgressEvent))
		}
	}
	return out
}

// Within one window a metric passes its first report and drops the middle
// ones, holds the last, and the window's end flushes that last figure. A
// stage change and the closing report pass at once, even inside the window.
func TestMetricProgressThrottleDropsInsideTheWindowAndFlushesTheLast(t *testing.T) {
	r := newMetricProgressRec(t, 100*time.Millisecond)
	const id = 7
	r.th.progress(MetricProgressEvent{MetricID: id, Stage: "compute", Done: 0, Total: 5})
	r.now = r.now.Add(10 * time.Millisecond)
	r.th.progress(MetricProgressEvent{MetricID: id, Stage: "compute", Done: 1, Total: 5})
	r.now = r.now.Add(10 * time.Millisecond)
	r.th.progress(MetricProgressEvent{MetricID: id, Stage: "compute", Done: 2, Total: 5})

	got := r.progressEvents()
	if len(got) != 1 || got[0].Done != 0 {
		t.Fatalf("inside the window: emitted %+v, want only the first report", got)
	}
	r.fireScheduled()
	got = r.progressEvents()
	if len(got) != 2 || got[1].Done != 2 {
		t.Fatalf("after the window: emitted %+v, want the held last report (done 2)", got)
	}

	r.now = r.now.Add(10 * time.Millisecond)
	r.th.progress(MetricProgressEvent{MetricID: id, Stage: "store", Done: 2, Total: 5})
	if n := len(r.progressEvents()); n != 3 || r.progressEvents()[2].Stage != "store" {
		t.Fatalf("a stage change inside the window was throttled: %d events", n)
	}

	r.th.progress(MetricProgressEvent{MetricID: id, Stage: "store", Done: 5, Total: 5})
	if n := len(r.progressEvents()); n != 4 {
		t.Fatalf("the closing report was throttled: %d events, want 4", n)
	}
}

// A window passes once it has elapsed: a report after 100 ms is emitted
// straight away, never held.
func TestMetricProgressThrottlePassesAfterTheWindow(t *testing.T) {
	r := newMetricProgressRec(t, 100*time.Millisecond)
	const id = 3
	r.th.progress(MetricProgressEvent{MetricID: id, Stage: "compute", Done: 0, Total: 9})
	r.now = r.now.Add(100 * time.Millisecond)
	r.th.progress(MetricProgressEvent{MetricID: id, Stage: "compute", Done: 1, Total: 9})
	if got := r.progressEvents(); len(got) != 2 || got[1].Done != 1 {
		t.Fatalf("after the window: %+v, want two events", got)
	}
	if len(r.scheduled) != 0 {
		t.Fatalf("a report that passed scheduled a flush")
	}
}

// done flushes the named metrics' held reports before it closes them, names
// only those metrics, and forgets their throttle state so a later read starts
// fresh. Another metric's held report is left alone.
func TestMetricProgressDoneFlushesAndNamesOnlyItsMetrics(t *testing.T) {
	r := newMetricProgressRec(t, 100*time.Millisecond)
	r.th.progress(MetricProgressEvent{MetricID: 1, Stage: "compute", Done: 0, Total: 4})
	r.th.progress(MetricProgressEvent{MetricID: 1, Stage: "compute", Done: 3, Total: 4})
	r.th.progress(MetricProgressEvent{MetricID: 2, Stage: "compute", Done: 0, Total: 2})
	r.th.progress(MetricProgressEvent{MetricID: 2, Stage: "compute", Done: 1, Total: 2})

	r.th.done([]int64{1})
	n := len(r.events)
	last := r.events[n-1]
	if last.name != eventMetricDone {
		t.Fatalf("the last event is %q, want the done event", last.name)
	}
	if ids := last.payload.(MetricDoneEvent).MetricIDs; len(ids) != 1 || ids[0] != 1 {
		t.Fatalf("done names %v, want [1]", ids)
	}
	if p := r.events[n-2]; p.name != eventMetricProgress || p.payload.(MetricProgressEvent).Done != 3 {
		t.Fatalf("metric 1's held report (done 3) was not flushed before done: %+v", p)
	}

	// Metric 2 keeps its held report until its own window ends.
	r.fireScheduled()
	found := false
	for _, e := range r.events[n:] {
		if e.name == eventMetricProgress && e.payload.(MetricProgressEvent).MetricID == 2 {
			found = true
		}
	}
	if !found {
		t.Fatalf("metric 2's held report was dropped by another metric's done")
	}

	// After done, metric 1 is forgotten: its next report passes at once.
	r.th.progress(MetricProgressEvent{MetricID: 1, Stage: "compute", Done: 0, Total: 4})
	if got := r.events[len(r.events)-1]; got.name != eventMetricProgress {
		t.Fatalf("a read after done was throttled against the closed read: %+v", got)
	}
}

// The closing done still fires when no report was held: an empty set of
// pending reports costs nothing, and the event names what the read reported.
func TestMetricProgressDoneWithNothingHeld(t *testing.T) {
	r := newMetricProgressRec(t, 100*time.Millisecond)
	r.th.progress(MetricProgressEvent{MetricID: 5, Stage: "compute", Done: 1, Total: 1})
	r.th.done([]int64{5})
	if len(r.events) != 2 || r.events[1].name != eventMetricDone {
		t.Fatalf("events %+v, want one progress then one done", r.events)
	}
}
