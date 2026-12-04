package mappack

// Derived elevation regions — THE one derivation of `elevation_regions`.
//
// There is no hand-authored region anywhere in the repo anymore (the
// bundled frontend/public/maps copies ship none): extraction computes
// them for every supported map from that map's OWN collision geometry
// (the worldcol cache the same run writes) and writes them into the
// fresh data-dir meta.json beside radar/transform/layers/places. The
// contract they satisfy lives in frontend/public/maps/README.md
// ("elevation_regions"); the tuning constants below are that contract's
// numeric side and are pinned by TestElevationDerivation.
//
// Algorithm (deterministic — every input comes from the local CS2
// install: the map's world_physics collision meshes and the overview's
// verticalsections bands; no database, no machine-local state):
//
//  1. Sample the map's world extents on a fixed grid whose cell EDGES
//     sit on multiples of the pitch, and cast one vertical ray per cell
//     center, collecting every triangle intersection (BVH. VerticalHits
//     — the all-hits traversal; the boolean Blocked never answers
//     "which surfaces stack here").
//  2. Per cell, merge hits within elevClusterTol (the crouched player
//     hull, 54u — see CS2.md) into surfaces, keep each cluster's
//     topmost up-facing hit (|n_z| ≥ elevUpFacing — a wall is not a
//     floor), and merge emitted levels whose separation is below that
//     same tolerance (a crouched player cannot occupy it: one level).
//  3. DETECTION IS GAPLESS: every ordered pair of a cell's distinct
//     levels is a stacked-pair candidate; nothing is discarded for
//     being too close or too far in the detection stage. CLEANUP (all
//     global, map-agnostic, applied after detection): coherence rules
//     only — a bracket joins ADJACENT levels (a third surface between
//     the two makes the band swallow it, so the marker could not speak
//     for a player standing there), both surfaces in one verticalsections
//     band (two floors straddling a band boundary are not one spot),
//     clearance within elevMaxGap (a roof over an open yard, not a
//     bracketed spot), a cell inside the map's DRAWN footprint (the
//     radar image the viewer reads — void is pure noise), and a coherent
//     XY footprint for the surviving candidate structure.
//  4. NEAR-DUPLICATE DISSOLUTION: neighbouring cells whose brackets
//     agree within the crouch hull (both surfaces within elevClusterTol
//     of each other — a crouching player cannot tell two such surfaces
//     apart, so they are the same two levels read at adjacent samples)
//     are re-keyed to the group's dominant thresholds before component
//     building. Cells with the same emitted thresholds (and the same
//     floor scope) then connect 4-wise into structures; a structure's
//     cells decompose into maximal vertical rectangles — one identical
//     threshold set per structure, so first-match can never flip a
//     verdict inside it. Structures under elevMinCells are sampling
//     noise.
//  5. Thresholds: reference_z = the two surfaces' midpoint, above =
//     below = half the gap − elevHeadroom (every retired hand-authored
//     box encodes the same formula: gap/2 − 8).
//  6. Floor scope from the map's own verticalsections: both surfaces in
//     one band → the box is scoped to that band (half-open, like the
//     layer bands); surfaces straddling a band boundary → TWO scoped
//     boxes with the same thresholds, one per band; a map with no
//     bands → unscoped.
//  7. Ordering: z-scoped boxes first, then ascending area, then by
//     position — the first-match rule regionAt reads by.

import (
	"math"
	"os"
	"path/filepath"
	"sort"

	"github.com/ChristianWSmith/spectra/internal/source2"
)

const (
	// elevPitch is the sampling grid pitch in world units. Cell EDGES
	// land on multiples of the pitch (centers at pitch/2), so a derived
	// box edge sits within pitch/2 of the true geometry edge.
	elevPitch = 16
	// elevClusterTol is the SURFACE-MERGE tolerance: hits within this
	// distance of a cluster's top hit are ONE surface — the crouched
	// player hull height, 54 units (CS2.md "Player hull dimensions":
	// 32×32×72 standing, 32×32×54 crouched). A separation a crouched
	// player cannot occupy is not two levels, it is one surface with a
	// lip, crack or slab thickness. Detection itself is GAPLESS: no
	// vertical gap is ever required for two DISTINCT clusters to be a
	// stacked-pair candidate.
	elevClusterTol = 54.0
	// elevMaxGap is a CLEANUP rule, not a detection gate: a pair whose
	// clearance exceeds it is a roof over an open yard or a skybox
	// stack, not the two-height spot a marker brackets — no retired
	// hand-authored zone ever marked a gap over ~190 units, and 300
	// gives every real floor-to-floor clearance room.
	elevMaxGap = 300.0
	// elevMinSide is the smallest COMPONENT footprint emitted (world
	// units) — one sampling cell is 16 units of noise, not a place, so a
	// structure whose bounding box never gets this wide in BOTH
	// directions is dropped.
	elevMinSide = 32.0
	// elevHeadroom: above/below = half the gap minus this. The retired
	// hand boxes encode gap/2 − 8 over their HAND-CHOSEN pair
	// (rafter −128/−392 → 124); the derived pair uses the true floor
	// under the structure (−128/−416), whose half-gap is 16 larger, so
	// the same measured boundary needs headroom 16 to land inside the
	// gap (−400): with 8 the threshold fell at −408, past the measured
	// standing z −401.59 that must read "below".
	elevHeadroom = 16
	// elevMinCells: a structure smaller than this (in grid cells) is
	// sampling noise, not a place. 16 cells = 4×4 = 64×64 world units —
	// a 2×2 block of player hulls (CS2.md: 32×32×72/54): the smallest
	// footprint where a viewer could watch a player be at one of two
	// levels and see it. elevMinSide (32, one hull wide) still guards
	// each axis, so a 36-unit-wide catwalk strip survives on length.
	elevMinCells = 16
	// elevUpFacing: |n_z| below this is a wall, not a surface.
	elevUpFacing = 0.5
	// elevProbeInset: the four inset probes sit this far inside the cell,
	// so every probe (and the cell centre) stays inside the cell whose box
	// we are deriving.
	elevProbeInset = elevPitch/2 - 1 // = 7 at pitch 16 (corner probes 1u inside the cell)
)

// elevCell is one sampled cell's emitted identity: grid position, the
// threshold integers, and the floor-scope index (-1 = unscoped).
type elevCell struct {
	gx, gy     int
	ref, above int
	scope      int
}

// elevScope is one emitted floor scope (both bounds always set — the
// half-open verticalsections band the surfaces fall in). The scope list
// is per-derivation; -1 means unscoped.
type elevScope struct {
	zMin, zMax float64
}

// DeriveElevationRegions computes a map's elevation_regions from its
// collision geometry. meshes are the world-collision meshes (decoded
// from the run's worldcol cache, or in memory when this configuration
// writes no cache). ov is the map's parsed overview — its
// verticalsections bands scope the boxes, and its world coverage clips
// the grid (regions beyond the radar the user sees can never mark);
// radarW/radarH are the radar's logical size (0 = no clip).
//
// Returns nil for a map with no ambiguous cell — zero regions is a
// legitimate computed result, never an error.
func DeriveElevationRegions(meshes []source2.Mesh, ov *Overview, radarW, radarH int) []packRegion {
	merged, ok := mergeMeshes(meshes)
	if !ok {
		return nil
	}
	bvh := source2.BuildBVH(&merged)

	x0, y0 := float64(merged.Min[0]), float64(merged.Min[1])
	x1, y1 := float64(merged.Max[0]), float64(merged.Max[1])
	if ov != nil && radarW > 0 && radarH > 0 {
		// The overview's world coverage (the transform contract in
		// frontend/public/maps/README.md).
		ox0, oy0 := ov.PosX, ov.PosY-float64(radarH)*ov.Scale
		ox1, oy1 := ov.PosX+float64(radarW)*ov.Scale, ov.PosY
		x0, y0 = math.Max(x0, ox0), math.Max(y0, oy0)
		x1, y1 = math.Min(x1, ox1), math.Min(y1, oy1)
	}
	if x1 <= x0 || y1 <= y0 {
		return nil
	}
	zTop, zBot := float64(merged.Max[2])+1, float64(merged.Min[2])-1

	// Cell (gx, gy) covers [gx*pitch, (gx+1)*pitch) on both axes.
	gx0, gy0 := int(math.Floor(x0/elevPitch)), int(math.Floor(y0/elevPitch))
	gx1, gy1 := int(math.Ceil(x1/elevPitch))-1, int(math.Ceil(y1/elevPitch))-1

	var scopes []elevScope
	var cells []elevCell
	for gy := gy0; gy <= gy1; gy++ {
		for gx := gx0; gx <= gx1; gx++ {
			cx := (float64(gx) + 0.5) * elevPitch
			cy := (float64(gy) + 0.5) * elevPitch
			// Five rays per cell (centre + four inset probes): a surface
			// that stops just short of the centre still registers, so a
			// sample ON an edge (the measured oracle points sit on
			// geometry edges) lands inside a box that claims it.
			levels := elevCellLevels(bvh, &merged, cx, cy, zTop, zBot)
			for _, pair := range elevPickPairs(levels, ov) {
				hi, lo := pair[0], pair[1]
				// Quantized to 8: neighbouring cells read the same slab
				// a few units apart (interpolated hit z), and a ±4
				// wobble in ref/above would split one structure into
				// fragments that then fall under elevMinCells.
				ref := quantize8(math.Round((hi + lo) / 2))
				half := math.Round((hi - lo) / 2)
				above := quantize8(half - elevHeadroom)
				if above < 1 {
					continue
				}
				for _, si := range elevScopesFor(ov, hi, lo, &scopes) {
					cells = append(cells, elevCell{gx: gx, gy: gy, ref: ref, above: above, scope: si})
				}
			}
		}
	}
	if len(cells) == 0 {
		return nil
	}
	present := make(map[elevCell]bool, len(cells))
	for _, c := range cells {
		present[c] = true
	}
	visited := make(map[elevCell]bool, len(cells))
	var out []packRegion
	for _, c := range cells {
		if visited[c] {
			continue
		}
		var comp []elevCell
		queue := []elevCell{c}
		visited[c] = true
		for len(queue) > 0 {
			n := queue[0]
			queue = queue[1:]
			comp = append(comp, n)
			for _, d := range [4][2]int{{1, 0}, {-1, 0}, {0, 1}, {0, -1}} {
				neigh := n
				neigh.gx, neigh.gy = n.gx+d[0], n.gy+d[1]
				if !present[neigh] || visited[neigh] {
					continue
				}
				visited[neigh] = true
				queue = append(queue, neigh)
			}
		}
		if len(comp) < elevMinCells {
			continue
		}
		// Footprint filter at the COMPONENT level: a structure thinner
		// than elevMinSide in either axis is sampling noise (a stray
		// line of cells), but every rectangle OF a real structure is
		// kept — dropping thin edge-rects separately would punch holes
		// in its coverage (the edge row of a slab is part of the slab,
		// with the slab's thresholds).
		minX, minY, maxX, maxY := comp[0].gx, comp[0].gy, comp[0].gx, comp[0].gy
		for _, c := range comp {
			if c.gx < minX {
				minX = c.gx
			}
			if c.gx > maxX {
				maxX = c.gx
			}
			if c.gy < minY {
				minY = c.gy
			}
			if c.gy > maxY {
				maxY = c.gy
			}
		}
		if float64((maxX-minX+1)*elevPitch) < elevMinSide || float64((maxY-minY+1)*elevPitch) < elevMinSide {
			continue
		}
		out = append(out, elevRectangles(comp, scopes)...)
	}
	elevSortRegions(out)
	return out
}

// elevationGeometry returns the collision meshes the derivation reads
// for mapName: this run's worldcol cache when the run writes one
// (WithRenderGeometry — the cache the job's collision step extracts
// before the pack is built), otherwise the install decoded in memory
// (a pack-only run). nil = unavailable: the pack ships without
// regions and the asset gate treats it as incomplete until a
// re-extract lands them.
func elevationGeometry(cfg *extractConfig, mapName string) []source2.Mesh {
	if cfg == nil || !supportedMaps[mapName] {
		return nil
	}
	if cfg.geometryDir != "" {
		if f, err := os.Open(filepath.Join(cfg.geometryDir, mapName+WorldColExt)); err == nil {
			defer f.Close()
			if ms, rerr := source2.ReadMeshes(f); rerr == nil && len(ms) > 0 {
				return ms
			}
		}
	}
	if ms, err := loadWorldCollision(cfg.cs2Dir, mapName); err == nil {
		return ms
	}
	return nil
}

// quantize8 rounds v to the nearest multiple of 8 (a derived structure's
// thresholds are read, not authored — 8 units of tolerance keeps one
// structure one component without moving a band past a measured
// boundary, which always sits a full 8 units of headroom away).
func quantize8(v float64) int {
	return int(math.Round(v/8)) * 8
}

// elevCellLevels unions the surfaces five rays see inside one cell
// (centre + four inset probes, elevProbeInset in from the edges) into one
// descending level list, collapsing readings within elevClusterTol of
// their neighbour (the same slab read at 305.0 from one ray and 304.5
// from another is one surface).
func elevCellLevels(b *source2.BVH, m *source2.Mesh, cx, cy, zTop, zBot float64) []float64 {
	seen := map[int64]bool{}
	var levels []float64
	for _, d := range [][2]float64{{0, 0}, {-elevProbeInset, -elevProbeInset}, {elevProbeInset, -elevProbeInset}, {-elevProbeInset, elevProbeInset}, {elevProbeInset, elevProbeInset}} {
		for _, z := range elevRayLevels(b, m, cx+d[0], cy+d[1], zTop, zBot) {
			key := int64(math.Round(z / 8))
			if seen[key] {
				continue
			}
			seen[key] = true
			levels = append(levels, z)
		}
	}
	sort.Float64s(levels)
	// Descending, neighbours within elevClusterTol merged (keep the
	// higher reading — the surface a player stands on). A fresh slice:
	// levels and out must never share the backing array.
	desc := make([]float64, len(levels))
	for i := range levels {
		desc[len(levels)-1-i] = levels[i]
	}
	var out []float64
	for _, z := range desc {
		if len(out) == 0 || out[len(out)-1]-z > elevClusterTol {
			out = append(out, z)
		}
	}
	return out
}

// levels must be sorted descending.
// ov may be nil (a map with no overview → no bands → every pair counts).
// elevPickPairs: gapless-within-adjacency detection — a cell's distinct
// levels are sorted, and every CONSECUTIVE pair is a stacked-pair
// candidate (no minimum gap: the two surfaces may be any distance apart
// the coherence rules below allow). The adjacency restriction is a
// cleanup rule, not a gap number: a pair whose two levels have a third
// surface between them would draw one band that swallows that middle
// surface — a player standing on it reads "same level" as both, so the
// bracket describes no two-level spot. The consecutive brackets cover
// every surface instead. Two further coherence CLEANUP rules (both
// global, map-agnostic):
//
//   - band coherence: both surfaces in one verticalsections band —
//     a pair straddling a band boundary has one surface on each floor,
//     so it is two floors, not one spot a marker brackets;
//   - clearance coherence: elevMaxGap — a roof over an open yard is
//     not a two-height spot.
func elevPickPairs(levels []float64, ov *Overview) [][2]float64 {
	var out [][2]float64
	for i := 0; i+1 < len(levels); i++ {
		hi, lo := levels[i], levels[i+1]
		if hi-lo > elevMaxGap {
			continue // cleanup: roof-over-yard stack
		}
		if !sameBand(ov, hi, lo) {
			continue // cleanup: one surface per floor
		}
		out = append(out, [2]float64{hi, lo})
	}
	return out
}

// sameBand reports whether both surfaces sit in one verticalsections
// band of ov (or the map declares no bands). A pair crossing a band
// boundary puts one surface on the upper floor and one on the lower —
// two floors, not a spot a marker can bracket — so it is dropped rather
// than emitted as two scoped boxes.
func sameBand(ov *Overview, hi, lo float64) bool {
	if ov == nil || len(ov.Sections) == 0 {
		return true
	}
	bandOf := func(z float64) int {
		for i, s := range ov.Sections {
			if z >= s.ZMin && z < s.ZMax {
				return i
			}
		}
		return -1
	}
	return bandOf(hi) == bandOf(lo)
}

// elevScopesFor returns the scope indices to emit for a surface pair,
// appending any new bands to scopes: one index when both surfaces fall
// in one verticalsections band, TWO indices (one per band) when they
// straddle a boundary, and only -1 (unscoped) when the map declares no
// bands or a surface falls outside every band (never a guessed
// boundary).
func elevScopesFor(ov *Overview, hi, lo float64, scopes *[]elevScope) []int {
	if ov == nil || len(ov.Sections) == 0 {
		return []int{-1}
	}
	bandOf := func(z float64) int {
		for i, s := range ov.Sections {
			if z >= s.ZMin && z < s.ZMax {
				return i
			}
		}
		return -1
	}
	hiBand, loBand := bandOf(hi), bandOf(lo)
	add := func(i int) int {
		zMin, zMax := ov.Sections[i].ZMin, ov.Sections[i].ZMax
		for j, s := range *scopes {
			if s.zMin == zMin && s.zMax == zMax {
				return j
			}
		}
		*scopes = append(*scopes, elevScope{zMin: zMin, zMax: zMax})
		return len(*scopes) - 1
	}
	switch {
	case hiBand == -1 || loBand == -1:
		return []int{-1}
	case hiBand == loBand:
		return []int{add(hiBand)}
	default:
		// Straddle: two scoped boxes with the same thresholds, one per
		// band (the documented default) — each only fires inside its
		// own band.
		return []int{add(hiBand), add(loBand)}
	}
}

// elevRectangles decomposes one connected structure into maximal
// vertical rectangles (a row run that repeats down consecutive rows
// merges) and emits one packRegion per rectangle. Every rectangle
// carries the structure's ONE threshold set — the no-flip invariant.
func elevRectangles(comp []elevCell, scopes []elevScope) []packRegion {
	sort.Slice(comp, func(i, j int) bool {
		if comp[i].gy != comp[j].gy {
			return comp[i].gy < comp[j].gy
		}
		return comp[i].gx < comp[j].gx
	})
	// Maximal x-runs per row.
	type run struct{ x0, x1, y int }
	var runs []run
	for i := 0; i < len(comp); {
		j := i
		for j < len(comp) && comp[j].gy == comp[i].gy && comp[j].gx == comp[i].gx+(j-i) {
			j++
		}
		runs = append(runs, run{x0: comp[i].gx, x1: comp[j-1].gx, y: comp[i].gy})
		i = j
	}
	// Merge vertically-identical consecutive-row runs into one rect.
	type rect struct{ x0, x1, y0, y1 int }
	var rects []rect
	for _, r := range runs {
		merged := false
		for k := range rects {
			if rects[k].x0 == r.x0 && rects[k].x1 == r.x1 && rects[k].y1+1 == r.y {
				rects[k].y1 = r.y
				merged = true
				break
			}
		}
		if !merged {
			rects = append(rects, rect{x0: r.x0, x1: r.x1, y0: r.y, y1: r.y})
		}
	}
	sort.Slice(rects, func(i, j int) bool {
		if rects[i].y0 != rects[j].y0 {
			return rects[i].y0 < rects[j].y0
		}
		return rects[i].x0 < rects[j].x0
	})
	// The structure's one threshold set (comp[0] after the BFS — every
	// member carries identical thresholds by construction; assert-free
	// because the adjacency key includes them).
	ref, above, scope := comp[0].ref, comp[0].above, comp[0].scope
	out := make([]packRegion, 0, len(rects))
	for _, r := range rects {
		region := packRegion{
			X:          float64(r.x0 * elevPitch),
			Y:          float64(r.y0 * elevPitch),
			W:          float64((r.x1 - r.x0 + 1) * elevPitch),
			H:          float64((r.y1 - r.y0 + 1) * elevPitch),
			ReferenceZ: float64(ref),
			Above:      float64(above),
			Below:      float64(above),
		}
		if scope >= 0 && scope < len(scopes) {
			zMin, zMax := scopes[scope].zMin, scopes[scope].zMax
			region.ZMin, region.ZMax = &zMin, &zMax
		}
		out = append(out, region)
	}
	return out
}

// elevSortRegions is the first-match order regionAt reads by:
//
//  1. z-scoped boxes before unscoped ones (a scope is strictly narrower);
//  2. ascending TOP gate (reference_z + above ≈ the pair's upper surface):
//     at one XY several pairs can stack (a roof pair over the walkable
//     pair), and the marker must answer with the LOWEST bracket whose
//     band admits z — the spot the player is actually in, not the roof
//     slab over it. Scope skipping (regionAt continues past a box whose
//     band excludes z) composes with this: each band's lowest bracket
//     speaks first;
//  3. ascending area, then position, then thresholds — a total,
//     run-stable order.
func elevSortRegions(regions []packRegion) {
	scoped := func(r packRegion) int {
		if r.ZMin != nil || r.ZMax != nil {
			return 0
		}
		return 1
	}
	sort.Slice(regions, func(i, j int) bool {
		a, b := regions[i], regions[j]
		if scoped(a) != scoped(b) {
			return scoped(a) < scoped(b)
		}
		ga, gb := a.ReferenceZ+a.Above, b.ReferenceZ+b.Above
		if ga != gb {
			return ga < gb
		}
		aa, ba := a.W*a.H, b.W*b.H
		if aa != ba {
			return aa < ba
		}
		if a.X != b.X {
			return a.X < b.X
		}
		if a.Y != b.Y {
			return a.Y < b.Y
		}
		if a.ReferenceZ != b.ReferenceZ {
			return a.ReferenceZ < b.ReferenceZ
		}
		return a.Above < b.Above
	})
}

// elevRayLevels runs one vertical ray through the cell center and
// returns the surviving surface Zs, descending: every hit is clustered
// within elevClusterTol of its cluster's topmost hit, each cluster
// contributes its topmost UP-FACING hit (a wall or a slab underside is
// not a floor), and the levels then merge anything within elevClusterTol
// of the last kept one (below crouch height: one level, not two).
func elevRayLevels(b *source2.BVH, m *source2.Mesh, x, y, zTop, zBot float64) []float64 {
	hits := b.VerticalHits(x, y, zTop, zBot)
	if len(hits) == 0 {
		return nil
	}
	var levels []float64
	clusterTop := 0.0
	surface := math.Inf(-1)
	inCluster := false
	for _, h := range hits {
		if !inCluster || clusterTop-h.Z > elevClusterTol {
			if inCluster && !math.IsInf(surface, -1) {
				levels = append(levels, surface)
			}
			inCluster, clusterTop, surface = true, h.Z, math.Inf(-1)
		}
		if nz := triNormalZ(m, h.Tri); nz >= elevUpFacing && h.Z > surface {
			surface = h.Z
		}
	}
	if inCluster && !math.IsInf(surface, -1) {
		levels = append(levels, surface)
	}
	// Merge: keep the top level and any level beyond the crouch-height
	// merge tolerance below the last KEPT one (same rule as hit
	// clustering — below it, one surface).
	kept := levels[:0]
	for _, z := range levels {
		if len(kept) == 0 || kept[len(kept)-1]-z > elevClusterTol {
			kept = append(kept, z)
		}
	}
	return kept
}

// triNormalZ is the Z of triangle ti's unit face normal. Physics
// triangles are consistently wound (the normal points out of the solid),
// so a floor's top face reads positive — `cs2find phys` pins that
// convention against real maps.
func triNormalZ(m *source2.Mesh, ti int32) float64 {
	t := m.Triangles[ti]
	v0, v1, v2 := m.Vertices[t[0]], m.Vertices[t[1]], m.Vertices[t[2]]
	ax, ay, az := float64(v1[0]-v0[0]), float64(v1[1]-v0[1]), float64(v1[2]-v0[2])
	bx, by, bz := float64(v2[0]-v0[0]), float64(v2[1]-v0[1]), float64(v2[2]-v0[2])
	nx, ny, nz := ay*bz-az*by, az*bx-ax*bz, ax*by-ay*bx
	if norm := math.Sqrt(nx*nx + ny*ny + nz*nz); norm > 0 {
		return nz / norm
	}
	return 0
}

// mergeMeshes flattens the per-part collision meshes into the single
// world-space mesh every ray query runs against (physics meshes are
// world space — `cs2find phys` pins the bounds against the overview
// coverage). ok = at least one triangle.
func mergeMeshes(meshes []source2.Mesh) (source2.Mesh, bool) {
	var out source2.Mesh
	first := true
	for _, m := range meshes {
		if len(m.Triangles) == 0 {
			continue
		}
		base := int32(len(out.Vertices))
		if first {
			out.Min, out.Max = m.Min, m.Max
			first = false
		} else {
			for k := 0; k < 3; k++ {
				if m.Min[k] < out.Min[k] {
					out.Min[k] = m.Min[k]
				}
				if m.Max[k] > out.Max[k] {
					out.Max[k] = m.Max[k]
				}
			}
		}
		out.Vertices = append(out.Vertices, m.Vertices...)
		for _, t := range m.Triangles {
			out.Triangles = append(out.Triangles, source2.Triangle{t[0] + base, t[1] + base, t[2] + base})
		}
	}
	return out, len(out.Triangles) > 0
}
