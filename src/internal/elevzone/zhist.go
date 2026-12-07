package elevzone

import (
	"math"
	"sort"
)

// Stage 3.4 — the area-weighted z-histogram: MAP-GLOBAL band assignment
// for the level split (run between the march and the island cull, so both
// stage 3.5 and stage 4 consume the same partition).
//
// The side-view diagnosis (2026-12-06) showed level structure is
// MAP-GLOBAL while the pipeline defines it PER CELL: de_nuke's ground
// plane (−450..−400) lies under 94.6% of kept cells and its roof
// (200..250) over 61.7%, de_dust2's shell (800..850) over 95.2% — yet
// each cell gap-chained its own raw surface stack into cell-local
// "levels" that drift from cell to cell (5.75 raw surfaces/cell → 2.95
// pairs/cell). This stage measures the map's walkable-surface AREA over
// z ONCE: the histogram's peaks are the global planes (floors, ceilings,
// shells), the valleys between them are band boundaries, and every cell
// partitions its stack along the same lines.
//
// METHOD — area-weighted z-histogram storey segmentation, the published
// BIM/building-model method (do not re-derive the literature):
//
//   - "Automated Storey Separation of Buildings from Airborne LiDAR
//     Data" Remote Sensing 13(17):3384 (2021),
//     https://www.mdpi.com/2072-4292/13/17/3384 — vertical histogram,
//     full bins by MAD, connected components of full bins as planes,
//     neighbouring-plane merging;
//   - VOX2BIM+ (PFG 2023, doi:10.1007/s41064-023-00243-1);
//   - "A Specialized Pipeline for Semantic 3D Modeling of Buildings from
//     Airborne LiDAR Data" Jimaging 4(10):261 (2024),
//     doi:10.3390/jimaging10100261.
//
// CONSTANTS — one set, derived or cited, never per-map (the owner's
// constants discipline):
//
//   - Bin width = DefaultGap (65), the canonical level-separation scale:
//     two planes closer than the gap are ONE level by the very rule this
//     histogram feeds, so one bin per level-scale window is the coarsest
//     binning that still separates every pair the rule separates (no new
//     magic number — the level rule's own constant).
//   - Full-bin mass = median + (3.5/0.6745)·MAD of the bin masses — the
//     modified z-score outlier convention (Iglewicz & Hoaglin, "A
//     Practical Guide to Robust Outlier Detection", in Hoaglin, Mosteller
//     & Tukey, Understanding Robust and Exploratory Data Analysis, 1993:
//     M = 0.6745·(x − median)/MAD flags an outlier at |M| > 3.5), which
//     is the MAD threshold the 2021 paper's "full bin" plane detector
//     uses. Degenerate MAD = 0 (a sparse histogram — half the bins empty)
//     collapses the threshold to the median, and to 0 when that is 0 too:
//     every occupied bin is then full, bands become occupancy runs, and
//     the boundary cut can only fall in an EMPTY z-run — where two
//     straddling surfaces are more than DefaultGap apart, so the gap rule
//     already cuts there. The degenerate case is therefore a conservative
//     no-op, never a tuned number.
//   - A BAND = one connected component of full bins (the 2021 paper's
//     connected components); its PEAK = the component's maximum-mass bin
//     centre; the boundary between neighbouring bands = the VALLEY, the
//     minimum-mass bin between them (centre; ties → the lowest bin —
//     deterministic). Outer bands extend to ±Inf, so every surface is
//     assigned and no z falls outside the partition. Neighbour merging
//     beyond adjacency is not applied: two components are already
//     separated by a below-threshold valley, i.e. they are distinct
//     planes by the paper's own full-bin criterion.
//
// AREA WEIGHT: stage 1 rasterizes plane-per-cell, so every counted
// surface IS one lattice cell's footprint of one plane — each contributes
// CellSize² of walkable area. The histogram is built from the COUNTED set
// (Surfaces[].reach — the mask-kept footprint, pre-cull): it measures the
// playable map, never the void the radar mask already culled.
//
// SEAM: the partition reaches the level split through
// splitLevelClusters(zs, gap, bounds) — the ONE canonical level rule,
// shared by Ambiguity and the island cull exactly as before. Bounds are
// an additional CUT at a band boundary: surfaces pre-assigned to global
// bands, gap-chaining still applies within a band (the "feed" seam — the
// smallest change that makes the bands global). With no histogram built
// (bounds nil) behavior is byte-identical to the island-cull wave.

// modifiedZFactor is the Iglewicz–Hoaglin modified z-score cutoff's
// scale: 3.5 / 0.6745 — a bin mass flags full when its modified z-score
// exceeds 3.5. One number, cited above, every map.
const modifiedZFactor = 3.5 / 0.6745

// ZHistStats is one BuildZBands run's audit: the marchzones run line, the
// side-view dump's provenance and the tests' assertions. Bounds and
// Peaks are ascending; empty (Bands ≤ 1) means the map has no detectable
// global structure and the level split runs exactly as without H.
type ZHistStats struct {
	// Surfaces is how many counted surfaces contributed mass.
	Surfaces int `json:"surfaces"`
	// Bins is the number of DefaultGap-wide bins spanning the z range.
	Bins int `json:"bins"`
	// Full is how many bins passed the MAD full-bin threshold.
	Full int `json:"full"`
	// Bands is the number of connected components of full bins.
	Bands int `json:"bands"`
	// Threshold is the full-bin mass threshold (area units, diagnostic).
	Threshold float64 `json:"threshold"`
	// Bounds are the interior band boundaries — valley-bin centres,
	// ascending; nil when the map resolved to ≤ 1 band.
	Bounds []float64 `json:"bounds,omitempty"`
	// Peaks are each band's peak-bin centre, ascending (one per band).
	Peaks []float64 `json:"peaks,omitempty"`
}

// BuildZBands measures the area-weighted z-histogram over the analysis's
// COUNTED surfaces and stores the band partition on the Analysis (the
// bounds splitLevelClusters consults). Call it once, after March and
// BEFORE CullIslands — the cull's island granularity consumes the same
// partition as stage 4. Returns the audit stats; a map with no counted
// surface or no detectable band structure stores nil bounds (H is a
// no-op there, byte-identical to the run without it).
func (a *Analysis) BuildZBands() ZHistStats {
	stats := ZHistStats{}
	// Pass 1: the z range over counted surfaces (quantized — the same
	// ZQuantum the level split thresholds on).
	lo, hi := int64(0), int64(0)
	have := false
	for ni := range a.Nodes {
		nd := &a.Nodes[ni]
		for j := nd.surfStart; j < nd.surfEnd; j++ {
			if !a.Surfaces[j].reach {
				continue
			}
			b := zBin(quantizeZ(a.Surfaces[j].z))
			if !have {
				lo, hi, have = b, b, true
				continue
			}
			lo, hi = min(lo, b), max(hi, b)
		}
	}
	if !have {
		a.zstats = stats
		return stats
	}
	// Pass 2: area mass per bin (each counted surface = CellSize² of
	// walkable area standing on that plane).
	mass := make([]float64, hi-lo+1)
	for ni := range a.Nodes {
		nd := &a.Nodes[ni]
		for j := nd.surfStart; j < nd.surfEnd; j++ {
			if !a.Surfaces[j].reach {
				continue
			}
			mass[zBin(quantizeZ(a.Surfaces[j].z))-lo] += CellSize * CellSize
			stats.Surfaces++
		}
	}
	stats.Bins = len(mass)

	// Full-bin threshold: median + modifiedZFactor·MAD over the bin
	// masses (the cited convention in the package note).
	sorted := append([]float64(nil), mass...)
	sort.Float64s(sorted)
	med := medianOf(sorted)
	devs := make([]float64, len(sorted))
	for i, v := range sorted {
		devs[i] = math.Abs(v - med)
	}
	sort.Float64s(devs)
	threshold := med + modifiedZFactor*medianOf(devs)
	stats.Threshold = threshold

	// Connected components of full bins → bands; peak = the component's
	// maximum-mass bin (ties → lowest bin).
	type comp struct{ start, end int } // inclusive bin indices into mass
	var comps []comp
	for i := 0; i < len(mass); {
		if mass[i] > threshold {
			j := i
			for j+1 < len(mass) && mass[j+1] > threshold {
				j++
			}
			comps = append(comps, comp{start: i, end: j})
			stats.Full += j - i + 1
			i = j + 1
			continue
		}
		i++
	}
	stats.Bands = len(comps)
	if len(comps) <= 1 {
		// No (or one) band: nothing to partition — H is a no-op.
		a.zstats = stats
		return stats
	}
	for k, c := range comps {
		peak := c.start
		for i := c.start + 1; i <= c.end; i++ {
			if mass[i] > mass[peak] {
				peak = i
			}
		}
		stats.Peaks = append(stats.Peaks, binCentre(int(lo)+peak))
		if k == 0 {
			continue
		}
		// The boundary between this band and the previous one: the
		// valley — minimum-mass bin strictly between the components
		// (ties → the lowest bin, deterministic).
		gapLo, gapHi := comps[k-1].end+1, c.start-1
		valley := gapLo
		for i := gapLo + 1; i <= gapHi; i++ {
			if mass[i] < mass[valley] {
				valley = i
			}
		}
		stats.Bounds = append(stats.Bounds, binCentre(int(lo)+valley))
	}
	a.zBounds = stats.Bounds
	a.zstats = stats
	return stats
}

// ZBandStats returns the stored partition audit (zero value when no
// histogram was built) — the dev tool's run line and dump provenance.
func (a *Analysis) ZBandStats() ZHistStats { return a.zstats }

// zBin is the DefaultGap-wide bin a quantized z falls in (edges at
// multiples of DefaultGap — the level rule's own scale).
func zBin(qz float64) int64 { return int64(math.Floor(qz / float64(DefaultGap))) }

// binCentre is a bin's z centre — the representative z of a peak or a
// valley (a valley centre is never an integer z when DefaultGap is odd,
// so a quantized surface z never sits exactly on a boundary).
func binCentre(b int) float64 { return (float64(b) + 0.5) * float64(DefaultGap) }

// medianOf takes the median of an ASCENDING slice (mean of the middle two
// on an even count; 0 for an empty slice).
func medianOf(s []float64) float64 {
	switch len(s) {
	case 0:
		return 0
	case 1:
		return s[0]
	}
	m := len(s) / 2
	if len(s)%2 == 1 {
		return s[m]
	}
	return (s[m-1] + s[m]) / 2
}

// bandOfZ is the global band a standing z belongs to: the number of
// valley boundaries at or below it (bands are contiguous, the outer ones
// unbounded). A boundary value belongs to the band ABOVE it — bands.go's
// half-open convention, one spelling for both partitions. bounds must be
// ascending; nil = one band.
func bandOfZ(z float64, bounds []float64) int {
	i := sort.SearchFloat64s(bounds, z)
	if i < len(bounds) && bounds[i] == z {
		i++
	}
	return i
}
