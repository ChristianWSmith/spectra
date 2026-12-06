package elevzone

import (
	"errors"
	"math"
	"sort"
	"strings"
	"time"
)

// Stage 3 — reachability (BFS from seeds).
//
// Seeds are spawn anchors and bomb sites (extracted game data, generic per
// map) snapped to the nearest occupied node within SeedSnap. Three edge
// kinds, PARTITIONED BY THE SIGN OF Δz so no transition is ever considered
// by two rules and none falls between them:
//
//   - Walk edge (|Δz| ≤ WalkStep, both directions): 8-neighbour lattice
//     adjacency, both ends occupied, and the clearance probe re-checked at
//     the hop's midpoint (so a barrier between the two nodes — which would
//     clip both endpoint probes — is caught explicitly).
//   - Jump edge (rise ≥ 0 — UP only): COUPLED quarter-ellipse envelope
//     (d/JumpDist)² + (rise/Rise(d))² ≤ 1 through the owner-given long-jump
//     (250u) horizontal bound and the case's rise bound — never an
//     independent rectangle: NormalJumpRise (56u, a moving jump's max
//     height) for any horizontal travel, JumpRise (65u) only for the
//     stationary case within StationaryJumpHoriz (owner ruling,
//     2026-12-05 — see the constants in elevzone.go).
//     Takeoff AND landing occupied (the landing floor is walkable by
//     construction — occupancy only exists on walkable triangles), and the
//     crouch clearance is sampled along the trajectory at ≤ JumpSampleStep
//     intervals. Candidate pairs come from a JumpDist-sized spatial hash
//     (any pair within JumpDist shares a 3×3 cell neighbourhood) — never
//     all-pairs.
//   - Fall edge (t.z < s.z — ALL down transitions, any depth): in game a
//     player walks off any ledge and falls as far as the geometry drops;
//     the model's symmetric |Δz| ≤ JumpRise bound therefore understates
//     descents (measured: tens of thousands of z-transition pairs per map
//     with no intermediate surface that neither walk nor the ellipse
//     cross). The ellipse's LOWER half is deliberately no longer
//     evaluated (jumpEnvValue is called only with rise ≥ 0) — the fall rule
//     replaces it and subsumes everything it used to accept, so nothing
//     double-counts. A fall requires horizontal d ≤ JumpDist (a CONSTANT
//     bound — see below) and a descent clearance: the crouch box swept down
//     the drop path at ≤ JumpSampleStep intervals against meshes and hulls,
//     landing surface occupied. Falling is DOWN-ONLY: a fall never ascends.
//
// Fall clearance is measured along the fall's actual PATH SHAPE — uniform
// horizontal motion with an accelerating (quadratic) drop — and that is
// deliberate: the horizontal phase of a drop happens by walking on the
// departing surface (the walk closure already owns that patch) plus
// uniform-speed air drift, while the vertical phase is gravity. A straight
// S→T line descends too fast early and re-crosses the floor it started
// from at the straddle samples (the box still overlaps the departing floor
// for the first CrouchHeight of a straight-line descent), self-blocking
// every fall from a broad platform. The curve z(f) = z1 − drop·f² with x
// uniform in f stays near the standing level while the horizontal
// position clears the departing floor, and — unlike a pure descent-column
// model — samples the INTERMEDIATE AIRSPACE between the two points, so an
// intermediate floor or wall the player would actually hit on the way
// down still refuses the fall (a column-only sweep over-claimed across
// stacked levels; measured, then corrected by this path).
//
// The constant horizontal bound: a real fall's horizontal travel is exit
// speed × fall time, which GROWS with drop depth — an exact model would
// need a momentum simulation with no single frozen gameplay bound behind
// it. Freezing the bound at the one existing horizontal constant
// (JumpDist, the long-jump distance) is the conservative choice: it never
// grants a transition more horizontal reach than the player's own jump,
// adds no new tunable, and only under-claims the deepest drops (the model
// never fabricates reach it can ground in a frozen bound).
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
//	Phase 2 — jump and fall bridges: every reachable state scans its
//	hash candidates ONCE (hash lookup + cheap arithmetic); the trajectory
//	clearance is sampled only for a landing NO walk/jump/fall path has
//	reached — the only bridges that change reachability, and the only ones
//	worth drawing. A landing starts its own walk CLOSURE: the flood
//	continues from every surface it claims until no new one is claimed, so
//	a bridge onto a walkable ledge claims the WHOLE ledge at once. The
//	one-hop claim this replaces left the rest of the ledge to flat rise-0
//	jump fill-ins — 75,220 of Nuke's 98,900 recorded jump edges were those
//	fill-ins, and Anubis's scan took 128s chasing them.

// hashKey is one spatial-hash cell of the jump candidate index.
type hashKey struct{ cx, cy int32 }

// reach runs the BFS. Seeds are sorted by label first — the outcome must
// not depend on caller ordering.
func (a *Analysis) reach(seeds []Seed) error {
	ordered := append([]Seed(nil), seeds...)
	sort.Slice(ordered, func(i, j int) bool { return ordered[i].Label < ordered[j].Label })

	// Spawn gate (Params.SpawnGate, owner rule): reachability is rooted
	// ONLY at spawn anchors — a seed whose label does not start with
	// "spawn" (the bombsites) snaps for the report but never becomes a
	// BFS root, so a spot only a site can reach is unreachable.
	gated := func(sd Seed) bool {
		return a.p.SpawnGate && !strings.HasPrefix(sd.Label, "spawn")
	}

	// Ladder spans (Params.LadderMode 2): index the footprints per node so
	// a claimed surface finds its span in O(1) — spans are few, their
	// footprint cells are few, and the inner claim scan runs only over a
	// span's own surfaces (never the whole lattice).
	if a.p.LadderMode == 2 && len(a.ladders) > 0 {
		a.ladderAt = make(map[nodeKey][]int32)
		for k, sp := range a.ladders {
			gx0 := int32(math.Floor(sp.MinX / CellSize))
			gx1 := int32(math.Floor(sp.MaxX / CellSize))
			gy0 := int32(math.Floor(sp.MinY / CellSize))
			gy1 := int32(math.Floor(sp.MaxY / CellSize))
			if int64(gx1-gx0+1)*int64(gy1-gy0+1) > 1<<22 {
				continue // corrupt-scale span; never stall on it
			}
			for gy := gy0; gy <= gy1; gy++ {
				for gx := gx0; gx <= gx1; gx++ {
					kk := nodeKey{gx: gx, gy: gy}
					a.ladderAt[kk] = append(a.ladderAt[kk], int32(k))
				}
			}
		}
	}

	// Jump candidate index over occupied surfaces NOT yet reached
	// (ascending index per cell — deterministic; the same pairs phase 2
	// has always tested, minus the ones already claimed: skipping a
	// reached candidate is a pure no-op, so the claim sequence — and
	// every recorded edge — is unchanged).
	a.unreachedCells = make(map[hashKey][]int32)
	a.pendingClaims = a.pendingClaims[:0]
	for i := range a.Surfaces {
		if !a.Surfaces[i].occ {
			continue
		}
		n := a.Nodes[a.Surfaces[i].node]
		k := hashKey{cx: int32(math.Floor(n.x / a.p.JumpDist)), cy: int32(math.Floor(n.y / a.p.JumpDist))}
		a.unreachedCells[k] = append(a.unreachedCells[k], int32(i))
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
		if gated(sd) {
			out.Gated = true // snapped-for-report only: never a BFS root
			a.Seeds = append(a.Seeds, out)
			continue
		}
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
			if d2 > a.p.SeedSnap*a.p.SeedSnap {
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
			a.noteClaimed(best)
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
		a.flushClaims() // previous source's claims leave the lists here
		if len(a.ladderAt) > 0 {
			// Ladder spans: a surface at a span's bottom/top claims the
			// other end (Params.LadderMode 2), joining the scan queue so a
			// climb enables the jump bridges above it exactly like a
			// walk-on landing does.
			work = append(work, a.ladderClaims(si, offsets)...)
		}
		hx := int32(math.Floor(nd.x / a.p.JumpDist))
		hy := int32(math.Floor(nd.y / a.p.JumpDist))
		for cx := hx - 1; cx <= hx+1; cx++ {
			for cy := hy - 1; cy <= hy+1; cy++ {
				for _, j := range a.unreachedCells[hashKey{cx, cy}] {
					if j == si {
						continue
					}
					t := &a.Surfaces[j]
					rise := t.z - s.z // SIGNED: >0 jump must rise, <0 fall
					if rise > a.p.JumpRise {
						continue // above a crouch-jump: no edge kind applies
					}
					if rise < 0 && a.p.FallMaxDepth > 0 && -rise > a.p.FallMaxDepth {
						continue // drop deeper than the tuned fall bound
					}
					tgt := a.Nodes[t.node]
					dx, dy := tgt.x-nd.x, tgt.y-nd.y
					d2 := dx*dx + dy*dy
					if d2 > a.p.JumpDist*a.p.JumpDist {
						continue // both kinds share the horizontal bound
					}
					d := math.Sqrt(d2)
					up := rise >= 0
					var env float64
					if up {
						// Jump: the frozen quarter ellipse, rise ≥ 0 half
						// only — the envelope's down half is deliberately
						// dead here (fall edges own every descent).
						env = jumpEnvValue(d, rise, a.p)
						if env > 1 {
							continue // outside the coupled envelope
						}
					} // else fall: no envelope — depth is unbounded
					if t.reach {
						continue // connectivity already covers this landing
					}
					if up {
						if !a.jumpClear(nd.x, nd.y, s.z, tgt.x, tgt.y, t.z) {
							continue
						}
					} else if !a.fallClear(nd.x, nd.y, s.z, tgt.x, tgt.y, t.z) {
						continue // drop path blocked
					}
					// An accepted bridge: this edge CHANGED reachability.
					if up {
						a.Jumps = append(a.Jumps, jumpEdge{
							from: si, to: j, d: d, dz: rise, env: env,
							samples: jumpSamples(d, rise, a.p),
						})
					} else {
						a.Falls = append(a.Falls, fallEdge{
							from: si, to: j, d: d, dz: -rise,
							samples: fallSamples(d, -rise, a.p),
						})
					}
					t.reach = true
					t.seed = s.seed
					t.parent = si
					t.depth = s.depth + 1
					a.noteClaimed(j)
					work = append(work, j)
					work = append(work, a.walkClosure(j, offsets)...)
				}
			}
		}
		// The source's scan is over: its claims (and its landing's walk
		// closure and ladder climbs) may now leave the candidate lists —
		// never during the scan, where a shift would skip unread entries.
		a.flushClaims()
	}
	a.Stages["reach_jump"] = time.Since(tPhase).Seconds()
	// Deterministic report order for jump and fall edges.
	sort.Slice(a.Jumps, func(i, j int) bool {
		if a.Jumps[i].from != a.Jumps[j].from {
			return a.Jumps[i].from < a.Jumps[j].from
		}
		return a.Jumps[i].to < a.Jumps[j].to
	})
	sort.Slice(a.Falls, func(i, j int) bool {
		if a.Falls[i].from != a.Falls[j].from {
			return a.Falls[i].from < a.Falls[j].from
		}
		return a.Falls[i].to < a.Falls[j].to
	})
	sort.Slice(a.ladderEdges, func(i, j int) bool {
		if a.ladderEdges[i].from != a.ladderEdges[j].from {
			return a.ladderEdges[i].from < a.ladderEdges[j].from
		}
		return a.ladderEdges[i].to < a.ladderEdges[j].to
	})
	return nil
}

// noteClaimed records a surface that just became reachable so its jump-
// hash cells drop it at the next flush point (see the field comment:
// removal must never happen under a live scan). Nil outside the
// geometric reach — the nav path and direct walkFlood tests never build
// the index, and there is nothing to remove from.
func (a *Analysis) noteClaimed(si int32) {
	if a.unreachedCells == nil {
		return
	}
	a.pendingClaims = append(a.pendingClaims, si)
}

// flushClaims applies the pending removals: each claimed surface leaves
// its cell's candidate list with an order-preserving tail shift (the
// lists stay ascending, so every later source tests the same pairs in
// the same order a full scan would have — skipping a reached candidate
// is a pure no-op, which is what makes this optimization output-
// identical). O(tail) per claim; called only between scans.
func (a *Analysis) flushClaims() {
	if a.unreachedCells == nil || len(a.pendingClaims) == 0 {
		return
	}
	for _, si := range a.pendingClaims {
		n := a.Nodes[a.Surfaces[si].node]
		key := hashKey{cx: int32(math.Floor(n.x / a.p.JumpDist)),
			cy: int32(math.Floor(n.y / a.p.JumpDist))}
		list := a.unreachedCells[key]
		pos := sort.Search(len(list), func(k int) bool { return list[k] >= si })
		if pos >= len(list) || list[pos] != si {
			continue // not in the index (never occupied, or already gone)
		}
		if pos < len(list)-1 {
			copy(list[pos:], list[pos+1:])
		}
		a.unreachedCells[key] = list[:len(list)-1]
	}
	a.pendingClaims = a.pendingClaims[:0]
}

// walkFlood claims start's immediate walk-neighbour surfaces (one lattice
// hop, with the midpoint clearance check) and returns the newly claimed
// indices in claim order. start must already be reachable; walkClosure
// composes these one-hop floods into the full component.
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
			if t.reach || !t.occ || math.Abs(t.z-a.Surfaces[start].z) > a.p.WalkStep {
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
			a.noteClaimed(j)
			claimed = append(claimed, j)
		}
	}
	return claimed
}

// walkClosure claims the ENTIRE walk-connected component reachable from
// start: walkFlood takes start's immediate neighbours, then each newly
// claimed surface is flooded in turn (FIFO claim order — deterministic)
// until no new surface is claimed. start must already be reachable; the
// returned indices exclude start itself.
//
// This is what makes a landing claim its whole ledge: the eligibility
// conditions a one-hop flood tests (occupied, within WalkStep, midpoint
// clear) are static, so a surface the flood refuses at one hop is
// refused at every hop — flooding the frontier to closure claims exactly
// the walk-reachable component, and no jump edge is ever spent walking
// along it.
func (a *Analysis) walkClosure(start int32, offsets [][2]int32) []int32 {
	claimed := a.walkFlood(start, offsets)
	for i := 0; i < len(claimed); i++ {
		claimed = append(claimed, a.walkFlood(claimed[i], offsets)...)
	}
	return claimed
}

// ladderClaims is the ladder-as-vertical-edge pass (Params.LadderMode 2):
// when start sits inside a ladder span's footprint at its bottom (within
// StepHeight) or its top, every occupied surface in the same footprint at
// the OTHER end is claimed, with a ladderEdge recording the climb, and
// each claim floods its own walk closure (a climb onto a ledge claims the
// whole ledge — the jump-landing rule). Called from the BFS scan queue,
// so a climb re-opens jump/fall scans from its landing. Returns the newly
// claimed indices in claim order (deterministic).
func (a *Analysis) ladderClaims(start int32, offsets [][2]int32) []int32 {
	if a.p.LadderMode != 2 || len(a.ladderAt) == 0 {
		return nil
	}
	s := &a.Surfaces[start]
	if !s.occ {
		return nil
	}
	nd := a.Nodes[s.node]
	spans := a.ladderAt[nodeKey{gx: nd.gx, gy: nd.gy}]
	if len(spans) == 0 {
		return nil
	}
	tol := a.p.StepHeight
	var claimed []int32
	for _, k := range spans {
		sp := &a.ladders[k]
		var other float64
		switch {
		case math.Abs(s.z-sp.ZBottom) <= tol:
			other = sp.ZTop
		case math.Abs(s.z-sp.ZTop) <= tol:
			other = sp.ZBottom
		default:
			continue // in the footprint but at neither end (mid-climb z)
		}
		for i := range a.Surfaces {
			t := &a.Surfaces[i]
			if t.reach || !t.occ || math.Abs(t.z-other) > tol {
				continue
			}
			tn := a.Nodes[t.node]
			if tn.x < sp.MinX || tn.x > sp.MaxX || tn.y < sp.MinY || tn.y > sp.MaxY {
				continue
			}
			t.reach = true
			t.seed = s.seed
			t.parent = start
			t.depth = s.depth + 1
			a.noteClaimed(int32(i))
			a.ladderEdges = append(a.ladderEdges, ladderEdge{
				from: start, to: int32(i),
				d:    math.Hypot(tn.x-nd.x, tn.y-nd.y),
				dz:   math.Abs(other - s.z),
				span: k,
			})
			claimed = append(claimed, int32(i))
			claimed = append(claimed, a.walkClosure(int32(i), offsets)...)
		}
	}
	return claimed
}

// jumpEnvValue is THE coupled jump envelope: (d/JumpDist)² + (rise/Rise(d))²
// where Rise(d) is JumpRise (65u, the stationary crouch-jump bound) for a
// jump with horizontal travel within StationaryJumpHoriz and NormalJumpRise
// (56u, a normal moving jump's max height) for every jump with horizontal
// travel — the owner's two-case rise ruling (2026-12-05, basis on the
// constants in elevzone.go). A jump is possible iff the value is ≤ 1 — a
// quarter ellipse through the long-jump (250u) and the case's rise bounds,
// never an independent rectangle of maxima (the owner rule; (250, 65) must
// fail).
func jumpEnvValue(d, rise float64, p Params) float64 {
	bound := p.NormalJumpRise
	if d <= p.StationaryJumpHoriz {
		bound = p.JumpRise
	}
	if p.EnvelopeOff {
		if rise > bound {
			return 2 // outside the rectangular bound (only ≤ 1 accepts)
		}
		return 0
	}
	return (d/p.JumpDist)*(d/p.JumpDist) + (rise/bound)*(rise/bound)
}

// jumpSamples is how many clearance samples a jump of (horiz, rise) takes:
// ceil(3D length / JumpSampleStep), used for the report and the loop bound.
func jumpSamples(horiz, rise float64, p Params) int32 {
	total := math.Sqrt(horiz*horiz + rise*rise)
	n := int32(math.Ceil(total / p.JumpSampleStep))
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
	n := jumpSamples(math.Sqrt(dx*dx+dy*dy), math.Abs(dz), a.p)
	for k := int32(1); k < n; k++ {
		f := float64(k) / float64(n)
		if a.probeHit(x1+dx*f, y1+dy*f, z1+dz*f) {
			return false
		}
	}
	return true
}

// fallSamples is how many samples a fall of (horiz, drop) takes along its
// quadratic path: ceil((d + drop) / JumpSampleStep), minimum 2 (the
// endpoints are the standing points; at least one interior sample). The
// arc length of the path is ≤ d + drop (sqrt(a²+b²) ≤ a + b under the
// integral), so this count guarantees ≤ JumpSampleStep along the curve.
func fallSamples(horiz, drop float64, p Params) int32 {
	n := int32(math.Ceil((horiz + drop) / p.JumpSampleStep))
	if n < 2 {
		n = 2
	}
	return n
}

// fallClear samples the crouch box along a fall's drop path — uniform
// horizontal motion (x(f) = x1 + dx·f) with a gravity drop (z(f) =
// z1 − drop·f²), the shape an actual fall traces — at ≤ JumpSampleStep
// arc intervals. Each sample probes the standing rule box
// [z+StepHeight, z+CrouchHeight] against meshes AND hulls, so a fall is
// refused when ANY geometry sits in the swept path: an intermediate
// floor between two stacked levels, a wall mid-flight, or the departing
// floor itself where the path has not yet cleared its footprint in XY
// (the model's honest under-approximation: a walk-off-the-lip fall whose
// path straddles the departing floor is refused once the box drops below
// the standing level while still over it — it never fabricates a
// connection).
func (a *Analysis) fallClear(x1, y1, z1, x2, y2, z2 float64) bool {
	dx, dy := x2-x1, y2-y1
	drop := z1 - z2
	n := fallSamples(math.Hypot(dx, dy), drop, a.p)
	for k := int32(1); k < n; k++ {
		f := float64(k) / float64(n)
		feet := z1 - drop*f*f
		// FULL box [feet, feet+CrouchHeight]: the step band is a STANDING
		// reservation (ground under a standing player's feet is steppable),
		// and a falling player steps onto nothing — geometry inside a fall
		// sample's band is a floor the path would have to pass through
		// (the model refuses: a band-masked intermediate floor was measured
		// tunneling stacked levels, so the descent probes in full).
		if a.probeRange(x1+dx*f, y1+dy*f, feet, feet+a.p.CrouchHeight) {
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

// RerunReach clears stage 3's state (reachability, seeds, accepted
// edges) and re-runs the BFS over the SAME stage-1/2 lattice with new
// params — the meshlab lab's fast path when only reach bounds change
// (stage 1/2 — walkable normal, clearance box — are unchanged by
// definition of the caller's cache key). The result is byte-equivalent
// to a fresh Analyze with the same input and params, pinned by
// TestRerunReachMatchesFreshAnalyze. Stage durations restart; probe
// counters accumulate (diagnostics only — never serialized output).
func (a *Analysis) RerunReach(p Params, seeds []Seed, ladders []LadderSpan) error {
	if a.navBacked {
		// A nav-backed analysis has no geometric stage 1/2 to reuse: its
		// lattice came from area polygons and its reach from the area
		// graph, so re-running the geometric BFS over it would answer a
		// different question under the same name. Call AnalyzeNav again.
		return errors.New("elevzone: RerunReach on a nav-backed analysis (re-run AnalyzeNav)")
	}
	a.p = p.Normalized()
	a.ladders = nil
	if a.p.LadderMode == 2 {
		a.ladders = append([]LadderSpan(nil), ladders...)
	}
	for i := range a.Surfaces {
		s := &a.Surfaces[i]
		s.reach = false
		s.seed = -1
		s.parent = -1
		s.depth = -1
		s.island = false
		s.islandArea = 0
		s.islandVia = 0
	}
	a.islandAreas = 0
	a.Jumps = nil
	a.Falls = nil
	a.ladderEdges = nil
	a.ladderAt = nil
	a.Seeds = nil
	t := time.Now()
	if err := a.reach(seeds); err != nil {
		return err
	}
	a.Stages["reach"] = time.Since(t).Seconds()
	return nil
}
