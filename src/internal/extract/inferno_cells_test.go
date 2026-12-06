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
	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/common"
	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/events"
)

// Characterization: do CS2 demos transmit populated per-cell inferno state
// ( the firegrid behind a Molotov/Incendiary), and does the per-cell burning
// flag actually change over the fire's life? The firecells plan depends on
// demoinfocs' common.Inferno.Fires()/Fires().Active() reading real networked
// props — m_fireCount, m_bFireIsBurning.NNNN and m_firePositions.NNNN (or
// origin + m_fireX/Y/ZDelta.NNNN) — rather than default-zero properties.
//
// Pinned golden numbers (de_cache, demoinfocs-golang v6.0.0-rc.2, captured
// 2026-12-05):
//
//   - 88 inferno generations = the demo's 88 inferno_startburn events (94
//     fire-nade throws, so 6 throws start no fire — smoke-suppressed /
//     air-failed, CS2.md "Smoke ⇄ fire interactions");
//   - all 88 report m_fireCount with up to 16 cells (peak 16 burning), every
//     position resolved from the networked m_firePositions.NNNN (0 cells
//     needed the origin+delta fallback, 0 flag reads missing);
//   - 9239 per-cell m_bFireIsBurning flips and 112 within-life decreases:
//     cells ignite and die individually while the fire lives;
//   - 88 InfernoFireOut events, each strictly before that entity's
//     InfernoExpired, and each agreeing with our own observed active→0 tick;
//   - a cell sits exactly on its inferno_startburn position (min XY delta 0);
//   - m_nInfernoType IS networked on the entity; m_bWasCreatedInSmoke is NOT
//     among the props (a smoke-suppressed firebomb spawns no inferno at all).
//
// Reported but not asserted: the throw-vs-startburn gap (suppression is
// inferred, never tagged) and the burn-length histogram.
//
//   - inferno entities (CInferno) appear with m_fireCount > 0 and burning
//     cells carrying non-zero absolute positions — props arrive POPULATED;
//   - per-cell burning flags flip mid-inferno (cells stop burning before the
//     whole fire is gone), so extinguish is observable at cell granularity;
//   - events.InfernoFireOut dispatches when the active set first reaches
//     zero, BEFORE events.InfernoExpired (the entity's destruction ~20 s
//     later or at round end) — the flame-out vs entity-destroy split;
//   - an inferno cell's XY sits near its inferno_startburn position
//     (events.FireGrenadeStart, whose GrenadeEntityID is the inferno entity id).
//
// Reported but not asserted: m_nInfernoType / m_bWasCreatedInSmoke
// reachability — CS2.md records that a firebomb suppressed by smoke never
// produces an inferno at all (25/1065 dev-library bounces get no
// inferno_startburn), so the suppressed case is expected to be ABSENT from
// the entity stream, and the molly-vs-incendiary type is known to be
// un-networked on the burn row (the real type lives on the throw row).
//
// Skip-if-absent: needs the LFS-pulled golden de_cache demo; skips in -short
// (it parses the whole demo, like the other golden tests). No network.
func TestGoldenInfernoCellsNetworked(t *testing.T) {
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
	// An LFS pointer file is not a zstd demo.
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

	type firePos struct{ x, y, z float64 }
	// startRec is one inferno_startburn (events.FireGrenadeStart) game event;
	// its GrenadeEntityID is the INFERNO entity's id, not a projectile's.
	type startRec struct {
		tick int
		id   int
		x, y float64
	}
	// tickRec is a typed inferno lifecycle event keyed by entity id.
	type tickRec struct {
		tick int
		id   int
	}
	// infGen is one inferno ENTITY lifetime. Entity ids are reused across the
	// demo, so an id reappearing after a gap starts a new generation.
	type infGen struct {
		id          int
		firstTick   int
		lastTick    int
		frames      int
		cells       int // max m_fireCount ever observed
		peakBurning int
		flips       int // per-cell m_bFireIsBurning changes (props present both frames)
		decreases   int // frames where the active (burning) count dropped
		activeLast  int
		hadActive   bool
		prevFrame   bool // last frame had readable flags, for diffing
		prevFlags   []bool
		obsFireOut  int // tick our own active→0 transition was first seen (0 = never)
		countMiss   int // frames where m_fireCount was absent
		flagMiss    int // cell flags read as absent
		directPos   int // cells read from m_firePositions.NNNN
		deltaPos    int // cells read from origin + m_fireX/Y/ZDelta.NNNN
		nonZeroPos  int // cells with a non-zero absolute position
		burningPos  int // burning cells with a readable position
		sample      []firePos
		startTick   int
		startSet    bool
		startX      float64
		startY      float64
		minXY       float64 // min XY distance (cell ↔ inferno_startburn pos)
		cellsXY     map[[2]int32]firePos
		infernoType int // m_nInfernoType value (0 if never sent)
		typeSeen    bool
		fireOutEvt  int // paired InfernoFireOut tick (0 = none)
		expireEvt   int // paired InfernoExpired tick (0 = none)
	}

	var (
		gens       []*infGen
		alive      = map[int]*infGen{}
		starts     []startRec
		fireOuts   []tickRec
		expires    []tickRec
		startEvN   int
		throwN     int
		propNames  = map[string]bool{}
		censusScan int
		censusMiss int // inferno-class entities NOT in GameState().Infernos()
		firstClass string
	)

	p.RegisterEventHandler(func(events.FrameDone) {
		tick := p.GameState().IngameTick()
		gs := p.GameState()
		infs := gs.Infernos()

		// Close generations whose entity disappeared this frame.
		for id, g := range alive {
			if _, ok := infs[id]; !ok {
				g.lastTick = tick
				delete(alive, id)
			}
		}

		for id, inf := range infs {
			g := alive[id]
			if g == nil {
				g = &infGen{id: id, firstTick: tick, lastTick: tick, minXY: math.MaxFloat64,
					cellsXY: map[[2]int32]firePos{}}
				alive[id] = g
				gens = append(gens, g)
			}
			g.lastTick = tick
			g.frames++

			ent := inf.Entity
			if ent == nil {
				continue
			}
			if firstClass == "" && ent.ServerClass() != nil {
				firstClass = ent.ServerClass().Name()
			}
			for _, prop := range ent.Properties() {
				propNames[normalizeProp(prop.Name())] = true
			}

			// m_nInfernoType (reported: is the molly-vs-incendiary split
			// networked on the entity, or un-networked as it is on the row?)
			if tv, ok := ent.PropertyValue("m_nInfernoType"); ok {
				g.typeSeen = true
				if iv, ok := tv.Any.(int32); ok {
					g.infernoType = int(iv)
				}
			}

			// m_fireCount
			n := 0
			if cv, ok := ent.PropertyValue("m_fireCount"); ok {
				if iv, ok := cv.Any.(int32); ok {
					n = int(iv)
				}
			} else {
				g.countMiss++
			}
			if n > g.cells {
				g.cells = n
			}

			// per-cell flags + positions
			if n > len(g.prevFlags) {
				g.prevFlags = make([]bool, n)
			}
			active := 0
			flagsPresent := false
			for i := 0; i < n; i++ {
				bv, ok := ent.PropertyValue(fmt.Sprintf("m_bFireIsBurning.%04d", i))
				if !ok {
					g.flagMiss++
					continue
				}
				flagsPresent = true
				burning, _ := bv.Any.(bool)
				if g.prevFrame && i < n && burning != g.prevFlags[i] {
					g.flips++
				}
				g.prevFlags[i] = burning
				if burning {
					active++
				}

				// absolute position of this cell
				var (
					pos  firePos
					got  bool
					used string
				)
				if pv, ok := ent.PropertyValue(fmt.Sprintf("m_firePositions.%04d", i)); ok {
					if v := pv.R3VecOrNil(); v != nil {
						pos = firePos{v.X, v.Y, v.Z}
						got = true
						used = "m_firePositions"
					}
				}
				if !got {
					ox, oy, oz := ent.Position().X, ent.Position().Y, ent.Position().Z
					dv, dokx := ent.PropertyValue(fmt.Sprintf("m_fireXDelta.%04d", i))
					_, doky := ent.PropertyValue(fmt.Sprintf("m_fireYDelta.%04d", i))
					if dokx && doky {
						dx, _ := dv.Any.(int32)
						pv, _ := ent.PropertyValue(fmt.Sprintf("m_fireYDelta.%04d", i))
						dy, _ := pv.Any.(int32)
						qv, qok := ent.PropertyValue(fmt.Sprintf("m_fireZDelta.%04d", i))
						var dz int32
						if qok {
							dz, _ = qv.Any.(int32)
						}
						pos = firePos{ox + float64(dx), oy + float64(dy), oz + float64(dz)}
						got = true
						used = "origin+delta"
					}
				}
				if !got {
					continue
				}
				if used == "m_firePositions" {
					g.directPos++
				} else {
					g.deltaPos++
				}
				if pos.x != 0 || pos.y != 0 || pos.z != 0 {
					g.nonZeroPos++
				}
				if burning {
					g.burningPos++
					if len(g.sample) < 3 {
						g.sample = append(g.sample, pos)
					}
				}
				// Cell positions are fixed for an inferno's life, so dedupe by
				// whole-unit XY and cross-check against inferno_startburn
				// after the parse (the pairing runs post-parse).
				key := [2]int32{int32(math.Round(pos.x)), int32(math.Round(pos.y))}
				if _, ok := g.cellsXY[key]; !ok {
					g.cellsXY[key] = pos
				}
			}
			if flagsPresent {
				if g.prevFrame && active < g.activeLast {
					g.decreases++
				}
				if active > 0 {
					g.hadActive = true
					if active > g.peakBurning {
						g.peakBurning = active
					}
				}
				if g.hadActive && active == 0 && g.obsFireOut == 0 {
					g.obsFireOut = tick
				}
				g.activeLast = active
				g.prevFrame = true
			} else {
				// Props absent this frame (PVS gap): don't diff across it.
				g.prevFrame = false
			}
		}

		// Periodic census: any CInferno-class entity outside GameState().Infernos()?
		censusScan++
		if censusScan%256 == 0 {
			for _, ent := range gs.Entities() {
				if ent == nil || ent.ServerClass() == nil {
					continue
				}
				name := ent.ServerClass().Name()
				if strings.Contains(name, "Inferno") {
					if _, ok := infs[ent.ID()]; !ok {
						censusMiss++
					}
				}
			}
		}
	})

	p.RegisterEventHandler(func(e events.FireGrenadeStart) {
		startEvN++
		starts = append(starts, startRec{tick: p.GameState().IngameTick(), id: e.GrenadeEntityID, x: e.Position.X, y: e.Position.Y})
	})
	p.RegisterEventHandler(func(e events.InfernoFireOut) {
		if e.Inferno == nil || e.Inferno.Entity == nil {
			return
		}
		fireOuts = append(fireOuts, tickRec{tick: p.GameState().IngameTick(), id: e.Inferno.Entity.ID()})
	})
	p.RegisterEventHandler(func(e events.InfernoExpired) {
		if e.Inferno == nil || e.Inferno.Entity == nil {
			return
		}
		expires = append(expires, tickRec{tick: p.GameState().IngameTick(), id: e.Inferno.Entity.ID()})
	})
	p.RegisterEventHandler(func(e events.GrenadeProjectileThrow) {
		if e.Projectile == nil || e.Projectile.WeaponInstance == nil {
			return
		}
		if e.Projectile.WeaponInstance.Type == common.EqMolotov || e.Projectile.WeaponInstance.Type == common.EqIncendiary {
			throwN++
		}
	})

	if err := p.ParseToEnd(context.Background()); err != nil {
		t.Fatalf("parse golden de_cache: %v", err)
	}
	for _, g := range alive {
		g.lastTick = p.GameState().IngameTick()
	}

	// ---- pairing: lifecycle events → generations (entity ids are reused) ----
	nearest := func(recs []tickRec, g *infGen, lo, hi int) int {
		best, bestD := 0, math.MaxInt
		for _, r := range recs {
			if r.id != g.id || r.tick < g.firstTick+lo || r.tick > g.lastTick+hi {
				continue
			}
			if d := absInt(r.tick - g.lastTick); d < bestD {
				best, bestD = r.tick, d
			}
		}
		return best
	}
	pairedStarts := 0
	for _, g := range gens {
		best, bestD := -1, math.MaxInt
		for i, s := range starts {
			if s.id != g.id {
				continue
			}
			if s.tick < g.firstTick-32 || s.tick > g.firstTick+32 {
				continue
			}
			if d := absInt(s.tick - g.firstTick); d < bestD {
				best, bestD = i, d
			}
		}
		if best >= 0 {
			g.startSet = true
			g.startTick = starts[best].tick
			g.startX, g.startY = starts[best].x, starts[best].y
			for _, c := range g.cellsXY {
				if d := math.Hypot(c.x-g.startX, c.y-g.startY); d < g.minXY {
					g.minXY = d
				}
			}
			pairedStarts++
		}
		g.fireOutEvt = nearest(fireOuts, g, 0, 0)
		g.expireEvt = nearest(expires, g, 0, 64)
	}

	// ---- report ----
	sort.Slice(gens, func(i, j int) bool { return gens[i].firstTick < gens[j].firstTick })

	t.Logf("inferno entities: %d generations | first server class: %s | fire nade throws: %d | inferno_startburn events: %d",
		len(gens), firstClass, throwN, startEvN)
	t.Logf("typed events: InfernoFireOut=%d InfernoExpired=%d | census: %d inferno-class entities outside GameState().Infernos()",
		len(fireOuts), len(expires), censusMiss)

	interesting := []string{}
	for name := range propNames {
		if strings.Contains(name, "smoke") || strings.Contains(name, "Type") ||
			strings.Contains(name, "fire") || strings.Contains(name, "Fire") ||
			strings.Contains(name, "burn") || strings.Contains(name, "owner") {
			interesting = append(interesting, name)
		}
	}
	sort.Strings(interesting)
	t.Logf("inferno prop names (union, indexed suffixes collapsed, %d total): %v", len(propNames), interesting)

	_, smokeProp := propNames["m_bWasCreatedInSmoke"]
	_, typeProp := propNames["m_nInfernoType"]
	typeVals := map[int]int{}
	for _, g := range gens {
		if g.typeSeen {
			typeVals[g.infernoType]++
		}
	}
	t.Logf("reachability: m_bWasCreatedInSmoke networked=%v | m_nInfernoType networked=%v values=%v",
		smokeProp, typeProp, typeVals)
	t.Logf("suppression context: %d fire-nade projectiles thrown vs %d inferno_startburn events (%d throws started no fire)",
		throwN, startEvN, throwN-startEvN)

	t.Logf("%-6s %-8s %-8s %-6s %-6s %-6s %-7s %-9s %-9s %-8s %-9s %-9s %-8s",
		"ent", "first", "last", "cells", "peak", "flips", "dec", "fireOut#", "expire#", "minXY", "directPos", "deltaPos", "missFlg")
	totalFlips, totalDecreases, populated, obsVsEvtMismatches := 0, 0, 0, 0
	var globalMinXY, shortLife, cellsMax, peakMax, deltaPosTotal, flagMissTotal int
	globalMinXY = math.MaxInt
	burnLens, deathLag := map[int]int{}, map[int]int{}
	for _, g := range gens {
		totalFlips += g.flips
		totalDecreases += g.decreases
		if g.cells > 0 && g.nonZeroPos > 0 {
			populated++
		}
		if g.cells > cellsMax {
			cellsMax = g.cells
		}
		if g.peakBurning > peakMax {
			peakMax = g.peakBurning
		}
		deltaPosTotal += g.deltaPos
		flagMissTotal += g.flagMiss
		if g.startSet && g.minXY < math.MaxFloat64 && int(g.minXY) < globalMinXY {
			globalMinXY = int(g.minXY)
		}
		if g.obsFireOut != 0 && g.fireOutEvt != 0 && absInt(g.obsFireOut-g.fireOutEvt) > 1 {
			obsVsEvtMismatches++
		}
		if g.fireOutEvt != 0 && g.expireEvt != 0 && g.fireOutEvt < g.expireEvt {
			shortLife++
		}
		if g.startSet && g.fireOutEvt != 0 {
			burnLens[g.fireOutEvt-g.startTick]++
		}
		if g.fireOutEvt != 0 && g.expireEvt != 0 {
			deathLag[g.expireEvt-g.fireOutEvt]++
		}
		minXY := "n/a"
		if g.minXY < math.MaxFloat64 {
			minXY = fmt.Sprintf("%.1f", g.minXY)
		}
		t.Logf("%-6d %-8d %-8d %-6d %-6d %-6d %-7d %-9d %-9d %-8s %-9d %-9d %-8d",
			g.id, g.firstTick, g.lastTick, g.cells, g.peakBurning, g.flips, g.decreases,
			g.fireOutEvt, g.expireEvt, minXY, g.directPos, g.deltaPos, g.flagMiss)
		if len(g.sample) > 0 {
			t.Logf("       samples: %v | startburn@%d (%.1f, %.1f) | countMiss=%d",
				g.sample, g.startTick, g.startX, g.startY, g.countMiss)
		}
	}

	t.Logf("totals: populated=%d/%d maxCells=%d peakBurning=%d flips=%d decreases=%d pairedStarts=%d fireOutBeforeExpire=%d obsVsEvtMismatch=%d globalMinXY=%d",
		populated, len(gens), cellsMax, peakMax, totalFlips, totalDecreases, pairedStarts, shortLife, obsVsEvtMismatches, globalMinXY)
	t.Logf("burn length startburn→FireOut (distinct:count): %v", burnLens)
	t.Logf("death lag FireOut→InfernoExpired (distinct:count): %v", deathLag)

	// ---- assertions: golden pin for the firecells plan ----
	if len(gens) == 0 {
		t.Fatal("no inferno entities observed in the golden demo")
	}
	// The golden demo holds exactly 88 inferno_startburn events (CS2.md's
	// de_cache 42+46=88) and 94 fire-nade throws; every one spawns a networked
	// inferno entity with populated cells.
	if len(gens) != 88 || startEvN != 88 {
		t.Errorf("inferno generations=%d startburn events=%d, want 88/88", len(gens), startEvN)
	}
	if populated != len(gens) {
		t.Errorf("only %d/%d generations reported m_fireCount > 0 with non-zero cell positions (props are default-zero)",
			populated, len(gens))
	}
	if deltaPosTotal != 0 {
		t.Errorf("%d cells resolved via origin+delta rather than the networked m_firePositions", deltaPosTotal)
	}
	if flagMissTotal != 0 {
		t.Errorf("%d per-cell burning-flag reads came back absent (GOTV demo: props should never be missing)", flagMissTotal)
	}
	if cellsMax != 16 || peakMax != 16 {
		t.Errorf("maxCells=%d peakBurning=%d, want 16/16 (the fire grid this demo networks)", cellsMax, peakMax)
	}
	// Cells ignite and die individually: every generation's flags change.
	if totalFlips == 0 || totalDecreases == 0 {
		t.Errorf("per-cell flags never changed: flips=%d decreases=%d across %d generations",
			totalFlips, totalDecreases, len(gens))
	}
	// Every fire flames out (active set hits zero) before its entity dies, and
	// the event matches our own observed active→0 transition.
	if len(fireOuts) != len(gens) || shortLife != len(gens) {
		t.Errorf("InfernoFireOut=%d fireOut-before-expire=%d over %d generations",
			len(fireOuts), shortLife, len(gens))
	}
	if len(expires) != len(gens) {
		t.Errorf("InfernoExpired=%d over %d generations", len(expires), len(gens))
	}
	if obsVsEvtMismatches > 0 {
		t.Errorf("%d generations where the observed active→0 tick disagrees with events.InfernoFireOut by >1 tick", obsVsEvtMismatches)
	}
	if censusMiss != 0 {
		t.Errorf("%d inferno-class entities were missing from GameState().Infernos()", censusMiss)
	}
	// Cross-check: a cell sits at the inferno_startburn position exactly (0
	// units in this demo); allow a couple of units of slack for the pairing.
	if globalMinXY == math.MaxInt {
		t.Error("no inferno cell could be cross-checked against its inferno_startburn position")
	} else if globalMinXY > 4 {
		t.Errorf("closest inferno cell sits %d units from its inferno_startburn position (want <= 4)", globalMinXY)
	}
	if pairedStarts != len(gens) {
		t.Errorf("%d/%d generations paired an inferno_startburn event by entity id + tick",
			pairedStarts, len(gens))
	}
}

// normalizeProp collapses an indexed prop suffix (".0007") so the property
// census stays compact.
func normalizeProp(name string) string {
	if i := strings.LastIndex(name, "."); i > 0 && len(name)-i-1 == 4 {
		allDigits := true
		for _, c := range name[i+1:] {
			if c < '0' || c > '9' {
				allDigits = false
				break
			}
		}
		if allDigits {
			return name[:i] + ".NNNN"
		}
	}
	return name
}
