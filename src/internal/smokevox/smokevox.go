// Package smokevox is THE canonical smoke voxel model (owner ruling
// 2026-12-06: the encounter-visibility smoke model and the replay's voxel
// propagation "need to be the same (voxel propagation)" — one
// reconstruction, two consumers).
//
// The networked CSmokeGrenadeProjectile.m_VoxelFrameData journal carries
// the smoke's simulation INPUTS, never the filled cloud: one seed
// occupancy list, per-frame rejection-word masks and a stop-seeding flag
// (payload layout pinned on golden de_cache, extract
// TestGoldenSmokeVoxelFormat §C). This package decodes that journal and
// replays it into a per-tick cell timeline:
//
//   - cell index → linear idx: MORTON over the 32³ grid with X as the
//     least-significant axis — idx = spread5(x) | spread5(y)<<1 |
//     spread5(z)<<2. Chosen by the reconstruction gate (extract
//     TestGoldenSmokeVoxelReconstruction) from 24 candidates by the
//     blocked envelope's spatial coherence and zero seed rejection; this
//     is the same encoding frontend/src/lib/replay/smokevoxels.js uses,
//     and the two are cross-pinned by internal/smokevox/testdata's
//     crosspin fixture (asserted by a Go test here and by
//     smokevoxels.test.js).
//   - the blocked envelope = every frame's rejection words UNIONED over
//     the journal's life (each cell's refusal is transmitted once), with
//     the SEED subtracted (filled is filled — the seed wins).
//   - growth = one 6-neighbour flood LAYER PER FRAME (the networked
//     7-tick heartbeat: frame n lands at detTick + 7n), adding only cells
//     inside the grid and within the SEED's own z-envelope that are
//     TRAVEL-ELIGIBLE (see travelEligible): the ≤144 u reach is spent on
//     travel, not straight-line distance — a cell's horizontal distance
//     from the detonation plus its detour around blocked cells must fit
//     in RadiusU. An unobstructed smoke has zero detour everywhere, so its
//     eligible set is exactly the old horizontal disc. Expansion HALTS at
//     the first stop-seeding frame, or at the first empty layer (every
//     reachable cell is already filled — the graph and bounds are static).
//   - the HE CARVE (ratified 2026-12-06): for each HE grenadeBlast row,
//     cells within CarveRadiusU of the blast position are removed on
//     [blastTick, blastTick+CarveTicks] and restore when the removal
//     expires ("regrow"). Overlapping blasts compose (a cell is carved
//     while ANY active blast covers it). C4 is excluded — the caller
//     passes HE rows only.
//
// Two consumers, one implementation:
//
//   - visibility: window stamping walks the eye-line through the
//     reconstructed cells (Timeline.SegHits, a 3-D DDA over the 20 u
//     grid) — a sightline through a carved hole at that tick is CLEAR;
//   - replay: analysis.json's `smokes` rows carry the timeline's
//     resolved cell delta stream (Timeline.Deltas), materialized in
//     analysis, so the renderer draws the same cells it would have
//     reconstructed.
//
// A smoke with no journal (POV PVS gap, an import before the stream
// existed) has no Timeline: the caller falls back to today's sphere model
// (encounter.SmokeRadius) — documented fallback, never a guess.
package smokevox

import (
	"container/heap"
	"fmt"
	"math"
	"sort"

	"github.com/ChristianWSmith/spectra/internal/thresholds"
)

// Grid model constants. The grid is 32³ cells of CellU world units,
// centred on the detonation: cell c's centre sits at
// det + (c − Center)·CellU per axis (pinned on all 127 golden smokes).
const (
	Dim        = 32                     // cells per axis
	CellU      = 20.0                   // world units per cell edge
	Center     = 15.5                   // grid coordinate of the detonation centre
	RadiusU    = thresholds.SmokeRadius // horizontal growth bound (the replay's SMOKE_RADIUS)
	FrameTicks = 7                      // the networked m_nVoxelUpdate heartbeat

	// CarveTicks / CarveRadiusU — the ratified HE carve (owner, 2026-12-06):
	// a blast clears cells within CarveRadiusU for CarveTicks ticks
	// (2 s @ 64 tick/s), the removal expiring after the window (regrow).
	CarveTicks   = 128
	CarveRadiusU = 144.0

	// voxBits is the 32³ grid's cell count; every cell set is a
	// 32768-bit slice (512 uint64 words).
	voxBits = Dim * Dim * Dim
)

// Cell is one grid cell, addressed by its Morton index in [0, voxBits)
// (the linear id the rejection words and the replay's cell stream both
// use). Grid coordinates are recovered with Decode.
type Cell uint16

// Morton encodes grid coordinates into the canonical cell index — X is
// the least-significant axis (the smokevoxels.js mortonEncode twin).
func Morton(x, y, z int) Cell {
	return Cell(spread5(x) | spread5(y)<<1 | spread5(z)<<2)
}

// Decode inverts Morton into grid coordinates in [0, Dim).
func Decode(c Cell) (x, y, z int) {
	v := int(c)
	return compact5(v), compact5(v >> 1), compact5(v >> 2)
}

// spread5 interleaves the low 5 bits of v across a 15-bit index.
func spread5(v int) int {
	r := 0
	for i := 0; i < 5; i++ {
		if v&(1<<i) != 0 {
			r |= 1 << (3 * i)
		}
	}
	return r
}

// compact5 is spread5's inverse: it keeps every third bit.
func compact5(v int) int {
	r := 0
	for i := 0; i < 5; i++ {
		if v&(1<<(3*i)) != 0 {
			r |= 1 << i
		}
	}
	return r
}

// Blast is one HE detonation the carve applies (tick + world position).
// The caller filters: only HE grenadeBlast rows reach a Timeline (C4,
// flash, smoke and fire detonations never carve).
type Blast struct {
	Tick int
	X    float64
	Y    float64
	Z    float64
}

// CellWorld maps a cell to its world-space centre under det.
func CellWorld(det [3]float64, c Cell) [3]float64 {
	x, y, z := Decode(c)
	return [3]float64{
		det[0] + (float64(x)-Center)*CellU,
		det[1] + (float64(y)-Center)*CellU,
		det[2] + (float64(z)-Center)*CellU,
	}
}

// ---------------------------------------------------------------------------
// journal decode
// ---------------------------------------------------------------------------

// Frame is one decoded journal frame (the payload layout pinned on golden,
// extract TestGoldenSmokeVoxelFormat §C):
//
//	payload[0] stop-seeding flag (0/1), payload[1] section flags
//	bit0 set → u8 count + count × 8-byte cells [x y z state×5], x,y,z < 32
//	          (the seed occupancy list — frame 0 only on golden)
//	bit1 set → u16 count + count × 10-byte words
//	          [u16 wordIndex < 512][u64 rejection mask, little-endian]
//	tail     → u8 extraCount + extraCount × 20-byte aux records
//	          (golden: 0 everywhere)
//
// The framing is u16 ordinal | u16 payloadLen | payload, append-only.
type Frame struct {
	Ord   int
	Stop  bool
	Cells []Cell // grid coordinates (the occupancy list)
	Rejs  []Rej  // rejection words
}

// Rej is one rejection word: the word index (< 512 → 64 cells) and its
// 64-bit mask of refused cells (bit b → word·64 + b).
type Rej struct {
	Word int
	Mask uint64
}

// DecodeLog walks a journal's bytes into frames. Any structural violation
// returns an error instead of guessing — a journal that does not decode
// is ABSENCE (the caller falls back), never a partially decoded cloud.
func DecodeLog(log []byte) ([]Frame, error) {
	size := len(log)
	var out []Frame
	pos, ord := 0, 0
	for pos < size {
		if pos+4 > size {
			return nil, fmt.Errorf("frame %d: header past size %d", ord, size)
		}
		pl := int(log[pos+2]) | int(log[pos+3])<<8
		if pos+4+pl > size {
			return nil, fmt.Errorf("frame %d: payload %d overruns size %d", ord, pl, size)
		}
		p := log[pos+4 : pos+4+pl]
		if len(p) < 2 {
			return nil, fmt.Errorf("frame %d: payload %d too short", ord, len(p))
		}
		if p[0] > 1 {
			return nil, fmt.Errorf("frame %d: stop-seeding flag %d", ord, p[0])
		}
		flags := int(p[1])
		if flags&^3 != 0 {
			return nil, fmt.Errorf("frame %d: section flags %d", ord, flags)
		}
		f := Frame{Ord: ord, Stop: p[0] == 1}
		off := 2
		if flags&1 != 0 {
			if len(p) < 3 {
				return nil, fmt.Errorf("frame %d: occupancy count past payload", ord)
			}
			cnt := int(p[2])
			off = 3
			if off+cnt*8 > len(p) {
				return nil, fmt.Errorf("frame %d: %d cells overrun payload %d", ord, cnt, len(p))
			}
			for i := 0; i < cnt; i++ {
				x, y, z := int(p[off+i*8]), int(p[off+i*8+1]), int(p[off+i*8+2])
				if x >= Dim || y >= Dim || z >= Dim {
					return nil, fmt.Errorf("frame %d: cell %d (%d,%d,%d) outside the %d³ grid", ord, i, x, y, z, Dim)
				}
				f.Cells = append(f.Cells, Morton(x, y, z))
			}
			off += cnt * 8
		}
		if flags&2 != 0 {
			if off+2 > len(p) {
				return nil, fmt.Errorf("frame %d: rejection count past payload", ord)
			}
			cnt := int(p[off]) | int(p[off+1])<<8
			off += 2
			if off+cnt*10 > len(p) {
				return nil, fmt.Errorf("frame %d: %d words overrun payload %d", ord, cnt, len(p))
			}
			for i := 0; i < cnt; i++ {
				wi := int(p[off+i*10]) | int(p[off+i*10+1])<<8
				if wi >= voxBits/64 {
					return nil, fmt.Errorf("frame %d: word %d outside %d", ord, wi, voxBits/64)
				}
				var mask uint64
				for b := 0; b < 8; b++ {
					mask |= uint64(p[off+i*10+2+b]) << (8 * b)
				}
				f.Rejs = append(f.Rejs, Rej{Word: wi, Mask: mask})
			}
			off += cnt * 10
		}
		if off >= len(p) {
			return nil, fmt.Errorf("frame %d: missing auxiliary count", ord)
		}
		ec := int(p[off])
		off++
		if off+ec*20 > len(p) {
			return nil, fmt.Errorf("frame %d: %d auxiliary records overrun payload %d", ord, ec, len(p))
		}
		off += ec * 20
		if off != len(p) {
			return nil, fmt.Errorf("frame %d: %d trailing payload bytes", ord, len(p)-off)
		}
		pos += 4 + pl
		out = append(out, f)
		ord++
	}
	return out, nil
}

// ---------------------------------------------------------------------------
// reconstruction + carve → the timeline
// ---------------------------------------------------------------------------

// Step is one timeline event: the cells that BECOME visible at Tick
// (growth births). Carve removals/restores are not steps — they are
// derived from the blasts at query time and materialized into the delta
// stream by Deltas.
type Step struct {
	Tick  int
	Cells []Cell // Morton indices, ascending
}

// Timeline is one smoke's canonical cell history: when each cell is born
// (growth) and which HE carves mask it (blast windows). It is the single
// truth both consumers read.
type Timeline struct {
	Det     [3]float64 // detonation position (world = det + (c − 15.5)·20)
	DetTick int
	ExpTick int // 0 = the demo never sent SmokeExpired

	steps  []Step         // growth, ascending tick
	birth  map[Cell]int32 // cell → first visible tick (absent = never filled)
	all    []Cell         // every filled cell, ascending Morton
	blasts []Blast        // HE carves applied to this smoke
	first  int            // the first growth tick (only when grown)
	grown  bool           // whether any growth step exists
}

// Reconstruct replays decoded frames into a growth-only timeline anchored
// at detTick (frame n lands at detTick + FrameTicks·n — the journal
// carries no per-frame ticks). Returns nil when the journal carries no
// seed list (a cloud with no start is never invented).
func Reconstruct(frames []Frame, detTick int) *Timeline {
	if len(frames) == 0 {
		return nil
	}
	// The seed = the first frame carrying an occupancy list.
	seedFrame := -1
	for i, f := range frames {
		if len(f.Cells) > 0 {
			seedFrame = i
			break
		}
	}
	if seedFrame < 0 {
		return nil
	}

	// Blocked envelope: the life-union of every frame's rejection words.
	var blocked [voxBits / 64]uint64
	for _, f := range frames {
		for _, r := range f.Rejs {
			for b := 0; b < 64; b++ {
				if r.Mask&(1<<b) != 0 {
					idx := r.Word*64 + b
					blocked[idx/64] |= 1 << (idx % 64)
				}
			}
		}
	}
	// The seed wins over a rejection mention (filled is filled).
	seed := frames[seedFrame].Cells
	seedZLo, seedZHi := Dim-1, 0
	for _, c := range seed {
		blocked[c/64] &^= 1 << (c % 64)
		_, _, z := Decode(c)
		if z < seedZLo {
			seedZLo = z
		}
		if z > seedZHi {
			seedZHi = z
		}
	}

	elig := travelEligible(seed, blocked[:], seedZLo, seedZHi)

	tl := &Timeline{DetTick: detTick, birth: make(map[Cell]int32, voxBits/8)}
	var filled [voxBits / 64]uint64
	seeded := false
	for _, f := range frames {
		tick := detTick + FrameTicks*f.Ord
		if !seeded {
			if len(f.Cells) == 0 {
				continue
			}
			var added []Cell
			for _, c := range seed {
				if !has(filled[:], c) {
					set(filled[:], c)
					added = append(added, c)
				}
			}
			seeded = true
			if len(added) > 0 {
				tl.push(tick, added)
			}
			continue
		}
		if f.Stop {
			break // stop-seeding: the journal's own end-of-growth signal
		}
		// One flood layer: every travel-eligible cell that is 6-adjacent to a
		// filled cell.
		var layer []Cell
		for idx := 0; idx < voxBits; idx++ {
			if !has(filled[:], Cell(idx)) {
				continue
			}
			x, y, z := Decode(Cell(idx))
			for _, n := range neighbors(x, y, z) {
				nc := Morton(n[0], n[1], n[2])
				if has(filled[:], nc) || !has(elig, nc) {
					continue
				}
				layer = append(layer, nc)
			}
		}
		// An empty layer means every reachable, eligible cell is
		// already filled — the graph and bounds are static, so no later frame
		// can ever add again.
		if len(layer) == 0 {
			break
		}
		var added []Cell
		for _, nc := range layer {
			if !has(filled[:], nc) {
				set(filled[:], nc)
				added = append(added, nc)
			}
		}
		if len(added) > 0 {
			tl.push(tick, added)
		}
	}
	if len(tl.all) == 0 {
		return nil
	}
	// Ascending Morton order: CellsAt iterates `all` directly, and Deltas'
	// merge walk over (prev, cur) relies on both being ascending.
	sort.Slice(tl.all, func(i, j int) bool { return tl.all[i] < tl.all[j] })
	return tl
}

// inBounds is the growth bound: horizontally within RadiusU of the
// detonation centre, vertically inside the seed's own z-envelope (the
// seed spans the cloud's height at frame 0 — growth fills it and never
// extends it; growing below the seed's lowest cell is not modeled, the
// journal carries no floor data beneath the cloud's bottom).
func inBounds(x, y, z, seedZLo, seedZHi int) bool {
	dx := (float64(x) - Center) * CellU
	dy := (float64(y) - Center) * CellU
	if dx*dx+dy*dy > RadiusU*RadiusU {
		return false
	}
	return z >= seedZLo && z <= seedZHi
}

// Geodesic step costs in world units: a face step is one CellU; an edge
// diagonal (√2) and a corner diagonal (√3) are rounded to integers so the
// Go and JS fields are bit-identical (20·√2 = 28.28 → 28, 20·√3 = 34.64 → 35).
const (
	costFace   = 20
	costEdge   = 28
	costCorner = 35
	geoInf     = math.MaxInt32
)

// travelEligible is the growth's fill set (seed cells excluded — a seed is
// always filled). A cell is eligible when the seed reaches it over in-bounds
// unblocked cells (gFree finite) and horizontalDistance(cell, det) +
// detour ≤ RadiusU, where detour = gFree − gOpen (gOpen ignores blocked
// cells). With nothing blocked the detour is 0 everywhere and the set is the
// horizontal disc of the old model, exactly.
func travelEligible(seed []Cell, blocked []uint64, seedZLo, seedZHi int) []uint64 {
	gOpen := geodesic(seed, nil, seedZLo, seedZHi)
	gFree := geodesic(seed, blocked, seedZLo, seedZHi)
	elig := make([]uint64, voxBits/64)
	for idx := 0; idx < voxBits; idx++ {
		if gFree[idx] == geoInf {
			continue // unreachable: infinite detour
		}
		x, y, _ := Decode(Cell(idx))
		dx := (float64(x) - Center) * CellU
		dy := (float64(y) - Center) * CellU
		hd := math.Sqrt(dx*dx + dy*dy)
		detour := float64(gFree[idx] - gOpen[idx])
		if hd+detour <= RadiusU {
			set(elig, Cell(idx))
		}
	}
	return elig
}

// geodesic is the least travel cost from the seed cells to every grid cell
// (geoInf when unreachable), over the in-bounds cells with 26-neighbour
// steps costed costFace / costEdge / costCorner. The seeds are sources even
// outside the bounds; every other node must be in bounds. With blocked
// non-nil, a step may not enter a blocked cell, and a diagonal step may not
// cut between blocked cells: it is forbidden when any lattice point strictly
// inside its box (the face-adjacent cells it squeezes past) is blocked.
// blocked == nil is the open field.
func geodesic(seed []Cell, blocked []uint64, seedZLo, seedZHi int) []int32 {
	dist := make([]int32, voxBits)
	for i := range dist {
		dist[i] = geoInf
	}
	h := &geoHeap{}
	for _, c := range seed {
		if dist[c] != 0 {
			dist[c] = 0
			heap.Push(h, geoItem{0, c})
		}
	}
	for h.Len() > 0 {
		it := heap.Pop(h).(geoItem)
		if it.d != dist[it.c] {
			continue
		}
		x, y, z := Decode(it.c)
		for dz := -1; dz <= 1; dz++ {
			for dy := -1; dy <= 1; dy++ {
				for dx := -1; dx <= 1; dx++ {
					if dx == 0 && dy == 0 && dz == 0 {
						continue
					}
					nx, ny, nz := x+dx, y+dy, z+dz
					if nx < 0 || ny < 0 || nz < 0 || nx >= Dim || ny >= Dim || nz >= Dim {
						continue
					}
					if !inBounds(nx, ny, nz, seedZLo, seedZHi) {
						continue
					}
					nc := Morton(nx, ny, nz)
					if blocked != nil {
						if has(blocked, nc) || squeezesBlocked(x, y, z, dx, dy, dz, blocked) {
							continue
						}
					}
					var cost int32
					switch nonzeroAxes(dx, dy, dz) {
					case 1:
						cost = costFace
					case 2:
						cost = costEdge
					default:
						cost = costCorner
					}
					if nd := it.d + cost; nd < dist[nc] {
						dist[nc] = nd
						heap.Push(h, geoItem{nd, nc})
					}
				}
			}
		}
	}
	return dist
}

// nonzeroAxes counts the axes a step moves along (1 face, 2 edge, 3 corner).
func nonzeroAxes(dx, dy, dz int) int {
	n := 0
	for _, d := range [3]int{dx, dy, dz} {
		if d != 0 {
			n++
		}
	}
	return n
}

// squeezesBlocked reports whether a step from (x,y,z) by (dx,dy,dz) passes
// between blocked cells: the lattice points strictly inside the step's box
// (the face-adjacent cells it squeezes past) are the non-empty proper
// subsets of its nonzero axis offsets. Face steps have none.
func squeezesBlocked(x, y, z, dx, dy, dz int, blocked []uint64) bool {
	for _, ox := range [2]int{0, dx} {
		for _, oy := range [2]int{0, dy} {
			for _, oz := range [2]int{0, dz} {
				if (ox == 0 && oy == 0 && oz == 0) || (ox == dx && oy == dy && oz == dz) {
					continue
				}
				px, py, pz := x+ox, y+oy, z+oz
				if px < 0 || py < 0 || pz < 0 || px >= Dim || py >= Dim || pz >= Dim {
					continue
				}
				if has(blocked, Morton(px, py, pz)) {
					return true
				}
			}
		}
	}
	return false
}

// geoItem and geoHeap: the binary min-heap the geodesic runs on.
type geoItem struct {
	d int32
	c Cell
}

type geoHeap []geoItem

func (h geoHeap) Len() int           { return len(h) }
func (h geoHeap) Less(i, j int) bool { return h[i].d < h[j].d }
func (h geoHeap) Swap(i, j int)      { h[i], h[j] = h[j], h[i] }
func (h *geoHeap) Push(x any)        { *h = append(*h, x.(geoItem)) }
func (h *geoHeap) Pop() any {
	old := *h
	it := old[len(old)-1]
	*h = old[:len(old)-1]
	return it
}

// neighbors is the in-grid 6-neighbourhood of a cell.
func neighbors(x, y, z int) [][3]int {
	var out [][3]int
	if x > 0 {
		out = append(out, [3]int{x - 1, y, z})
	}
	if x < Dim-1 {
		out = append(out, [3]int{x + 1, y, z})
	}
	if y > 0 {
		out = append(out, [3]int{x, y - 1, z})
	}
	if y < Dim-1 {
		out = append(out, [3]int{x, y + 1, z})
	}
	if z > 0 {
		out = append(out, [3]int{x, y, z - 1})
	}
	if z < Dim-1 {
		out = append(out, [3]int{x, y, z + 1})
	}
	return out
}

// push records one growth step (cells are unique across steps — growth
// never re-adds a filled cell).
func (tl *Timeline) push(tick int, added []Cell) {
	tl.steps = append(tl.steps, Step{Tick: tick, Cells: added})
	if !tl.grown || tick < tl.first {
		tl.first = tick
	}
	tl.grown = true
	for _, c := range added {
		if _, ok := tl.birth[c]; !ok {
			tl.birth[c] = int32(tick)
		}
		tl.all = append(tl.all, c)
	}
}

// ApplyBlasts attaches the HE carves to the timeline. Blasts whose carve
// window cannot overlap this smoke's life are dropped (they can never
// change a query answer); the rest compose by union at query time.
func (tl *Timeline) ApplyBlasts(blasts []Blast) {
	if tl == nil {
		return
	}
	lifeEnd := tl.first + math.MaxInt32
	if tl.ExpTick > 0 {
		lifeEnd = tl.ExpTick
	}
	for _, b := range blasts {
		// The carve window [b.Tick, b.Tick+CarveTicks] must intersect
		// [first, lifeEnd].
		if b.Tick+CarveTicks < tl.first || b.Tick > lifeEnd {
			continue
		}
		tl.blasts = append(tl.blasts, b)
	}
}

// FirstTick is the tick the first cell becomes visible (growth start).
// Before it the cloud does not exist yet — callers fall back to the
// sphere for that sliver (the volume says live, the journal has no cells
// born yet).
func (tl *Timeline) FirstTick() int {
	if tl == nil || !tl.grown {
		return math.MaxInt32
	}
	return tl.first
}

// activeBlasts returns the carves covering tick.
func (tl *Timeline) activeBlasts(tick int) []Blast {
	var out []Blast
	for _, b := range tl.blasts {
		if tick >= b.Tick && tick <= b.Tick+CarveTicks {
			out = append(out, b)
		}
	}
	return out
}

// carved reports whether the cell's centre sits inside any active blast's
// carve sphere (3-D distance, CarveRadiusU).
func carved(det [3]float64, c Cell, active []Blast) bool {
	if len(active) == 0 {
		return false
	}
	w := CellWorld(det, c)
	r2 := CarveRadiusU * CarveRadiusU
	for _, b := range active {
		dx, dy, dz := w[0]-b.X, w[1]-b.Y, w[2]-b.Z
		if dx*dx+dy*dy+dz*dz <= r2 {
			return true
		}
	}
	return false
}

// CellsAt is the timeline's cell set at tick: every cell born at or
// before tick, minus the cells an active HE carve removes. Ascending
// Morton order. (The sidecar materializes this as the delta stream;
// queries over samples use SegHits, which never materializes a set.)
func (tl *Timeline) CellsAt(tick int) []Cell {
	if tl == nil {
		return nil
	}
	active := tl.activeBlasts(tick)
	var out []Cell
	for _, c := range tl.all {
		if int(tl.birth[c]) > tick {
			continue
		}
		if carved(tl.Det, c, active) {
			continue
		}
		out = append(out, c)
	}
	return out
}

// SegHits reports whether the segment a–b passes through any VISIBLE cell
// at tick — the eye-line sightline test (world coordinates). It walks the
// grid with a 3-D DDA over the segment (never segment × cells): the
// segment is clipped to the smoke's grid box, then each crossed cell is
// checked against the birth map and the active carves. A sightline
// through a carved hole reads CLEAR.
func (tl *Timeline) SegHits(tick int, a, b [3]float64) bool {
	if tl == nil || len(tl.all) == 0 {
		return false
	}
	if tick < tl.first {
		return false
	}
	active := tl.activeBlasts(tick)
	// World → grid-box space: u = (w − det)/CellU + Center + ½, so cell c
	// occupies u ∈ [c, c+1) (cell c's body is its centre ± CellU/2).
	var ua, ub [3]float64
	for i := 0; i < 3; i++ {
		ua[i] = (a[i]-tl.Det[i])/CellU + Center + 0.5
		ub[i] = (b[i]-tl.Det[i])/CellU + Center + 0.5
	}
	// Liang–Barsky clip of the parametric segment to the [0, Dim]³ box.
	t0, t1 := 0.0, 1.0
	for i := 0; i < 3; i++ {
		d := ub[i] - ua[i]
		if d == 0 {
			if ua[i] < 0 || ua[i] > Dim {
				return false
			}
			continue
		}
		tn := (0 - ua[i]) / d
		tf := (Dim - ua[i]) / d
		if tn > tf {
			tn, tf = tf, tn
		}
		if tn > t0 {
			t0 = tn
		}
		if tf < t1 {
			t1 = tf
		}
		if t0 > t1 {
			return false
		}
	}
	// Current cell = the cell containing the clipped start point.
	var cur [3]int
	for i := 0; i < 3; i++ {
		p := ua[i] + t0*(ub[i]-ua[i])
		c := int(math.Floor(p))
		if c < 0 {
			c = 0
		}
		if c >= Dim {
			c = Dim - 1
		}
		cur[i] = c
	}
	// DDA stepping: tMax[i] is the segment parameter of the next boundary
	// crossing on axis i, tDelta[i] the parameter per cell beyond it.
	var step [3]int
	tMax := [3]float64{math.Inf(1), math.Inf(1), math.Inf(1)}
	tDelta := [3]float64{math.Inf(1), math.Inf(1), math.Inf(1)}
	for i := 0; i < 3; i++ {
		d := ub[i] - ua[i]
		if d > 0 {
			step[i] = 1
			tMax[i] = (float64(cur[i]+1) - ua[i]) / d
			tDelta[i] = 1 / d
		} else if d < 0 {
			step[i] = -1
			tMax[i] = (float64(cur[i]) - ua[i]) / d
			tDelta[i] = -1 / d
		}
	}
	for {
		if tl.visible(Morton(cur[0], cur[1], cur[2]), tick, active) {
			return true
		}
		axis := 0
		if tMax[1] < tMax[axis] {
			axis = 1
		}
		if tMax[2] < tMax[axis] {
			axis = 2
		}
		if tMax[axis] > t1 {
			break // the next crossing leaves the clipped segment
		}
		cur[axis] += step[axis]
		if cur[axis] < 0 || cur[axis] >= Dim {
			break // left the grid box (only at the exact far face)
		}
		tMax[axis] += tDelta[axis]
	}
	return false
}

// visible reports whether the cell holds smoke at tick: born, and not
// carved by any active blast.
func (tl *Timeline) visible(c Cell, tick int, active []Blast) bool {
	b, ok := tl.birth[c]
	if !ok || int(b) > tick {
		return false
	}
	return !carved(tl.Det, c, active)
}

// ---------------------------------------------------------------------------
// resolved delta stream (the sidecar's `cells` field)
// ---------------------------------------------------------------------------

// Delta is one resolved timeline event: the cells that APPEAR (Added) or
// DISAPPEAR (Removed) at Tick — growth births, carve removals at a blast
// tick, and restores when a removal expires. Replaying the deltas from
// empty reproduces CellsAt at every tick.
type Delta struct {
	Tick    int
	Added   []Cell
	Removed []Cell
}

// Deltas materializes the timeline as the resolved cell delta stream the
// sidecar stores (frame-stamped +cell/−cell entries — a full per-frame
// grid would be 32768 cells × ~200 frames; this is ~one entry per filled
// cell plus the carve's removes/restores). The stream starts from the
// empty set: the first entry carries every cell visible at the first
// event tick.
func (tl *Timeline) Deltas() []Delta {
	if tl == nil || len(tl.all) == 0 {
		return nil
	}
	// Event ticks: every growth step, every blast start, every blast end
	// (the tick the removal expires — restores happen there).
	events := make(map[int]bool, len(tl.steps)+2*len(tl.blasts))
	for _, s := range tl.steps {
		events[s.Tick] = true
	}
	for _, b := range tl.blasts {
		events[b.Tick] = true
		events[b.Tick+CarveTicks+1] = true
	}
	ticks := make([]int, 0, len(events))
	for t := range events {
		ticks = append(ticks, t)
	}
	// Ascending insertion sort (the event count is tiny and this keeps the
	// dependency-free determinism the sidecar's bytes rely on).
	for i := 1; i < len(ticks); i++ {
		for j := i; j > 0 && ticks[j] < ticks[j-1]; j-- {
			ticks[j], ticks[j-1] = ticks[j-1], ticks[j]
		}
	}

	var out []Delta
	var prev []Cell // the visible set after the previous event (ascending)
	for _, t := range ticks {
		cur := tl.CellsAt(t)
		d := Delta{Tick: t}
		// diff(prev, cur): both ascending → merge walk.
		i, j := 0, 0
		for i < len(prev) && j < len(cur) {
			switch {
			case prev[i] == cur[j]:
				i++
				j++
			case prev[i] < cur[j]:
				d.Removed = append(d.Removed, prev[i])
				i++
			default:
				d.Added = append(d.Added, cur[j])
				j++
			}
		}
		d.Removed = append(d.Removed, prev[i:]...)
		d.Added = append(d.Added, cur[j:]...)
		if len(d.Added) > 0 || len(d.Removed) > 0 {
			out = append(out, d)
		}
		prev = cur
	}
	return out
}

// ---------------------------------------------------------------------------
// bitset helpers
// ---------------------------------------------------------------------------

func has(set []uint64, c Cell) bool {
	return set[c/64]&(1<<(c%64)) != 0
}

func set(set []uint64, c Cell) {
	set[c/64] |= 1 << (c % 64)
}
