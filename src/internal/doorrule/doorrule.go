// Package doorrule is the door state rule: it turns one match's RAW door facts
// (what the demo showed: pose runs, entity deletions, model handles, round
// bounds) into the door tracks the sight-line occluder and the replay read.
// The import stores the facts; analysis (encbuild) and the replay producer
// apply Derive. Pure: no demo, no store, no sidecar.
//
// The rule's two judgements, both documented where they are applied:
//   - Gone: a deletion is a destruction unless it sits at a round boundary's
//     churn (nearBound) or is one door of a round end's teardown (teardown).
//   - Damaged: the model handle differs from the one the entity was created
//     with (per entity generation) and the span ends at the handle's return,
//     the deletion or the respawn; a round start clamps it (the doors are
//     recreated there), a round end alone does not.
package doorrule

import (
	"sort"

	"github.com/ChristianWSmith/spectra/internal/encounter"
	"github.com/ChristianWSmith/spectra/internal/thresholds"
)

// RuleVersion is the door state rule's version: bump it when Derive's output
// changes for the same facts. The replay stream's fingerprint folds it in
// (library streamInputs.DoorRule).
//
// PRE-RELEASE FREEZE (owner, 2026-12-14): frozen at 1 until the first release — NO
// contract version is ever bumped pre-release (developer data is disposable; wipe and
// re-import instead of declaring staleness). After 1.0, bump it when Derive's output
// changes for the same facts.
const RuleVersion = 1

// EventKind is one raw door observation kind other than a pose run.
type EventKind int

const (
	// Absent: the entity was deleted from the demo's entity stream (a DELETE,
	// not a PVS exit: an entity out of the PVS stays in the stream).
	Absent EventKind = iota
	// Model: the entity's body model handle was observed at Tick.
	Model
)

// Event is one raw door observation in tick order within its track.
type Event struct {
	Tick   int
	Kind   EventKind
	Handle uint64 // Model: the body model handle (compared for equality only)
	// First marks a Model that is the first handle of a new entity generation
	// (the entity's creation baseline, or a new index carrying the door).
	First bool
}

// Track is one physical door's raw facts.
type Track struct {
	Class  string
	Origin [3]float64
	// Runs are the pose runs as observed (InPVS, frame-contiguous).
	Runs   []encounter.DoorRun
	Events []Event
}

// Facts is one match's raw door facts.
type Facts struct {
	// Starts and Ends are the RoundStart and RoundEnd ticks, warmup included.
	Starts []int
	Ends   []int
	// EndTick is the parse's last frame tick: a span still open there ends at
	// EndTick+1.
	EndTick int
	Tracks  []Track
}

// Derive applies the door state rule to the raw facts. The output tracks keep
// the facts' track order; Runs are sorted by Start.
func Derive(f Facts) []encounter.DoorTrack {
	starts := append([]int(nil), f.Starts...)
	ends := append([]int(nil), f.Ends...)
	sort.Ints(starts)
	sort.Ints(ends)
	bounds := append(append([]int(nil), starts...), ends...)
	sort.Ints(bounds)

	out := make([]encounter.DoorTrack, len(f.Tracks))
	spans := make([][]encounter.DoorSpan, len(out))
	dmg := make([][]encounter.DoorSpan, len(out))
	var onsets []int
	for i, tr := range f.Tracks {
		runs := append([]encounter.DoorRun(nil), tr.Runs...)
		sort.SliceStable(runs, func(a, b int) bool { return runs[a].Start < runs[b].Start })
		out[i] = encounter.DoorTrack{Class: tr.Class, Origin: tr.Origin, Runs: runs}
		spans[i] = goneSpans(tr.Events, runs, f.EndTick)
		dmg[i] = damagedSpans(tr.Events, f.EndTick)
		for _, g := range spans[i] {
			onsets = append(onsets, g.Start)
		}
	}
	sort.Ints(onsets)
	for i := range out {
		// A damaged span ends at the door's destruction, deletion or respawn;
		// it is clamped only at round starts, where the doors are recreated.
		for _, g := range dmg[i] {
			if g.End <= g.Start {
				continue
			}
			for _, b := range starts {
				if b > g.Start {
					g.End = min(g.End, b)
					break
				}
			}
			out[i].Damaged = append(out[i].Damaged, g)
		}
		for _, g := range spans[i] {
			if g.End <= g.Start || nearBound(starts, g.Start, thresholds.DoorBoundaryWindow) || teardown(ends, onsets, g.Start) {
				continue
			}
			for _, b := range bounds {
				if b > g.Start {
					g.End = min(g.End, b)
					break
				}
			}
			out[i].Gone = append(out[i].Gone, g)
		}
	}
	return out
}

// goneSpans returns each deletion's destroyed span: it opens at the deletion
// and closes at the door's next observed run (the next run start at or after
// the deletion), or at EndTick+1 when the door is never seen again. A deletion
// at or before the closing run's start while a span is open is the same
// destruction (the original observation order: deletions precede observations
// within a frame), so it opens nothing.
func goneSpans(events []Event, runs []encounter.DoorRun, endTick int) []encounter.DoorSpan {
	var out []encounter.DoorSpan
	closedAt := -1 // the close tick of the last span; -1 before any span
	for _, ev := range events {
		if ev.Kind != Absent {
			continue
		}
		if len(out) > 0 && ev.Tick <= closedAt {
			continue
		}
		end := endTick + 1
		for _, r := range runs {
			if r.Start >= ev.Tick {
				end = r.Start
				break
			}
		}
		out = append(out, encounter.DoorSpan{Start: ev.Tick, End: end})
		closedAt = end
	}
	return out
}

// damagedSpans returns the spans the door's model was not its creation
// baseline. The span opens at the first differing handle and closes when the
// handle returns to the baseline, at a deletion, or at a new generation's
// baseline. A span still open at the parse's end ends at EndTick+1.
func damagedSpans(events []Event, endTick int) []encounter.DoorSpan {
	var out []encounter.DoorSpan
	from := -1
	var base uint64
	closeAt := func(tick int) {
		if from >= 0 {
			out = append(out, encounter.DoorSpan{Start: from, End: tick})
			from = -1
		}
	}
	for _, ev := range events {
		switch {
		case ev.Kind == Absent:
			closeAt(ev.Tick)
		case ev.First:
			base = ev.Handle
			closeAt(ev.Tick)
		case ev.Handle != base:
			if from < 0 {
				from = ev.Tick
			}
		default:
			closeAt(ev.Tick)
		}
	}
	if from >= 0 {
		out = append(out, encounter.DoorSpan{Start: from, End: endTick + 1})
	}
	return out
}

// nearBound reports whether tick lies within window ticks of a bound.
func nearBound(bounds []int, tick, window int) bool {
	for _, b := range bounds {
		if tick-b <= window && b-tick <= window {
			return true
		}
	}
	return false
}

// teardown reports whether a deletion just after a round end is that round's
// teardown: the doors go at the round end together, so a deletion within the
// window after an end is churn when at least two doors' deletions fall in
// that window. A lone deletion there is one door going and stays.
func teardown(ends, onsets []int, tick int) bool {
	if !afterBound(ends, tick) {
		return false
	}
	n := 0
	for _, o := range onsets {
		if o >= tick-thresholds.DoorBoundaryWindow && o <= tick+thresholds.DoorBoundaryWindow && afterBound(ends, o) {
			n++
		}
	}
	return n >= 2
}

// afterBound reports whether tick falls within DoorBoundaryWindow after a bound.
func afterBound(bounds []int, tick int) bool {
	for _, b := range bounds {
		if tick >= b && tick-b <= thresholds.DoorBoundaryWindow {
			return true
		}
	}
	return false
}
