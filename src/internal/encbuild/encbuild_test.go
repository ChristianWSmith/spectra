package encbuild

import (
	"testing"

	"github.com/ChristianWSmith/spectra/internal/asidecar"
	"github.com/ChristianWSmith/spectra/internal/encounter"
	"github.com/ChristianWSmith/spectra/internal/extract"
)

// TestMergeFramesMirrorsCollectorMerge: a counted tick's in-air, weapon and
// speed land on the frame at that tick, by steam id; a player absent from the
// frame, a tick with no frame, and a frame with no tick sample keep the zero
// values, exactly as the parse-time collector left them.
func TestMergeFramesMirrorsCollectorMerge(t *testing.T) {
	// Tick 9 positions player 1 at the origin; tick 10 is 250/64 u away, so at 64 Hz
	// its speed is exactly 250 u/s. Tick 11 is another 250/64 u on, the same speed.
	speed := 250.0
	step := speed / 64
	frames := []asidecar.Frame{
		{Tick: 10, Players: []extract.PositionPlayer{
			{SteamID: 1, X: 1, Y: 2, Z: 3, Yaw: 90, Pitch: -5, Duck: true, Side: "t"},
			{SteamID: 2, X: 4, Y: 5, Z: 6, Side: "ct", Air: true},
		}},
		{Tick: 11, Players: []extract.PositionPlayer{
			{SteamID: 1, X: 7, Y: 8, Z: 9, Side: "t"},
		}},
		{Tick: 12, Players: []extract.PositionPlayer{
			{SteamID: 2, X: 10, Y: 11, Z: 12, Side: "ct"},
		}},
	}
	ticks := []asidecar.TickFrame{
		{Tick: 9, Round: 1, Samples: []asidecar.TickSample{
			{SteamID: 1, X: 0, Y: 0},
		}},
		{Tick: 10, Round: 1, Samples: []asidecar.TickSample{
			{SteamID: 1, Weapon: "AK-47", X: step, Y: 0},
			{SteamID: 2, Weapon: "", InAir: true, X: 1, Y: 1},
			{SteamID: 99, Weapon: "ghost", X: 1, Y: 1}, // not in the frame: changes nothing
		}},
		{Tick: 11, Round: 1, Samples: []asidecar.TickSample{
			{SteamID: 1, Weapon: "M4A1", InAir: true, X: 2 * step, Y: 0},
		}},
	}
	got := MergeFrames(frames, ticks, 64)
	if len(got) != 3 {
		t.Fatalf("frames = %d, want 3", len(got))
	}
	p1 := got[0].Players[1]
	if p1.Weapon != "AK-47" || p1.Speed == nil || *p1.Speed != speed || p1.Air || !p1.Duck || p1.Yaw != 90 || p1.Pitch != -5 {
		t.Errorf("tick 10 player 1 = %+v, want weapon AK-47, speed %v, not in air, ducking, yaw 90, pitch -5", p1, speed)
	}
	if p2 := got[0].Players[2]; !p2.Air || p2.Speed != nil || p2.Weapon != "" {
		t.Errorf("tick 10 player 2 = %+v, want in air, no speed, no weapon", p2)
	}
	if p := got[1].Players[1]; p.Weapon != "M4A1" || !p.Air || p.Speed == nil || *p.Speed != speed {
		t.Errorf("tick 11 player 1 = %+v, want M4A1 in air, speed %v", p, speed)
	}
	if p := got[2].Players[2]; p.Air || p.Weapon != "" || p.Speed != nil {
		t.Errorf("tick 12 player 2 = %+v, want no tick sample applied", p)
	}
}

// TestMergeFramesDropsRepeatedTick: a repeated frame tick is dropped (the
// collector's add), and the tick sample for it still lands on the kept frame.
func TestMergeFramesDropsRepeatedTick(t *testing.T) {
	frames := []asidecar.Frame{
		{Tick: 5, Players: []extract.PositionPlayer{{SteamID: 1, X: 1}}},
		{Tick: 5, Players: []extract.PositionPlayer{{SteamID: 1, X: 2}}},
	}
	ticks := []asidecar.TickFrame{{Tick: 5, Samples: []asidecar.TickSample{{SteamID: 1, Weapon: "knife", InAir: true}}}}
	got := MergeFrames(frames, ticks, 64)
	if len(got) != 1 {
		t.Fatalf("frames = %d, want 1 (repeat dropped)", len(got))
	}
	if got[0].Players[1].X != 1 || got[0].Players[1].Weapon != "knife" || !got[0].Players[1].Air {
		t.Errorf("kept frame = %+v, want the first sighting with the tick sample applied", got[0].Players[1])
	}
}

// defaultRule is the default rule the build runs under: the visible-face grid at
// N=2 with one point required, and the default timeline rules.
func defaultRule() Rule {
	return Rule{Method: encounter.DefaultSampler(), Timeline: encounter.DefaultTimeline()}
}

// TestDefaultRuleIsVisibleFaceGrid pins the default rule text: the fingerprint of
// the build moves when the method, its parameters or the timeline rules change.
func TestDefaultRuleIsVisibleFaceGrid(t *testing.T) {
	const want = "method=visible-face-grid;params=n=2,required=1;timeline min=2 gap=4 max=0"
	r := defaultRule()
	if got := encounter.RuleCanonical(r.Method, r.Timeline); got != want {
		t.Fatalf("DefaultRule's canonical text = %q, want %q", got, want)
	}
	if got := encounter.DefaultRuleCanonical(); got != want {
		t.Fatalf("encounter.DefaultRuleCanonical() = %q, want %q", got, want)
	}
}

// TestTimelineRejectsNegatives: a negative timeline value is an error, never a
// silent rule the fingerprint cannot describe.
func TestTimelineRejectsNegatives(t *testing.T) {
	r := defaultRule()
	r.Timeline = encounter.Timeline{GapTicks: -1}
	if _, err := Build(Inputs{}, nil, r); err == nil {
		t.Fatal("Build with a negative timeline = nil error")
	}
}

// TestBuildWithoutFramesIsEmpty: a match with no frames builds no windows and
// no error, as the import did for a match with no frames.
func TestBuildWithoutFramesIsEmpty(t *testing.T) {
	res, err := Build(Inputs{}, func(int, [3]float64, [3]float64) bool { return false }, defaultRule())
	if err != nil || len(res.Windows) != 0 {
		t.Fatalf("Build(no frames) = %d windows, %v; want none, nil", len(res.Windows), err)
	}
}

// TestRoundRangesOwnTheirTicks: a round runs from its start to the tick before
// the next round's start, the last round to the demo's last tick, and a win
// tick never bounds a round.
func TestRoundRangesOwnTheirTicks(t *testing.T) {
	got := RoundRangesOf([]RoundSpan{
		{Number: 2, StartTick: 1000, EndTick: 1500},
		{Number: 1, StartTick: 100, EndTick: 400},
	}, 2000)
	if r := got[1]; r.Start != 100 || r.End != 999 {
		t.Errorf("round 1 = %+v, want 100..999", r)
	}
	if r := got[2]; r.Start != 1000 || r.End != 1999 {
		t.Errorf("round 2 = %+v, want 1000..1999", r)
	}
}
