package extract

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/klauspost/compress/zstd"
	demoinfocs "github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs"
	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/events"
	st "github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/sendtables"
)

// Characterization probe for the networked smoke voxel buffer — the two
// questions smoke_voxel_test.go left open:
//
//	A. FORMAT: what is m_VoxelFrameData[0..m_nVoxelFrameDataSize]? Full
//	   snapshot per update or delta? What structure (byte distribution, runs,
//	   size vs non-zero count)? Does the non-zero footprint correlate
//	   spatially with the smoke (grid hypothesis)?
//	B. HE blow-open: does an HE detonation against a live smoke produce an
//	   m_nVoxelUpdate burst / size drop / byte-region clear at or just after
//	   the HE tick, versus the baseline cadence? With a negative control
//	   (deterministic non-HE ticks against the same live smokes).
//	C. CELLS: what does a frame payload mean, and where do cells sit in the
//	   world? The seed frame's occupancy list decodes to grid coordinates
//	   in [0,32)³; the grid is 32³ cells of 20 u centred on the detonation
//	   position (world = det + (cell − 15.5) · 20 per axis). See
//	   decodeVoxLogCells for the payload layout and assertVoxCells for the
//	   golden pins.
//
// Method: one parse of golden de_cache. Per smoke generation we keep the
// per-frame (tick, m_nVoxelUpdate, m_nVoxelFrameDataSize) series and a byte
// snapshot of the whole 3072-slot array at every observed update bump, plus
// sampled "no bump" frames used to test whether the array is stable between
// updates. HE detonations are collected with their positions for B.
//
// SPECTRA_VOXEL_DUMP=<dir> additionally writes the raw snapshots (binary)
// and the index CSVs for offline analysis; byte VALUES never enter the repo
// — assertions below are structural only (sizes, counts, correlations).
//
// Skips in -short and when the golden demo is absent or an LFS pointer.
// No network.
func TestGoldenSmokeVoxelFormat(t *testing.T) {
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
		gens      []*voxGen
		alive     = map[int]*voxGen{}
		dets      []voxLifeRec
		exps      []voxLifeRec
		hes       []voxHeRec
		round     int
		propUnion = map[string]bool{}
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

			if g.frames == 1 {
				for _, prop := range ent.Properties() {
					propUnion[normalizeProp(prop.Name())] = true
				}
			}

			upd, updOK := voxNumProp(ent, "m_nVoxelUpdate")
			size, sizeOK := voxNumProp(ent, "m_nVoxelFrameDataSize")
			g.fTicks = append(g.fTicks, tick)
			g.fUpd = append(g.fUpd, upd)
			g.fSize = append(g.fSize, size)
			if !updOK {
				g.updUnreadable++
			}
			if !sizeOK {
				g.sizeUnreadable++
			}

			if !g.haveDetPos {
				if pv, ok := ent.PropertyValue("m_vSmokeDetonationPos"); ok && pv.Any != nil {
					if v := pv.R3VecOrNil(); v != nil && (v.X != 0 || v.Y != 0 || v.Z != 0) {
						g.detX, g.detY, g.detZ = v.X, v.Y, v.Z
						g.haveDetPos = true
					}
				}
				// The prop is default-zero while the projectile is still in
				// flight, so also track the live origin and take it once the
				// entity has stopped (the resting/detonation position).
				if o := ent.Position(); o.X != 0 || o.Y != 0 || o.Z != 0 {
					g.lastX, g.lastY, g.lastZ = o.X, o.Y, o.Z
					g.lastPosTick = tick
				}
			}

			// Snapshot on every observed update bump; sample stability on
			// non-bump frames.
			needSnap := len(g.snaps) == 0 || upd != g.snaps[len(g.snaps)-1].upd
			needSample := !needSnap && g.frames%23 == 0
			if !needSnap && !needSample {
				continue
			}
			buf := readVoxBuf(ent, g)
			if buf == nil {
				g.bufUnreadable++
				continue
			}
			if needSnap {
				if prev := g.snaps; len(prev) > 0 {
					p := prev[len(prev)-1]
					g.updBumps++
					if bytes.Equal(buf, p.buf) {
						g.updBumpNoChange++
					} else {
						g.updBumpChanged++
						g.updBumpDiffBytes += countDiff(buf, p.buf)
					}
					if size != p.size {
						g.sizeChangedBetweenSnaps++
					}
				}
				g.snaps = append(g.snaps, voxSnap{
					tick: tick, upd: upd, size: size, nz: countNZ(buf), buf: buf,
				})
			} else {
				g.stableChecked++
				if !bytes.Equal(buf, g.snaps[len(g.snaps)-1].buf) {
					g.stableDiff++
				}
			}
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
	p.RegisterEventHandler(func(e events.HeExplode) {
		hes = append(hes, voxHeRec{
			tick: p.GameState().IngameTick(), round: round,
			x: e.Position.X, y: e.Position.Y, z: e.Position.Z,
		})
	})
	p.RegisterEventHandler(func(events.RoundStart) { round++ })

	if err := p.ParseToEnd(context.Background()); err != nil && err != demoinfocs.ErrUnexpectedEndOfDemo {
		t.Fatalf("parse golden de_cache: %v", err)
	}
	for _, g := range alive {
		g.lastTick = p.GameState().IngameTick()
	}

	// ---- pairing: lifecycle events → generations (entity ids are reused) ----
	for _, g := range gens {
		g.detTick, g.detRound = nearestSmokeRec(dets, g, -64, 0)
		g.expTick, _ = nearestSmokeRec(exps, g, 0, 64)
		if !g.haveDetPos {
			// fall back to the projectile origin observed at detonation, then
			// to the last origin seen while alive.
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

	dumpDir := os.Getenv("SPECTRA_VOXEL_DUMP")
	if dumpDir != "" {
		writeVoxDump(t, dumpDir, gens, hes)
	}

	// ---- A: format characterization ----
	logSmokePropCensus(t, propUnion)
	logVoxFormat(t, gens)
	assertVoxFormat(t, gens)

	// ---- C: cell semantics (index → world) ----
	assertVoxCells(t, gens)

	// ---- B: HE → update correlation ----
	heTable := correlateHE(t, gens, hes)
	assertNoHEBlowOpen(t, heTable)

	// ---- pins (structural only; byte values never enter the repo) ----
	if len(gens) == 0 {
		t.Fatal("no smoke-grenade projectile entities observed")
	}
	if len(hes) == 0 {
		t.Fatalf("no HE detonations observed (%d)", len(hes))
	}
	for _, g := range gens {
		if g.updUnreadable > 0 || g.sizeUnreadable > 0 {
			t.Errorf("entity %d: unreadable voxel counters (upd=%d size=%d)",
				g.id, g.updUnreadable, g.sizeUnreadable)
		}
		if len(g.snaps) < 2 {
			t.Errorf("entity %d: only %d buffer snapshots (need ≥2 to characterize updates)",
				g.id, len(g.snaps))
		}
	}
}

// ---------------------------------------------------------------------------
// types
// ---------------------------------------------------------------------------

type voxSnap struct {
	tick int
	upd  int64
	size int64
	nz   int // non-zero bytes across the whole 3072-slot array
	buf  []byte
}

type voxGen struct {
	id                  int
	firstTick           int
	lastTick            int
	frames              int
	detTick             int
	detRound            int
	expTick             int
	detX, detY, detZ    float64
	haveDetPos          bool
	lastX, lastY, lastZ float64
	lastPosTick         int

	fTicks []int
	fUpd   []int64
	fSize  []int64

	snaps []voxSnap

	updUnreadable, sizeUnreadable, bufUnreadable int
	voxElemType                                  string
	voxElemBadType                               int
	updBumps                                     int
	updBumpChanged, updBumpNoChange              int
	updBumpDiffBytes                             int
	sizeChangedBetweenSnaps                      int
	stableChecked, stableDiff                    int

	elemIdx         map[int]bool
	elemIdxComplete bool
}

type voxHeRec struct {
	tick    int
	round   int
	x, y, z float64
}

// ---------------------------------------------------------------------------
// reading
// ---------------------------------------------------------------------------

// voxNumProp reads a numeric prop as int64.
func voxNumProp(ent *st.Entity, name string) (int64, bool) {
	pv, ok := ent.PropertyValue(name)
	if !ok || pv.Any == nil {
		return 0, false
	}
	switch n := pv.Any.(type) {
	case int32:
		return int64(n), true
	case int64:
		return n, true
	case int:
		return int64(n), true
	case uint32:
		return int64(n), true
	case uint64:
		return int64(n), true
	case uint8:
		return int64(n), true
	case float32:
		return int64(n), true
	case float64:
		return int64(n), true
	default:
		return 0, false
	}
}

const voxPrefix = "m_VoxelFrameData."

// readVoxBuf reads the networked m_VoxelFrameData element array into a dense
// 3072-slot byte slice (index from the ".NNNN" suffix). Returns nil when no
// element resolves this frame. It also records which indices were seen on g's
// first read so the probe can report whether the declared array is fully
// addressed.
func readVoxBuf(ent *st.Entity, g *voxGen) []byte {
	buf := make([]byte, 3072)
	seen := 0
	for _, prop := range ent.Properties() {
		name := prop.Name()
		if !strings.HasPrefix(name, voxPrefix) {
			continue
		}
		idx, ok := voxElemIndex(name[len(voxPrefix):])
		if !ok || idx >= 3072 {
			continue
		}
		pv := prop.Value()
		if pv.Any == nil {
			continue
		}
		if g.voxElemType == "" {
			g.voxElemType = fmt.Sprintf("%T", pv.Any)
		}
		v, ok := voxByteVal(pv.Any)
		if !ok {
			g.voxElemBadType++
			continue
		}
		buf[idx] = v
		seen++
		if !g.elemIdxComplete {
			g.elemIdx[idx] = true
		}
	}
	if seen == 0 {
		return nil
	}
	if !g.elemIdxComplete && len(g.elemIdx) == 3072 {
		g.elemIdxComplete = true
	}
	return buf
}

func voxElemIndex(s string) (int, bool) {
	if s == "" {
		return 0, false
	}
	n := 0
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c < '0' || c > '9' {
			return 0, false
		}
		n = n*10 + int(c-'0')
	}
	return n, true
}

func voxByteVal(v any) (byte, bool) {
	switch n := v.(type) {
	case int8:
		return byte(n), true
	case int16:
		return byte(n), true
	case int32:
		return byte(n), true
	case int64:
		return byte(n), true
	case int:
		return byte(n), true
	case uint8:
		return n, true
	case uint16:
		return byte(n), true
	case uint32:
		return byte(n), true
	case uint64:
		return byte(n), true
	case uint:
		return byte(n), true
	case float32:
		return byte(n), true
	case float64:
		return byte(n), true
	default:
		return 0, false
	}
}

func countNZ(b []byte) int {
	n := 0
	for _, c := range b {
		if c != 0 {
			n++
		}
	}
	return n
}

func countDiff(a, b []byte) int {
	n := 0
	for i := range a {
		if i >= len(b) || a[i] != b[i] {
			n++
		}
	}
	return n
}

// voxLifeRec is one SmokeStart/SmokeExpired lifecycle event; the start carries
// the projectile's detonation position (the smoke's resting spot).
type voxLifeRec struct {
	tick    int
	round   int
	id      int
	x, y, z float64
	hasPos  bool
}

// nearestSmokeRec pairs a lifecycle generation with an event by entity id and
// tick window; returns (tick, round) or (0, 0).
func nearestSmokeRec(recs []voxLifeRec, g *voxGen, lo, hi int) (int, int) {
	best, bestD, bestRound := 0, 1<<62, 0
	for _, r := range recs {
		if r.id != g.id {
			continue
		}
		if r.tick < g.firstTick+lo || r.tick > g.lastTick+hi {
			continue
		}
		d := absInt(r.tick - g.firstTick)
		if d < bestD {
			best, bestD, bestRound = r.tick, d, r.round
		}
	}
	if bestD == 1<<62 {
		return 0, 0
	}
	return best, bestRound
}

// ---------------------------------------------------------------------------
// A: format report
// ---------------------------------------------------------------------------

func logSmokePropCensus(t *testing.T, union map[string]bool) {
	names := make([]string, 0, len(union))
	for n := range union {
		names = append(names, n)
	}
	sort.Strings(names)
	t.Logf("smoke-class prop census (%d distinct): %v", len(names), names)
}

func logVoxFormat(t *testing.T, gens []*voxGen) {
	var (
		totalBumps, totalChanged, totalNoChange, totalDiffBytes int
		totalStable, totalStableDiff, totalSizeNoUpd            int
		completeIdx                                             int
		elemTypes                                               = map[string]int{}
		totalElemBad                                            int
	)
	// Per-update diff fractions across consecutive snapshots.
	var diffFrac []float64
	var nzAtFirst, nzAtPeak, nzAtLast []int
	var sizeAtPeak []int
	var peakTickOffset []int // peak nz tick − det tick
	for _, g := range gens {
		totalBumps += g.updBumps
		totalChanged += g.updBumpChanged
		totalNoChange += g.updBumpNoChange
		totalDiffBytes += g.updBumpDiffBytes
		totalStable += g.stableChecked
		totalStableDiff += g.stableDiff
		totalSizeNoUpd += sizeChangesWithoutBump(g)
		totalElemBad += g.voxElemBadType
		if g.voxElemType != "" {
			elemTypes[g.voxElemType]++
		}
		if g.elemIdxComplete {
			completeIdx++
		}
		if len(g.snaps) == 0 {
			continue
		}
		nzAtFirst = append(nzAtFirst, g.snaps[0].nz)
		peak := 0
		for i, s := range g.snaps {
			if s.nz > g.snaps[peak].nz {
				peak = i
			}
		}
		nzAtPeak = append(nzAtPeak, g.snaps[peak].nz)
		nzAtLast = append(nzAtLast, g.snaps[len(g.snaps)-1].nz)
		sizeAtPeak = append(sizeAtPeak, int(g.snaps[peak].size))
		peakTickOffset = append(peakTickOffset, g.snaps[peak].tick-g.detTick)
		for i := 1; i < len(g.snaps); i++ {
			d := countDiff(g.snaps[i].buf, g.snaps[i-1].buf)
			diffFrac = append(diffFrac, float64(d)/3072.0)
		}
	}

	t.Logf("A: array element indices complete (all 3072 slots ever seen) on %d/%d generations", completeIdx, len(gens))
	t.Logf("A: element value Go type %v (unconvertible reads=%d)", elemTypes, totalElemBad)
	t.Logf("A: update bumps=%d (buffer changed=%d identical=%d) | sampled no-bump frames=%d (changed without bump=%d) | size changed without bump=%d",
		totalBumps, totalChanged, totalNoChange, totalStable, totalStableDiff, totalSizeNoUpd)
	if len(diffFrac) > 0 {
		sort.Float64s(diffFrac)
		t.Logf("A: per-bump fraction of the 3072 slots that differ — min=%.4f p25=%.4f median=%.4f p75=%.4f max=%.4f (n=%d)",
			diffFrac[0], diffFrac[len(diffFrac)/4], diffFrac[len(diffFrac)/2],
			diffFrac[3*len(diffFrac)/4], diffFrac[len(diffFrac)-1], len(diffFrac))
	}
	t.Logf("A: non-zero bytes — first-snap min/median/max=%d/%d/%d | peak-snap min/median/max=%d/%d/%d | last-snap min/median/max=%d/%d/%d",
		intMin(nzAtFirst), intMed(nzAtFirst), intMax(nzAtFirst),
		intMin(nzAtPeak), intMed(nzAtPeak), intMax(nzAtPeak),
		intMin(nzAtLast), intMed(nzAtLast), intMax(nzAtLast))
	t.Logf("A: m_nVoxelFrameDataSize at nz-peak — min/median/max=%d/%d/%d ; peak-nz tick offset from det — min/median/max=%d/%d/%d",
		intMin(sizeAtPeak), intMed(sizeAtPeak), intMax(sizeAtPeak),
		intMin(peakTickOffset), intMed(peakTickOffset), intMax(peakTickOffset))

	// size vs non-zero count: is size the count of meaningful bytes?
	var exactSizeNZ, sizeNearNZ int
	for _, g := range gens {
		for _, s := range g.snaps {
			if int(s.size) == s.nz {
				exactSizeNZ++
			}
			if absInt(int(s.size)-s.nz) <= 4 {
				sizeNearNZ++
			}
		}
	}
	totalSnaps := 0
	for _, g := range gens {
		totalSnaps += len(g.snaps)
	}
	t.Logf("A: snapshots=%d | size==nonZeroCount on %d | |size-nonZero|<=4 on %d", totalSnaps, exactSizeNZ, sizeNearNZ)

	// Byte-value structure at each generation's peak snapshot: binary?
	// multi-valued? runs?
	var valKinds [256]int
	runStats := []int{}
	maxVal := 0
	for _, g := range gens {
		if len(g.snaps) == 0 {
			continue
		}
		peak := 0
		for i, s := range g.snaps {
			if s.nz > g.snaps[peak].nz {
				peak = i
			}
		}
		s := g.snaps[peak]
		seen := map[byte]bool{}
		for _, c := range s.buf {
			valKinds[c]++
			seen[c] = true
			if int(c) > maxVal {
				maxVal = int(c)
			}
		}
		runs, longest := 0, 0
		cur := 0
		for _, c := range s.buf {
			if c != 0 {
				cur++
				if cur > longest {
					longest = cur
				}
			} else if cur > 0 {
				runs++
				cur = 0
			}
		}
		if cur > 0 {
			runs++
		}
		runStats = append(runStats, runs)
	}
	distinctVals := 0
	for _, n := range valKinds {
		if n > 0 {
			distinctVals++
		}
	}
	zeroFrac := float64(valKinds[0]) / float64(sumInt(valKinds[:]))
	oneFrac := float64(valKinds[1]) / float64(sumInt(valKinds[:]))
	t.Logf("A: peak-snapshot byte values — distinct=%d max=%d zeroFrac=%.3f oneFrac=%.3f | nonzero runs/gen min/median/max=%d/%d/%d",
		distinctVals, maxVal, zeroFrac, oneFrac, intMin(runStats), intMed(runStats), intMax(runStats))
}

// ---------------------------------------------------------------------------
// B: HE → update correlation
// ---------------------------------------------------------------------------

type heRow struct {
	heTick   int
	heDist   float64
	genID    int
	bumps    int     // bumps in [he-8, he+64]
	before   int     // bumps in the equal-length window [he-80, he-8]
	rateExp  float64 // smoke's own bump rate × 72 ticks
	nzDrop   int     // max nz in [he-8,he] minus min nz in (he,he+64]
	sizeDrop int     // max size in [he-8,he] minus min size in (he,he+64]
	maxApp   int     // largest log append within [he-8, he+64]
	maxPre   int     // largest log append within [he-80, he-8]
	growth   int     // log bytes appended in [he-8, he+64]
	expGrow  float64 // that smoke's mean delta-append × the window's bump count
	latency  int     // ticks to first bump after HE (-1 = none)
}

func correlateHE(t *testing.T, gens []*voxGen, hes []voxHeRec) []heRow {
	var rows []heRow
	ctlAll := []int{}
	bumpAll := []int{}
	for _, h := range hes {
		// live smokes at this tick, same round
		bestDist := math.MaxFloat64
		best := (*voxGen)(nil)
		for _, g := range gens {
			if g.detTick == 0 || g.expTick == 0 {
				continue
			}
			if h.tick < g.detTick || h.tick > g.expTick {
				continue
			}
			if g.detRound != h.round {
				continue
			}
			if !g.haveDetPos {
				continue
			}
			d := math.Sqrt(sq(h.x-g.detX) + sq(h.y-g.detY) + sq(h.z-g.detZ))
			if d < bestDist {
				bestDist, best = d, g
			}
		}
		if best == nil {
			continue
		}
		bumps := bumpsIn(best, h.tick-8, h.tick+64)
		ctl := bumpsIn(best, h.tick-80, h.tick-8)
		latency := firstBumpAfter(best, h.tick, h.tick+64)
		nzDrop, sizeDrop := nzAndSizeDelta(best, h.tick)
		maxApp := maxAppend(best, h.tick-8, h.tick+64)
		maxPre := maxAppend(best, h.tick-80, h.tick-8)
		growth := sizeGrowth(best, h.tick-8, h.tick+64)
		expGrow := 0.0
		if len(best.snaps) > 2 {
			seed := int(best.snaps[0].size)
			last := int(best.snaps[len(best.snaps)-1].size)
			mean := float64(last-seed) / float64(len(best.snaps)-1)
			expGrow = mean * float64(bumps)
		}
		life := best.lastTick - best.firstTick
		rateExp := 0.0
		if life > 0 {
			rateExp = float64(bumpsIn(best, best.firstTick, best.lastTick)) * 72 / float64(life)
		}
		rows = append(rows, heRow{
			heTick: h.tick, heDist: bestDist, genID: best.id,
			bumps: bumps, before: ctl, rateExp: rateExp,
			nzDrop: nzDrop, sizeDrop: sizeDrop, maxApp: maxApp, maxPre: maxPre,
			growth: growth, expGrow: expGrow, latency: latency,
		})
		bumpAll = append(bumpAll, bumps)
		ctlAll = append(ctlAll, ctl)
	}

	t.Logf("B: %d HE detonations paired to a live same-round smoke (of %d HE total)", len(rows), len(hes))
	if len(rows) == 0 {
		return rows
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].heTick < rows[j].heTick })
	dists := make([]int, 0, len(rows))
	near := 0
	for _, r := range rows {
		dists = append(dists, int(r.heDist))
		if r.heDist <= 300 {
			near++
		}
	}
	t.Logf("%-10s %-6s %-7s %-6s %-6s %-7s %-7s %-7s %-7s",
		"heTick", "smoke", "dist", "bumps", "before", "maxApp", "maxPre", "nzDrop", "latency")
	for _, r := range rows {
		t.Logf("%-10d %-6d %-7d %-6d %-6d %-7d %-7d %-7d %-7d",
			r.heTick, r.genID, int(r.heDist), r.bumps, r.before, r.maxApp, r.maxPre, r.nzDrop, r.latency)
	}
	t.Logf("B: HE→smoke distance min/median/max=%d/%d/%d units | within 300u: %d/%d | within 1000u: %d/%d",
		intMin(dists), intMed(dists), intMax(dists), near, len(rows),
		countLE(dists, 1000), len(rows))
	meanB := float64(sumInt(bumpAll)) / float64(len(bumpAll))
	meanC := float64(sumInt(ctlAll)) / float64(len(ctlAll))
	var meanExp float64
	for _, r := range rows {
		meanExp += r.rateExp
	}
	meanExp /= float64(len(rows))
	extra, dropN, szDropN := 0, 0, 0
	for _, r := range rows {
		if r.bumps > r.before {
			extra++
		}
		if r.nzDrop > 0 {
			dropN++
		}
		if r.sizeDrop > 0 {
			szDropN++
		}
	}
	t.Logf("B: mean bumps HE window=%.2f | equal-length pre-window=%.2f | smoke-rate expectation=%.2f | HE>pre on %d/%d",
		meanB, meanC, meanExp, extra, len(rows))
	var appSum, preSum int
	for _, r := range rows {
		appSum += r.maxApp
		preSum += r.maxPre
	}
	t.Logf("B: mean largest log append HE window=%d B | pre-window=%d B (a blow-open carve would spike the window)",
		appSum/len(rows), preSum/len(rows))
	var gSum, eSum float64
	for _, r := range rows {
		gSum += float64(r.growth)
		eSum += r.expGrow
	}
	t.Logf("B: mean log growth in HE window=%.1f B vs %.1f B expected from that smoke's own cadence (ratio %.2f)",
		gSum/float64(len(rows)), eSum/float64(len(rows)), gSum/maxF(eSum, 1))
	t.Logf("B: non-zero byte count dropped after HE on %d/%d | size dropped after HE on %d/%d | first bump latency min/median/max=%d/%d/%d",
		dropN, len(rows), szDropN, len(rows),
		intMin(latencies(rows)), intMed(latencies(rows)), intMax(latencies(rows)))
	return rows
}

func latencies(rows []heRow) []int {
	out := make([]int, 0, len(rows))
	for _, r := range rows {
		if r.latency >= 0 {
			out = append(out, r.latency)
		}
	}
	return out
}

// bumpsIn counts observed m_nVoxelUpdate changes in [lo, hi].
func bumpsIn(g *voxGen, lo, hi int) int {
	n := 0
	for i := range g.fTicks {
		if g.fTicks[i] < lo {
			continue
		}
		if g.fTicks[i] > hi {
			break
		}
		if i > 0 && g.fUpd[i] != g.fUpd[i-1] {
			n++
		}
	}
	return n
}

// sizeChangesWithoutBump counts frames where m_nVoxelFrameDataSize moved
// while m_nVoxelUpdate did not (the two props are independent fields).
func sizeChangesWithoutBump(g *voxGen) int {
	n := 0
	for i := 1; i < len(g.fTicks); i++ {
		if g.fSize[i] != g.fSize[i-1] && g.fUpd[i] == g.fUpd[i-1] {
			n++
		}
	}
	return n
}

// firstBumpAfter returns ticks from `from` to the first observed bump in
// [from, to], or -1 when none.
func firstBumpAfter(g *voxGen, from, to int) int {
	for i := range g.fTicks {
		if g.fTicks[i] < from {
			continue
		}
		if g.fTicks[i] > to {
			return -1
		}
		if i > 0 && g.fUpd[i] != g.fUpd[i-1] {
			return g.fTicks[i] - from
		}
	}
	return -1
}

// controlWindow is retired: the HE comparison now uses the equal-length
// pre-window [he-80, he-8] plus the smoke's own bump rate (no clamping
// bias), see correlateHE.

// maxAppend returns the largest log append (size delta) among snapshots whose
// tick falls in [lo, hi].
func maxAppend(g *voxGen, lo, hi int) int {
	m := 0
	for i := 1; i < len(g.snaps); i++ {
		s := g.snaps[i]
		if s.tick < lo {
			continue
		}
		if s.tick > hi {
			break
		}
		if d := int(s.size - g.snaps[i-1].size); d > m {
			m = d
		}
	}
	return m
}

// sizeGrowth returns log bytes appended in [lo, hi] (size at the last snapshot
// ≤ hi minus size at the last snapshot ≤ lo).
func sizeGrowth(g *voxGen, lo, hi int) int {
	after, before := -1, -1
	for i, s := range g.snaps {
		if s.tick <= lo {
			before = i
		}
		if s.tick <= hi {
			after = i
		}
	}
	if before < 0 || after < 0 || after <= before {
		return 0
	}
	return int(g.snaps[after].size - g.snaps[before].size)
}

func countLE(v []int, lim int) int {
	n := 0
	for _, x := range v {
		if x <= lim {
			n++
		}
	}
	return n
}

func maxF(a, b float64) float64 {
	if a > b {
		return a
	}
	return b
}

// otherGaps renders the inter-bump gaps that are not the 7/8-tick heartbeat,
// as "gap:count" pairs (structural, no byte values).
func otherGaps(m map[int]int) string {
	keys := make([]int, 0, len(m))
	for k := range m {
		if k != 7 && k != 8 {
			keys = append(keys, k)
		}
	}
	sort.Ints(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, fmt.Sprintf("%d:%d", k, m[k]))
	}
	if len(parts) == 0 {
		return "none"
	}
	return strings.Join(parts, " ")
}

// nzAndSizeDelta compares the buffer's non-zero byte count and declared size
// just before the HE with the minimum observed within the 64 ticks after it.
func nzAndSizeDelta(g *voxGen, heTick int) (int, int) {
	var beforeNZ, afterNZ, beforeSz, afterSz []int
	for _, s := range g.snaps {
		switch {
		case s.tick >= heTick-8 && s.tick <= heTick:
			beforeNZ = append(beforeNZ, s.nz)
			beforeSz = append(beforeSz, int(s.size))
		case s.tick > heTick && s.tick <= heTick+64:
			afterNZ = append(afterNZ, s.nz)
			afterSz = append(afterSz, int(s.size))
		}
	}
	nzDrop, szDrop := 0, 0
	if len(beforeNZ) > 0 && len(afterNZ) > 0 {
		nzDrop = intMax(beforeNZ) - intMin(afterNZ)
	}
	if len(beforeSz) > 0 && len(afterSz) > 0 {
		szDrop = intMax(beforeSz) - intMin(afterSz)
	}
	return nzDrop, szDrop
}

// ---------------------------------------------------------------------------
// dump (scratch, /tmp only)
// ---------------------------------------------------------------------------

func writeVoxDump(t *testing.T, dir string, gens []*voxGen, hes []voxHeRec) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Logf("dump: mkdir %s: %v", dir, err)
		return
	}
	idx, err := os.Create(filepath.Join(dir, "smokes.csv"))
	if err != nil {
		t.Logf("dump: %v", err)
		return
	}
	_, _ = fmt.Fprintln(idx, "id,firstTick,lastTick,detTick,expTick,round,detX,detY,detZ,snaps")
	for _, g := range gens {
		_, _ = fmt.Fprintf(idx, "%d,%d,%d,%d,%d,%d,%.2f,%.2f,%.2f,%d\n",
			g.id, g.firstTick, g.lastTick, g.detTick, g.expTick, g.detRound,
			g.detX, g.detY, g.detZ, len(g.snaps))
	}
	idx.Close()

	hf, err := os.Create(filepath.Join(dir, "he.csv"))
	if err == nil {
		_, _ = fmt.Fprintln(hf, "tick,round,x,y,z")
		for _, h := range hes {
			_, _ = fmt.Fprintf(hf, "%d,%d,%.2f,%.2f,%.2f\n", h.tick, h.round, h.x, h.y, h.z)
		}
		hf.Close()
	}

	// Per-generation binary: records of [tick i32][upd i32][size i32][nz i32][3072 bytes]
	var rec [3088]byte
	for _, g := range gens {
		f, err := os.Create(filepath.Join(dir, fmt.Sprintf("gen_%d.bin", g.id)))
		if err != nil {
			t.Logf("dump: %v", err)
			return
		}
		for _, s := range g.snaps {
			binary.LittleEndian.PutUint32(rec[0:4], uint32(s.tick))
			binary.LittleEndian.PutUint32(rec[4:8], uint32(s.upd))
			binary.LittleEndian.PutUint32(rec[8:12], uint32(s.size))
			binary.LittleEndian.PutUint32(rec[12:16], uint32(s.nz))
			copy(rec[16:], s.buf)
			if _, err := f.Write(rec[:]); err != nil {
				t.Logf("dump: write gen %d: %v", g.id, err)
				break
			}
		}
		f.Close()
	}
	// per-frame series
	sf, err := os.Create(filepath.Join(dir, "series.csv"))
	if err == nil {
		_, _ = fmt.Fprintln(sf, "gen,tick,upd,size")
		for _, g := range gens {
			for i := range g.fTicks {
				_, _ = fmt.Fprintf(sf, "%d,%d,%d,%d\n", g.id, g.fTicks[i], g.fUpd[i], g.fSize[i])
			}
		}
		sf.Close()
	}
	t.Logf("dump: wrote %d gens + %d HE to %s", len(gens), len(hes), dir)
}

// ---------------------------------------------------------------------------
// A: format assertions (structural only — no byte values enter the repo)
// ---------------------------------------------------------------------------

// assertVoxFormat pins the decoded shape of the networked buffer:
//
//	m_VoxelFrameData[0..m_nVoxelFrameDataSize] is an APPEND-ONLY framed log.
//	Each snapshot walks exactly to size as a sequence of
//
//		u16 frameIndex (little-endian, 0-based, == the frame's ordinal)
//		u16 payloadLen
//		byte[payloadLen] payload
//
//	Nothing before the previous snapshot's size ever changes, and every byte
//	at/after size is zero. Non-initial frames carry payload[1]==2 and
//	payloadLen == 5 + 10*u16(payload[2:4]) (a count of 10-byte entries); the
//	initial frame (index 0, payload[1]==3) is the per-smoke seed dump and is
//	immutable for the smoke's whole life.
func assertVoxFormat(t *testing.T, gens []*voxGen) {
	const rec = 4 // u16 index + u16 payloadLen
	walked, frames, nonEmpty, empty, seed := 0, 0, 0, 0, 0
	var finals []int
	for _, g := range gens {
		if len(g.snaps) == 0 {
			continue
		}
		if g.snaps[0].size != 0 {
			t.Errorf("entity %d: first snapshot has size %d, want 0 (log starts empty)", g.id, g.snaps[0].size)
		}
		finals = append(finals, int(g.snaps[len(g.snaps)-1].size))
		for i, s := range g.snaps {
			// exact frame walk
			pos, ordinal := 0, 0
			for pos < int(s.size) {
				if pos+rec > len(s.buf) {
					t.Fatalf("entity %d snap %d: frame header past buffer", g.id, i)
				}
				idx := int(s.buf[pos]) | int(s.buf[pos+1])<<8
				pl := int(s.buf[pos+2]) | int(s.buf[pos+3])<<8
				if idx != ordinal {
					t.Fatalf("entity %d snap %d: frame %d index=%d, want %d", g.id, i, ordinal, idx, ordinal)
				}
				if pos+rec+pl > int(s.size) {
					t.Fatalf("entity %d snap %d: frame %d payload (%d) overruns size %d", g.id, i, ordinal, pl, s.size)
				}
				if ordinal == 0 {
					seed++
					if pl < 4 || s.buf[pos+rec+1] != 3 {
						t.Fatalf("entity %d snap %d: initial frame payload not the seed form", g.id, i)
					}
				} else if s.buf[pos+rec+1] == 2 {
					cnt := int(s.buf[pos+rec+2]) | int(s.buf[pos+rec+3])<<8
					if pl != 5+10*cnt {
						t.Fatalf("entity %d snap %d: frame %d payload %d != 5+10*%d", g.id, i, ordinal, pl, cnt)
					}
					nonEmpty++
				} else {
					empty++
				}
				frames++
				pos += rec + pl
				ordinal++
			}
			if pos != int(s.size) {
				t.Fatalf("entity %d snap %d: frame walk ended at %d, size %d", g.id, i, pos, s.size)
			}
			walked++
			// append-only + zero tail
			if i > 0 {
				prev := g.snaps[i-1]
				for j := 0; j < int(prev.size); j++ {
					if prev.buf[j] != s.buf[j] {
						t.Fatalf("entity %d snap %d: byte %d changed below the previous size %d (log is not append-only)",
							g.id, i, j, prev.size)
					}
				}
			}
			for j := int(s.size); j < len(s.buf); j++ {
				if s.buf[j] != 0 {
					t.Fatalf("entity %d snap %d: non-zero byte %d at/after size %d", g.id, i, j, s.size)
				}
			}
		}
	}
	t.Logf("A: %d snapshots walk exactly as framed logs (%d frames: %d seed, %d delta, %d empty)",
		walked, frames, seed, nonEmpty, empty)
	if len(finals) > 0 {
		t.Logf("A: final log size min/median/max=%d/%d/%d bytes (array capacity 3072)",
			intMin(finals), intMed(finals), intMax(finals))
	}
	// cadence aggregate
	gapDist := map[int]int{}
	for _, g := range gens {
		if g.stableDiff > 0 {
			t.Errorf("entity %d: buffer changed on %d sampled frames without an update bump", g.id, g.stableDiff)
		}
		if g.updBumps != g.updBumpChanged {
			t.Errorf("entity %d: %d update bumps did not change the buffer", g.id, g.updBumpNoChange)
		}
		if !g.elemIdxComplete {
			t.Errorf("entity %d: not all 3072 element slots ever read", g.id)
		}
		// The update counter is a fixed 7-tick heartbeat, not an event signal:
		// every bump lands 7 (occasionally 8, frame sampling) ticks after the
		// previous one. Rare demo-frame hiccups exist (golden has a single
		// 10-tick gap), so the pin is a share, not exactness.
		last, gaps, off := -1, 0, 0
		for i := range g.fTicks {
			if i > 0 && g.fUpd[i] != g.fUpd[i-1] {
				if last >= 0 {
					gaps++
					d := g.fTicks[i] - last
					gapDist[d]++
					if d != 7 && d != 8 {
						off++
					}
				}
				last = g.fTicks[i]
			}
		}
		if gaps > 0 && off*20 > gaps {
			t.Errorf("entity %d: %d of %d update gaps off the 7-tick heartbeat", g.id, off, gaps)
		}
	}
	t.Logf("A: inter-bump tick gaps: 7=%d 8=%d other=%v (fixed heartbeat)",
		gapDist[7], gapDist[8], otherGaps(gapDist))
}

// assertNoHEBlowOpen pins the HE blow-open verdict on golden de_cache: HE
// detonations that land next to a live smoke produce NO response in the
// networked voxel log. The update cadence is a fixed heartbeat (see
// assertVoxFormat), the bytes appended inside an HE window are ordinary delta
// appends — never a seed-/carve-scale block — and no window grows the log
// beyond what that smoke's own cadence predicts. A carve of ≥ ~15 cells would
// have to append ≥150 bytes and is therefore excluded; the blow-open is not
// demo truth at the buffer level.
func assertNoHEBlowOpen(t *testing.T, rows []heRow) {
	if len(rows) == 0 {
		t.Fatal("no HE detonation paired to a live same-round smoke — nothing to correlate")
	}
	near, drops, bigApp := 0, 0, 0
	var heBumps, preBumps, heGrow, expGrow float64
	for _, r := range rows {
		if r.heDist <= 300 {
			near++
		}
		if r.nzDrop > 0 || r.sizeDrop > 0 {
			drops++
		}
		if r.maxApp >= 200 {
			bigApp++
		}
		heBumps += float64(r.bumps)
		preBumps += float64(r.before)
		heGrow += float64(r.growth)
		expGrow += r.expGrow
	}
	// golden genuinely exercises HE-in-smoke, so the negative result is a
	// measurement, not an absence of samples.
	if near < 25 {
		t.Errorf("only %d/%d HE detonations within 300u of a live smoke (pool too thin to judge)", near, len(rows))
	}
	if drops != 0 {
		t.Errorf("%d/%d HE windows shrank the log (a carve would append, not shrink — unexpected either way)", drops, len(rows))
	}
	if bigApp != 0 {
		t.Errorf("%d/%d HE windows carried a seed-/carve-scale append (≥200 B) — re-check the correlation", bigApp, len(rows))
	}
	if heBumps > preBumps*1.2 {
		t.Errorf("HE windows averaged %.2f bumps vs %.2f in the equal-length pre-window — update burst?",
			heBumps/float64(len(rows)), preBumps/float64(len(rows)))
	}
	if heGrow > expGrow*1.3 {
		t.Errorf("HE windows appended %.1f B vs %.1f B expected from the smoke's own cadence — extra payload?",
			heGrow/float64(len(rows)), expGrow/float64(len(rows)))
	}
}

// ---------------------------------------------------------------------------
// C: cell semantics — seed cells → world positions
// ---------------------------------------------------------------------------

// voxCell is one decoded seed cell: grid coordinates in [0, 32) plus the
// entry's 5 trailing state bytes (their meaning is not decoded here; the
// seed list is a simulation INPUT, not the filled cloud).
type voxCell struct {
	x, y, z byte
	state   [5]byte
}

// voxLogCells is the decoded cell semantics of one smoke's framed log.
type voxLogCells struct {
	seed        []voxCell // the occupancy list (golden: exactly one frame carries it)
	seedOrdinal int       // ordinal of the frame that carried the FIRST occupancy list
	occFrames   int       // frames carrying an occupancy list (golden: 1)
	frames      int       // total frames walked
	flagsSeen   int       // bitmask 1<<payload[1] over all frames (golden: {0,2,3})
	stopFrac    float64   // ordinal fraction of the first stop-seeding frame; -1 if never
	maxWord     int       // largest rejection-word index seen
	auxRecords  int       // 20-byte auxiliary records (golden: 0)
}

// decodeVoxLogCells decodes the cell semantics of a framed log. The framing
// itself (u16 ordinal | u16 payloadLen | payload, append-only) is pinned by
// assertVoxFormat; here every payload is parsed under the layout established
// on golden de_cache (structural facts only — no byte values):
//
//	payload[0] stop-seeding flag, 0 or 1
//	payload[1] section flags: bit 0 = seed list, bit 1 = rejection words
//	          (golden carries exactly {0, 2, 3}: heartbeats, deltas, seed)
//	bit0 set: u8 count, then count × 8-byte cells [x y z state×5], x,y,z < 32
//	bit1 set: u16 count, then count × 10-byte words
//	          [u16 wordIndex (< 512)] [u64 rejection mask]
//	tail:     u8 extraCount, then extraCount × 20-byte auxiliary records
//	          (golden: extraCount == 0 on every frame)
//
// The occupancy list is transmitted ONCE (frame 0) and never replaced; the
// evolving cloud is the client simulation's output and is NOT in this log.
// Any structural violation returns an error instead of guessing.
func decodeVoxLogCells(buf []byte, size int) (voxLogCells, error) {
	var out voxLogCells
	out.stopFrac = -1
	pos, ord := 0, 0
	firstStop := -1
	for pos < size {
		if pos+4 > size {
			return out, fmt.Errorf("frame %d: header past size %d", ord, size)
		}
		pl := int(buf[pos+2]) | int(buf[pos+3])<<8
		if pos+4+pl > size {
			return out, fmt.Errorf("frame %d: payload %d overruns size %d", ord, pl, size)
		}
		p := buf[pos+4 : pos+4+pl]
		if len(p) < 2 {
			return out, fmt.Errorf("frame %d: payload %d too short", ord, len(p))
		}
		out.frames++
		if p[0] > 1 {
			return out, fmt.Errorf("frame %d: stop-seeding flag %d", ord, p[0])
		}
		if p[0] == 1 && firstStop < 0 {
			firstStop = ord
		}
		flags := int(p[1])
		if flags & ^3 != 0 {
			return out, fmt.Errorf("frame %d: section flags %d", ord, flags)
		}
		out.flagsSeen |= 1 << flags
		off := 2
		if flags&1 != 0 {
			if len(p) < 3 {
				return out, fmt.Errorf("frame %d: seed count past payload", ord)
			}
			cnt := int(p[2])
			off = 3
			if off+cnt*8 > len(p) {
				return out, fmt.Errorf("frame %d: %d seed cells overrun payload %d", ord, cnt, len(p))
			}
			if out.occFrames == 0 {
				out.seedOrdinal = ord
				out.seed = make([]voxCell, cnt)
				for i := 0; i < cnt; i++ {
					x, y, z := p[off+i*8], p[off+i*8+1], p[off+i*8+2]
					if x >= 32 || y >= 32 || z >= 32 {
						return out, fmt.Errorf("frame %d: cell %d (%d,%d,%d) outside the 32³ grid", ord, i, x, y, z)
					}
					out.seed[i] = voxCell{x: x, y: y, z: z}
					copy(out.seed[i].state[:], p[off+i*8+3:off+i*8+8])
				}
			}
			off += cnt * 8
			out.occFrames++
		}
		if flags&2 != 0 {
			if off+2 > len(p) {
				return out, fmt.Errorf("frame %d: rejection-word count past payload", ord)
			}
			cnt := int(p[off]) | int(p[off+1])<<8
			off += 2
			if off+cnt*10 > len(p) {
				return out, fmt.Errorf("frame %d: %d rejection words overrun payload %d", ord, cnt, len(p))
			}
			for i := 0; i < cnt; i++ {
				wi := int(p[off+i*10]) | int(p[off+i*10+1])<<8
				if wi >= 512 {
					return out, fmt.Errorf("frame %d: rejection word index %d outside the 32³ grid", ord, wi)
				}
				if wi > out.maxWord {
					out.maxWord = wi
				}
			}
			off += cnt * 10
		}
		if off >= len(p) {
			return out, fmt.Errorf("frame %d: missing auxiliary-record count", ord)
		}
		ec := int(p[off])
		off++
		if off+ec*20 > len(p) {
			return out, fmt.Errorf("frame %d: %d auxiliary records overrun payload %d", ord, ec, len(p))
		}
		out.auxRecords += ec
		off += ec * 20
		if off != len(p) {
			return out, fmt.Errorf("frame %d: %d trailing payload bytes", ord, len(p)-off)
		}
		pos += 4 + pl
		ord++
	}
	if pos != size {
		return out, fmt.Errorf("frame walk ended at %d, size %d", pos, size)
	}
	if firstStop >= 0 && ord > 1 {
		out.stopFrac = float64(firstStop) / float64(ord-1)
	}
	return out, nil
}

// assertVoxCells pins the decoded cell semantics on golden de_cache:
//
//	Every frame parses exactly under the payload layout (23k+ frames, no
//	trailing bytes, no coordinate outside [0,32)³, no rejection word outside
//	[0,512)). Each smoke carries exactly ONE occupancy list, at frame 0, of
//	40–44 seed cells, and that list is byte-stable for the smoke's whole life
//	decoded from every snapshot. Mapped to the world as det + (cell − 15.5)·20
//	per axis, the seed cells of every smoke sit on a sane cloud footprint:
//	at least one cell within 20 u of the detonation centre, farthest cell
//	80–160 u out (the known ~144 u smoke circle), vertical span ≤ 280 u with
//	every cell within ±180 u of the detonation height, and the cell barycentre
//	within 4 cells of the grid centre. Stop-seeding arrives only in the last
//	fifth of a smoke's frame life. No 20-byte auxiliary record appears on
//	golden (their semantics stay open).
func assertVoxCells(t *testing.T, gens []*voxGen) {
	t.Helper()
	decoded, neverStop := 0, 0
	var seedCounts, maxRads, minRads, zSpans, stopFracs []int
	flagsUnion := 0
	maxWordSeen := -1
	cellsBelow, cellsTotal := 0, 0
	states := map[[5]byte]bool{}
	for _, g := range gens {
		if len(g.snaps) == 0 {
			continue
		}
		if !g.haveDetPos {
			t.Errorf("entity %d: no detonation position — cannot map cells to the world", g.id)
			continue
		}
		final := g.snaps[len(g.snaps)-1]
		cells, err := decodeVoxLogCells(final.buf, int(final.size))
		if err != nil {
			t.Errorf("entity %d: cell decode of final log: %v", g.id, err)
			continue
		}
		if cells.occFrames != 1 || cells.seedOrdinal != 0 {
			t.Errorf("entity %d: occupancy list on %d frames (first at ordinal %d), want exactly frame 0",
				g.id, cells.occFrames, cells.seedOrdinal)
			continue
		}
		n := len(cells.seed)
		if n < 40 || n > 44 {
			t.Errorf("entity %d: seed cell count %d, want 40–44", g.id, n)
		}
		// determinism: the decoded seed is identical from EVERY snapshot that
		// carries it (the list never changes for the smoke's whole life).
		for i := range g.snaps {
			s := g.snaps[i]
			if s.size == 0 {
				continue
			}
			again, err := decodeVoxLogCells(s.buf, int(s.size))
			if err != nil {
				t.Errorf("entity %d snap %d: cell decode: %v", g.id, i, err)
				break
			}
			if len(again.seed) != len(cells.seed) {
				t.Errorf("entity %d snap %d: seed cell count %d != final %d", g.id, i, len(again.seed), len(cells.seed))
				break
			}
			for j := range again.seed {
				if again.seed[j] != cells.seed[j] {
					t.Errorf("entity %d snap %d: seed cell %d changed across the smoke's life", g.id, i, j)
					break
				}
			}
		}
		// world geometry: det + (cell − 15.5) · 20 per axis.
		rmin, rmax := math.MaxFloat64, 0.0
		zlo, zhi := math.MaxFloat64, -math.MaxFloat64
		var sx, sy float64
		for _, c := range cells.seed {
			dx := (float64(c.x) - 15.5) * 20
			dy := (float64(c.y) - 15.5) * 20
			dz := (float64(c.z) - 15.5) * 20
			if c.z < 16 {
				cellsBelow++
			}
			cellsTotal++
			states[c.state] = true
			r := math.Sqrt(dx*dx + dy*dy)
			if r < rmin {
				rmin = r
			}
			if r > rmax {
				rmax = r
			}
			if dz < zlo {
				zlo = dz
			}
			if dz > zhi {
				zhi = dz
			}
			sx += float64(c.x)
			sy += float64(c.y)
		}
		if n > 0 {
			sx /= float64(n)
			sy /= float64(n)
		}
		if rmin > 20 {
			t.Errorf("entity %d: no seed cell within %.0f u of the detonation centre (closest %.0f u)",
				g.id, 20.0, rmin)
		}
		if rmax < 80 || rmax > 160 {
			t.Errorf("entity %d: farthest seed cell %.0f u from the detonation centre, want 80–160 u (known ~144 u cloud)", g.id, rmax)
		}
		if zhi-zlo > 280 {
			t.Errorf("entity %d: seed vertical span %.0f u, want ≤ 280 u", g.id, zhi-zlo)
		}
		if zlo < -180 || zhi > 180 {
			t.Errorf("entity %d: seed cells outside ±180 u of the detonation height [%.0f, %.0f]", g.id, zlo, zhi)
		}
		if math.Abs(sx-16) > 4 || math.Abs(sy-16) > 4 {
			t.Errorf("entity %d: seed barycentre (%.1f, %.1f) more than 4 cells from the grid centre", g.id, sx, sy)
		}
		if cells.stopFrac < 0 {
			neverStop++
		} else if cells.stopFrac < 0.8 {
			t.Errorf("entity %d: first stop-seeding frame at %.0f%% of frame life, want ≥ 80%%", g.id, 100*cells.stopFrac)
		}
		if cells.auxRecords != 0 {
			t.Errorf("entity %d: %d auxiliary 20-byte records on golden (semantics unverified — do not skip them silently)", g.id, cells.auxRecords)
		}
		flagsUnion |= cells.flagsSeen
		if cells.maxWord > maxWordSeen {
			maxWordSeen = cells.maxWord
		}
		seedCounts = append(seedCounts, n)
		maxRads = append(maxRads, int(rmax))
		minRads = append(minRads, int(rmin))
		zSpans = append(zSpans, int(zhi-zlo))
		if cells.stopFrac >= 0 {
			stopFracs = append(stopFracs, int(100*cells.stopFrac))
		}
		decoded++
	}
	if decoded == 0 {
		t.Fatal("no smoke logs decoded for cell semantics")
	}
	// golden's frame payload flags are exactly {0 heartbeat, 2 delta, 3 seed};
	// a flags==1 frame (occupancy without rejection words) never appears.
	const wantFlags = 1<<0 | 1<<2 | 1<<3
	if flagsUnion != wantFlags {
		t.Errorf("frame payload flag set = %#b, want %#b (heartbeat/delta/seed only)", flagsUnion, wantFlags)
	}
	// Orientation of the vertical axis: cell z=16 is the first cell whose
	// centre sits ABOVE the detonation height (world +10 u), z=15 spans
	// [−20, 0] below it. Seeds below the origin are a small minority on
	// golden (a smoke resting on elevated ground may seed a little under its
	// own origin); a flipped z axis would put most cells underground.
	if cellsTotal == 0 || cellsBelow*10 > cellsTotal {
		t.Errorf("seed cells below the detonation height: %d/%d, want ≤10%% (the cloud grows upward from the ground)", cellsBelow, cellsTotal)
	}
	t.Logf("C: %d logs decoded — seed cells min/med/max=%d/%d/%d | farthest cell min/med/max=%d/%d/%d u | closest cell min/max=%d/%d u | z-span min/med/max=%d/%d/%d u",
		decoded, intMin(seedCounts), intMed(seedCounts), intMax(seedCounts),
		intMin(maxRads), intMed(maxRads), intMax(maxRads),
		intMin(minRads), intMax(minRads),
		intMin(zSpans), intMed(zSpans), intMax(zSpans))
	t.Logf("C: first stop-seeding frame at %d–%d%% of frame life (%d/%d logs never stop) | max rejection word index=%d (<512) | auxiliary records=0",
		intMin(stopFracs), intMax(stopFracs), neverStop, decoded, maxWordSeen)
	t.Logf("C: seed cells below the detonation height %d/%d (%.1f%%) | distinct 5-byte seed state patterns=%d",
		cellsBelow, cellsTotal, 100*float64(cellsBelow)/float64(maxInt(cellsTotal, 1)), len(states))
}

// ---------------------------------------------------------------------------

func sq(v float64) float64 { return v * v }

func sumInt(v []int) int {
	n := 0
	for _, x := range v {
		n += x
	}
	return n
}

func intMin(v []int) int {
	if len(v) == 0 {
		return 0
	}
	m := v[0]
	for _, x := range v {
		if x < m {
			m = x
		}
	}
	return m
}

func intMax(v []int) int {
	if len(v) == 0 {
		return 0
	}
	m := v[0]
	for _, x := range v {
		if x > m {
			m = x
		}
	}
	return m
}

func intMed(v []int) int {
	if len(v) == 0 {
		return 0
	}
	c := append([]int(nil), v...)
	sort.Ints(c)
	return c[len(c)/2]
}
