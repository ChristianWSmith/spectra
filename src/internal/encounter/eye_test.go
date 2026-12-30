package encounter

import (
	"testing"
)

// eyeTestOcc blocks every sight line whose target is above z 58. With the shooter at
// (-200, 0, 64) the recorded eye 55 (box top 63) sees a different set of the enemy's
// sample points than the crouched eye 46 (box top 54).
func eyeTestOcc(_ int, _ [3]float64, b [3]float64) bool { return b[2] > 58 }

// TestEyeZIsRecorded: the sight test reads the recorded eye height and nothing else; the
// crouch flag chooses no height.
func TestEyeZIsRecorded(t *testing.T) {
	for _, p := range []Pos{{Eye: 55.25}, {Eye: 55.25, Duck: true}, {Eye: 63.96875}} {
		if got := eyeZ(p); got != p.Eye {
			t.Fatalf("eyeZ(%+v) = %v, want the recorded %v", p, got, p.Eye)
		}
	}
	// No recorded eye: no stand-in height, by stance or otherwise.
	for _, p := range []Pos{{}, {Duck: true}} {
		if got := eyeZ(p); got != 0 {
			t.Fatalf("eyeZ(%+v) = %v, want 0 (unknown, no constant)", p, got)
		}
	}
}

// TestSampleWithoutEyeTakesNoPart: a sample with no recorded eye height is neither a
// viewer nor a target. The same geometry with an eye is seen.
func TestSampleWithoutEyeTakesNoPart(t *testing.T) {
	open := func(int, [3]float64, [3]float64) bool { return false }
	with := Frame{Tick: 10, Players: map[uint64]Pos{
		1: {Side: "ct", Eye: 64}, 2: {X: 500, Side: "t", Eye: 64},
	}}
	if got := visibleEnemies(with, 1, open, VisibleFaceGrid{N: 2, Required: 1}); len(got) != 1 {
		t.Fatalf("with eyes the enemy is not visible: %v", got)
	}
	noEnemyEye := Frame{Tick: 10, Players: map[uint64]Pos{
		1: {Side: "ct", Eye: 64}, 2: {X: 500, Side: "t"},
	}}
	if got := visibleEnemies(noEnemyEye, 1, open, VisibleFaceGrid{N: 2, Required: 1}); len(got) != 0 {
		t.Fatalf("an enemy without a recorded eye is seen: %v", got)
	}
	if pairVisibleAt(noEnemyEye, 1, 2, open, VisibleFaceGrid{N: 2, Required: 1}) {
		t.Fatalf("a pair with an enemy without a recorded eye is visible")
	}
	noShooterEye := Frame{Tick: 10, Players: map[uint64]Pos{
		1: {Side: "ct"}, 2: {X: 500, Side: "t", Eye: 64},
	}}
	if got := visibleEnemies(noShooterEye, 1, open, VisibleFaceGrid{N: 2, Required: 1}); len(got) != 0 {
		t.Fatalf("a shooter without a recorded eye sees: %v", got)
	}
	if pairVisibleAt(noShooterEye, 1, 2, open, VisibleFaceGrid{N: 2, Required: 1}) {
		t.Fatalf("a pair whose shooter has no recorded eye is visible")
	}
}

// TestCountMissingEye: the samples without a recorded eye are counted, so the gap is
// visible in the build's stats.
func TestCountMissingEye(t *testing.T) {
	frames := []Frame{
		{Tick: 1, Players: map[uint64]Pos{1: {Side: "ct", Eye: 64}, 2: {Side: "t"}}},
		{Tick: 2, Players: map[uint64]Pos{1: {Side: "ct"}, 2: {Side: "t"}}},
	}
	if got := CountMissingEye(frames); got != 3 {
		t.Fatalf("CountMissingEye = %d, want 3", got)
	}
}

// TestEyeHalfwayChangesSight: a pawn halfway between the stances (recorded 55, still
// flagged crouched) sees a different set than the crouched height 46 would give.
func TestEyeHalfwayChangesSight(t *testing.T) {
	from := [3]float64{-200, 0, 64}
	bits := func(p Pos) string {
		s := ""
		for need := 1; need <= 8; need++ {
			if anyClear(from, p, eyeTestOcc, 0, VisibleFaceGrid{N: 2, Required: need}) {
				s += "1"
			} else {
				s += "0"
			}
		}
		return s
	}
	recorded := bits(Pos{Eye: 55, Duck: true})
	crouched := bits(Pos{Eye: 46, Duck: true})
	t.Logf("sight by required count 1..8: recorded 55 %s, recorded 46 %s", recorded, crouched)
	if recorded == crouched {
		t.Fatalf("the halfway eye sees what the crouched eye sees: %s", recorded)
	}
}

// TestWindowSampleSkipsNoEye: inside a window, a tick where one player has no recorded eye
// height gives no sample (no height is stored in its place); the neighbouring ticks are kept.
func TestWindowSampleSkipsNoEye(t *testing.T) {
	frames := []Frame{
		{Tick: 10, Players: map[uint64]Pos{1: {Side: "ct", Eye: 64}, 2: {X: 500, Side: "t", Eye: 64}}},
		{Tick: 11, Players: map[uint64]Pos{1: {Side: "ct", Eye: 64}, 2: {X: 500, Side: "t"}}},
		{Tick: 12, Players: map[uint64]Pos{1: {Side: "ct", Eye: 64}, 2: {X: 500, Side: "t", Eye: 46}}},
	}
	got := samplesFor(frames, 1, 2, 10, 12)
	if len(got) != 2 || got[0].Tick != 10 || got[1].Tick != 12 {
		t.Fatalf("samples = %+v, want ticks 10 and 12 only", got)
	}
	if got[1].P2Eye[2] != 46 {
		t.Fatalf("tick 12 enemy eye z = %v, want the recorded 46", got[1].P2Eye[2])
	}
}
