package encounter

import (
	"reflect"
	"testing"
)

// killFrames returns one frame per tick in [from, to]; the killer (1, ct) and the
// victim (2, t) are present in every frame. Extra players may be added by the caller.
func killFrames(from, to int, extra ...map[uint64]Pos) []Frame {
	var out []Frame
	for tk := from; tk <= to; tk++ {
		p := map[uint64]Pos{1: {Side: "ct", Eye: 64}, 2: {X: 500, Side: "t", Eye: 64}}
		for _, e := range extra {
			for id, pos := range e {
				if tk >= 0 {
					p[id] = pos
				}
			}
		}
		out = append(out, Frame{Tick: tk, Players: p})
	}
	return out
}

func clearSight(int, [3]float64, [3]float64) bool { return false }

// TestFirstShotKillGetsFullWindow: a kill with no earlier shot still gets a window,
// seeded one frame before the death and walked back over the whole visible span.
func TestFirstShotKillGetsFullWindow(t *testing.T) {
	frames := killFrames(100, 109) // victim alive through 109, gone at the kill tick 110
	kill := Kill{Round: 1, Tick: 110, Killer: 1, Victim: 2}
	encs, st := BuildKills(frames, []Kill{kill}, map[int]Range{1: {Start: 0, End: 200}}, clearSight, DefaultSampler(), nil)
	if len(encs) != 1 {
		t.Fatalf("encounters = %d, want 1 (stats %+v)", len(encs), st)
	}
	e := encs[0]
	if e.Shooter != 1 || e.Enemy != 2 || e.Start != 100 || e.End != 109 || e.Seed != 110 || e.Round != 1 {
		t.Errorf("encounter = %+v, want killer 1 over victim 2, span 100..109, seed 110", e)
	}
	if st.Kills != 1 || st.KillSeeds != 1 {
		t.Errorf("stats = %+v, want one kill seed", st)
	}
}

// TestKillBehindWallGetsNoWindow: the same sight test as a shot seed; blocked means no window.
func TestKillBehindWallGetsNoWindow(t *testing.T) {
	frames := killFrames(100, 109)
	blocked := func(int, [3]float64, [3]float64) bool { return true }
	encs, st := BuildKills(frames, []Kill{{Round: 1, Tick: 110, Killer: 1, Victim: 2}},
		map[int]Range{1: {Start: 0, End: 200}}, blocked, DefaultSampler(), nil)
	if len(encs) != 0 || st.KillNoLineOfSight != 1 || st.KillSeeds != 0 {
		t.Errorf("encounters = %+v, stats = %+v; want none, one not in sight", encs, st)
	}
}

// TestKillCoveredPairNoSecondWindow: a shot seed already covers the pair at the seed
// frame, so the kill adds no window and the shot encounter is unchanged.
func TestKillCoveredPairNoSecondWindow(t *testing.T) {
	frames := killFrames(100, 109)
	rounds := map[int]Range{1: {Start: 0, End: 200}}
	shotEncs, _ := Build(frames, []Shot{{Round: 1, Tick: 101, Shooter: 1}}, rounds, clearSight, 0, DefaultSampler())
	encs, st := BuildKills(frames, []Kill{{Round: 1, Tick: 110, Killer: 1, Victim: 2}}, rounds, clearSight, DefaultSampler(), shotEncs)
	if len(encs) != 1 || !reflect.DeepEqual(encs[0], shotEncs[0]) {
		t.Fatalf("encounters = %+v, want the shot encounter alone", encs)
	}
	if st.KillCovered != 1 || st.KillSeeds != 0 {
		t.Errorf("stats = %+v, want one covered kill and no kill seed", st)
	}
}

// TestSameTickTradeStillSeeds: the killer dies on the kill's own tick (traded by
// player 3). The seed frame is before the death, so both kills of the tick get
// their windows: 1 over 2 and 3 over 1.
func TestSameTickTradeStillSeeds(t *testing.T) {
	frames := killFrames(100, 109, map[uint64]Pos{3: {X: 900, Side: "t", Eye: 64}})
	kills := []Kill{
		{Round: 1, Tick: 110, Killer: 1, Victim: 2},
		{Round: 1, Tick: 110, Killer: 3, Victim: 1},
	}
	encs, st := BuildKills(frames, kills, map[int]Range{1: {Start: 0, End: 200}}, clearSight, DefaultSampler(), nil)
	if len(encs) != 2 || st.KillSeeds != 2 {
		t.Fatalf("encounters = %+v, stats = %+v; want both trade kills seeded", encs, st)
	}
	if e := encs[0]; e.Shooter != 1 || e.Enemy != 2 || e.Start != 100 || e.End != 109 {
		t.Errorf("first trade window = %+v, want 1 over 2, 100..109", e)
	}
	if e := encs[1]; e.Shooter != 3 || e.Enemy != 1 || e.Start != 100 || e.End != 109 {
		t.Errorf("second trade window = %+v, want 3 over 1, 100..109", e)
	}
}

// TestKillRoundStartNotCrossed: a frame from the previous round is not a seed, and the
// walk does not go back past the round start.
func TestKillRoundStartNotCrossed(t *testing.T) {
	frames := killFrames(100, 107)
	rounds := map[int]Range{1: {Start: 105, End: 200}}
	encs, _ := BuildKills(frames, []Kill{{Round: 1, Tick: 108, Killer: 1, Victim: 2}}, rounds, clearSight, DefaultSampler(), nil)
	if len(encs) != 1 || encs[0].Start != 105 || encs[0].End != 107 || encs[0].Seed != 108 {
		t.Fatalf("encounters = %+v, want span 105..107 seed 108", encs)
	}
	// Only a previous-round frame holds both players: no seed.
	early := killFrames(100, 104)
	encs, st := BuildKills(early, []Kill{{Round: 1, Tick: 106, Killer: 1, Victim: 2}}, rounds, clearSight, DefaultSampler(), nil)
	if len(encs) != 0 || st.KillNoFrame != 1 {
		t.Errorf("encounters = %+v, stats = %+v; want none and one kill without a frame", encs, st)
	}
}

// TestKillLookBackBounded: the seed frame lies within killLookBack ticks of the
// death. A gap longer than that before the kill means no seed, not a jump back.
func TestKillLookBackBounded(t *testing.T) {
	rounds := map[int]Range{1: {Start: 0, End: 200}}
	kill := Kill{Round: 1, Tick: 121, Killer: 1, Victim: 2}
	gap := append(killFrames(90, 90), killFrames(121, 125)...) // nothing in 91..120
	encs, st := BuildKills(gap, []Kill{kill}, rounds, clearSight, DefaultSampler(), nil)
	if len(encs) != 0 || st.KillNoFrame != 1 {
		t.Errorf("gap: encounters = %+v, stats %+v; want none, no seed frame", encs, st)
	}
	near := killFrames(118, 120) // seed at 120, walk back over 118..120 only
	encs, _ = BuildKills(near, []Kill{kill}, rounds, clearSight, DefaultSampler(), nil)
	if len(encs) != 1 || encs[0].Start != 118 || encs[0].End != 120 {
		t.Errorf("near: encounters = %+v, want span 118..120", encs)
	}
}

// TestKillSeedDeterministic: the kill order in the input does not change the result.
func TestKillSeedDeterministic(t *testing.T) {
	frames := killFrames(100, 109, map[uint64]Pos{3: {X: 900, Side: "t", Eye: 64}, 4: {X: 0, Y: 300, Side: "ct", Eye: 64}})
	kills := []Kill{
		{Round: 1, Tick: 110, Killer: 1, Victim: 2},
		{Round: 1, Tick: 110, Killer: 4, Victim: 3},
		{Round: 1, Tick: 110, Killer: 3, Victim: 1},
	}
	rounds := map[int]Range{1: {Start: 0, End: 200}}
	a, sa := BuildKills(frames, kills, rounds, clearSight, DefaultSampler(), nil)
	rev := []Kill{kills[2], kills[1], kills[0]}
	b, sb := BuildKills(frames, rev, rounds, clearSight, DefaultSampler(), nil)
	if !reflect.DeepEqual(a, b) || sa != sb {
		t.Errorf("order changed the result:\n%+v %+v\n%+v %+v", a, sa, b, sb)
	}
}
