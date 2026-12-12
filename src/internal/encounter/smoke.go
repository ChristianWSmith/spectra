package encounter

import "github.com/ChristianWSmith/spectra/internal/thresholds"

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
const SmokeRadius = thresholds.SmokeRadius

// SmokeCloud is a smoke's RECONSTRUCTED voxel cloud (smokevox.Timeline —
// the owner's marriage ruling, 2026-12-06: visibility and the replay's
// voxel propagation are ONE truth). An interface here keeps this package
// dependency-free; nil Cells falls back to the sphere model below.
type SmokeCloud interface {
	// SegHits reports whether the eye-to-eye segment passes through a
	// filled cell of the cloud at tick (the HE carve is already inside the
	// cloud: a sightline through a blown-open hole reads clear).
	SegHits(tick int, a, b [3]float64) bool
	// FirstTick is the first tick any cell exists (growth start); before
	// it the cloud has not formed yet.
	FirstTick() int
}

// SmokeVolume is one smoke cloud's live span in one round: from its
// smokegrenade_detonate tick to its smokegrenade_expired tick, both
// inclusive, at the detonation position (the cloud releases on landing, so
// the det position is the rest position — CS2.md).
type SmokeVolume struct {
	Round      int
	Start, End int // inclusive ticks: det → expired
	X, Y, Z    float64
	// Entity is the projectile entity id the detonation row carried (the
	// pairing key the replay's journal map uses — smokeVoxKey(round,
	// entity)); 0 when the row had none.
	Entity int
	// Cells is the reconstructed voxel cloud for this volume (joined by
	// (round, entity) at window build). nil ⇒ the sphere fallback.
	Cells SmokeCloud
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

// SmokedAt reports whether the eye-to-eye segment a-b passes through the
// smoke at tick. When the volume carries its reconstructed voxel cloud
// (Cells, the married model — owner 2026-12-06) the cloud decides: the
// segment must cross a FILLED cell at that tick, so a sightline through
// an HE-carved hole reads clear, and the wall-clipped footprint decides
// instead of the bounding sphere. A cloud that has not started growing
// yet (tick < FirstTick) and a volume with NO cloud (POV PVS gap, an
// import before the stream existed) fall back to the documented sphere
// model: the cloud treated as a sphere of radius SmokeRadius centred at
// its detonation position (see SmokeRadius). Multiple live smokes are
// ANY-match; round must equal the window's round, so a cloud in another
// round never counts. Blind/flash events never reach this function
// (owner ruling: not blind-aware).
func SmokedAt(round, tick int, a, b [3]float64, vols []SmokeVolume) bool {
	r2 := SmokeRadius * SmokeRadius
	for _, v := range vols {
		if v.Round != round || !v.live(tick) {
			continue
		}
		if v.Cells != nil {
			if tick < v.Cells.FirstTick() {
				// The journal has not grown a cell yet — the sphere
				// fallback covers the detonation sliver.
				if segPointDist2(a, b, [3]float64{v.X, v.Y, v.Z}) <= r2 {
					return true
				}
				continue
			}
			if v.Cells.SegHits(tick, a, b) {
				return true
			}
			continue // the cloud is the truth for this smoke
		}
		if segPointDist2(a, b, [3]float64{v.X, v.Y, v.Z}) <= r2 {
			return true
		}
	}
	return false
}
