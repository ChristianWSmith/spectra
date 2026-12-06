package encounter

import "testing"

// Geometry of the smoke sightline test: segment vs sphere (SmokeRadius).

// TestSmokedAtSegmentThroughCloud: the eye-to-eye segment crossing a live
// cloud's center region is smoked; a segment far away (even at the same tick)
// is not.
func TestSmokedAtSegmentThroughCloud(t *testing.T) {
	vols := []SmokeVolume{{Round: 1, Start: 100, End: 200, X: 0, Y: 0, Z: 0}}
	// Segment (0,0,64)→(300,0,64): passes 0u from the cloud center in X/Y
	// (the vertical offset 64 is inside the 144u radius).
	if !SmokedAt(1, 150, [3]float64{0, 0, 64}, [3]float64{300, 0, 64}, vols) {
		t.Error("segment through the cloud = not smoked, want smoked")
	}
	// Same segment, 500u away from the cloud: clear.
	if SmokedAt(1, 150, [3]float64{500, 0, 64}, [3]float64{800, 0, 64}, vols) {
		t.Error("segment 500u from the cloud = smoked, want clear")
	}
	// The sphere is 3D: a segment 143u off to the side is inside, 145u is not
	// (radius boundary, both at the closest point of the segment).
	if !SmokedAt(1, 150, [3]float64{0, 143, 0}, [3]float64{100, 143, 0}, vols) {
		t.Error("segment 143u off-center = not smoked, want smoked (inside 144u)")
	}
	if SmokedAt(1, 150, [3]float64{0, 145, 0}, [3]float64{100, 145, 0}, vols) {
		t.Error("segment 145u off-center = smoked, want clear (outside 144u)")
	}
}

// TestSmokedAtEndpointClamp: the closest point of the segment to the cloud
// may be an endpoint — an enemy standing at the cloud edge (endpoint
// overshoot) is measured to that endpoint, not to the infinite line.
func TestSmokedAtEndpointClamp(t *testing.T) {
	vols := []SmokeVolume{{Round: 1, Start: 100, End: 200, X: 400, Y: 0, Z: 0}}
	// Segment ends at x=300; the cloud sits at x=400 (100u beyond the end):
	// the infinite line would pass through x=400, but the real segment stops —
	// distance is 100u → inside 144u anyway; push it out to prove the clamp.
	vols[0].X = 500 // 200u past the endpoint: outside the radius.
	if SmokedAt(1, 150, [3]float64{0, 0, 64}, [3]float64{300, 0, 64}, vols) {
		t.Error("cloud 200u past the segment endpoint = smoked, want clear (clamped to endpoint)")
	}
	// Degenerate segment (both eyes the same point): still tested as a point.
	vols[0].X = 50
	if !SmokedAt(1, 150, [3]float64{50, 0, 0}, [3]float64{50, 0, 0}, vols) {
		t.Error("point segment inside the cloud = not smoked, want smoked")
	}
}

// TestSmokedAtLifetimeAndRound: the flag is tick- and round-scoped — before
// the detonation, after the expiry, and in another round are all clear.
func TestSmokedAtLifetimeAndRound(t *testing.T) {
	vols := []SmokeVolume{{Round: 1, Start: 100, End: 200, X: 0, Y: 0, Z: 0}}
	seg := func() ([3]float64, [3]float64) {
		return [3]float64{0, 0, 64}, [3]float64{300, 0, 64}
	}
	a, b := seg()
	if SmokedAt(1, 99, a, b, vols) {
		t.Error("one tick before detonation = smoked, want clear")
	}
	if !SmokedAt(1, 100, a, b, vols) {
		t.Error("the detonation tick (inclusive) = not smoked, want smoked")
	}
	if !SmokedAt(1, 200, a, b, vols) {
		t.Error("the expiry tick (inclusive) = not smoked, want smoked")
	}
	if SmokedAt(1, 201, a, b, vols) {
		t.Error("one tick after expiry = smoked, want clear")
	}
	if SmokedAt(2, 150, a, b, vols) {
		t.Error("the same cloud in another round = smoked, want clear")
	}
}

// TestSmokedAtAnyMatch: several live clouds — ANY of them covering the
// segment smokes it; none covering leaves it clear.
func TestSmokedAtAnyMatch(t *testing.T) {
	vols := []SmokeVolume{
		{Round: 1, Start: 100, End: 200, X: 1000, Y: 1000, Z: 0}, // far away
		{Round: 1, Start: 150, End: 300, X: 150, Y: 0, Z: 0},     // on the segment
	}
	a, b := [3]float64{0, 0, 64}, [3]float64{300, 0, 64}
	if !SmokedAt(1, 160, a, b, vols) {
		t.Error("second live cloud covers the segment = not smoked, want smoked")
	}
	if SmokedAt(1, 160, a, b, []SmokeVolume{vols[0]}) {
		t.Error("only the far cloud live = smoked, want clear")
	}
}
