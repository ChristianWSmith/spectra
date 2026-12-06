package extract

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/klauspost/compress/zstd"
	demoinfocs "github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs"
	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/events"
)

// Characterization: is the smoke grenade's VOXEL SHAPE networked in demos?
// CS2OpenDev (server+client schemas, build 27045800) declares on
// CSmokeGrenadeProjectile / C_SmokeGrenadeProjectile:
//
//	m_VoxelFrameData        CNetworkUtlVectorBase<uint8>  (the shape buffer)
//	m_nVoxelFrameDataSize   (buffer length)
//	m_nVoxelUpdate          (update counter)
//	m_bSmokeVolumeDataReceived / m_vSmokeDetonationPos / m_nSmokeEffectTickBegin
//	m_bDidSmokeEffect / m_bExplodeFromInferno / m_bDidGroundScorch   (client)
//
// CS2.md "HE/C4 explosions ⇄ smoke" records the open question: if
// m_VoxelFrameData arrives POPULATED, the smoke shape is demo truth — the
// flood-fill model is superseded for replay and an HE blow-open becomes
// directly observable (buffer diff / m_nVoxelUpdate bump). This probe answers
// it per smoke projectile entity in the golden pool.
//
// "Populated" = a size/counter/buffer value that LEAVES ZERO while the smoke
// is alive. Props that are declared but never leave zero are reported as
// present-but-default; props missing from the sendtable entirely are counted
// absent (the PVS/schema-gap honesty counters below).
//
// Pool: de_cache by default; SPECTRA_DIAG_ALL=1 walks every demo in golden/
// (the established pool-walk switch in this package). Skips in -short and
// when the demo is absent or still an LFS pointer. No network.
//
// Pinned golden numbers live in the assertions at the bottom; the per-entity
// tables are t.Logf (quiet unless -v).
func TestGoldenSmokeVoxelNetworked(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping full-demo parse in -short mode")
	}
	paths := []string{"../../../golden/de_cache.dem.zst"}
	if os.Getenv("SPECTRA_DIAG_ALL") != "" {
		matches, err := filepath.Glob("../../../golden/*.dem.zst")
		if err != nil || len(matches) == 0 {
			t.Fatalf("glob golden demos: %v", err)
		}
		paths = matches
	}
	for _, path := range paths {
		t.Run(filepath.Base(path), func(t *testing.T) {
			probeSmokeVoxel(t, path)
		})
	}
}

// smokeVoxelGen is one smoke-grenade projectile ENTITY lifetime. Entity ids
// are reused across the demo, so an id reappearing after a gap starts a new
// generation.
type smokeVoxelGen struct {
	id        int
	firstTick int
	lastTick  int
	frames    int
	class     string

	// declared: the sendtable prop names this entity class actually carries
	// (census on the generation's first frame).
	declared map[string]bool

	// Per-frame presence honesty. absent = PropertyValue said no (not in the
	// sendtable / not resolvable this frame); nilVal = declared but Any == nil.
	sizeAbsent, updAbsent int
	sizeNil, updNil       int
	voxAbsent             int // m_VoxelFrameData itself not resolvable
	targetAbsent          map[string]int

	// m_nVoxelFrameDataSize over the entity's life.
	sizeSet bool
	sizeMin int64
	sizeMax int64
	sizeNZ  int // frames with size > 0
	firstNZ int
	lastNZ  int

	// m_nVoxelUpdate over the entity's life: distinct values and the number
	// of times the counter moved while alive (a bump = a shape update).
	updSet    bool
	updPrev   int64
	updPrevOK bool // previous frame had a readable value (don't diff across gaps)
	updBumps  int
	updValues map[int64]int

	// m_VoxelFrameData: element-prop census (the networked array may arrive
	// as m_VoxelFrameData.NNNN elements) or as one whole-buffer value.
	elemMax   int // max element props readable in one frame
	elemNZMax int // max NON-ZERO elements readable in one frame
	bufLenMax int // whole-buffer value length, if it decodes as bytes/string
	voxTypes  map[string]string

	// Client-side corroboration props.
	detPosSeen                   bool
	detPosNZ                     bool
	effectBegin                  int64
	effectBeginOK                bool
	didSmoke                     bool
	didSmokeOK                   bool
	explodeInferno, groundScorch bool
	explodeSeen, scorchSeen      bool

	// Lifecycle pairing (entity id + window, like the inferno probe).
	detTick int
	expTick int

	// Census honesty: frames where the entity was seen in gs.Entities() but
	// NOT in gs.GrenadeProjectiles() (i.e. missed by the per-frame sample).
	censusOnly int
}

type smokeTickRec struct {
	tick  int
	round int
	id    int
	altID int
}

func probeSmokeVoxel(t *testing.T, path string) {
	f, err := os.Open(path)
	if err != nil {
		t.Skipf("golden demo absent (git lfs pull): %v", err)
	}
	magic := make([]byte, 4)
	if _, err := io.ReadFull(f, magic); err != nil {
		f.Close()
		t.Fatal(err)
	}
	// An LFS pointer file is not a zstd demo.
	if magic[0] != 0x28 || magic[1] != 0xb5 {
		f.Close()
		t.Skip("golden demo is an LFS pointer, not pulled")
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
		gens       []*smokeVoxelGen
		alive      = map[int]*smokeVoxelGen{}
		dets       []smokeTickRec
		exps       []smokeTickRec
		round      int
		propUnion  = map[string]bool{}
		firstClass string
		sampleMiss int // smoke entities outside GrenadeProjectiles() at census
		censusN    int
		frameN     int
	)

	targetProps := []string{
		"m_nVoxelFrameDataSize", "m_nVoxelUpdate", "m_VoxelFrameData",
		"m_bSmokeVolumeDataReceived", "m_vSmokeDetonationPos",
		"m_nSmokeEffectTickBegin", "m_bDidSmokeEffect",
		"m_bExplodeFromInferno", "m_bDidGroundScorch",
	}
	isSmokeClass := func(name string) bool {
		return strings.Contains(name, "SmokeGrenadeProjectile")
	}
	numVal := func(v any) (int64, bool) {
		switch n := v.(type) {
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

	p.RegisterEventHandler(func(events.FrameDone) {
		frameN++
		tick := p.GameState().IngameTick()
		gs := p.GameState()

		// Close generations whose entity disappeared this frame.
		for id, g := range alive {
			seen := false
			if proj, ok := gs.GrenadeProjectiles()[id]; ok && proj.Entity != nil &&
				isSmokeClass(proj.Entity.ServerClass().Name()) {
				seen = true
			}
			if !seen {
				g.lastTick = tick
				delete(alive, id)
			}
		}

		for id, proj := range gs.GrenadeProjectiles() {
			if proj.Entity == nil {
				continue
			}
			ent := proj.Entity
			cls := ent.ServerClass()
			if cls == nil || !isSmokeClass(cls.Name()) {
				continue
			}
			g := alive[id]
			if g == nil {
				g = &smokeVoxelGen{
					id: id, firstTick: tick, lastTick: tick,
					declared: map[string]bool{}, targetAbsent: map[string]int{},
					updValues: map[int64]int{}, voxTypes: map[string]string{},
				}
				alive[id] = g
				gens = append(gens, g)
			}
			g.lastTick = tick
			g.frames++
			g.class = cls.Name()
			if firstClass == "" {
				firstClass = cls.Name()
			}

			if g.frames == 1 {
				for _, prop := range ent.Properties() {
					g.declared[normalizeProp(prop.Name())] = true
					propUnion[normalizeProp(prop.Name())] = true
				}
			}

			// m_nVoxelFrameDataSize
			if pv, ok := ent.PropertyValue("m_nVoxelFrameDataSize"); !ok {
				g.sizeAbsent++
			} else if pv.Any == nil {
				g.sizeNil++
			} else if v, ok2 := numVal(pv.Any); ok2 {
				if !g.sizeSet || v < g.sizeMin {
					g.sizeMin = v
				}
				if !g.sizeSet || v > g.sizeMax {
					g.sizeMax = v
				}
				g.sizeSet = true
				if v > 0 {
					g.sizeNZ++
					if g.firstNZ == 0 {
						g.firstNZ = tick
					}
					g.lastNZ = tick
				}
			} else if g.voxTypes["m_nVoxelFrameDataSize"] == "" {
				g.voxTypes["m_nVoxelFrameDataSize"] = fmt.Sprintf("%T", pv.Any)
			}

			// m_nVoxelUpdate
			if pv, ok := ent.PropertyValue("m_nVoxelUpdate"); !ok {
				g.updAbsent++
			} else if pv.Any == nil {
				g.updNil++
			} else if v, ok2 := numVal(pv.Any); ok2 {
				g.updSet = true
				g.updValues[v]++
				if g.updPrevOK && v != g.updPrev {
					g.updBumps++
				}
				g.updPrev, g.updPrevOK = v, true
			} else {
				g.updPrevOK = false
				if g.voxTypes["m_nVoxelUpdate"] == "" {
					g.voxTypes["m_nVoxelUpdate"] = fmt.Sprintf("%T", pv.Any)
				}
			}

			// m_VoxelFrameData: whole-buffer value OR indexed elements.
			if pv, ok := ent.PropertyValue("m_VoxelFrameData"); ok {
				switch v := pv.Any.(type) {
				case nil:
					g.voxAbsent++
				case []byte:
					if len(v) > g.bufLenMax {
						g.bufLenMax = len(v)
					}
				case string:
					if len(v) > g.bufLenMax {
						g.bufLenMax = len(v)
					}
				case []interface{}:
					if len(v) > g.bufLenMax {
						g.bufLenMax = len(v)
					}
				default:
					if g.voxTypes["m_VoxelFrameData"] == "" {
						g.voxTypes["m_VoxelFrameData"] = fmt.Sprintf("%T", v)
					}
				}
			}
			elemN, elemNZ := 0, 0
			for _, prop := range ent.Properties() {
				n := prop.Name()
				if !strings.HasPrefix(n, "m_VoxelFrameData.") {
					continue
				}
				pv := prop.Value()
				if pv.Any == nil {
					continue
				}
				elemN++
				if v, ok2 := numVal(pv.Any); ok2 && v != 0 {
					elemNZ++
				}
			}
			if elemN > g.elemMax {
				g.elemMax = elemN
			}
			if elemNZ > g.elemNZMax {
				g.elemNZMax = elemNZ
			}

			// Client-side corroboration props.
			for _, name := range targetProps {
				if _, ok := ent.PropertyValue(name); !ok {
					g.targetAbsent[name]++
				}
			}
			if pv, ok := ent.PropertyValue("m_vSmokeDetonationPos"); ok && pv.Any != nil {
				g.detPosSeen = true
				if v := pv.R3VecOrNil(); v != nil && (v.X != 0 || v.Y != 0 || v.Z != 0) {
					g.detPosNZ = true
				}
			}
			if pv, ok := ent.PropertyValue("m_nSmokeEffectTickBegin"); ok && pv.Any != nil {
				if v, ok2 := numVal(pv.Any); ok2 {
					g.effectBegin, g.effectBeginOK = v, true
				}
			}
			if pv, ok := ent.PropertyValue("m_bDidSmokeEffect"); ok && pv.Any != nil {
				if b, ok2 := pv.Any.(bool); ok2 {
					g.didSmoke, g.didSmokeOK = b, true
				}
			}
			if pv, ok := ent.PropertyValue("m_bExplodeFromInferno"); ok && pv.Any != nil {
				g.explodeSeen = true
				if b, ok2 := pv.Any.(bool); ok2 && b {
					g.explodeInferno = true
				}
			}
			if pv, ok := ent.PropertyValue("m_bDidGroundScorch"); ok && pv.Any != nil {
				g.scorchSeen = true
				if b, ok2 := pv.Any.(bool); ok2 && b {
					g.groundScorch = true
				}
			}
		}

		// Periodic census: smoke entities present in gs.Entities() but not
		// sampled above (i.e. outside GrenadeProjectiles()).
		censusN++
		if censusN%256 == 0 {
			for _, ent := range gs.Entities() {
				if ent == nil || ent.ServerClass() == nil || !isSmokeClass(ent.ServerClass().Name()) {
					continue
				}
				if g, ok := alive[ent.ID()]; ok {
					g.censusOnly++ // tracked, but only via census windows
				} else {
					sampleMiss++
				}
			}
		}
	})

	p.RegisterEventHandler(func(e events.SmokeStart) {
		rec := smokeTickRec{tick: p.GameState().IngameTick(), round: round, id: e.GrenadeEntityID}
		if e.Projectile != nil && e.Projectile.Entity != nil {
			rec.altID = e.Projectile.Entity.ID()
		}
		dets = append(dets, rec)
	})
	p.RegisterEventHandler(func(e events.SmokeExpired) {
		rec := smokeTickRec{tick: p.GameState().IngameTick(), round: round, id: e.GrenadeEntityID}
		if e.Projectile != nil && e.Projectile.Entity != nil {
			rec.altID = e.Projectile.Entity.ID()
		}
		exps = append(exps, rec)
	})
	p.RegisterEventHandler(func(events.RoundStart) { round++ })

	if err := p.ParseToEnd(context.Background()); err != nil && err != demoinfocs.ErrUnexpectedEndOfDemo {
		t.Fatalf("parse %s: %v", filepath.Base(path), err)
	}
	for _, g := range alive {
		g.lastTick = p.GameState().IngameTick()
	}

	// ---- pairing: lifecycle events → generations (entity ids are reused) ----
	nearest := func(recs []smokeTickRec, g *smokeVoxelGen, lo, hi int) int {
		best, bestD := 0, 1<<62
		for _, r := range recs {
			if r.id != g.id && r.altID != g.id {
				continue
			}
			if r.tick < g.firstTick+lo || r.tick > g.lastTick+hi {
				continue
			}
			d := absInt(r.tick - g.firstTick)
			if d < bestD {
				best, bestD = r.tick, d
			}
		}
		if bestD == 1<<62 {
			return 0
		}
		return best
	}
	for _, g := range gens {
		g.detTick = nearest(dets, g, -64, 0)
		g.expTick = nearest(exps, g, 0, 64)
	}

	// ---- report ----
	sort.Slice(gens, func(i, j int) bool { return gens[i].firstTick < gens[j].firstTick })

	t.Logf("smoke projectile entities: %d generations | first class: %s | SmokeStart=%d SmokeExpired=%d | frames=%d",
		len(gens), firstClass, len(dets), len(exps), frameN)
	t.Logf("census honesty: %d smoke-entity frames seen only outside GrenadeProjectiles() sampling windows", sampleMiss)

	// Declared-prop verdict per target prop (union over generations).
	t.Logf("%-34s %-9s %-9s", "target prop", "declared", "absentFr")
	for _, name := range targetProps {
		decl, absent, gensWith := false, 0, 0
		for _, g := range gens {
			if g.declared[name] || g.declared[normalizeProp(name)] {
				decl = true
				gensWith++
			}
			absent += g.targetAbsent[name]
		}
		t.Logf("%-34s %-9v %-9d (in %d gens)", name, decl, absent, gensWith)
	}

	interesting := []string{}
	for name := range propUnion {
		if strings.Contains(name, "oxel") || strings.Contains(name, "moke") ||
			strings.Contains(name, "Smoke") || strings.Contains(name, "Volume") {
			interesting = append(interesting, name)
		}
	}
	sort.Strings(interesting)
	t.Logf("smoke-entity prop names (union, indexed suffixes collapsed, %d total): %v", len(propUnion), interesting)

	t.Logf("%-6s %-8s %-8s %-5s %-6s %-9s %-9s %-8s %-8s %-9s %-9s %-7s %-7s",
		"ent", "first", "last", "frames", "det", "expired", "sizeMin", "sizeMax", "nzFrms", "updBumps", "updVals", "elemMax", "elemNZ")
	populated, unpaired := 0, 0
	var totalBumps, totalNZFrames, maxElem, maxElemNZ, maxBuf int
	for _, g := range gens {
		if g.detTick == 0 || g.expTick == 0 {
			unpaired++
		}
		if (g.sizeSet && g.sizeMax > 0) || g.updBumps > 0 || g.elemNZMax > 0 || g.bufLenMax > 0 {
			populated++
		}
		totalBumps += g.updBumps
		totalNZFrames += g.sizeNZ
		if g.elemMax > maxElem {
			maxElem = g.elemMax
		}
		if g.elemNZMax > maxElemNZ {
			maxElemNZ = g.elemNZMax
		}
		if g.bufLenMax > maxBuf {
			maxBuf = g.bufLenMax
		}
		updVals := "-"
		if len(g.updValues) > 0 {
			updVals = fmt.Sprintf("%d", len(g.updValues))
		}
		sizeMin, sizeMax := "-", "-"
		if g.sizeSet {
			sizeMin, sizeMax = fmt.Sprintf("%d", g.sizeMin), fmt.Sprintf("%d", g.sizeMax)
		}
		t.Logf("%-6d %-8d %-8d %-5d %-6d %-9d %-9s %-8s %-8d %-9d %-9s %-7d %-7d",
			g.id, g.firstTick, g.lastTick, g.frames, g.detTick, g.expTick,
			sizeMin, sizeMax, g.sizeNZ, g.updBumps, updVals, g.elemMax, g.elemNZMax)
		t.Logf("       declared-voxel=%v typeSamples=%v sizeAbsent=%d sizeNil=%d updAbsent=%d updNil=%d censusOnly=%d",
			voxelDeclared(g), g.voxTypes, g.sizeAbsent, g.sizeNil, g.updAbsent, g.updNil, g.censusOnly)
		t.Logf("       client: detPos=%v/%v effectBegin=%v(%v) didSmoke=%v(%v) inferno=%v(%v) scorch=%v(%v)",
			g.detPosSeen, g.detPosNZ, g.effectBeginOK, g.effectBegin, g.didSmokeOK, g.didSmoke,
			g.explodeSeen, g.explodeInferno, g.scorchSeen, g.groundScorch)
	}
	t.Logf("totals: populated=%d/%d unpaired(det/exp)=%d updBumps=%d nzSizeFrames=%d maxElem=%d maxElemNZ=%d maxBufLen=%d",
		populated, len(gens), unpaired, totalBumps, totalNZFrames, maxElem, maxElemNZ, maxBuf)

	// ---- assertions: golden pin for the voxelsmoke decision ----
	if len(gens) == 0 {
		t.Fatal("no smoke-grenade projectile entities observed in the golden demo")
	}
	if len(dets) == 0 || len(exps) == 0 {
		t.Fatalf("lifecycle events missing: SmokeStart=%d SmokeExpired=%d", len(dets), len(exps))
	}

	// The verdict itself: EVERY smoke generation carries voxel sizes and an
	// update counter that LEAVE ZERO while the smoke lives. A generation that
	// stays at zero would mean present-but-default props (the PVS/schema-gap
	// case) and the flood-fill model would stand for it.
	if populated != len(gens) {
		t.Errorf("populated=%d/%d generations: voxel size/counter/buffer never left zero for some smokes (present-but-default?)",
			populated, len(gens))
	}
	// Every generation reads m_nVoxelFrameDataSize and m_nVoxelUpdate on
	// EVERY frame (GOTV: props must never be absent), and every size reaches
	// a non-zero value while alive.
	for _, g := range gens {
		if g.sizeAbsent > 0 || g.updAbsent > 0 || g.sizeNil > 0 || g.updNil > 0 {
			t.Errorf("entity %d: voxel props absent/nil frames (sizeAbsent=%d sizeNil=%d updAbsent=%d updNil=%d)",
				g.id, g.sizeAbsent, g.sizeNil, g.updAbsent, g.updNil)
		}
		if !g.sizeSet || g.sizeMax == 0 {
			t.Errorf("entity %d: m_nVoxelFrameDataSize never left zero (sizeSet=%v)", g.id, g.sizeSet)
		}
		if g.updBumps == 0 {
			t.Errorf("entity %d: m_nVoxelUpdate never moved while alive", g.id)
		}
		if g.elemMax == 0 || g.elemNZMax == 0 {
			t.Errorf("entity %d: m_VoxelFrameData elements never non-zero (elemMax=%d elemNZMax=%d)",
				g.id, g.elemMax, g.elemNZMax)
		}
	}
	// The buffer carries indexed elements on every generation (the sendtable
	// declares the full 3072-slot array; the populated byte count varies per
	// smoke and is reported, not pinned slot-by-slot).
	if maxElem != 3072 {
		t.Errorf("max m_VoxelFrameData element slots read = %d, want 3072 (the declared array)", maxElem)
	}
	// Client-only props are NOT on the server class this demo records:
	// m_bSmokeVolumeDataReceived / m_bExplodeFromInferno / m_bDidGroundScorch
	// are absent on every frame of every generation.
	for _, g := range gens {
		for _, name := range []string{"m_bSmokeVolumeDataReceived", "m_bExplodeFromInferno", "m_bDidGroundScorch"} {
			if g.targetAbsent[name] != g.frames {
				t.Errorf("entity %d: client-only prop %s present on some frames (%d/%d) — unexpected on the server class",
					g.id, name, g.frames-g.targetAbsent[name], g.frames)
			}
		}
	}
	// No smoke entity was ever seen outside GrenadeProjectiles() sampling:
	// no PVS-gap holes in this GOTV demo.
	if sampleMiss != 0 {
		t.Errorf("%d smoke-entity census sightings fell outside GrenadeProjectiles() sampling (PVS gap?)", sampleMiss)
	}

	// de_cache exact pins (first clean run, 2026-12-05): the demo's 127
	// smoke throws each spawn a networked projectile whose voxel size rises
	// from 0 to a per-smoke peak (~2.4k–2.9k slots) at detonation and stays
	// non-zero for the whole ~1412-tick life, with m_nVoxelUpdate bumping
	// ~192–202 times per smoke (25107 total) and up to 1127 non-zero buffer
	// elements in a single frame.
	if filepath.Base(path) == "de_cache.dem.zst" {
		if len(gens) != 127 || len(dets) != 127 {
			t.Errorf("generations=%d SmokeStart=%d, want 127/127", len(gens), len(dets))
		}
		if totalBumps != 25107 {
			t.Errorf("total m_nVoxelUpdate bumps=%d, want 25107", totalBumps)
		}
		if totalNZFrames != 176380 {
			t.Errorf("frames with size>0=%d, want 176380", totalNZFrames)
		}
		if maxElemNZ < 1100 || maxElemNZ > 1150 {
			t.Errorf("peak non-zero buffer elements in one frame=%d, want ~1127 (1100–1150)", maxElemNZ)
		}
	}
}

func voxelDeclared(g *smokeVoxelGen) bool {
	for _, n := range []string{"m_VoxelFrameData", "m_nVoxelFrameDataSize", "m_nVoxelUpdate"} {
		if g.declared[n] {
			return true
		}
	}
	return false
}
