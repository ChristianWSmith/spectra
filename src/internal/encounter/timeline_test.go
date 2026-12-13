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

func TestGapToleranceMergesWithinG(t *testing.T) {
	wins := []Window{tlWin(1, 1, 2, 10, 20), tlWin(1, 1, 2, 24, 30)} // 3 invisible ticks between
	encs := []Encounter{
		{Round: 1, Shooter: 1, Enemy: 2, Start: 10, End: 20, Window: 0},
		{Round: 1, Shooter: 2, Enemy: 1, Start: 24, End: 30, Window: 1},
	}
	gw, ge := ApplyTimeline(wins, encs, Timeline{GapTicks: 4})
	if len(gw) != 1 || gw[0].Start != 10 || gw[0].End != 30 {
		t.Fatalf("merged windows = %+v, want one 10..30", gw)
	}
	if n := len(gw[0].Samples); n != 11+7 {
		t.Fatalf("merged samples = %d, want 18 (gap ticks carry none)", n)
	}
	for _, e := range ge {
		if e.Window != 0 {
			t.Fatalf("encounter %+v not remapped to window 0", e)
		}
	}
	if ge[1].Start != 24 || ge[1].End != 30 {
		t.Fatalf("encounter spans changed: %+v", ge[1])
	}
}

func TestGapToleranceBoundaryAndOff(t *testing.T) {
	wins := []Window{tlWin(1, 1, 2, 10, 20), tlWin(1, 1, 2, 25, 30)} // 4 invisible ticks
	if gw, _ := ApplyTimeline(wins, nil, Timeline{GapTicks: 3}); len(gw) != 2 {
		t.Fatalf("gap 4 with G=3 merged, want 2 windows")
	}
	if gw, _ := ApplyTimeline(wins, nil, Timeline{GapTicks: 4}); len(gw) != 1 {
		t.Fatalf("gap 4 with G=4 not merged, want 1 window")
	}
	if gw, _ := ApplyTimeline(wins, nil, Timeline{MinTicks: 1}); len(gw) != 2 {
		t.Fatalf("min-only rule changed the gap structure")
	}
}

func TestGapToleranceNeverCrossesPairsOrRounds(t *testing.T) {
	wins := []Window{tlWin(1, 1, 2, 10, 20), tlWin(1, 1, 3, 21, 30), tlWin(2, 1, 2, 21, 30)}
	if gw, _ := ApplyTimeline(wins, nil, Timeline{GapTicks: 9}); len(gw) != 3 {
		t.Fatalf("merged across pairs or rounds: %d windows", len(gw))
	}
}

func TestMinDurationDropsShortWithEncounters(t *testing.T) {
	wins := []Window{tlWin(1, 1, 2, 10, 10), tlWin(1, 1, 3, 20, 21)}
	encs := []Encounter{
		{Round: 1, Shooter: 1, Enemy: 2, Start: 10, End: 10, Window: 0},
		{Round: 1, Shooter: 1, Enemy: 3, Start: 20, End: 21, Window: 1},
	}
	gw, ge := ApplyTimeline(wins, encs, Timeline{MinTicks: 2})
	if len(gw) != 1 || gw[0].P2 != 3 {
		t.Fatalf("windows = %+v, want only the 2-tick window", gw)
	}
	if ge[0].Window != -1 || ge[1].Window != 0 {
		t.Fatalf("encounter windows = %d, %d; want -1, 0", ge[0].Window, ge[1].Window)
	}
}

func TestMinDurationTwoTicksKeepsTwo(t *testing.T) {
	gw, _ := ApplyTimeline([]Window{tlWin(1, 1, 2, 10, 11)}, nil, Timeline{MinTicks: 2})
	if len(gw) != 1 {
		t.Fatalf("a 2-tick window with min 2 was dropped")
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
	if err := (Timeline{MinTicks: -1}).Check(); err == nil {
		t.Fatal("negative min accepted")
	}
	if err := (Timeline{MinTicks: 2, GapTicks: 4, MaxDistance: 0}).Check(); err != nil {
		t.Fatalf("valid timeline refused: %v", err)
	}
}
