package encounter

// ApplyTimeline applies the timeline rules to a built window set. The only rule
// left is the max distance: a sample whose world positions (feet, the trade
// rule's distance) are farther apart than MaxDistance units is dropped, and a
// window splits into the maximal runs of in-range samples, each run a window
// spanning its first to its last sample tick. 0 means off: the zero Timeline
// returns its inputs unchanged.
//
// Encounters keep their own spans, clipped to the run they belong to: an
// encounter that overlaps several runs (after the distance split) is kept in each
// overlapping run, clipped to it; an encounter overlapping none is dropped.
func ApplyTimeline(wins []Window, encs []Encounter, t Timeline) ([]Window, []Encounter) {
	if t == (Timeline{}) {
		return wins, encs
	}
	out := append([]Encounter(nil), encs...)
	if t.MaxDistance > 0 {
		wins, out = splitDistance(wins, out, float64(t.MaxDistance))
	}
	return wins, out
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
