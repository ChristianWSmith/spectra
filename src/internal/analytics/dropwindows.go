package analytics

// The drop-layer window rule (lib/replay/drops.js dropWindow, ported
// exactly): for one death drop, the half-open ground-visibility window
// [From, To) — from the drop's own tick to the earliest of the canonical
// round cut (the next round_start, roundcut.js roundCutTick) and the
// earliest same-round same-name drop-layer pickup after it. A drop with
// no stored position has NO window (never drawn, never guessed) and is
// absent from the output; To nil is the unbounded window (the match's
// last round with no pickup — JS Infinity).
//
// The producer (library buildAnalysisDoc) stores the result on the
// analysis stream's drops block; the renderer reads the stored window
// and applies no rule of its own. This file is THE rule: drops.js keeps
// dropWindow/dropEvidenceAt as the reference the equivalence test pins
// against (frontend test/fixtures/stream-rule-inputs.json).

// DropWinDrop is one death drop the window rule reads (the analysis
// stream's drops row: identity, position, name).
type DropWinDrop struct {
	ID     int64
	Tick   int
	Round  int
	Weapon string
	X, Y   *float64
}

// DropWinPickup is one stored item_pickup row: its cat is the stored
// classification (extract dropCat), and only a drop-layer cat
// (gun/util/kit — drops.js DROP_PICKUP_CATS) can terminate a window.
type DropWinPickup struct {
	Tick   int
	Round  int
	Weapon string
	Cat    string
}

// DropWindowInput is everything the rule reads: the drops, every stored
// pickup and the stored rounds (chronological; the rule scans, it never
// assumes order).
type DropWindowInput struct {
	Drops   []DropWinDrop
	Pickups []DropWinPickup
	Rounds  []RoundSpan
}

// DropWindow is one drop's stored window: From is the drop tick, To the
// exclusive end (nil = unbounded, JS Infinity).
type DropWindow struct {
	ID   int64
	From int
	To   *int
}

// dropLayerPickup mirrors drops.js DROP_PICKUP_CATS membership: the
// stored cat decides, never a re-derivation.
func dropLayerPickup(cat string) bool {
	return cat == "gun" || cat == "util" || cat == "kit"
}

// RoundSpan is one stored round's boundary: Start is its first tick (the
// round_start), End its stored last tick (rounds.round_end_tick — the next
// round's start - 1, or the match's final tick for the last round).
type RoundSpan struct {
	Round int
	Start int
	End   int
}

// roundCutTick is roundcut.js roundCutTick over the stored rounds: the owner
// is the round whose start is the last at or before tick, and its cut is the
// tick after its stored end (where the next round starts). A tick before the
// first round is cut at the first round's start; the last round has no cut
// (nil). Shares the rule with the replay, so the stored ends are the only
// round boundaries either side reads.
func roundCutTick(tick int, rounds []RoundSpan) *int {
	var owner, last, first *RoundSpan
	for i := range rounds {
		r := &rounds[i]
		if last == nil || r.Start > last.Start {
			last = r
		}
		if r.Start <= tick && (owner == nil || r.Start > owner.Start) {
			owner = r
		}
		if r.Start > tick && (first == nil || r.Start < first.Start) {
			first = r
		}
	}
	if owner == nil {
		if first == nil {
			return nil
		}
		v := first.Start
		return &v
	}
	if owner == last {
		return nil
	}
	v := owner.End + 1
	return &v
}

// DropWindows runs the rule over every drop, in input order.
func DropWindows(in DropWindowInput) []DropWindow {
	out := make([]DropWindow, 0, len(in.Drops))
	for _, d := range in.Drops {
		if d.X == nil || d.Y == nil {
			continue // no stored position → no window (hasDropPos)
		}
		var to *int
		if cut := roundCutTick(d.Tick, in.Rounds); cut != nil {
			to = cut
		}
		for _, p := range in.Pickups {
			if !dropLayerPickup(p.Cat) {
				continue // membership follows the stored cat
			}
			if p.Round != d.Round || p.Weapon != d.Weapon || p.Tick <= d.Tick {
				continue
			}
			if to == nil || p.Tick < *to {
				v := p.Tick
				to = &v
			}
		}
		out = append(out, DropWindow{ID: d.ID, From: d.Tick, To: to})
	}
	return out
}
