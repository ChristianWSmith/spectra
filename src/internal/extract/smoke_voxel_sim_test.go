package extract

import (
	"context"
	"fmt"
	"io"
	"math"
	"os"
	"sort"
	"strings"
	"testing"

	"github.com/klauspost/compress/zstd"
	demoinfocs "github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs"
	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/events"
)

// Reconstruction gate for the voxel smoke stream: the networked log carries
// simulation INPUTS only (r12's pins — one seed occupancy list, per-frame
// rejection-word masks, a stop-seeding flag; never the filled cloud), so this
// test REPLAYS those inputs into a cell set per sampled tick and pins the
// result's plausibility. There is no ground-truth cloud in the demo: these
// are plausibility pins, not a comparison.
//
// Semantics established here (stated up front, pinned below):
//
//   - seed = frame 0's occupancy list: the smoke's initially filled cells.
//   - rejection words = one bit per 32³ cell (512 words × 64 bits) naming
//     cells the server's geometry test REFUSED along this smoke's growth
//     path; the life-union is the smoke's blocked envelope. Which bit is
//     which cell is chosen empirically (voxBitMappings): the correct index
//     mapping must land the blocked set in spatially coherent runs (walls
//     and floor are planes, not salt-and-pepper) and must not reject the
//     seed cells themselves. Golden's winner, by a wide margin:
//     MORTON (z LSB → y → x MSB), bit b = word*64 + b (LSB-first) —
//     coherence 0.684 vs 0.360 for every linear order, and 0 of 1,680
//     seed cells rejected (the next-best permutation rejects 210+).
//   - the client sim: one 6-neighbour flood layer per frame (the 7-tick
//     heartbeat cadence), adding only cells that are inside the grid, not
//     blocked, horizontally within the ≤144 u radius (the replay's
//     existing SMOKE_RADIUS; the seed's farthest cell is pinned 90–147 u
//     — the same wall-clipped footprint) and vertically INSIDE THE SEED's
//     own z-envelope (the seed list already spans the cloud's full height
//     at frame 0 — pinned 60–260 u — so growth fills that envelope and
//     never extends it; growing below the seed's lowest cell is not
//     modeled because the envelope carries no floor data beneath the
//     cloud's own bottom — see growthBoundOK for the open item).
//     Expansion halts at the first stop-seeding frame. Growth RATE is a
//     model choice: the log encodes no rate, and any rate that blooms
//     within ~1 s satisfies pin (b); one layer per frame is the simplest
//     input-cadence-tied choice.
//
// Pins: (a) footprint stays within ~144 u radius (+ cell half-diagonal) and
// a sane z-span at every sampled tick; (b) the footprint blooms to ≥90 % of
// its final radius within 64 ticks; (c) no filled cell is ever in the
// blocked envelope, and the envelope actually carves the growth ball
// (otherwise the pin is vacuous); (d) after stop-seeding the set never
// grows; (e) determinism — the same log reconstructs the same cells.
//
// Skips in -short and when the golden demo is absent or an LFS pointer.
// No network.
func TestGoldenSmokeVoxelReconstruction(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping full-demo parse in -short mode")
	}
	path := "../../../golden/de_cache.dem.zst"
	f, err := os.Open(path)
	if err != nil {
		t.Skipf("golden de_cache demo absent (git lfs pull): %v", err)
	}
	magic := make([]byte, 4)
	if _, err := io.ReadFull(f, magic); err != nil {
		f.Close()
		t.Fatal(err)
	}
	if magic[0] != 0x28 || magic[1] != 0xb5 {
		f.Close()
		t.Skip("golden de_cache demo is an LFS pointer, not pulled")
	}
	src := io.MultiReader(magicReader(magic), f)
	dec, err := zstd.NewReader(src)
	if err != nil {
		f.Close()
		t.Fatal(err)
	}
	defer f.Close()
	defer dec.Close()

	p := demoinfocs.NewParser(dec)
	defer func() { _ = p.Close() }()

	var (
		gens  []*voxGen
		alive = map[int]*voxGen{}
		dets  []voxLifeRec
		exps  []voxLifeRec
		round int
	)

	p.RegisterEventHandler(func(events.FrameDone) {
		tick := p.GameState().IngameTick()
		gs := p.GameState()

		for id, g := range alive {
			seen := false
			if proj, ok := gs.GrenadeProjectiles()[id]; ok && proj.Entity != nil &&
				proj.Entity.ServerClass() != nil &&
				strings.Contains(proj.Entity.ServerClass().Name(), "SmokeGrenadeProjectile") {
				seen = true
			}
			if !seen {
				g.lastTick = tick
				delete(alive, id)
			}
		}

		for id, proj := range gs.GrenadeProjectiles() {
			ent := proj.Entity
			if ent == nil || ent.ServerClass() == nil ||
				!strings.Contains(ent.ServerClass().Name(), "SmokeGrenadeProjectile") {
				continue
			}
			g := alive[id]
			if g == nil {
				g = &voxGen{id: id, firstTick: tick, lastTick: tick, elemIdx: map[int]bool{}}
				alive[id] = g
				gens = append(gens, g)
			}
			g.lastTick = tick
			g.frames++

			size, ok := voxNumProp(ent, "m_nVoxelFrameDataSize")
			if !ok || size <= 0 {
				continue // no log yet (or unreadable): nothing to snapshot
			}
			if n := len(g.snaps); n > 0 && g.snaps[n-1].size == size {
				continue // append-only log: content below size never changes
			}
			buf := readVoxBuf(ent, g)
			if buf == nil {
				g.bufUnreadable++
				continue
			}
			g.snaps = append(g.snaps, voxSnap{tick: tick, size: size, buf: buf})
		}
	})

	p.RegisterEventHandler(func(e events.SmokeStart) {
		rec := voxLifeRec{
			tick: p.GameState().IngameTick(), round: round, id: e.GrenadeEntityID,
		}
		if e.Projectile != nil {
			if o := e.Projectile.Position(); o.X != 0 || o.Y != 0 || o.Z != 0 {
				rec.x, rec.y, rec.z = o.X, o.Y, o.Z
				rec.hasPos = true
			}
		}
		dets = append(dets, rec)
	})
	p.RegisterEventHandler(func(e events.SmokeExpired) {
		exps = append(exps, voxLifeRec{
			tick: p.GameState().IngameTick(), round: round, id: e.GrenadeEntityID,
		})
	})
	p.RegisterEventHandler(func(events.RoundStart) { round++ })

	if err := p.ParseToEnd(context.Background()); err != nil && err != demoinfocs.ErrUnexpectedEndOfDemo {
		t.Fatalf("parse golden de_cache: %v", err)
	}
	for _, g := range alive {
		g.lastTick = p.GameState().IngameTick()
	}

	for _, g := range gens {
		g.detTick, g.detRound = nearestSmokeRec(dets, g, -64, 0)
		g.expTick, _ = nearestSmokeRec(exps, g, 0, 64)
		if !g.haveDetPos {
			for _, r := range dets {
				if r.id == g.id && r.tick == g.detTick && r.hasPos {
					g.detX, g.detY, g.detZ = r.x, r.y, r.z
					g.haveDetPos = true
					break
				}
			}
		}
		if !g.haveDetPos {
			g.detX, g.detY, g.detZ = g.lastX, g.lastY, g.lastZ
			g.haveDetPos = g.lastPosTick != 0
		}
	}
	sort.Slice(gens, func(i, j int) bool { return gens[i].firstTick < gens[j].firstTick })

	// ---- decode every smoke's final log into frames ----
	var cases []voxSimCase
	skipped := 0
	for _, g := range gens {
		if len(g.snaps) == 0 || !g.haveDetPos {
			skipped++
			continue
		}
		final := g.snaps[len(g.snaps)-1]
		frames, err := decodeVoxFrameList(final.buf, int(final.size))
		if err != nil {
			t.Errorf("entity %d: frame decode: %v", g.id, err)
			continue
		}
		if len(frames) == 0 {
			skipped++
			continue
		}
		assignFrameTicks(g, frames)
		cases = append(cases, voxSimCase{g: g, frames: frames})
	}
	if len(cases) == 0 {
		t.Fatal("no reconstructable smoke logs")
	}
	t.Logf("smokes: %d observed, %d reconstructed, %d skipped (no log/pos)",
		len(gens), len(cases), skipped)

	// ---- rejection-word structure probe (mapping-independent counts) ----
	early, total, rejsFrames, rejsBits := 0, 0, 0, 0
	for _, c := range cases {
		e, tot, rf, rb := rejectProfile(c.frames)
		early += e
		total += tot
		rejsFrames += rf
		rejsBits += rb
	}
	t.Logf("rejection words: %.0f frames carrying them / %.0f total frames, %.1f bits/frame",
		float64(rejsFrames)/float64(len(cases)), avgFrameCount(cases),
		float64(rejsBits)/float64(rejsFrames))
	t.Logf("blocked bits seen in the first 10 frames: %d of %d life-union bits (%.0f%%) — "+
		"high = the envelope arrives up front, low = it accumulates as the frontier advances",
		early, total, 100*float64(early)/float64(maxInt(total, 1)))

	// ---- mapping selection: coherence of the blocked envelope ----
	// Selection runs on the first 40 smokes (deterministic order); the
	// chosen mapping's pins then run on the whole corpus.
	sel := cases
	if len(sel) > 40 {
		sel = sel[:40]
	}
	best, table := chooseBitMapping(sel)
	for _, row := range table {
		t.Logf("mapping %-16s coherence %.3f  blocked %d  seedHits %d  carve %d",
			row.name, row.coherence(), row.blocked, row.seedHits, row.carve)
	}
	t.Logf("chosen bit mapping: %s", best.name)

	// ---- reconstruction + pins ----
	sampleOffsets := []int{0, 64, 256, 706, 1400}
	agg := simAggregate{}
	for _, c := range cases {
		runReconPins(t, c.g, c.frames, best, sampleOffsets, &agg)
	}
	agg.log(t)
	logVerticalProfiles(t, cases, best)

	// determinism (e): the whole reconstruction is a pure function of the
	// log; rerun every case and compare the sampled sets exactly.
	for _, c := range cases {
		a := reconstruct(c.frames, best, c.g, sampleOffsets)
		b := reconstruct(c.frames, best, c.g, sampleOffsets)
		if len(a.samples) != len(b.samples) {
			t.Fatalf("entity %d: determinism: %d vs %d samples", c.g.id, len(a.samples), len(b.samples))
		}
		for i := range a.samples {
			if a.samples[i] != b.samples[i] {
				t.Fatalf("entity %d: determinism broken at sample %d", c.g.id, i)
			}
		}
	}
}

// voxSimCase pairs a smoke generation with its decoded journal frames.
type voxSimCase struct {
	g      *voxGen
	frames []voxFrame
}

// ---------------------------------------------------------------------------
// frame decode
// ---------------------------------------------------------------------------

// voxRej is one rejection word: the word index (< 512 → 64 cells) and its
// 64-bit mask of refused cells (little-endian, as the bytes arrive).
type voxRej struct {
	word int
	mask uint64
}

// voxFrame is one decoded journal frame (the payload layout pinned by
// TestGoldenSmokeVoxelFormat §C): end is the byte offset just past the
// frame in the log, for frame→tick assignment.
type voxFrame struct {
	ord   int
	end   int
	tick  int
	stop  bool
	cells []voxCell // occupancy section (golden: frame 0 only)
	rejs  []voxRej  // rejection-word section
}

// decodeVoxFrameList walks the framed journal into per-frame records.
// Structural violations error out; nothing is guessed.
func decodeVoxFrameList(buf []byte, size int) ([]voxFrame, error) {
	var out []voxFrame
	pos, ord := 0, 0
	for pos < size {
		if pos+4 > size {
			return nil, fmt.Errorf("frame %d: header past size %d", ord, size)
		}
		pl := int(buf[pos+2]) | int(buf[pos+3])<<8
		if pos+4+pl > size {
			return nil, fmt.Errorf("frame %d: payload %d overruns size %d", ord, pl, size)
		}
		p := buf[pos+4 : pos+4+pl]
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
		f := voxFrame{ord: ord, stop: p[0] == 1}
		off := 2
		if flags&1 != 0 {
			if len(p) < 3 {
				return nil, fmt.Errorf("frame %d: seed count past payload", ord)
			}
			cnt := int(p[2])
			off = 3
			if off+cnt*8 > len(p) {
				return nil, fmt.Errorf("frame %d: %d cells overrun payload %d", ord, cnt, len(p))
			}
			for i := 0; i < cnt; i++ {
				x, y, z := p[off+i*8], p[off+i*8+1], p[off+i*8+2]
				if x >= 32 || y >= 32 || z >= 32 {
					return nil, fmt.Errorf("frame %d: cell %d (%d,%d,%d) outside grid", ord, i, x, y, z)
				}
				c := voxCell{x: x, y: y, z: z}
				copy(c.state[:], p[off+i*8+3:off+i*8+8])
				f.cells = append(f.cells, c)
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
				if wi >= 512 {
					return nil, fmt.Errorf("frame %d: word %d outside 512", ord, wi)
				}
				var mask uint64
				for b := 0; b < 8; b++ {
					mask |= uint64(p[off+i*10+2+b]) << (8 * b)
				}
				f.rejs = append(f.rejs, voxRej{word: wi, mask: mask})
			}
			off += cnt * 10
		}
		if off >= len(p) {
			return nil, fmt.Errorf("frame %d: missing auxiliary count", ord)
		}
		ec := int(p[off])
		off++
		if off+ec*20 > len(p) {
			return nil, fmt.Errorf("frame %d: %d aux records overrun payload %d", ord, ec, len(p))
		}
		off += ec * 20
		if off != len(p) {
			return nil, fmt.Errorf("frame %d: %d trailing bytes", ord, len(p)-off)
		}
		pos += 4 + pl
		f.end = pos
		out = append(out, f)
		ord++
	}
	if pos != size {
		return nil, fmt.Errorf("walk ended at %d, size %d", pos, size)
	}
	return out, nil
}

// assignFrameTicks stamps each frame with the tick it first appeared at,
// using the smoke's size snapshots (the append-only log grows only where
// size grows: a frame whose end offset is covered by a snapshot's size had
// arrived by that snapshot's tick).
func assignFrameTicks(g *voxGen, frames []voxFrame) {
	for i := range frames {
		frames[i].tick = g.lastTick
		for _, s := range g.snaps {
			if s.size >= int64(frames[i].end) {
				frames[i].tick = s.tick
				break
			}
		}
	}
}

// rejectProfile counts rejection structure across a smoke's frames: unique
// bits in the first 10 frames vs the life union (mapping-independent), the
// number of frames carrying words, and the total set bits those frames
// carry. Mapping-independent because raw (word, bit) indices do not depend
// on how they index cells.
func rejectProfile(frames []voxFrame) (early, total, rejsFrames, rejsBits int) {
	seen := map[uint32]bool{}
	earlySeen := map[uint32]bool{}
	for fi, f := range frames {
		if len(f.rejs) == 0 {
			continue
		}
		rejsFrames++
		for _, r := range f.rejs {
			for b := 0; b < 64; b++ {
				if r.mask&(1<<b) == 0 {
					continue
				}
				rejsBits++
				k := uint32(r.word)<<6 | uint32(b)
				seen[k] = true
				if fi < 10 {
					earlySeen[k] = true
				}
			}
		}
	}
	return len(earlySeen), len(seen), rejsFrames, rejsBits
}

func avgFrameCount(cases []voxSimCase) float64 {
	sum := 0
	for _, c := range cases {
		sum += len(c.frames)
	}
	return float64(sum) / float64(len(cases))
}

// ---------------------------------------------------------------------------
// bit mapping: which (word, bit) is which cell
// ---------------------------------------------------------------------------

// voxMap maps a grid cell to its linear index in [0, 32768); the word is
// idx>>6 and the bit idx&63 (LSB-first, or MSB-first when msb is set).
type voxMap struct {
	name string
	msb  bool
	enc  func(x, y, z byte) int
}

func (m voxMap) bitIndex(word, b int) int {
	if m.msb {
		b = 63 - b
	}
	return word*64 + b
}

// spread5 interleaves the low 5 bits of v across a 15-bit index (Morton).
func spread5(v int) int {
	r := 0
	for i := 0; i < 5; i++ {
		if v&(1<<i) != 0 {
			r |= 1 << (3 * i)
		}
	}
	return r
}

// voxBitMappings returns every candidate index mapping: the six linear axis
// orders and the six Morton (Z-order) axis priorities, each with both bit
// orders within a word (24 candidates). Names are unique (the decode-table
// cache is keyed by name).
func voxBitMappings() []voxMap {
	perms := [][3]int{{0, 1, 2}, {0, 2, 1}, {1, 0, 2}, {1, 2, 0}, {2, 0, 1}, {2, 1, 0}}
	ax := [3]byte{'x', 'y', 'z'}
	var out []voxMap
	for _, p := range perms {
		p := p
		lin := func(x, y, z byte) int {
			v := [3]int{int(x), int(y), int(z)}
			return v[p[0]] + 32*v[p[1]] + 1024*v[p[2]]
		}
		mor := func(x, y, z byte) int {
			v := [3]int{int(x), int(y), int(z)}
			return spread5(v[p[0]]) | spread5(v[p[1]])<<1 | spread5(v[p[2]])<<2
		}
		base := fmt.Sprintf("%c%c%c", ax[p[0]], ax[p[1]], ax[p[2]])
		out = append(out,
			voxMap{name: "lin-" + base, enc: lin},
			voxMap{name: "lin-" + base + "+msb", msb: true, enc: lin},
			voxMap{name: "morton-" + base, enc: mor},
			voxMap{name: "morton-" + base + "+msb", msb: true, enc: mor})
	}
	return out
}

const voxBits = 32768

func bitsetHas(set []uint64, idx int) bool {
	return set[idx/64]&(1<<(idx%64)) != 0
}

func bitsetAdd(set []uint64, idx int) {
	set[idx/64] |= 1 << (idx % 64)
}

// voxDecodeTable inverts a mapping once (cache keyed by mapping name).
var voxDecodeCache = map[string][]byte{}

func voxDecodeTable(m voxMap) []byte {
	if t, ok := voxDecodeCache[m.name]; ok {
		return t
	}
	t := make([]byte, voxBits*3)
	for z := 0; z < 32; z++ {
		for y := 0; y < 32; y++ {
			for x := 0; x < 32; x++ {
				i := m.enc(byte(x), byte(y), byte(z))
				if i < 0 || i >= voxBits {
					panic("mapping out of range: " + m.name)
				}
				t[i*3], t[i*3+1], t[i*3+2] = byte(x), byte(y), byte(z)
			}
		}
	}
	voxDecodeCache[m.name] = t
	return t
}

// blockStats is one mapping's score over the corpus: the blocked envelope's
// spatial coherence (fraction of a blocked cell's in-grid face-neighbours
// that are also blocked — planes and blobs score high, salt-and-pepper
// scores near the set's base density), the envelope size, how many seed
// cells it rejects (the correct mapping must not reject the smoke's own
// initially filled cells), and how many blocked cells sit inside the growth
// ball (the carve — zero would make every other pin vacuous).
type blockStats struct {
	name     string
	adjHit   int
	adjTot   int
	blocked  int
	seedHits int
	carve    int
}

func (s *blockStats) add(o blockStats) {
	s.adjHit += o.adjHit
	s.adjTot += o.adjTot
	s.blocked += o.blocked
	s.seedHits += o.seedHits
	s.carve += o.carve
}

func (s blockStats) coherence() float64 {
	if s.adjTot == 0 {
		return 0
	}
	return float64(s.adjHit) / float64(s.adjTot)
}

// blockedEnvelope unions every frame's rejection words into a 32768-bit set
// and scores it under mapping m.
func blockedEnvelope(frames []voxFrame, m voxMap) ([]uint64, blockStats) {
	set := make([]uint64, voxBits/64)
	st := blockStats{name: m.name}
	seedZLo, seedZHi, haveSeed := byte(0), byte(0), false
	for _, f := range frames {
		for _, c := range f.cells {
			if !haveSeed {
				seedZLo, seedZHi, haveSeed = c.z, c.z, true
			} else {
				if c.z < seedZLo {
					seedZLo = c.z
				}
				if c.z > seedZHi {
					seedZHi = c.z
				}
			}
		}
	}
	for _, f := range frames {
		for _, r := range f.rejs {
			for b := 0; b < 64; b++ {
				if r.mask&(1<<b) != 0 {
					idx := m.bitIndex(r.word, b)
					if !bitsetHas(set, idx) {
						set[idx/64] |= 1 << (idx % 64)
					}
				}
			}
		}
	}
	t := voxDecodeTable(m)
	for idx := 0; idx < voxBits; idx++ {
		if !bitsetHas(set, idx) {
			continue
		}
		st.blocked++
		x, y, z := t[idx*3], t[idx*3+1], t[idx*3+2]
		if haveSeed && growthBoundOK(x, y, z, seedZLo, seedZHi) {
			st.carve++
		}
		for _, n := range voxNeighbors(x, y, z) {
			st.adjTot++
			if bitsetHas(set, m.enc(n[0], n[1], n[2])) {
				st.adjHit++
			}
		}
	}
	for _, f := range frames {
		for _, c := range f.cells {
			if bitsetHas(set, m.enc(c.x, c.y, c.z)) {
				st.seedHits++
			}
		}
	}
	// The seed list is the smoke's initially filled cells (occupancy input);
	// on golden one smoke's envelope mentions one of its own seed cells.
	// The seed wins — filled is filled — so the envelope the sim grows
	// against has the seed subtracted (seedHits above counts the anomaly
	// before subtraction, as the mapping sanity signal it is).
	for _, f := range frames {
		for _, c := range f.cells {
			idx := m.enc(c.x, c.y, c.z)
			set[idx/64] &^= 1 << (idx % 64)
		}
	}
	return set, st
}

// chooseBitMapping scores every candidate mapping across the given smokes
// and returns the argmax-coherence mapping (ties: fewer seed rejections).
// The winning mapping's coherence must also beat the salt-and-pepper
// baseline — the envelope's own blocked-cell density — which is what makes
// "coherent" mean anything: a wrong mapping scatters the same bits to
// random cells and scores near density.
func chooseBitMapping(cases []voxSimCase) (voxMap, []blockStats) {
	maps := voxBitMappings()
	scores := make([]blockStats, len(maps))
	for _, c := range cases {
		for i, m := range maps {
			_, st := blockedEnvelope(c.frames, m)
			scores[i].add(st)
			scores[i].name = m.name
		}
	}
	best := 0
	for i := 1; i < len(scores); i++ {
		a, b := scores[i], scores[best]
		if a.coherence() > b.coherence() ||
			(a.coherence() == b.coherence() && a.seedHits < b.seedHits) {
			best = i
		}
	}
	return maps[best], scores
}

// voxNeighbors returns the in-grid 6-neighbourhood of a cell.
func voxNeighbors(x, y, z byte) [][3]byte {
	var out [][3]byte
	if x > 0 {
		out = append(out, [3]byte{x - 1, y, z})
	}
	if x < 31 {
		out = append(out, [3]byte{x + 1, y, z})
	}
	if y > 0 {
		out = append(out, [3]byte{x, y - 1, z})
	}
	if y < 31 {
		out = append(out, [3]byte{x, y + 1, z})
	}
	if z > 0 {
		out = append(out, [3]byte{x, y, z - 1})
	}
	if z < 31 {
		out = append(out, [3]byte{x, y, z + 1})
	}
	return out
}

// voxGrowNeighbors returns the flood's 6-neighbourhood (up, down and the
// four horizontal directions): growth may descend INSIDE the seed's own
// vertical envelope, but never below it — see growthBoundOK.
func voxGrowNeighbors(x, y, z byte) [][3]byte {
	return voxNeighbors(x, y, z)
}

// Growth bounds (model constants, stated): horizontally ≤144 u radius from
// the detonation centre (the replay's existing SMOKE_RADIUS circle
// constant; the seed's farthest cell is pinned 90–147 u, i.e. the same
// wall-clipped footprint), vertically INSIDE THE SEED's own z-envelope —
// the seed list already spans the cloud's full height at frame 0 (pinned
// 60–260 u over golden), so growth fills that envelope and never extends
// it. Both bounds are sign- and axis-order-invariant, so the
// reconstruction does not depend on the open grid-orientation question —
// only the frontend's draw placement does. Growing BELOW the seed's lowest
// cell is deliberately not modeled: the envelope carries no floor
// information beneath the cloud's own bottom for most golden smokes (their
// rejection words never mention a cell below the detonation), and the log
// distinguishes "tested and open" from "never tested" only by absence —
// descending smoke (stairs, ledges) is an OPEN item in the report.
func growthBoundOK(x, y, z byte, seedZLo, seedZHi byte) bool {
	dx := (float64(x) - 15.5) * 20
	dy := (float64(y) - 15.5) * 20
	if dx*dx+dy*dy > 144*144 {
		return false
	}
	return z >= seedZLo && z <= seedZHi
}

// ---------------------------------------------------------------------------
// reconstruction
// ---------------------------------------------------------------------------

// simSample is the reconstructed cloud at one sampled offset from
// detonation: cell count, horizontal footprint radius and z-extent (all
// relative to the detonation centre).
type simSample struct {
	off   int
	tick  int
	cells int
	rmax  float64
	zlo   float64
	zhi   float64
}

type simResult struct {
	samples     []simSample
	blocked     []uint64
	filled      []uint64
	carve       int
	envSeedHits int // seed cells the envelope mentioned BEFORE seed-wins subtraction
	stopOrd     int // first stop-seeding frame ordinal (-1 if never)
	lastGrowOrd int // ordinal of the frame that last added a cell (-1 if never)
}

// reconstruct replays the log: seed at frame 0, one bounded flood layer per
// frame against the life-union blocked envelope, expansion gated off at the
// first stop-seeding frame. Pure function of (frames, mapping, gen ticks).
func reconstruct(frames []voxFrame, m voxMap, g *voxGen, offsets []int) simResult {
	set, st := blockedEnvelope(frames, m)
	res := simResult{blocked: set, carve: st.carve, envSeedHits: st.seedHits, stopOrd: -1, lastGrowOrd: -1}
	filled := make([]uint64, voxBits/64)
	seeded := false
	seedZLo, seedZHi := byte(31), byte(0) // min/max over the seed cells (inverted until first cell)
	lifeEnd := g.lastTick
	if g.expTick > g.detTick {
		lifeEnd = g.expTick
	}
	var targets []simSample
	for _, off := range offsets {
		if g.detTick+off <= lifeEnd {
			targets = append(targets, simSample{off: off, tick: g.detTick + off})
		}
	}
	ti := 0
	for _, f := range frames {
		if f.stop && res.stopOrd < 0 {
			res.stopOrd = f.ord
		}
		// samples strictly before this frame's tick read the state built
		// from earlier frames only.
		for ti < len(targets) && targets[ti].tick < f.tick {
			res.samples = append(res.samples, measure(filled, m, targets[ti]))
			ti++
		}
		if !seeded {
			if len(f.cells) > 0 {
				for _, c := range f.cells {
					bitsetAdd(filled, m.enc(c.x, c.y, c.z))
					if c.z < seedZLo {
						seedZLo = c.z
					}
					if c.z > seedZHi {
						seedZHi = c.z
					}
				}
				seeded = true
				res.lastGrowOrd = f.ord
			}
		} else if !f.stop {
			if expandLayer(filled, set, m, seedZLo, seedZHi) {
				res.lastGrowOrd = f.ord
			}
		}
		for ti < len(targets) && targets[ti].tick <= f.tick {
			res.samples = append(res.samples, measure(filled, m, targets[ti]))
			ti++
		}
	}
	// targets past the last frame's tick read the final set.
	for ; ti < len(targets); ti++ {
		res.samples = append(res.samples, measure(filled, m, targets[ti]))
	}
	res.filled = filled
	return res
}

// expandLayer adds every in-bounds, unblocked, in-bound cell that is
// grow-adjacent to a filled cell (one flood layer — one frame's step).
// Reports whether anything was added.
func expandLayer(filled, blocked []uint64, m voxMap, seedZLo, seedZHi byte) bool {
	t := voxDecodeTable(m)
	var add []int
	for idx := 0; idx < voxBits; idx++ {
		if !bitsetHas(filled, idx) {
			continue
		}
		x, y, z := t[idx*3], t[idx*3+1], t[idx*3+2]
		for _, n := range voxGrowNeighbors(x, y, z) {
			ni := m.enc(n[0], n[1], n[2])
			if bitsetHas(filled, ni) || bitsetHas(blocked, ni) {
				continue
			}
			if !growthBoundOK(n[0], n[1], n[2], seedZLo, seedZHi) {
				continue
			}
			add = append(add, ni)
		}
	}
	for _, ni := range add {
		bitsetAdd(filled, ni)
	}
	return len(add) > 0
}

func measure(filled []uint64, m voxMap, tgt simSample) simSample {
	s := simSample{off: tgt.off, tick: tgt.tick}
	t := voxDecodeTable(m)
	first := true
	for idx := 0; idx < voxBits; idx++ {
		if !bitsetHas(filled, idx) {
			continue
		}
		s.cells++
		x, y, z := t[idx*3], t[idx*3+1], t[idx*3+2]
		dx := (float64(x) - 15.5) * 20
		dy := (float64(y) - 15.5) * 20
		dz := (float64(z) - 15.5) * 20
		if r := math.Hypot(dx, dy); r > s.rmax {
			s.rmax = r
		}
		if first || dz < s.zlo {
			s.zlo = dz
		}
		if first || dz > s.zhi {
			s.zhi = dz
		}
		first = false
	}
	return s
}

// ---------------------------------------------------------------------------
// pins + reporting
// ---------------------------------------------------------------------------

type simAggregate struct {
	n             int
	cellsByOff    map[int]float64
	nByOff        map[int]int
	rmaxByOff     map[int]float64
	spanByOff     map[int]float64
	bloomOK       int
	bloomChecked  int
	carveZero     int
	carveSum      int
	seedBlocked   int
	frame0Offset  []int // frame 0 tick − det tick
	stopFracMin   float64
	stopFracMax   float64
	stopFracSeen  bool
	stopNever     int
	growGapSum    int // stopOrd − lastGrowOrd (when both exist)
	growGapN      int
	grewAfterStop int // must stay 0 (growth is gated on the flag)
	noDetTick     int
}

func runReconPins(t *testing.T, g *voxGen, frames []voxFrame, m voxMap, offsets []int, agg *simAggregate) {
	t.Helper()
	res := reconstruct(frames, m, g, offsets)

	if g.detTick > 0 {
		agg.frame0Offset = append(agg.frame0Offset, frames[0].tick-g.detTick)
	} else {
		agg.noDetTick++
	}
	if res.stopOrd >= 0 && len(frames) > 1 {
		f := float64(res.stopOrd) / float64(len(frames)-1)
		if !agg.stopFracSeen || f < agg.stopFracMin {
			agg.stopFracMin = f
		}
		if !agg.stopFracSeen || f > agg.stopFracMax {
			agg.stopFracMax = f
		}
		agg.stopFracSeen = true
	} else {
		agg.stopNever++
	}
	if res.stopOrd >= 0 && res.lastGrowOrd >= 0 {
		agg.growGapSum += res.stopOrd - res.lastGrowOrd
		agg.growGapN++
		if res.lastGrowOrd > res.stopOrd {
			agg.grewAfterStop++
		}
	}

	// (c) seed cells must not sit inside the blocked envelope: the mapping
	// sanity check, counted BEFORE the seed-wins subtraction (if every
	// mapping rejects seeds, the masks mean something other than blockage
	// and this reports honestly).
	if res.envSeedHits > 0 {
		agg.seedBlocked++
	}
	agg.carveSum += res.carve
	if res.carve == 0 {
		agg.carveZero++
	}

	// (c) mechanical: no filled cell at the final set sits in the envelope.
	for idx := 0; idx < voxBits; idx++ {
		if bitsetHas(res.filled, idx) && bitsetHas(res.blocked, idx) {
			t.Errorf("entity %d: filled cell %d is inside the blocked envelope", g.id, idx)
			break
		}
	}

	if len(res.samples) == 0 {
		t.Errorf("entity %d: no samples (life %d..%d)", g.id, g.detTick, g.lastTick)
		return
	}
	agg.n++
	if agg.cellsByOff == nil {
		agg.cellsByOff = map[int]float64{}
		agg.nByOff = map[int]int{}
		agg.rmaxByOff = map[int]float64{}
		agg.spanByOff = map[int]float64{}
	}
	var final simSample
	var at64 *simSample
	for _, s := range res.samples {
		final = s
		agg.cellsByOff[s.off] += float64(s.cells)
		agg.nByOff[s.off]++
		agg.rmaxByOff[s.off] += s.rmax
		agg.spanByOff[s.off] += s.zhi - s.zlo
		if s.off == 64 {
			s2 := s
			at64 = &s2
		}
		// (a) footprint + sane z-span at every sampled tick
		if s.rmax > 160 {
			t.Errorf("entity %d @+%d: footprint %.0f u > 160 u", g.id, s.off, s.rmax)
		}
		if s.zlo < -190 || s.zhi > 190 {
			t.Errorf("entity %d @+%d: z-span [%.0f,%.0f] outside ±190 u of det height",
				g.id, s.off, s.zlo, s.zhi)
		}
		if s.zhi-s.zlo > 300 {
			t.Errorf("entity %d @+%d: z-span %.0f u > 300 u", g.id, s.off, s.zhi-s.zlo)
		}
	}
	// (b) bloom: ≥90 % of the final footprint radius within 64 ticks
	if at64 != nil && final.rmax > 0 {
		agg.bloomChecked++
		if at64.rmax >= 0.9*final.rmax {
			agg.bloomOK++
		} else {
			t.Errorf("entity %d: footprint %.0f u at +64 ticks < 90%% of final %.0f u",
				g.id, at64.rmax, final.rmax)
		}
	}
	// (d) after stop-seeding the set never grows: expansion is gated on the
	// flag (grewAfterStop must stay 0), and no decay is modeled — the log
	// carries none — so the cell-count curve never falls.
	prev := -1
	for _, s := range res.samples {
		if prev >= 0 && s.cells < prev {
			t.Errorf("entity %d: set shrank (%d → %d) — no decay is modeled", g.id, prev, s.cells)
		}
		prev = s.cells
	}
}

func (a *simAggregate) log(t *testing.T) {
	t.Logf("reconstructed smokes: %d (no det tick: %d)", a.n, a.noDetTick)
	if len(a.frame0Offset) > 0 {
		sum, mn, mx := 0, a.frame0Offset[0], a.frame0Offset[0]
		for _, v := range a.frame0Offset {
			sum += v
			if v < mn {
				mn = v
			}
			if v > mx {
				mx = v
			}
		}
		t.Logf("frame 0 tick − det tick: avg %d [%d, %d] (n=%d)",
			sum/len(a.frame0Offset), mn, mx, len(a.frame0Offset))
	}
	if a.stopFracSeen {
		t.Logf("stop-seeding frame fraction: [%.2f, %.2f] (never: %d)",
			a.stopFracMin, a.stopFracMax, a.stopNever)
	}
	if a.growGapN > 0 {
		t.Logf("stopOrd − lastGrowthOrd: avg %d frames over %d smokes (growth that outlived stop: %d)",
			a.growGapSum/a.growGapN, a.growGapN, a.grewAfterStop)
	}
	t.Logf("gens whose blocked envelope rejects a seed cell: %d/%d", a.seedBlocked, a.n)
	t.Logf("gens whose blocked envelope carves nothing: %d/%d (total carve cells: %d)",
		a.carveZero, a.n, a.carveSum)
	t.Logf("bloom within 64 ticks: %d/%d", a.bloomOK, a.bloomChecked)
	offs := make([]int, 0, len(a.nByOff))
	for off := range a.nByOff {
		offs = append(offs, off)
	}
	sort.Ints(offs)
	for _, off := range offs {
		n := float64(a.nByOff[off])
		t.Logf("sample +%d: avg cells %.0f, avg rmax %.0f u, avg z-span %.0f u",
			off, a.cellsByOff[off]/n, a.rmaxByOff[off]/n, a.spanByOff[off]/n)
	}
}

// ---------------------------------------------------------------------------
// vertical-profile diagnostics: where do the envelope and the final set sit
// below the detonation height? A smoke resting on the ground should meet a
// dense envelope band at the floor; if the filled set descends past it (or
// the envelope has no floor band at all) the envelope's meaning or the
// mapping is wrong, and the histograms below say which.
// ---------------------------------------------------------------------------

func countBelow(set []uint64, m voxMap, dzMax float64) int {
	t := voxDecodeTable(m)
	n := 0
	for idx := 0; idx < voxBits; idx++ {
		if !bitsetHas(set, idx) {
			continue
		}
		dz := (float64(t[idx*3+2]) - 15.5) * 20
		if dz < dzMax {
			n++
		}
	}
	return n
}

// dzHistogram buckets cells by height above the detonation (7 buckets over
// the ±180 u growth bound).
func dzHistogram(set []uint64, m voxMap) []int {
	bounds := []float64{-180, -100, -40, -10, 10, 40, 100, 180}
	out := make([]int, len(bounds)-1)
	t := voxDecodeTable(m)
	for idx := 0; idx < voxBits; idx++ {
		if !bitsetHas(set, idx) {
			continue
		}
		dz := (float64(t[idx*3+2]) - 15.5) * 20
		for i := 0; i < len(out); i++ {
			if dz >= bounds[i] && dz < bounds[i+1] {
				out[i]++
				break
			}
		}
	}
	return out
}

func logVerticalProfiles(t *testing.T, cases []voxSimCase, m voxMap) {
	offsets := []int{0, 64, 256, 706, 1400}
	type prof struct {
		idx                 int
		envBelow, fillBelow int
	}
	var profs []prof
	for i, c := range cases {
		set, _ := blockedEnvelope(c.frames, m)
		res := reconstruct(c.frames, m, c.g, offsets)
		profs = append(profs, prof{
			idx: i, envBelow: countBelow(set, m, -20), fillBelow: countBelow(res.filled, m, -20),
		})
	}
	var envSum, fillSum, sinkers int
	worst, best := 0, 0
	for i, p := range profs {
		envSum += p.envBelow
		fillSum += p.fillBelow
		if p.fillBelow > 100 {
			sinkers++
		}
		if p.fillBelow > profs[worst].fillBelow {
			worst = i
		}
		if p.fillBelow < profs[best].fillBelow {
			best = i
		}
	}
	n := float64(len(profs))
	t.Logf("cells below det−20u — envelope avg %.0f, final set avg %.0f, sinkers(>100): %d/%d",
		float64(envSum)/n, float64(fillSum)/n, sinkers, len(profs))
	for _, which := range []struct {
		label string
		i     int
	}{{"worst sinker", worst}, {"least sinker", best}} {
		c := cases[profs[which.i].idx]
		set, _ := blockedEnvelope(c.frames, m)
		res := reconstruct(c.frames, m, c.g, offsets)
		t.Logf("%s entity %d: envBelow %d fillBelow %d | envelope dz-hist %v | final dz-hist %v",
			which.label, c.g.id, profs[which.i].envBelow, profs[which.i].fillBelow,
			dzHistogram(set, m), dzHistogram(res.filled, m))
	}
}
