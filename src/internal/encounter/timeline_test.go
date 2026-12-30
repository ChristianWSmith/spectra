package encounter

import (
	"reflect"
	"testing"
)

// tlWin builds a window over ticks [start,end] with one sample per tick, the
// two players a unit apart on the x axis unless far is set.
func tlWin(round int, p1, p2 uint64, start, end int) Window {
	w := Window{Round: round, P1: p1, P2: p2, Start: start, End: end}
	for t := start; t <= end; t++ {
		w.Samples = append(w.Samples, WindowSample{Tick: t, P1World: [3]float64{0, 0, 0}, P2World: [3]float64{1, 0, 0}})
	}
	return w
}

func TestTimelineZeroIsIdentity(t *testing.T) {
	wins := []Window{tlWin(1, 1, 2, 10, 12)}
	encs := []Encounter{{Round: 1, Shooter: 1, Enemy: 2, Start: 10, End: 12, Window: 0}}
	gw, ge := ApplyTimeline(wins, encs, Timeline{})
	if !reflect.DeepEqual(gw, wins) || !reflect.DeepEqual(ge, encs) {
		t.Fatalf("zero timeline changed the set")
	}
}

// TestTimelineKeepsEverySpan: there is no gap merge and no minimum duration, so
// two spans of the same pair separated by 1..4 invisible ticks stay two windows,
// and a 1-tick span is kept with its encounter.
func TestTimelineKeepsEverySpan(t *testing.T) {
	for gap := 1; gap <= 4; gap++ {
		wins := []Window{tlWin(1, 1, 2, 10, 20), tlWin(1, 1, 2, 21+gap, 30)}
		encs := []Encounter{
			{Round: 1, Shooter: 1, Enemy: 2, Start: 10, End: 20, Window: 0},
			{Round: 1, Shooter: 2, Enemy: 1, Start: 21 + gap, End: 30, Window: 1},
		}
		gw, ge := ApplyTimeline(wins, encs, Timeline{})
		if len(gw) != 2 {
			t.Fatalf("gap %d: windows = %d, want 2 (no gap merge)", gap, len(gw))
		}
		if ge[0].Window != 0 || ge[1].Window != 1 {
			t.Fatalf("gap %d: encounter windows = %d, %d; want 0, 1", gap, ge[0].Window, ge[1].Window)
		}
	}

	wins := []Window{tlWin(1, 1, 2, 10, 10), tlWin(1, 1, 3, 20, 21)}
	encs := []Encounter{
		{Round: 1, Shooter: 1, Enemy: 2, Start: 10, End: 10, Window: 0},
		{Round: 1, Shooter: 1, Enemy: 3, Start: 20, End: 21, Window: 1},
	}
	gw, ge := ApplyTimeline(wins, encs, Timeline{})
	if len(gw) != 2 || gw[0].Start != 10 || gw[0].End != 10 {
		t.Fatalf("windows = %+v, want the 1-tick window kept", gw)
	}
	if len(ge) != 2 || ge[0].Window != 0 || ge[1].Window != 1 {
		t.Fatalf("encounters = %+v, want both kept and indexed 0, 1", ge)
	}
}

func TestMaxDistanceSplitsRuns(t *testing.T) {
	w := tlWin(1, 1, 2, 10, 14)
	// Ticks 12 and 13 are 100 units apart; the rest are 1 unit apart.
	w.Samples[2].P2World = [3]float64{100, 0, 0}
	w.Samples[3].P2World = [3]float64{100, 0, 0}
	encs := []Encounter{{Round: 1, Shooter: 1, Enemy: 2, Start: 10, End: 14, Window: 0}}
	gw, ge := ApplyTimeline([]Window{w}, encs, Timeline{MaxDistance: 10})
	if len(gw) != 2 {
		t.Fatalf("windows = %d, want 2 runs", len(gw))
	}
	if gw[0].Start != 10 || gw[0].End != 11 || gw[1].Start != 14 || gw[1].End != 14 {
		t.Fatalf("runs = %d..%d and %d..%d", gw[0].Start, gw[0].End, gw[1].Start, gw[1].End)
	}
	if len(ge) != 2 || ge[0].Window != 0 || ge[1].Window != 1 {
		t.Fatalf("encounters = %+v, want one clipped to each run", ge)
	}
	if ge[0].Start != 10 || ge[0].End != 11 || ge[1].Start != 14 || ge[1].End != 14 {
		t.Fatalf("encounter clips = %+v", ge)
	}
}

func TestMaxDistanceBoundIsInclusiveAndDropsAllOut(t *testing.T) {
	w := tlWin(1, 1, 2, 10, 12)
	for i := range w.Samples {
		w.Samples[i].P2World = [3]float64{10, 0, 0}
	}
	if gw, _ := ApplyTimeline([]Window{w}, nil, Timeline{MaxDistance: 10}); len(gw) != 1 {
		t.Fatalf("distance equal to the bound was dropped")
	}
	if gw, _ := ApplyTimeline([]Window{w}, nil, Timeline{MaxDistance: 9}); len(gw) != 0 {
		t.Fatalf("all samples beyond the bound kept a window")
	}
}

func TestCheckRejectsNegatives(t *testing.T) {
	if err := (Timeline{MaxDistance: -1}).Check(); err == nil {
		t.Fatal("negative max distance accepted")
	}
	if err := (Timeline{MaxDistance: 0}).Check(); err != nil {
		t.Fatalf("valid timeline refused: %v", err)
	}
}

// TestBuildWindowsKeepsGapsAndShortSpans runs the real path (BuildWindows then the
// zero timeline) over one pair with spans separated by 1..4 invisible ticks and a
// 1-tick span: each span stays its own window and encounter. The gap merge and the
// minimum duration are gone, so nothing here may be bridged or dropped.
func TestBuildWindowsKeepsGapsAndShortSpans(t *testing.T) {
	for gap := 1; gap <= 4; gap++ {
		var frames []Frame
		for tk := 100; tk <= 130; tk++ {
			frames = append(frames, Frame{Tick: tk, Players: map[uint64]Pos{1: {Side: "ct", Eye: 64}, 2: {X: 500, Side: "t", Eye: 64}}})
		}
		encs := []Encounter{
			{Round: 1, Shooter: 1, Enemy: 2, Start: 100, End: 110, Window: -1},
			{Round: 1, Shooter: 1, Enemy: 2, Start: 111 + gap, End: 120, Window: -1},
			{Round: 1, Shooter: 1, Enemy: 2, Start: 130, End: 130, Window: -1},
		}
		wins, out := BuildWindows(frames, encs)
		wins, out = ApplyTimeline(wins, out, Timeline{})
		if len(wins) != 3 {
			t.Fatalf("gap %d: windows = %d, want 3 (no bridge, 1-tick kept)", gap, len(wins))
		}
		if wins[2].Start != 130 || wins[2].End != 130 || len(wins[2].Samples) != 1 {
			t.Fatalf("gap %d: 1-tick window = %+v, want 130..130 with one sample", gap, wins[2])
		}
		for i, e := range out {
			if e.Window != i {
				t.Fatalf("gap %d: encounter %d points at window %d, want %d", gap, i, e.Window, i)
			}
		}
	}
}
