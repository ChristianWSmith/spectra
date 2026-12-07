package elevzone

import "math"

// Band is one LEVEL BAND: the world-Z range one radar panel covers — the
// pack's `layers[]` entry (half-open [ZMin, ZMax), the layers.js
// convention in frontend/src/lib/replay/layers.js), or the install's
// overview verticalsections when no pack declares layers.
//
// Stage 4 partitions each cell's reachable clusters by band and emits a
// box only when two clusters share one band (owner ruling, 2026-12-04):
// clusters in DIFFERENT bands are separated by the multi-panel display
// already — each band renders as its own panel — so a cross-band
// overlap is never indicator ambiguity on any one panel. The evidence
// basis: every hand-authored box is intra-band with band-boundary
// z_min/z_max scopes (Nuke catwalk's scope is exactly −495), and the
// region-only design forbids indiscriminate whole-floor marking
// (layers.js: "a mark is only meaningful at an XY where an entity
// could reasonably be at two heights").
//
// A map with no declared sections is ONE band covering everything:
// with a single panel the indicator is the only disambiguation, so
// every multi-cluster cell stays eligible (documented as correct —
// nothing separates the floors there but the box itself).
type Band struct {
	ZMin float64 `json:"z_min"`
	ZMax float64 `json:"z_max"`
}

// bandIndexFor is the band a standing z belongs to — the port of
// layers.js layerIndexForZ, so stage 4 partitions clusters by exactly
// the rule the display assigns entities to panels with:
//
//   - HALF-OPEN [ZMin, ZMax): the first band claiming z wins, so a
//     boundary value belongs to the band whose ZMin it is (Nuke −495 is
//     the Upper band's, never the Lower band's) — never both;
//   - a band with a non-finite bound (NaN or ±Inf) never claims (an
//     unbounded range would swallow every z — layers.js skips it too);
//   - a z outside every band — or no bands at all — falls back to band
//     0, the default panel's index (layers.js never guesses a
//     non-default panel it cannot prove).
func bandIndexFor(z float64, bands []Band) int {
	if len(bands) == 0 || math.IsNaN(z) {
		return 0
	}
	for i, b := range bands {
		if !finite(b.ZMin) || !finite(b.ZMax) {
			continue
		}
		if z >= b.ZMin && z < b.ZMax {
			return i
		}
	}
	return 0
}

// finite reports whether a bound is a real number (layers.js
// Number.isFinite: NaN and ±Inf are not).
func finite(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

// BandIndexFor is bandIndexFor's exported form — the --zoneprov dump
// labels each region's band with exactly the rule stage 4 partitions by
// (half-open [ZMin,ZMax), fallback 0 — see bandIndexFor).
func BandIndexFor(z float64, bands []Band) int { return bandIndexFor(z, bands) }
