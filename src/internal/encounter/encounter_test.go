package encounter

import "testing"

func TestWindowSamplesCarryBothEyes(t *testing.T) {
	frames := []Frame{
		{Tick: 100, Players: map[uint64]Pos{1: {X: 0, Y: 0, Side: "ct", Eye: 64}, 2: {X: 500, Y: 0, Side: "t", Eye: 64}}},
		{Tick: 101, Players: map[uint64]Pos{1: {X: 0, Y: 0, Side: "ct", Eye: 64}, 2: {X: 500, Y: 0, Side: "t", Eye: 64}}},
		{Tick: 102, Players: map[uint64]Pos{1: {X: 0, Y: 0, Side: "ct", Eye: 46}, 2: {X: 500, Y: 0, Side: "t", Eye: 46, Duck: true}}},
	}
	open := func(tick int, a, b [3]float64) bool { return false }
	encs, _ := Build(frames, []Shot{{Round: 1, Tick: 101, Shooter: 1}}, map[int]Range{1: {Start: 0, End: 200}}, open, 0, DefaultSampler())
	wins, out := BuildWindows(frames, encs)
	if len(wins) != 1 || len(out) != 1 || out[0].Window != 0 {
		t.Fatalf("windows = %d, encounter window = %d", len(wins), out[0].Window)
	}
	w := wins[0]
	if len(w.Samples) != 3 {
		t.Fatalf("samples = %d, want 3", len(w.Samples))
	}
	if got := w.Samples[0].P2Eye; got != [3]float64{500, 0, 64} {
		t.Errorf("standing enemy eye = %v, want [500 0 64]", got)
	}
	if got := w.Samples[2].P2Eye; got != [3]float64{500, 0, 46} {
		t.Errorf("ducked enemy eye = %v, want [500 0 46]", got)
	}
	if got := w.Samples[0].P2World; got != [3]float64{500, 0, 0} {
		t.Errorf("enemy world = %v, want [500 0 0]", got)
	}
}

// TestWindowsMergeMutualEncounters: A sees B and B sees A over overlapping spans is
// one window with two encounters; a later separate fight is its own window.
func TestWindowsMergeMutualEncounters(t *testing.T) {
	var frames []Frame
	for tk := 0; tk <= 400; tk++ {
		frames = append(frames, Frame{Tick: tk, Players: map[uint64]Pos{1: {Side: "ct", Eye: 64}, 2: {X: 300, Side: "t", Eye: 64}}})
	}
	encs := []Encounter{
		{Round: 1, Shooter: 1, Enemy: 2, Start: 100, End: 200},
		{Round: 1, Shooter: 2, Enemy: 1, Start: 150, End: 300},
		{Round: 1, Shooter: 1, Enemy: 2, Start: 350, End: 380},
	}
	wins, out := BuildWindows(frames, encs)
	if len(wins) != 2 {
		t.Fatalf("windows = %d, want 2 (merged mutual pair, then the later fight)", len(wins))
	}
	if out[0].Window != 0 || out[1].Window != 0 || out[2].Window != 1 {
		t.Errorf("encounter windows = %d %d %d, want 0 0 1", out[0].Window, out[1].Window, out[2].Window)
	}
	if wins[0].Start != 100 || wins[0].End != 300 {
		t.Errorf("merged window = [%d, %d], want [100, 300]", wins[0].Start, wins[0].End)
	}
	if out[0].Start != 100 || out[0].End != 200 || out[1].Start != 150 || out[1].End != 300 {
		t.Errorf("encounters keep their own spans: %+v %+v", out[0], out[1])
	}
}

// TestWindowSamplesOnePerTick: a repeated tick in the sidecar gives one sample.
func TestWindowSamplesOnePerTick(t *testing.T) {
	frames := []Frame{
		{Tick: 100, Players: map[uint64]Pos{1: {Side: "ct", Eye: 64}, 2: {X: 500, Side: "t", Eye: 64}}},
		{Tick: 101, Players: map[uint64]Pos{1: {Side: "ct", Eye: 64}, 2: {X: 500, Side: "t", Eye: 64}}},
		{Tick: 101, Players: map[uint64]Pos{1: {Side: "ct", Eye: 64}, 2: {X: 500, Side: "t", Eye: 64}}},
		{Tick: 102, Players: map[uint64]Pos{1: {Side: "ct", Eye: 64}, 2: {X: 500, Side: "t", Eye: 64}}},
	}
	open := func(tick int, a, b [3]float64) bool { return false }
	encs, _ := Build(frames, []Shot{{Round: 1, Tick: 101, Shooter: 1}}, map[int]Range{1: {Start: 0, End: 200}}, open, 0, DefaultSampler())
	wins, _ := BuildWindows(frames, encs)
	if len(wins) != 1 || len(wins[0].Samples) != 3 {
		t.Fatalf("samples = %d, want 3 (one per tick 100, 101, 102)", len(wins[0].Samples))
	}
}

// TestWindowSamplesCarryPitch: a participant's pitch on its Pos lands on its
// own side of the window sample, and the other side keeps its own pitch.
func TestWindowSamplesCarryPitch(t *testing.T) {
	frames := []Frame{
		{Tick: 100, Players: map[uint64]Pos{1: {Side: "ct", Eye: 64, Pitch: -12.5, Yaw: 75}, 2: {X: 500, Side: "t", Eye: 64, Pitch: 30, Yaw: -90}}},
		{Tick: 101, Players: map[uint64]Pos{1: {Side: "ct", Eye: 64, Pitch: -12.5, Yaw: 75}, 2: {X: 500, Side: "t", Eye: 64, Pitch: 30, Yaw: -90}}},
	}
	open := func(tick int, a, b [3]float64) bool { return false }
	encs, _ := Build(frames, []Shot{{Round: 1, Tick: 101, Shooter: 1}}, map[int]Range{1: {Start: 0, End: 200}}, open, 0, DefaultSampler())
	wins, _ := BuildWindows(frames, encs)
	if len(wins) != 1 || len(wins[0].Samples) != 2 {
		t.Fatalf("windows = %d, samples = %d", len(wins), len(wins[0].Samples))
	}
	s := wins[0].Samples[1]
	p1, p2 := wins[0].P1, wins[0].P2
	wantP1, wantP2 := -12.5, 30.0
	if p1 != 1 {
		wantP1, wantP2 = 30.0, -12.5
	}
	if s.P1Pitch != wantP1 || s.P2Pitch != wantP2 {
		t.Errorf("pitch = (%v, %v), want (%v, %v) for window %d/%d", s.P1Pitch, s.P2Pitch, wantP1, wantP2, p1, p2)
	}
	// Yaw follows the same side rule (the crosshair angle needs the full view direction).
	wantY1, wantY2 := 75.0, -90.0
	if p1 != 1 {
		wantY1, wantY2 = -90.0, 75.0
	}
	if s.P1Yaw != wantY1 || s.P2Yaw != wantY2 {
		t.Errorf("yaw = (%v, %v), want (%v, %v) for window %d/%d", s.P1Yaw, s.P2Yaw, wantY1, wantY2, p1, p2)
	}
}

// TestSecondVisibleEnemyGetsOwnEncounter: two enemies visible at the same seed each
// get their own (shooter, enemy) encounter, from the same shot.
func TestSecondVisibleEnemyGetsOwnEncounter(t *testing.T) {
	var frames []Frame
	for tk := 100; tk <= 110; tk++ {
		frames = append(frames, Frame{Tick: tk, Players: map[uint64]Pos{
			1: {Side: "ct", Eye: 64}, 2: {X: 500, Side: "t", Eye: 64}, 3: {X: 600, Side: "t", Eye: 64},
		}})
	}
	open := func(tick int, a, b [3]float64) bool { return false }
	encs, st := Build(frames, []Shot{{Round: 1, Tick: 101, Shooter: 1}},
		map[int]Range{1: {Start: 0, End: 200}}, open, 0, DefaultSampler())
	if st.Seeds != 1 || len(encs) != 2 {
		t.Fatalf("seeds = %d, encounters = %d, want 1, 2", st.Seeds, len(encs))
	}
	for i, want := range []uint64{2, 3} {
		e := encs[i]
		if e.Enemy != want || e.Seed != 101 || e.Start != 100 || e.End != 110 {
			t.Errorf("encounter %d = %+v, want enemy %d seed 101 span 100..110", i, e, want)
		}
	}
}

// TestCoveredPairIsSkipped: a later shot at a tick where every visible enemy is
// already covered for the shooter does not seed.
func TestCoveredPairIsSkipped(t *testing.T) {
	var frames []Frame
	for tk := 100; tk <= 110; tk++ {
		frames = append(frames, Frame{Tick: tk, Players: map[uint64]Pos{
			1: {Side: "ct", Eye: 64}, 2: {X: 500, Side: "t", Eye: 64}, 3: {X: 600, Side: "t", Eye: 64},
		}})
	}
	open := func(tick int, a, b [3]float64) bool { return false }
	encs, st := Build(frames, []Shot{{Round: 1, Tick: 101, Shooter: 1}, {Round: 1, Tick: 104, Shooter: 1}},
		map[int]Range{1: {Start: 0, End: 200}}, open, 0, DefaultSampler())
	if st.Seeds != 1 || st.SkippedCovered != 1 || len(encs) != 2 {
		t.Fatalf("seeds = %d, covered = %d, encounters = %d, want 1, 1, 2", st.Seeds, st.SkippedCovered, len(encs))
	}
}

// TestUncoveredEnemyWalkedWhenOtherCovered: a seed whose visible enemies are not all
// covered for their pairs still walks the uncovered ones; the covered pair is not
// walked again.
func TestUncoveredEnemyWalkedWhenOtherCovered(t *testing.T) {
	var frames []Frame
	for tk := 100; tk <= 110; tk++ {
		p := map[uint64]Pos{1: {Side: "ct", Eye: 64}, 2: {X: 500, Side: "t", Eye: 64}}
		if tk >= 105 {
			p[3] = Pos{X: 600, Side: "t", Eye: 64} // enemy 3 comes into view at tick 105
		}
		frames = append(frames, Frame{Tick: tk, Players: p})
	}
	open := func(tick int, a, b [3]float64) bool { return false }
	encs, st := Build(frames, []Shot{{Round: 1, Tick: 101, Shooter: 1}, {Round: 1, Tick: 107, Shooter: 1}},
		map[int]Range{1: {Start: 0, End: 200}}, open, 0, DefaultSampler())
	if st.Seeds != 2 || st.SkippedCovered != 0 || len(encs) != 2 {
		t.Fatalf("seeds = %d, covered = %d, encounters = %d, want 2, 0, 2", st.Seeds, st.SkippedCovered, len(encs))
	}
	if e := encs[0]; e.Enemy != 2 || e.Start != 100 || e.End != 110 {
		t.Errorf("first encounter = %+v, want enemy 2 span 100..110", e)
	}
	if e := encs[1]; e.Enemy != 3 || e.Seed != 107 || e.Start != 105 || e.End != 110 {
		t.Errorf("second encounter = %+v, want enemy 3 seed 107 span 105..110", e)
	}
}
