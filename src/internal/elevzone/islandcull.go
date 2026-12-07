package elevzone

import (
	"math"
	"sort"
)

// Stage 3.5 — the island cull (the owner's scoped island graph,
// 2026-12-06).
//
// The march counts EVERY walkable surface under a kept cell, so a map-wide
// open-topped roof/shell plane 644–1750u above the ground pairs with that
// ground in essentially every cell — the measured FP driver of the zone
// march (the side-view diagnosis: 99.97% of kept nuke cells flag, top pair
// ground↔roof). The hand reference marks only the local overhead spots a
// player can actually get to. This stage drops the levels no player could
// reach, WITHOUT reintroducing the axed reachability machinery: a
// deliberately narrow island graph whose only edges are the two the owner
// scoped (2026-12-06 — "JUMP + LADDER edges only — no walk connectivity,
// no fall/drop edges, no nav, no area-graph BFS over the axed substrates"):
//
//   - Nodes are ISLANDS: one cell's level cluster — stage 4's own
//     single-linkage split of the cell's counted surfaces at DefaultGap
//     (the crouch-jump gap), each cluster tagged with the band of its
//     quantized mean exactly as stage 4 partitions it. The cull therefore
//     operates on the unit stage 4 flags and thresholds on, and the
//     gap-65 evaluation instrument sees the same islands.
//   - LADDER edges are the owner's "a given": an island inside a ladder
//     span's footprint at any z of its climb (± StepHeight, ladderClaims'
//     tolerance) is reachable — seeded, never culled. Spans come from the
//     render-materials sidecar (CS2.md "Ladder identification via RENDER
//     materials"); when they are unavailable the cull runs without them
//     and says so.
//   - JUMP edges run lower→higher only (never a fall/drop): cell centre
//     to cell centre through the canonical coupled envelope
//     jumpEnvValue — rise within the stationary crouch-jump bound
//     (JumpRise, 65u) inside one cell and the moving bound
//     (NormalJumpRise, 56u) beyond, horizontal within the long-jump bound
//     (JumpDist, 250u): the quarter ellipse the owner ruled ("(250, 65)
//     must fail"). Both gameplay constants are cited in CS2.md ("Jump
//     height: 56 moving vs 65 stationary crouch" + the long-jump entry).
//   - Seeds are the layer's ground/base: each cell's LOWEST island in
//     each band — you spawn and stand on the floor of your cell. Bands
//     are the pack's layers[] z-bands (bandIndexFor — stage 4's own
//     partition), so the graph runs PER LAYER (the owner's per-layer
//     requirement): nuke's Lower floor never seeds or bridges its Upper
//     stack.
//
// Every island a seed reaches — by a chain of jump edges (stairs and
// stepped geometry chain naturally, each step inside the envelope) or by
// touching a ladder — is kept. An island with NO path from any seed in
// its layer loses its surfaces from the counted set (reach=false), and
// stage 4 never sees it. Islands are judged INDIVIDUALLY: culling one
// never cascades to anything above it (the owner correction — "we would
// only want to cull the island in question").
//
// No clearance probes, no occupancy, no walk edges: the graph is over
// level clusters only. The reached set is order-independent (reachability
// over a static graph), so identical input yields identical bytes.

// CullStats is one CullIslands run's audit trail (the marchzones run
// line, the side-view dump's provenance, and the tests' assertions).
type CullStats struct {
	// Islands is how many level clusters the graph judged.
	Islands int `json:"islands"`
	// Seeds is how many cell-bottom islands seeded the flood (one per
	// cell per band).
	Seeds int `json:"seeds"`
	// LadderSeeds is how many islands a ladder span touched — the
	// owner's "anything that touches a ladder is a given".
	LadderSeeds int `json:"ladder_seeds"`
	// Culled is how many islands had no path from any seed.
	Culled int `json:"culled_islands"`
	// CulledSurfaces is how many surfaces left the counted set.
	CulledSurfaces int `json:"culled_surfaces"`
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

// IslandProv is one island's reach provenance — the --zoneprov dump's
// "why did this level survive" record (owner ruling, 2026-12-07). Every
// island the graph judged carries its cell, band, quantized z, member
// surface z's, and how validity arrived:
//
//   - Origin "cell-bottom": the cell's lowest island in its band — a
//     seed by standing on your own floor (Span unused).
//   - Origin "ladder-touch": inside a render-material ladder span's
//     footprint at a z of its climb (Span = the span's index).
//   - Origin "jump": reached from Parent by one jump-envelope edge —
//     D (horizontal), Rise (vertical) and Env (the coupled envelope
//     value, ≤ 1 by construction) document that edge against the
//     250/65 bound.
//   - Origin "" : no seed reached it — the island was culled.
//
// Parent chains walk back to a seed, so the dump can print the full
// chain of islands a level used ("the chain of islands it used").
type IslandProv struct {
	GX      int32     `json:"gx"` // lattice cell of the island's node
	GY      int32     `json:"gy"`
	Band    int       `json:"band"`
	Z       float64   `json:"z"`
	Members []float64 `json:"members"` // member surface z's, ascending
	Origin  string    `json:"origin"`  // cell-bottom | ladder-touch | jump | ""
	Span    int       `json:"span"`    // ladder span index (-1 unless ladder-touch)
	Parent  int       `json:"parent"`  // parent island index (-1 = seed itself)
	D       float64   `json:"d"`       // edge horizontal distance (0 for seeds)
	Rise    float64   `json:"rise"`    // edge rise (0 for seeds)
	Env     float64   `json:"env"`     // jumpEnvValue of the edge (0 for seeds)
	Culled  bool      `json:"culled"`
}

// CullIslands runs the scoped island graph over the march's counted
// surfaces and removes every island no jump chain or ladder reaches.
// bands is the pack's layers (nil/empty = one band), ladders the render
// material ladder spans (nil = no ladder edges — reported by the caller).
// It mutates only Surfaces[].reach; nodes, geometry and every other stage
// stay untouched, so a run that culls nothing is a no-op byte-for-byte.
func (a *Analysis) CullIslands(bands []Band, ladders []LadderSpan) CullStats {
	stats, _ := a.cullIslandsTraced(bands, ladders, nil)
	return stats
}

// CullIslandsTraced is CullIslands plus the per-island provenance the
// --zoneprov dump serializes (nil trace = no recording, zero behavior
// change — the flood is identical either way).
func (a *Analysis) CullIslandsTraced(bands []Band, ladders []LadderSpan) (CullStats, []IslandProv) {
	return a.cullIslandsTraced(bands, ladders, &[]IslandProv{})
}

// cullIslandsTraced is the one cull; trace nil = no provenance record.
func (a *Analysis) cullIslandsTraced(bands []Band, ladders []LadderSpan, trace *[]IslandProv) (CullStats, []IslandProv) {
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
		return stats, nil
	}

	// Provenance skeleton (one record per island, in graph order — the
	// flood below fills Origin/Parent as validity arrives).
	var prov []IslandProv
	if trace != nil {
		prov = make([]IslandProv, len(isl))
		for i := range isl {
			nd := &a.Nodes[isl[i].node]
			members := make([]float64, len(isl[i].members))
			for k, s := range isl[i].members {
				members[k] = a.Surfaces[s].z
			}
			prov[i] = IslandProv{
				GX: nd.gx, GY: nd.gy, Band: isl[i].band, Z: isl[i].z,
				Members: members, Origin: "", Span: -1, Parent: -1,
			}
		}
	}

	// --- Seeds: each cell's LOWEST island in each band (the layer's
	// ground/base — you stand on your cell's floor).
	seeded := make([]bool, len(isl))
	type cellBand struct {
		node int32
		band int
	}
	lowest := make(map[cellBand]int, len(isl))
	for i := range isl {
		k := cellBand{node: isl[i].node, band: isl[i].band}
		if cur, ok := lowest[k]; !ok || isl[i].z < isl[cur].z {
			lowest[k] = i
		}
	}
	// Ascending island order — deterministic seed queue regardless of map
	// iteration order.
	for i := range isl {
		if lowest[cellBand{node: isl[i].node, band: isl[i].band}] == i {
			seeded[i] = true
			stats.Seeds++
			if trace != nil {
				prov[i].Origin = "cell-bottom"
			}
		}
	}

	// --- Ladder touch: an island inside a span's footprint at any z of
	// its climb (± StepHeight) is a given — reachable, never culled. The
	// footprint test is ladderAt's cell-index rule (reach.go); the z
	// tolerance is ladderClaims'.
	type ladderBox struct {
		gx0, gx1, gy0, gy1 float64
		zlo, zhi           float64
	}
	boxes := make([]ladderBox, 0, len(ladders))
	for k := range ladders {
		sp := &ladders[k]
		boxes = append(boxes, ladderBox{
			gx0: math.Floor(sp.MinX / CellSize), gx1: math.Floor(sp.MaxX / CellSize),
			gy0: math.Floor(sp.MinY / CellSize), gy1: math.Floor(sp.MaxY / CellSize),
			zlo: sp.ZBottom - StepHeight, zhi: sp.ZTop + StepHeight,
		})
	}
	for i := range isl {
		nd := &a.Nodes[isl[i].node]
		gx, gy := math.Floor(nd.x/CellSize), math.Floor(nd.y/CellSize)
		for k := range boxes {
			b := &boxes[k]
			if gx < b.gx0 || gx > b.gx1 || gy < b.gy0 || gy > b.gy1 {
				continue
			}
			if isl[i].z < b.zlo || isl[i].z > b.zhi {
				continue
			}
			if !seeded[i] {
				seeded[i] = true
				stats.LadderSeeds++
				if trace != nil {
					prov[i].Origin = "ladder-touch"
					prov[i].Span = k
				}
			}
			break
		}
	}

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

	reached := make([]bool, len(isl))
	queue := make([]int, 0, len(isl))
	for i := range isl {
		if seeded[i] {
			reached[i] = true
			queue = append(queue, i)
		}
	}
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
				// Window [src.z, src.z+JumpRise]: the envelope's rise
				// bound is never above JumpRise (moving jumps cap at
				// NormalJumpRise), so anything past it is no edge.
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
					env := jumpEnvValue(d, t.z-src.z, a.p)
					if env > 1 {
						continue // outside the coupled jump envelope
					}
					reached[j] = true
					queue = append(queue, j)
					if trace != nil {
						prov[j].Origin = "jump"
						prov[j].Parent = i
						prov[j].D = d
						prov[j].Rise = t.z - src.z
						prov[j].Env = env
					}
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
		if trace != nil {
			prov[i].Culled = true
		}
		for _, s := range isl[i].members {
			if a.Surfaces[s].reach {
				a.Surfaces[s].reach = false
				stats.CulledSurfaces++
			}
		}
	}
	return stats, prov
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
