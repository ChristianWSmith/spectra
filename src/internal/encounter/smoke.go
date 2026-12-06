package encounter

// Smoke-aware sight lines (owner ruling 2026-12-05: "smoke aware encounter
// windows, but NOT blind-aware"). Live smoke reduces visibility; blind/flash
// events play NO part — they stay demo-truth display data.
//
// The flag is computed at WINDOW BUILD time and stored on each
// encounter_window_samples row (analysis-derived values are STORED at
// analyze time; read-time thresholding of rule outputs is forbidden).

// SmokeRadius is the smoke cloud radius in world units. 144u is the
// CS:GO-documented value and the constant a CS2 replay reimplementation uses
// (SMOKE_RADIUS = 144); CS2's actual value is UNPUBLISHED (CS2.md entry,
// retrieved 2026-12-05). It is an APPROXIMATION, never a measured CS2
// constant: every consumer treats the cloud as a sphere of this radius and
// nothing more precise is claimed.
const SmokeRadius = 144.0

// SmokeVolume is one smoke cloud's live span in one round: from its
// smokegrenade_detonate tick to its smokegrenade_expired tick, both
// inclusive, at the detonation position (the cloud releases on landing, so
// the det position is the rest position — CS2.md).
type SmokeVolume struct {
	Round      int
	Start, End int // inclusive ticks: det → expired
	X, Y, Z    float64
}

// live reports whether the cloud exists at tick (inclusive on both ends).
func (v SmokeVolume) live(tick int) bool {
	return tick >= v.Start && tick <= v.End
}

// segPointDist2 is the SQUARED distance from c to the segment a-b: project c
// onto the (infinite) line, clamp the parameter to [0,1] so an endpoint
// overshoot measures to the nearer endpoint, and return the squared length of
// c minus that closest point. Squared throughout — every caller compares
// against a squared radius, so no sqrt is spent.
func segPointDist2(a, b, c [3]float64) float64 {
	dx, dy, dz := b[0]-a[0], b[1]-a[1], b[2]-a[2]
	len2 := dx*dx + dy*dy + dz*dz
	var t float64
	if len2 > 0 {
		t = ((c[0]-a[0])*dx + (c[1]-a[1])*dy + (c[2]-a[2])*dz) / len2
		if t < 0 {
			t = 0
		} else if t > 1 {
			t = 1
		}
	}
	px, py, pz := a[0]+t*dx-c[0], a[1]+t*dy-c[1], a[2]+t*dz-c[2]
	return px*px + py*py + pz*pz
}

// SmokedAt reports whether the eye-to-eye segment a-b passes within
// SmokeRadius of a LIVE smoke at tick — the per-tick sightline coverage test.
// The cloud is treated as a sphere of radius SmokeRadius centered at its
// detonation position (documented approximation, see SmokeRadius): the
// segment intersects it exactly when the sphere's center is within SmokeRadius
// of the segment (segPointDist2). Multiple live smokes are ANY-match; round
// must equal the window's round, so a cloud in another round never counts.
// Blind/flash events never reach this function (owner ruling: not
// blind-aware).
func SmokedAt(round, tick int, a, b [3]float64, vols []SmokeVolume) bool {
	r2 := SmokeRadius * SmokeRadius
	for _, v := range vols {
		if v.Round != round || !v.live(tick) {
			continue
		}
		if segPointDist2(a, b, [3]float64{v.X, v.Y, v.Z}) <= r2 {
			return true
		}
	}
	return false
}
