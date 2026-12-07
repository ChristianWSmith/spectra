package elevzone

import (
	"math"
	"sort"
)

// Stage 3.5 — the island cull (the owner's DEPENDENCY-CHAIN model,
// 2026-12-06, second correction — roots and conditional ladders).
//
// The march counts EVERY walkable surface under a kept cell, so a map-wide
// open-topped roof/shell plane 644–1750u above the ground pairs with that
// ground in essentially every cell — the measured FP driver of the zone
// march. The hand reference marks only the local overhead spots a player
// can actually get to. This stage drops the levels no player could reach,
// WITHOUT reintroducing the axed reachability machinery: a deliberately
// narrow island graph whose only edges are the two the owner scoped (JUMP
// + LADDER edges — no walk connectivity, no fall/drop edges, no nav, no
// area-graph BFS over the axed substrates).
//
//   - Nodes are ISLANDS: one cell's level cluster — stage 4's own
//     single-linkage split of the cell's counted surfaces at DefaultGap
//     (the crouch-jump gap), each cluster tagged with the band of its
//     quantized mean exactly as stage 4 partitions it. The cull therefore
//     operates on the unit stage 4 flags and thresholds on, and the
//     gap-65 evaluation instrument sees the same islands.
//   - JUMP edges run lower→higher AND laterally (rise ≥ 0, never a
//     fall/drop): cell centre to cell centre through the canonical coupled
//     envelope jumpEnvValue — rise within the stationary crouch-jump bound
//     (JumpRise, 65u) inside one cell and the moving bound (NormalJumpRise,
//     56u) beyond, horizontal within the long-jump bound (JumpDist, 250u):
//     the quarter ellipse the owner ruled ("(250, 65) must fail"). A
//     rise-0 edge between two islands of the SAME height is inside the
//     envelope for any horizontal d ≤ JumpDist — lateral ground spreading
//     is part of the same rule, never an added one, and it is load-bearing
//     here: ground reaches spawn ground sideways before anything climbs.
//     Both gameplay constants are cited in CS2.md ("Jump height: 56 moving
//     vs 65 stationary crouch" + the long-jump entry).
//   - LADDER edges are CONDITIONAL (the owner's second message): a ladder
//     span "greenlights every island it touches" only once a KNOWN VALID
//     island directly touches that same span (its footprint at a z of its
//     climb, ± StepHeight, ladderClaims' tolerance). An untouched span is
//     a dead edge: it never roots anything. Spans come from the
//     render-materials sidecar (CS2.md "Ladder identification via RENDER
//     materials"); when they are unavailable the cull runs without them
//     and says so.
//   - ROOTS are the CT/T SPAWN ISLANDS and nothing else — "the base case
//     for known valid islands is CT/T spawns" (owner, 2026-12-06). A
//     spawn's XY is mapped to the island it stands on: the island in the
//     lattice cells the player hull (PlayerWidth = 2·CellSize) can cover
//     from that point whose z is nearest at-or-below the spawn's foot
//     height (spawn origins sit ON the floor, so the floor is the nearest
//     island at or below them; a source that carries no z — the pack meta's
//     radar fractions — falls back to the origin's own cell's LOWEST
//     island, a spawn never floats). A root is unconditionally valid:
//     players appear there.
//
// Validity is TRANSITIVE along the edges: an island is kept iff a chain of
// jump edges and ACTIVATED ladders reaches a root — the owner's dependency
// chain ("a roof that can only be accessed by a roof that itself isn't
// accessible … the chain terminates, the leaf falls first and once the
// root has no valid children it falls too"). Expressed as reachability that
// is exactly unreachability from the roots: invalid islands drop one by one
// and everything that depended on them drops because nothing else reaches
// it — the propagation needs no cascade bookkeeping.
//
// The earlier seeds — each cell's lowest island per band, plus one
// unconditional root per ladder span — manufactured FAKE roots: a roof over
// void is by definition its own cell's bottom island, so it justified
// itself and the chains above it (the dust2 rooftop, the nuke −100 mid
// plane, the overpass z≈1700 shell all survived that way). Those seeds are
// gone; nothing but a spawn makes a root.
//
// No clearance probes, no occupancy, no walk edges: the graph is over
// level clusters only. The reached set is a monotone closure over a static
// relation (roots, jump edges, span→touching-islands once a span is
// active), so it is order-independent: identical input yields identical
// bytes.

// Root is one genuine root of the island graph — a spawn point, where
// players appear, so its island is valid by construction. X/Y are world
// coordinates. Z is the spawn origin's foot height when the source carried
// one (the map's entity-lump origins do; the pack meta's radar fractions
// do not, and then ZKnown is false).
type Root struct {
	X, Y, Z float64
	ZKnown  bool
}

// CullStats is one CullIslands run's audit trail (the marchzones run
// line, the side-view dump's provenance, and the tests' assertions).
type CullStats struct {
	// Islands is how many level clusters the graph judged.
	Islands int `json:"islands"`
	// Seeds is how many distinct islands the spawn roots mapped to — the
	// graph's only unconditionally valid nodes (one per spawn island, not
	// one per spawn point).
	Seeds int `json:"seeds"`
	// UnmappedRoots is how many spawn roots found no island to stand on
	// (no counted surface in the cells the hull covers) — an audit number,
	// never silently dropped.
	UnmappedRoots int `json:"unmapped_roots"`
	// LadderSeeds is how many islands an ACTIVATED ladder span greenlit.
	// A span activates only when a known-valid island touches it; an
	// untouched span seeds nothing.
	LadderSeeds int `json:"ladder_seeds"`
	// LadderSpans is how many spans activated at least once during the
	// fixpoint (the audit for "which ladders actually mattered").
	LadderSpans int `json:"ladder_spans"`
	// Culled is how many islands had no chain from a root.
	Culled int `json:"culled_islands"`
	// CulledSurfaces is how many surfaces left the counted set.
	CulledSurfaces int `json:"culled_surfaces"`
	// RootDzs is, for every z-KNOWN root, the spawn's foot height minus
	// the island it mapped to (ascending; a few u means the origin sat
	// on that floor — the audit for the mapping rule, printed by the run
	// line).
	RootDzs []float64 `json:"root_dz,omitempty"`
}

// cullIsland is one node's level cluster inside the graph: the band it
// belongs to, its quantized mean (stage 4's threshold z — the value the
// edges compare and the band partition reads), and its member surfaces.
type cullIsland struct {
	node    int32
	band    int
	z       float64
	members []int32
}

// CullIslands runs the scoped island graph over the march's counted
// surfaces and removes every island no spawn-rooted chain reaches. bands is
// the pack's layers (nil/empty = one band), ladders the render material
// ladder spans (nil = no ladder edges — reported by the caller), roots the
// CT/T spawn points (nil = nothing is valid and every island culls — the
// caller refuses to call it that way and says so instead).
// It mutates only Surfaces[].reach; nodes, geometry and every other stage
// stay untouched, so a run that culls nothing is a no-op byte-for-byte.
func (a *Analysis) CullIslands(bands []Band, ladders []LadderSpan, roots []Root) CullStats {
	stats := CullStats{}

	// --- Islands: stage 4's level split per cell, band-tagged the way
	// stage 4 partitions clusters (quantized mean, bands.go).
	var isl []cullIsland
	for ni := range a.Nodes {
		nd := &a.Nodes[ni]
		var order []int32 // counted surfaces
		for j := nd.surfStart; j < nd.surfEnd; j++ {
			if a.Surfaces[j].reach {
				order = append(order, j)
			}
		}
		if len(order) == 0 {
			continue
		}
		// Sort the members z-ascending (storage is descending within a
		// node), then split — one cluster of one is still an island: it
		// can be a jump target or a ladder touch for its neighbourhood.
		sort.Slice(order, func(x, y int) bool {
			return a.Surfaces[order[x]].z < a.Surfaces[order[y]].z
		})
		zs := make([]float64, len(order))
		for k, s := range order {
			zs[k] = a.Surfaces[s].z
		}
		clusters := splitLevelClusters(zs, DefaultGap, a.zBounds)
		off := 0
		for _, cl := range clusters {
			sum := 0.0
			for _, z := range cl {
				sum += z
			}
			qz := quantizeZ(sum / float64(len(cl)))
			isl = append(isl, cullIsland{
				node:    int32(ni),
				band:    bandIndexFor(qz, bands),
				z:       qz,
				members: append([]int32(nil), order[off:off+len(cl)]...),
			})
			off += len(cl)
		}
	}
	stats.Islands = len(isl)
	if len(isl) == 0 {
		return stats
	}

	// Islands by lattice cell — the root mapping's lookup (the cell an
	// island's surfaces were rasterized in is its node's cell).
	byCell := make(map[cullCellKey][]int, len(isl))
	for i := range isl {
		nd := &a.Nodes[isl[i].node]
		k := cullCellKey{gx: nd.gx, gy: nd.gy}
		byCell[k] = append(byCell[k], i)
	}

	// --- Roots: the spawn islands, mapped from their spawn points (see
	// Root's comment for the rule and its derivation). A root already
	// valid is not counted twice, so Seeds is the count of distinct root
	// ISLANDS.
	reached := make([]bool, len(isl))
	queue := make([]int, 0, len(isl))
	for ri := range roots {
		idx := rootIsland(isl, byCell, roots[ri])
		if idx < 0 {
			stats.UnmappedRoots++
			continue
		}
		if !reached[idx] {
			reached[idx] = true
			queue = append(queue, idx)
			stats.Seeds++
		}
		if roots[ri].ZKnown {
			stats.RootDzs = append(stats.RootDzs, roots[ri].Z-isl[idx].z)
		}
	}
	sort.Float64s(stats.RootDzs)

	// --- Ladder spans as CONDITIONAL edges: index each span's footprint
	// (the ladder-touch test — ladderAt's cell-index rule in reach.go, z
	// window ± StepHeight as ladderClaims' tolerance), both directions:
	// which spans an island touches, and which islands a span touches.
	type ladderBox struct {
		gx0, gx1, gy0, gy1 int32
		zlo, zhi           float64
	}
	boxes := make([]ladderBox, 0, len(ladders))
	for k := range ladders {
		sp := &ladders[k]
		boxes = append(boxes, ladderBox{
			gx0: int32(math.Floor(sp.MinX / CellSize)), gx1: int32(math.Floor(sp.MaxX / CellSize)),
			gy0: int32(math.Floor(sp.MinY / CellSize)), gy1: int32(math.Floor(sp.MaxY / CellSize)),
			zlo: sp.ZBottom - StepHeight, zhi: sp.ZTop + StepHeight,
		})
	}
	islSpans := make([][]int, len(isl))
	spanIslands := make([][]int, len(boxes))
	for i := range isl {
		nd := &a.Nodes[isl[i].node]
		for k := range boxes {
			b := &boxes[k]
			if nd.gx < b.gx0 || nd.gx > b.gx1 || nd.gy < b.gy0 || nd.gy > b.gy1 {
				continue
			}
			if isl[i].z < b.zlo || isl[i].z > b.zhi {
				continue
			}
			islSpans[i] = append(islSpans[i], k)
			spanIslands[k] = append(spanIslands[k], i)
		}
	}
	active := make([]bool, len(boxes))

	// --- Jump-edge flood: XY hash buckets of JumpDist (reach.go's own
	// rule — any pair within JumpDist shares a 3×3 neighbourhood),
	// keyed per band so edges never cross layers, each bucket z-sorted
	// for the rise window's binary search.
	type bucketKey struct {
		band   int
		cx, cy int32
	}
	buckets := make(map[bucketKey][]int, len(isl))
	for i := range isl {
		nd := &a.Nodes[isl[i].node]
		k := bucketKey{band: isl[i].band,
			cx: int32(math.Floor(nd.x / a.p.JumpDist)),
			cy: int32(math.Floor(nd.y / a.p.JumpDist))}
		buckets[k] = append(buckets[k], i)
	}
	for _, list := range buckets {
		sort.Slice(list, func(x, y int) bool {
			if isl[list[x]].z != isl[list[y]].z {
				return isl[list[x]].z < isl[list[y]].z
			}
			return list[x] < list[y]
		})
	}

	// --- The fixpoint: pop a valid island, jump-flood from it, and
	// activate every span it touches — an active span greenlights the
	// islands it touches, which land in the same queue and open their own
	// jumps and spans when popped. Monotone (nothing ever leaves the
	// reached set) and static, so the closure is order-independent.
	for head := 0; head < len(queue); head++ {
		i := queue[head]
		src := &isl[i]
		nd := &a.Nodes[src.node]
		cx := int32(math.Floor(nd.x / a.p.JumpDist))
		cy := int32(math.Floor(nd.y / a.p.JumpDist))
		hi := src.z + a.p.JumpRise // no edge rises above the crouch-jump
		for dx := cx - 1; dx <= cx+1; dx++ {
			for dy := cy - 1; dy <= cy+1; dy++ {
				list := buckets[bucketKey{band: src.band, cx: dx, cy: dy}]
				// Window [src.z, src.z+JumpRise]: rise ≥ 0 only (a jump
				// never ascends past the bound, a fall is no edge), and
				// the window INCLUDES src.z — a rise-0 lateral hop at
				// equal height is an edge of the same envelope (the
				// load-bearing ground-spreading case; see the header).
				lo := sort.Search(len(list), func(k int) bool {
					return isl[list[k]].z >= src.z
				})
				for k := lo; k < len(list); k++ {
					j := list[k]
					if reached[j] {
						continue
					}
					t := &isl[j]
					if t.z > hi {
						break // z-sorted: the rest of the window is past
					}
					td := &a.Nodes[t.node]
					d := math.Hypot(td.x-nd.x, td.y-nd.y)
					if jumpEnvValue(d, t.z-src.z, a.p) > 1 {
						continue // outside the coupled jump envelope
					}
					reached[j] = true
					queue = append(queue, j)
				}
			}
		}
		// Ladder activation: a known-valid island touches these spans,
		// so each greenlights every island it touches (the fixpoint's
		// second edge kind). An already-active span stays active.
		for _, k := range islSpans[i] {
			if active[k] {
				continue
			}
			active[k] = true
			stats.LadderSpans++
			for _, j := range spanIslands[k] {
				if !reached[j] {
					reached[j] = true
					queue = append(queue, j)
					stats.LadderSeeds++
				}
			}
		}
	}

	// --- Cull: only the unreached islands, only their surfaces.
	for i := range isl {
		if reached[i] {
			continue
		}
		stats.Culled++
		for _, s := range isl[i].members {
			if a.Surfaces[s].reach {
				a.Surfaces[s].reach = false
				stats.CulledSurfaces++
			}
		}
	}
	return stats
}

// cullCellKey is one lattice cell in the root mapping's index.
type cullCellKey struct{ gx, gy int32 }

// rootIsland maps one spawn point to the island it stands on (−1 when it
// stands on nothing counted). The candidate cells are the spawn's own
// lattice cell plus its 8 neighbours — every cell the player hull
// (PlayerWidth = 2·CellSize, so ±CellSize of the origin in the worst
// alignment) can cover from that point, never a wider window.
//
// With the spawn's foot height known: the island nearest AT-OR-BELOW it
// (a spawn origin sits ON the floor, so the floor is the closest island at
// or below; anything nearer and above would be a ledge the player would
// clip through). Ties fall to the lower island, then the lower index.
// Without a height (the pack meta's radar fractions carry only x, y): the
// candidate set collapses to the origin's own cell and the island is that
// cell's LOWEST — the floor under the origin, because a spawn never floats.
func rootIsland(isl []cullIsland, byCell map[cullCellKey][]int, r Root) int {
	gx := int32(math.Floor(r.X / CellSize))
	gy := int32(math.Floor(r.Y / CellSize))
	collect := func(lo, hi int) []int {
		var out []int
		for dx := lo; dx <= hi; dx++ {
			for dy := lo; dy <= hi; dy++ {
				out = append(out, byCell[cullCellKey{gx: gx + int32(dx), gy: gy + int32(dy)}]...)
			}
		}
		return out
	}
	better := func(i, cur int) bool { return i < cur } // ties → the lower index
	if !r.ZKnown {
		// No height: the origin's own cell's lowest island.
		best := -1
		for _, i := range collect(0, 0) {
			if best < 0 || isl[i].z < isl[best].z || (isl[i].z == isl[best].z && better(i, best)) {
				best = i
			}
		}
		return best
	}
	// Nearest island at or below the spawn's foot; if the origin sits
	// under every counted island (a floor plane a hair above it), the
	// nearest above instead — never a root left unmapped for a few units.
	bestBelow, bestAbove := -1, -1
	for _, i := range collect(-1, 1) {
		switch {
		case isl[i].z <= r.Z:
			if bestBelow < 0 || isl[i].z > isl[bestBelow].z ||
				(isl[i].z == isl[bestBelow].z && better(i, bestBelow)) {
				bestBelow = i
			}
		default:
			if bestAbove < 0 || isl[i].z < isl[bestAbove].z ||
				(isl[i].z == isl[bestAbove].z && better(i, bestAbove)) {
				bestAbove = i
			}
		}
	}
	if bestBelow >= 0 {
		return bestBelow
	}
	return bestAbove
}

// splitLevelClusters is stage 4's single-linkage level split (the loop
// Ambiguity has always run), extended by the z-histogram seam: a new
// cluster starts when consecutive z's exceed the gap OR when they fall
// in DIFFERENT global bands (bounds — BuildZBands' valley partition,
// nil = no histogram, today's behavior byte-for-byte). A staircase
// chains into one cluster while it stays inside one band, a catwalk over
// a floor splits in two, and two surfaces straddling a map-global valley
// never chain even when they are within the gap — the global planes the
// histogram measured cut every cell's stack at the same z. zs must be
// sorted ascending. Shared by Ambiguity and the island cull so both cut
// islands at exactly one rule — the histogram never forks the level
// definition, it feeds it.
func splitLevelClusters(zs []float64, gap int, bounds []float64) [][]float64 {
	if len(zs) == 0 {
		return nil
	}
	var clusters [][]float64
	cur := []float64{zs[0]}
	curBand := bandOfZ(zs[0], bounds)
	for _, z := range zs[1:] {
		b := bandOfZ(z, bounds)
		if z-cur[len(cur)-1] > float64(gap) || b != curBand {
			clusters = append(clusters, cur)
			cur = []float64{z}
			curBand = b
		} else {
			cur = append(cur, z)
		}
	}
	return append(clusters, cur)
}
