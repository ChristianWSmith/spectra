package analytics

import "testing"

// kitRS is one stored round starting at tick; the fixtures' rounds run 1000
// ticks, so its stored end is the tick before the next fixture round starts.
func kitRS(tick, round int) RoundSpan { return RoundSpan{Start: tick, Round: round, End: tick + 999} }

func kitAt(id int64, tick, round int, sid string, x, y float64) KitEvent {
	return KitEvent{ID: id, Tick: tick, Round: round, SteamID: sid, X: x, Y: y, HasPos: true}
}

func intp(v int) *int { return &v }

// TestDefuseKitsNearestDeath: the pickup claims the NEARER death, so that drop
// ends at the pickup; the far drop stays to the next round start.
func TestDefuseKitsNearestDeath(t *testing.T) {
	in := KitInput{
		Rounds: []RoundSpan{kitRS(0, 1), kitRS(1000, 2)},
		Drops: []KitEvent{
			kitAt(-1, 200, 1, "1", 100, 100),
			kitAt(-2, 250, 1, "2", 600, 600),
		},
		Pickups:  []KitEvent{kitAt(4, 500, 1, "3", 100, 100)},
		BuyEnds:  map[int]int{1: 400},
		TickRate: 64,
	}
	got := DefuseKits(in).Windows
	want := []KitWindow{{ID: -1, From: 200, To: intp(500)}, {ID: -2, From: 250, To: intp(1000)}}
	assertWindows(t, got, want)
}

// TestDefuseKitsBuyIsNotAPickup: a pickup at or before buytime_ended is a buy and
// never terminates a drop.
func TestDefuseKitsBuyIsNotAPickup(t *testing.T) {
	in := KitInput{
		Rounds:   []RoundSpan{kitRS(0, 1), kitRS(1000, 2)},
		Drops:    []KitEvent{kitAt(-1, 200, 1, "1", 100, 100)},
		Pickups:  []KitEvent{kitAt(4, 500, 1, "1", 100, 100)},
		BuyEnds:  map[int]int{1: 600},
		TickRate: 64,
	}
	assertWindows(t, DefuseKits(in).Windows, []KitWindow{{ID: -1, From: 200, To: intp(1000)}})
}

// TestDefuseKitsMatchMax: a pickup beyond KitMatchMax never claims a drop.
func TestDefuseKitsMatchMax(t *testing.T) {
	in := KitInput{
		Rounds:   []RoundSpan{kitRS(0, 1), kitRS(1000, 2)},
		Drops:    []KitEvent{kitAt(-1, 200, 1, "1", 100, 100)},
		Pickups:  []KitEvent{kitAt(4, 500, 1, "2", 100+KitMatchMax+1, 100)},
		BuyEnds:  map[int]int{1: 400},
		TickRate: 64,
	}
	assertWindows(t, DefuseKits(in).Windows, []KitWindow{{ID: -1, From: 200, To: intp(1000)}})
}

// TestDefuseKitsNoPositionNeverDrawn: a drop without a position gets no window and
// never claims a pickup.
func TestDefuseKitsNoPositionNeverDrawn(t *testing.T) {
	noPos := KitEvent{ID: -1, Tick: 200, Round: 1, SteamID: "1"}
	in := KitInput{
		Rounds:   []RoundSpan{kitRS(0, 1)},
		Drops:    []KitEvent{noPos},
		Pickups:  []KitEvent{kitAt(4, 500, 1, "2", 100, 100)},
		BuyEnds:  map[int]int{1: 400},
		TickRate: 64,
	}
	ev := DefuseKits(in)
	if len(ev.Windows) != 0 {
		t.Fatalf("a position-less drop is drawn: %+v", ev.Windows)
	}
}

// TestDefuseKitsHolds: gain, death-loss, gain again; a new round resets the kit.
func TestDefuseKitsHolds(t *testing.T) {
	in := KitInput{
		Rounds: []RoundSpan{kitRS(0, 1), kitRS(1000, 2)},
		Pickups: []KitEvent{
			{ID: 1, Tick: 100, Round: 1, SteamID: "1"},
			{ID: 2, Tick: 1200, Round: 2, SteamID: "1"},
		},
		Drops:    []KitEvent{{ID: -1, Tick: 300, Round: 1, SteamID: "1"}},
		TickRate: 64,
	}
	got := DefuseKits(in).Holds
	want := []KitHold{{SteamID: "1", From: 100, To: intp(300)}, {SteamID: "1", From: 1200, To: nil}}
	if len(got) != len(want) {
		t.Fatalf("holds = %+v, want %+v", got, want)
	}
	for i := range want {
		if got[i].SteamID != want[i].SteamID || got[i].From != want[i].From || !sameOptInt(got[i].To, want[i].To) {
			t.Fatalf("hold %d = %+v, want %+v", i, got[i], want[i])
		}
	}
}

func assertWindows(t *testing.T, got, want []KitWindow) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("windows = %+v, want %+v", got, want)
	}
	for i := range want {
		if got[i].ID != want[i].ID || got[i].From != want[i].From || !sameOptInt(got[i].To, want[i].To) {
			t.Fatalf("window %d = %+v, want %+v", i, got[i], want[i])
		}
	}
}

func sameOptInt(a, b *int) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}
