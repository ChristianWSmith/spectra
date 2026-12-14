package analytics

import "sort"

// The plant/defuse ATTEMPT interval rule (lib/replay/bomb.js
// actionIntervals, ported exactly): pairing a begin row with its
// completion, abort or round-end fallback is an INTERPRETATION of the
// stored lifecycle rows (the throw-snapshot precedent: the producer
// pairs, Replay reads pairs). For every begin row the window is
// [begin, the next begin of the same action); inside it a COMPLETION
// wins over an abort (both actor-gated: another player's close never
// closes this attempt), else that round's round_end at/after the begin,
// else the next round_start, capped at the next begin ("next-begin");
// with no round rows loaded the attempt is DROPPED — no invented
// duration. A close at/before its own begin (zero span) is dropped too.
//
// The returned span bounds the ring's VISIBILITY only; the ring's
// FRACTION is elapsed over the fixed game duration (bomb.js
// actionDurationTicks — the thresholds registry's durations), never over
// the attempt's own observed span.
//
// The producer stores the result in the analysis stream's bomb block;
// the renderer's progress rings read the stored intervals and pair
// nothing. This file is THE rule: bomb.js actionIntervals stays as the
// reference the equivalence test pins against.

// ActionKind is one lifecycle row of the attempt taxonomy (models.EventKind
// spellings — ACTION_KINDS in bomb.js).
type ActionKind struct {
	Kind     string
	Tick     int
	Round    int
	Attacker string
}

// ActionInterval is one paired attempt: Start/End bound the ring's
// visibility, ClosedBy names the evidence that closed it ("complete",
// "abort", "round", "next-begin"), SteamID the actor ("" = unknown).
type ActionInterval struct {
	Action   string // "plant" | "defuse"
	Start    int
	End      int
	ClosedBy string
	SteamID  string
	Round    int
}

// actionKinds mirrors bomb.js ACTION_KINDS: which typed kind opens,
// completes and cancels each action family.
var actionKinds = map[string]struct{ begin, complete, abort string }{
	"plant":  {begin: "bomb_plant_begin", complete: "bomb_plant", abort: "bomb_plant_abort"},
	"defuse": {begin: "bomb_defuse_start", complete: "bomb_defuse", abort: "bomb_defuse_abort"},
}

// ActionIntervals runs the rule over the match's lifecycle rows (any
// order; begin and close lists are sorted by tick the way the JS does).
func ActionIntervals(rows []ActionKind) []ActionInterval {
	begins := map[string][]ActionKind{"plant": {}, "defuse": {}}
	closes := map[string][]ActionKind{"plant": {}, "defuse": {}}
	var roundEnds, roundStarts []ActionKind
	for _, r := range rows {
		family := ""
		for action, k := range actionKinds {
			if r.Kind == k.begin || r.Kind == k.complete || r.Kind == k.abort {
				family = action
				break
			}
		}
		switch {
		case family != "":
			k := actionKinds[family]
			if r.Kind == k.begin {
				begins[family] = append(begins[family], r)
			} else {
				closes[family] = append(closes[family], r)
			}
		case r.Kind == "round_end":
			roundEnds = append(roundEnds, r)
		case r.Kind == "round_start":
			roundStarts = append(roundStarts, r)
		}
	}
	byTick := func(items []ActionKind) {
		sort.SliceStable(items, func(i, j int) bool { return items[i].Tick < items[j].Tick })
	}
	var out []ActionInterval
	for _, action := range []string{"plant", "defuse"} {
		k := actionKinds[action]
		bs, cs := begins[action], closes[action]
		byTick(bs)
		byTick(cs)
		for i, b := range bs {
			windowEnd := -1 // -1 = the unbounded window (no next begin)
			if i+1 < len(bs) {
				windowEnd = bs[i+1].Tick
			}
			actor := b.Attacker
			var completion, abort *ActionKind
			for idx := range cs {
				c := &cs[idx]
				if c.Tick < b.Tick || (windowEnd >= 0 && c.Tick >= windowEnd) {
					continue
				}
				// Another player's close never closes this attempt; an
				// unknown actor on either side never vetoes (absent data).
				if ca := c.Attacker; ca != "" && actor != "" && ca != actor {
					continue
				}
				if c.Kind == k.complete {
					if completion == nil || c.Tick < completion.Tick {
						completion = c
					}
				} else if abort == nil || c.Tick < abort.Tick {
					abort = c
				}
			}
			var end *int
			closedBy := ""
			switch {
			case completion != nil:
				v := completion.Tick
				end, closedBy = &v, "complete"
			case abort != nil:
				v := abort.Tick
				end, closedBy = &v, "abort"
			default:
				for idx := range roundEnds {
					r := &roundEnds[idx]
					if r.Round == b.Round && r.Tick >= b.Tick && (end == nil || r.Tick < *end) {
						v := r.Tick
						end = &v
					}
				}
				if end == nil {
					for idx := range roundStarts {
						s := &roundStarts[idx]
						if s.Tick > b.Tick && (end == nil || s.Tick < *end) {
							v := s.Tick
							end = &v
						}
					}
				}
				closedBy = "round"
				if end != nil && windowEnd >= 0 && *end > windowEnd {
					v := windowEnd
					end = &v // the next attempt's begin bounds this one
					closedBy = "next-begin"
				}
			}
			if end == nil || *end <= b.Tick {
				continue // no evidence → no ring (never invented)
			}
			out = append(out, ActionInterval{
				Action: action, Start: b.Tick, End: *end,
				ClosedBy: closedBy, SteamID: actor, Round: b.Round,
			})
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Start < out[j].Start })
	return out
}
