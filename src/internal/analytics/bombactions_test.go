package analytics

import (
	"reflect"
	"testing"
)

// The attempt-pairing rule pinned against the JS behaviour it was ported
// from (lib/replay/bomb.js actionIntervals — the cases mirror the rule's
// own doc and src/lib/bomb.test.js, and the stored-output pin over real
// rows is frontend test/fixtures/stream-rule-inputs.json, replayed by
// src/lib/replay/streamrules.test.js).

func TestActionIntervalsRule(t *testing.T) {
	row := func(kind string, tick, round int, attacker string) ActionKind {
		return ActionKind{Kind: kind, Tick: tick, Round: round, Attacker: attacker}
	}

	t.Run("completion closes the attempt; the begin window bounds it", func(t *testing.T) {
		rows := []ActionKind{
			row("bomb_plant_begin", 100, 1, "p1"),
			row("bomb_plant", 300, 1, "p1"),
			row("bomb_plant_begin", 500, 1, "p1"), // the NEXT begin bounds window one
		}
		got := ActionIntervals(rows)
		want := []ActionInterval{{Action: "plant", Start: 100, End: 300, ClosedBy: "complete", SteamID: "p1", Round: 1}}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("got %+v, want %+v", got, want)
		}
	})

	t.Run("a completion wins over an earlier abort; another player's close never counts", func(t *testing.T) {
		rows := []ActionKind{
			row("bomb_defuse_start", 100, 1, "p1"),
			row("bomb_defuse_abort", 150, 1, "p2"), // someone else's cancel
			row("bomb_defuse", 400, 1, "p1"),
		}
		got := ActionIntervals(rows)
		want := []ActionInterval{{Action: "defuse", Start: 100, End: 400, ClosedBy: "complete", SteamID: "p1", Round: 1}}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("got %+v, want %+v", got, want)
		}
	})

	t.Run("abort closes when there is no completion", func(t *testing.T) {
		rows := []ActionKind{
			row("bomb_plant_begin", 100, 1, "p1"),
			row("bomb_plant_abort", 150, 1, "p1"),
		}
		got := ActionIntervals(rows)
		want := []ActionInterval{{Action: "plant", Start: 100, End: 150, ClosedBy: "abort", SteamID: "p1", Round: 1}}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("got %+v, want %+v", got, want)
		}
	})

	t.Run("round-end fallback, then the next round start", func(t *testing.T) {
		rows := []ActionKind{
			row("bomb_plant_begin", 100, 1, "p1"),
			row("round_end", 600, 1, ""),
		}
		got := ActionIntervals(rows)
		want := []ActionInterval{{Action: "plant", Start: 100, End: 600, ClosedBy: "round", SteamID: "p1", Round: 1}}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("round_end fallback: got %+v, want %+v", got, want)
		}
		// No round_end of its own round → the next round_start (strictly
		// after the begin; a start at/before the begin never closes it).
		rows = []ActionKind{
			row("bomb_plant_begin", 100, 1, "p1"),
			row("round_start", 50, 1, ""),
			row("round_start", 700, 2, ""),
		}
		got = ActionIntervals(rows)
		want = []ActionInterval{{Action: "plant", Start: 100, End: 700, ClosedBy: "round", SteamID: "p1", Round: 1}}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("round_start fallback: got %+v, want %+v", got, want)
		}
	})

	t.Run("the next begin caps the fallback ('next-begin')", func(t *testing.T) {
		rows := []ActionKind{
			row("bomb_plant_begin", 100, 1, "p1"),
			row("round_end", 600, 1, ""),
			row("bomb_plant_begin", 500, 1, "p1"), // window one ends at 500
		}
		got := ActionIntervals(rows)
		want := []ActionInterval{
			{Action: "plant", Start: 100, End: 500, ClosedBy: "next-begin", SteamID: "p1", Round: 1},
			{Action: "plant", Start: 500, End: 600, ClosedBy: "round", SteamID: "p1", Round: 1},
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("got %+v, want %+v", got, want)
		}
	})

	t.Run("no round rows loaded → the attempt is dropped, never invented", func(t *testing.T) {
		rows := []ActionKind{row("bomb_plant_begin", 100, 1, "p1")}
		if got := ActionIntervals(rows); len(got) != 0 {
			t.Fatalf("attempt without evidence got a ring: %+v", got)
		}
	})

	t.Run("a close at/before the begin is no evidence (zero span dropped)", func(t *testing.T) {
		rows := []ActionKind{
			row("bomb_plant_begin", 100, 1, "p1"),
			row("bomb_plant_abort", 100, 1, "p1"),
		}
		if got := ActionIntervals(rows); len(got) != 0 {
			t.Fatalf("zero-span attempt got a ring: %+v", got)
		}
	})

	t.Run("intervals sort by start, families and attempts stay separate", func(t *testing.T) {
		rows := []ActionKind{
			row("bomb_defuse_start", 600, 1, "p2"),
			row("bomb_plant_begin", 100, 1, "p1"),
			row("bomb_plant", 300, 1, "p1"),
			row("bomb_defuse", 920, 1, "p2"),
		}
		got := ActionIntervals(rows)
		want := []ActionInterval{
			{Action: "plant", Start: 100, End: 300, ClosedBy: "complete", SteamID: "p1", Round: 1},
			{Action: "defuse", Start: 600, End: 920, ClosedBy: "complete", SteamID: "p2", Round: 1},
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("got %+v, want %+v", got, want)
		}
	})
}
