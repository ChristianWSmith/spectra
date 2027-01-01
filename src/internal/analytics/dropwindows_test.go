package analytics

import (
	"reflect"
	"testing"
)

// The drop-window rule pinned against the JS behaviour it was ported from
// (lib/replay/drops.js dropWindow — the cases mirror src/lib/drops.test.js,
// and the stored-output pin over real rows is
// frontend test/fixtures/stream-rule-inputs.json, replayed by
// src/lib/replay/streamrules.test.js).

func fptr(v float64) *float64 { return &v }

func TestDropWindowsRule(t *testing.T) {
	akDrop := DropWinDrop{ID: -1, Tick: 100, Round: 7, Weapon: "AK-47", X: fptr(300), Y: fptr(400)}
	akPick := DropWinPickup{Tick: 400, Round: 7, Weapon: "AK-47", Cat: "gun"}

	t.Run("no stored position → no window", func(t *testing.T) {
		// The zero-vector convention: the row exists but there is nowhere
		// honest to draw it (hasDropPos).
		noPos := DropWinDrop{ID: -2, Tick: 100, Round: 7, Weapon: "AK-47"}
		got := DropWindows(DropWindowInput{Drops: []DropWinDrop{noPos}})
		if len(got) != 0 {
			t.Fatalf("position-less drop got a window: %+v", got)
		}
	})

	t.Run("no terminators → unbounded window from the drop tick", func(t *testing.T) {
		got := DropWindows(DropWindowInput{Drops: []DropWinDrop{akDrop}})
		want := []DropWindow{{ID: -1, From: 100, To: nil}}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("got %+v, want %+v", got, want)
		}
	})

	t.Run("same-name same-round pickup after the drop closes the window", func(t *testing.T) {
		in := DropWindowInput{Drops: []DropWinDrop{akDrop}, Pickups: []DropWinPickup{akPick}}
		got := DropWindows(in)
		if len(got) != 1 || got[0].To == nil || *got[0].To != 400 {
			t.Fatalf("pickup did not close at 400: %+v", got)
		}
		// Before the drop / another round / another name: no effect.
		for _, p := range []DropWinPickup{
			{Tick: 50, Round: 7, Weapon: "AK-47", Cat: "gun"},    // before the drop
			{Tick: 200, Round: 8, Weapon: "AK-47", Cat: "gun"},   // wrong round
			{Tick: 200, Round: 7, Weapon: "AWP", Cat: "gun"},     // wrong name
			{Tick: 200, Round: 7, Weapon: "AK-47", Cat: "other"}, // not a drop-layer pickup
		} {
			got := DropWindows(DropWindowInput{Drops: []DropWinDrop{akDrop}, Pickups: []DropWinPickup{p}})
			if len(got) != 1 || got[0].To != nil {
				t.Fatalf("pickup %+v must not close the window: %+v", p, got)
			}
		}
	})

	t.Run("the next round start cuts it; the earliest terminator wins", func(t *testing.T) {
		in := DropWindowInput{Drops: []DropWinDrop{akDrop}, Rounds: spansOf(550, 650)}
		got := DropWindows(in)
		if len(got) != 1 || got[0].To == nil || *got[0].To != 550 {
			t.Fatalf("round cut not applied: %+v", got)
		}
		// A pickup earlier than the cut wins (the MIN rule).
		in.Pickups = []DropWinPickup{{Tick: 300, Round: 7, Weapon: "AK-47", Cat: "util"}}
		got = DropWindows(in)
		if len(got) != 1 || got[0].To == nil || *got[0].To != 300 {
			t.Fatalf("pickup must win over the later cut: %+v", got)
		}
		// A round start BEFORE the drop never cuts (strictly-after, like
		// roundcut.js nextRoundStartTick).
		in.Pickups = nil
		in.Rounds = spansOf(50, 550)
		got = DropWindows(in)
		if len(got) != 1 || got[0].To == nil || *got[0].To != 550 {
			t.Fatalf("a start before the drop must not cut: %+v", got)
		}
	})
}

// spansOf is the stored rounds of the given round starts: each round stops the
// tick before the next one starts, and the last round runs to the end.
func spansOf(starts ...int) []RoundSpan {
	out := make([]RoundSpan, 0, len(starts))
	for i, st := range starts {
		end := 1 << 30
		if i+1 < len(starts) {
			end = starts[i+1] - 1
		}
		out = append(out, RoundSpan{Round: i + 1, Start: st, End: end})
	}
	return out
}
