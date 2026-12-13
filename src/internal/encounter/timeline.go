package encounter

// ApplyTimeline applies the timeline rules to a built window set, in this order:
//
//  1. Gap tolerance (GapTicks > 0): consecutive windows of the same round and
//     pair are merged when the invisible ticks between them, next.Start -
//     prev.End - 1, are at most GapTicks. The merged window spans both and keeps
//     the samples of both; the ticks of the gap carry no sample (they were not
//     visible). 0 means off: nothing is bridged.
//  2. Max distance (MaxDistance > 0): a sample whose world positions (feet, the
//     trade rule's distance) are farther apart than MaxDistance units is dropped.
//     A window splits into the maximal runs of in-range samples, each run a
//     window spanning its first to its last sample tick. 0 means off.
//  3. Minimum visible duration (MinTicks > 0): a window spanning fewer than
//     MinTicks ticks (End - Start + 1) is dropped with its encounters. 0 means off.
//
// Encounters keep their own spans, clipped to the run they belong to: an
// encounter that overlaps several runs (after the distance split) is kept in each
// overlapping run, clipped to it; an encounter overlapping none is dropped. A
// window left with no samples is dropped. Encounters whose Window is dropped
// get Window = -1 (the row builder skips them). The zero Timeline returns its
// inputs unchanged.
func ApplyTimeline(wins []Window, encs []Encounter, t Timeline) ([]Window, []Encounter) {
	if t == (Timeline{}) {
		return wins, encs
	}
	out := append([]Encounter(nil), encs...)
	if t.GapTicks > 0 {
		wins, out = mergeGaps(wins, out, t.GapTicks)
	}
	if t.MaxDistance > 0 {
		wins, out = splitDistance(wins, out, float64(t.MaxDistance))
	}
	if t.MinTicks > 0 {
		wins, out = dropShort(wins, out, t.MinTicks)
	}
	return wins, out
}

// remap rewrites each encounter's Window index through keep (old index to new, -1 dropped).
func remap(out []Encounter, keep []int) {
	// keep maps an old window index to its new index (-1 = dropped).
	for i := range out {
		if out[i].Window < 0 || out[i].Window >= len(keep) {
			out[i].Window = -1
			continue
		}
		out[i].Window = keep[out[i].Window]
	}
}

// mergeGaps joins same round/pair windows whose invisible gap is at most g ticks.
// The windows are already ordered by pair then start (BuildWindows' output
// order is per pair in start order), so only neighbours in the list can merge.
func mergeGaps(wins []Window, encs []Encounter, g int) ([]Window, []Encounter) {
	keep := make([]int, len(wins))
	var merged []Window
	for i := 0; i < len(wins); i++ {
		w := wins[i]
		keep[i] = len(merged)
		for i+1 < len(wins) && sameKey(wins[i+1], w) && wins[i+1].Start-w.End-1 <= g {
			i++
			keep[i] = len(merged)
			next := wins[i]
			w.End = next.End
			w.Samples = append(append([]WindowSample(nil), w.Samples...), next.Samples...)
		}
		merged = append(merged, w)
	}
	remap(encs, keep)
	return merged, encs
}

// sameKey reports whether two windows are the same round and pair.
func sameKey(a, b Window) bool {
	return a.Round == b.Round && a.P1 == b.P1 && a.P2 == b.P2
}

// splitDistance drops samples beyond maxDist and splits each window into its runs
// of in-range samples. An encounter is clipped to each run it overlaps.
func splitDistance(wins []Window, encs []Encounter, maxDist float64) ([]Window, []Encounter) {
	var outWins []Window
	var outEncs []Encounter
	for wi, w := range wins {
		var runs []Window
		var cur *Window
		for _, s := range w.Samples {
			if dist3(s.P1World, s.P2World) > maxDist {
				cur = nil
				continue
			}
			if cur == nil {
				runs = append(runs, Window{Round: w.Round, P1: w.P1, P2: w.P2, Start: s.Tick, End: s.Tick})
				cur = &runs[len(runs)-1]
			}
			cur.End = s.Tick
			cur.Samples = append(cur.Samples, s)
		}
		for _, r := range runs {
			ni := len(outWins)
			outWins = append(outWins, r)
			for _, e := range encs {
				if e.Window != wi || e.End < r.Start || e.Start > r.End {
					continue
				}
				c := e
				c.Start = max(e.Start, r.Start)
				c.End = min(e.End, r.End)
				c.Window = ni
				outEncs = append(outEncs, c)
			}
		}
	}
	// Encounters of windows that are no longer present (none, unless the window had
	// no in-range run) are dropped; those that point at a kept run were appended above.
	return outWins, outEncs
}

// dropShort removes windows spanning fewer than minTicks ticks, with their encounters.
func dropShort(wins []Window, encs []Encounter, minTicks int) ([]Window, []Encounter) {
	keep := make([]int, len(wins))
	var kept []Window
	for i, w := range wins {
		if w.End-w.Start+1 < minTicks {
			keep[i] = -1
			continue
		}
		keep[i] = len(kept)
		kept = append(kept, w)
	}
	remap(encs, keep)
	return kept, encs
}
