package elevzone

import (
	"math"
	"sort"
	"time"
)

// Stage 3 — reachability (BFS from seeds).
//
// Seeds are spawn anchors and bomb sites (extracted game data, generic per
// map) snapped to the nearest occupied node within SeedSnap. Two edge kinds:
//
//   - Walk edge: 8-neighbour lattice adjacency with |Δz| ≤ WalkStep (a step
//     is walked, not jumped), both ends occupied, and the clearance probe
//     re-checked at the hop's midpoint (so a barrier between the two nodes
//     — which would clip both endpoint probes — is caught explicitly).
//   - Jump edge: COUPLED quarter-ellipse envelope
//     (d/JumpDist)² + (rise/JumpRise)² ≤ 1 through the owner-given long-jump
//     (250u) and crouch-jump (65u) bounds — never an independent rectangle.
//     Takeoff AND landing occupied (the landing floor is walkable by
//     construction — occupancy only exists on walkable triangles), and the
//     crouch clearance is sampled along the trajectory at ≤ JumpSampleStep
//     intervals. Candidate pairs come from a JumpHashCell spatial hash (any
//     pair within JumpDist shares a 3×3 cell neighbourhood) — never all-pairs.
//
// Reachable vs merely-occupiable are recorded separately: an occupied
// surface no seed reaches stays reach=false (occupancy ≠ reachability).
//
// The BFS runs in two phases so the trajectory clearance — the expensive
// measurement — is spent only where it matters:
//
//	Phase 1 — walk closure: walk edges from every snapped seed, flood to
//	closure (the lattice already answers "can these two nodes meet by
//	stepwise movement"; re-measuring it as 250u jump trajectories would be
//	pure redundancy — on a flat floor EVERY pair within 250u passes the
//	envelope).
//	Phase 2 — jump bridges: every reachable state scans its envelope
//	candidates ONCE (hash lookup + cheap arithmetic); the trajectory
//	clearance is sampled only for a landing NO walk/jump path has reached
//	— the only jumps that change reachability, and the only ones worth
//	drawing. A landing starts its own walk flood, so a jump onto a walkable
//	ledge claims the whole ledge.

// hashKey is one spatial-hash cell of the jump candidate index.
type hashKey struct{ cx, cy int32 }

// reach runs the BFS. Seeds are sorted by label first — the outcome must
// not depend on caller ordering.
func (a *Analysis) reach(seeds []Seed) error {
	ordered := append([]Seed(nil), seeds...)
	sort.Slice(ordered, func(i, j int) bool { return ordered[i].Label < ordered[j].Label })

	// Jump candidate index over occupied surfaces (ascending index per
	// cell — deterministic).
	jumpCells := make(map[hashKey][]int32)
	for i := range a.Surfaces {
		if !a.Surfaces[i].occ {
			continue
		}
		n := a.Nodes[a.Surfaces[i].node]
		k := hashKey{cx: int32(math.Floor(n.x / JumpHashCell)), cy: int32(math.Floor(n.y / JumpHashCell))}
		jumpCells[k] = append(jumpCells[k], int32(i))
	}

	// Walk offsets, sorted (dx, then dy) — one deterministic sequence.
	var offsets [][2]int32
	for dx := int32(-1); dx <= 1; dx++ {
		for dy := int32(-1); dy <= 1; dy++ {
			if dx != 0 || dy != 0 {
				offsets = append(offsets, [2]int32{dx, dy})
			}
		}
	}

	// Seed snapping: nearest occupied surface by XY within SeedSnap
	// (deterministic tie-break: lower z, then lower surface index), with a
	// void-floor exclusion first: a candidate whose cell has NO walkable
	// geometry above it within half the map's own vertical extent is a bare
	// void/death plane, not a play level (vertigo's ground sits 12,480u
	// below the structure above its cell — beyond its 8,180u bound — while
	// every spawn/site floor on all ten maps has structure above within
	// this bound: the widest is cache's 901u against its 903u bound). When
	// NO candidate survives — an open-sky spawn whose cell has nothing
	// above it at all — the exclusion is void and snapping is exactly the
	// unfiltered rule (evidenced: no seed changes on any map but vertigo).
	a.Seeds = nil
	bound := (a.HullSpace.MeshBounds[5] - a.HullSpace.MeshBounds[2]) / 2
	var work []int32 // walk-closure queue (phase 1), then jump-scan queue
	for si, sd := range ordered {
		out := SeedOutcome{Label: sd.Label, X: sd.X, Y: sd.Y, Z: math.NaN()}
		anyPlausible := false
		var cands []struct {
			i  int32
			d2 float64
			ok bool
		}
		for i := range a.Surfaces {
			if !a.Surfaces[i].occ {
				continue
			}
			n := a.Nodes[a.Surfaces[i].node]
			dx, dy := n.x-sd.X, n.y-sd.Y
			d2 := dx*dx + dy*dy
			if d2 > SeedSnap*SeedSnap {
				continue
			}
			ok := a.hasStructureAbove(a.Surfaces[i].node, a.Surfaces[i].z, bound)
			cands = append(cands, struct {
				i  int32
				d2 float64
				ok bool
			}{int32(i), d2, ok})
			anyPlausible = anyPlausible || ok
		}
		best, bestD := int32(-1), math.MaxFloat64
		for _, c := range cands {
			if anyPlausible && !c.ok {
				continue // void plane — a plausible candidate exists
			}
			s := &a.Surfaces[c.i]
			if best < 0 || c.d2 < bestD || (c.d2 == bestD &&
				(s.z < a.Surfaces[best].z || (s.z == a.Surfaces[best].z && c.i < best))) {
				best, bestD = c.i, c.d2
			}
		}
		if best >= 0 {
			out.Snapped = true
			out.GX = int(a.Nodes[a.Surfaces[best].node].gx)
			out.GY = int(a.Nodes[a.Surfaces[best].node].gy)
			out.Z = a.Surfaces[best].z
			a.Surfaces[best].reach = true
			a.Surfaces[best].seed = int32(si)
			a.Surfaces[best].depth = 0
			a.Surfaces[best].parent = -1
			work = append(work, best)
		}
		a.Seeds = append(a.Seeds, out)
	}

	// Phase 1: walk closure (FIFO, so depth stays the shortest hop count).
	tPhase := time.Now()
	for head := 0; head < len(work); head++ {
		work = append(work, a.walkFlood(work[head], offsets)...)
	}
	a.Stages["reach_walk"] = time.Since(tPhase).Seconds()
	tPhase = time.Now()

	// Phase 2: jump bridges from every reachable state, in claim order;
	// a landing resumes its walk flood and joins the scan queue.
	for head := 0; head < len(work); head++ {
		si := work[head]
		s := &a.Surfaces[si]
		nd := a.Nodes[s.node]
		hx := int32(math.Floor(nd.x / JumpHashCell))
		hy := int32(math.Floor(nd.y / JumpHashCell))
		for cx := hx - 1; cx <= hx+1; cx++ {
			for cy := hy - 1; cy <= hy+1; cy++ {
				for _, j := range jumpCells[hashKey{cx, cy}] {
					if j == si {
						continue
					}
					t := &a.Surfaces[j]
					dz := math.Abs(t.z - s.z)
					if dz > JumpRise {
						continue
					}
					tgt := a.Nodes[t.node]
					dx, dy := tgt.x-nd.x, tgt.y-nd.y
					d2 := dx*dx + dy*dy
					if d2 > JumpDist*JumpDist {
						continue
					}
					env := jumpEnvValue(math.Sqrt(d2), dz)
					if env > 1 {
						continue // outside the coupled envelope
					}
					if t.reach {
						continue // connectivity already covers this landing
					}
					if !a.jumpClear(nd.x, nd.y, s.z, tgt.x, tgt.y, t.z) {
						continue
					}
					// An accepted bridge: this jump CHANGED reachability.
					d := math.Sqrt(d2)
					a.Jumps = append(a.Jumps, jumpEdge{
						from: si, to: j, d: d, dz: dz, env: env,
						samples: jumpSamples(d, dz),
					})
					t.reach = true
					t.seed = s.seed
					t.parent = si
					t.depth = s.depth + 1
					work = append(work, j)
					work = append(work, a.walkFlood(j, offsets)...)
				}
			}
		}
	}
	a.Stages["reach_jump"] = time.Since(tPhase).Seconds()
	// Deterministic report order for jump edges.
	sort.Slice(a.Jumps, func(i, j int) bool {
		if a.Jumps[i].from != a.Jumps[j].from {
			return a.Jumps[i].from < a.Jumps[j].from
		}
		return a.Jumps[i].to < a.Jumps[j].to
	})
	return nil
}

// walkFlood claims every walk-connected surface from start (with the
// midpoint clearance check) and returns the newly claimed surface indices
// in claim order. start must already be reachable.
func (a *Analysis) walkFlood(start int32, offsets [][2]int32) []int32 {
	var claimed []int32
	nd := &a.Nodes[a.Surfaces[start].node]
	for _, off := range offsets {
		ti, ok := a.nodeAt[nodeKey{gx: nd.gx + off[0], gy: nd.gy + off[1]}]
		if !ok {
			continue
		}
		tgt := &a.Nodes[ti]
		for j := tgt.surfStart; j < tgt.surfEnd; j++ {
			t := &a.Surfaces[j]
			if t.reach || !t.occ || math.Abs(t.z-a.Surfaces[start].z) > WalkStep {
				continue
			}
			mx := (nd.x + tgt.x) / 2
			my := (nd.y + tgt.y) / 2
			mz := (a.Surfaces[start].z + t.z) / 2
			if a.probeHit(mx, my, mz) {
				continue // barrier between the two standing points
			}
			t.reach = true
			t.parent = start
			t.depth = a.Surfaces[start].depth + 1
			t.seed = a.Surfaces[start].seed
			claimed = append(claimed, j)
		}
	}
	return claimed
}

// jumpEnvValue is THE coupled jump envelope: (d/JumpDist)² + (rise/JumpRise)².
// A jump is possible iff the value is ≤ 1 — a quarter ellipse through the
// long-jump (250u) and crouch-jump (65u) bounds, never an independent
// rectangle of maxima (the owner rule; (250, 65) must fail).
func jumpEnvValue(d, rise float64) float64 {
	return (d/JumpDist)*(d/JumpDist) + (rise/JumpRise)*(rise/JumpRise)
}

// jumpSamples is how many clearance samples a jump of (horiz, rise) takes:
// ceil(3D length / JumpSampleStep), used for the report and the loop bound.
func jumpSamples(horiz, rise float64) int32 {
	total := math.Sqrt(horiz*horiz + rise*rise)
	n := int32(math.Ceil(total / JumpSampleStep))
	if n < 2 {
		n = 2 // endpoints are the standing points; at least one interior sample
	}
	return n
}

// jumpClear samples the crouch clearance along a jump trajectory at ≤
// JumpSampleStep intervals. The step-band rule applies at every sample: the
// probe sits [z+StepHeight, z+CrouchHeight] above the trajectory's feet z —
// the same standing rule the endpoints were occupied under.
func (a *Analysis) jumpClear(x1, y1, z1, x2, y2, z2 float64) bool {
	dx, dy, dz := x2-x1, y2-y1, z2-z1
	n := jumpSamples(math.Sqrt(dx*dx+dy*dy), math.Abs(dz))
	for k := int32(1); k < n; k++ {
		f := float64(k) / float64(n)
		if a.probeHit(x1+dx*f, y1+dy*f, z1+dz*f) {
			return false
		}
	}
	return true
}

// hasStructureAbove reports whether walkable geometry stands above the
// surface at node ni within bound world units — the void-floor test for
// seed snapping. All surfaces count (a rejected floor is still structure);
// the bound is half the map's own vertical extent (see reach's comment).
func (a *Analysis) hasStructureAbove(ni int32, z, bound float64) bool {
	if bound <= 0 {
		return true // degenerate extent: the exclusion is off
	}
	nd := &a.Nodes[ni]
	for j := nd.surfStart; j < nd.surfEnd; j++ {
		if s := &a.Surfaces[j]; s.z > z && s.z-z <= bound {
			return true
		}
	}
	return false
}

// ReachStats counts occupied and reachable surfaces.
func (a *Analysis) ReachStats() (occupied, reachable int) {
	for _, s := range a.Surfaces {
		if s.occ {
			occupied++
			if s.reach {
				reachable++
			}
		}
	}
	return
}
