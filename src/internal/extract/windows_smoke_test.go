package extract

import (
	"testing"

	"github.com/ChristianWSmith/spectra/internal/encounter"
	"github.com/ChristianWSmith/spectra/internal/models"
)

// windowBuildFrames frames two players (ids 100 / 200, opposite sides) at
// (0,0,0) and (300,0,0) over ticks 100..120 — one shot at 112 seeds a window
// covering the whole span.
func windowBuildFrames(c *windowCollector) {
	for tk := 100; tk <= 120; tk++ {
		c.add(int32(tk), []PositionPlayer{
			{SteamID: 100, Side: "ct"},
			{SteamID: 200, X: 300, Side: "t"},
		})
	}
}

func windowBuildMatch(gen []models.GenericEvent) *models.ExtractedMatch {
	return windowBuildMatchShots(gen, 112)
}

// windowBuildMatchShots is windowBuildMatch with explicit shot ticks —
// the split characterization seeds a second shot after the smoke clears.
func windowBuildMatchShots(gen []models.GenericEvent, shotTicks ...int) *models.ExtractedMatch {
	m := &models.ExtractedMatch{
		Rounds:        []models.Round{{Number: 1, StartTick: 0, EndTick: 500}},
		GenericEvents: gen,
	}
	for _, tk := range shotTicks {
		m.Events = append(m.Events, models.Event{Tick: tk, Round: 1, Kind: "weapon_fire", Attacker: "100"})
	}
	return m
}

// smokedByTick maps each sample tick of the single window to its stored flag.
func smokedByTick(t *testing.T, m *models.ExtractedMatch) map[int]bool {
	t.Helper()
	if len(m.Windows) != 1 || len(m.Windows[0].Samples) == 0 {
		t.Fatalf("windows = %d, want 1 with samples", len(m.Windows))
	}
	out := make(map[int]bool)
	for _, s := range m.Windows[0].Samples {
		if prev, dup := out[s.Tick]; dup && prev != s.Smoked {
			t.Fatalf("duplicate sample tick %d with conflicting flags", s.Tick)
		}
		out[s.Tick] = s.Smoked
	}
	return out
}

// windowSpan is a window's (start, end, samples) triple, for the gate pins
// that assert exact spans.
func windowSpan(w models.EncounterWindow) (int, int, int) {
	return w.StartTick, w.EndTick, len(w.Samples)
}

// eyeOnlyCloud is a fake SmokeCloud that hits the PURE eye-to-eye segment
// (the enemy's eye sits at x=300; detection's eight hull targets are at
// x=284/316) and nothing else. It pins that the gate and the stored flag
// read ONE cloud interface: detection's target segments pass (the window
// qualifies and extends) while the eye-to-eye flag stamps smoked during the
// live span.
type eyeOnlyCloud struct{ first int }

func (c eyeOnlyCloud) FirstTick() int { return c.first }
func (c eyeOnlyCloud) SegHits(tick int, a, b [3]float64) bool {
	return b[0] == 300
}

// carveCloud is a fake SmokeCloud filled at every tick except [lo, hi],
// which an HE blast carved open — the gate's carve semantics without a
// full reconstruction: carved-clear reads clear.
type carveCloud struct{ first, lo, hi int }

func (c carveCloud) FirstTick() int { return c.first }
func (c carveCloud) SegHits(tick int, a, b [3]float64) bool {
	return tick < c.lo || tick > c.hi
}

// TestWindowBuildGateBlocksSmokedSighting: THE detection gate (owner
// 2026-12-06: "the only thing smokes do is impact visibility DURING that
// detection"). A smoke live at the seed tick swallows the sighting — the
// shot seeds nothing and NO window exists. The same frames with gate=false
// (the pre-gate characterization baseline) produce the full window: only
// smoke's participation in visibility differs.
func TestWindowBuildGateBlocksSmokedSighting(t *testing.T) {
	m := windowBuildMatch([]models.GenericEvent{
		smokeGen("smokegrenade_detonate", 110, 1, `{"entityid":3,"x":150,"y":0,"z":64}`),
		smokeGen("smokegrenade_expired", 115, 1, `{"entityid":3}`),
	})

	c := &windowCollector{occ: func(int, [3]float64, [3]float64) bool { return false }}
	windowBuildFrames(c)
	gated, st := c.detect(m, true)
	if len(gated) != 0 {
		t.Fatalf("gated windows = %d, want 0 (smoked sighting seeds nothing)", len(gated))
	}
	if st.NoLineOfSight != 1 || st.Seeds != 0 {
		t.Errorf("gated stats = %+v, want NoLineOfSight=1 Seeds=0", st)
	}

	base := &windowCollector{occ: func(int, [3]float64, [3]float64) bool { return false }}
	windowBuildFrames(base)
	pre, _ := base.detect(m, false)
	if len(pre) != 1 {
		t.Fatalf("pre-gate windows = %d, want 1 (the characterization baseline)", len(pre))
	}
	if s, e, n := windowSpan(pre[0]); s != 100 || e != 120 || n != 21 {
		t.Errorf("pre-gate span = [%d..%d] %d samples, want [100..120] 21", s, e, n)
	}
}

// TestWindowBuildStampsSmokedFlag: the window-build-time stamp through the
// RECONSTRUCTED cloud (the married model — the flag and the replay's cells
// read one timeline). A smoke live at ticks 110..115 marks exactly those
// eye-to-eye samples; every other tick stays clear, and the window span is
// unchanged — the flag is additive data for replay/exports (metrics never
// read it).
func TestWindowBuildStampsSmokedFlag(t *testing.T) {
	c := &windowCollector{occ: func(int, [3]float64, [3]float64) bool { return false }}
	windowBuildFrames(c)
	m := windowBuildMatch(nil)
	vols := []encounter.SmokeVolume{{
		Round: 1, Start: 110, End: 115, X: 150, Entity: 3,
		Cells: eyeOnlyCloud{first: 100},
	}}
	m.Windows, _ = c.detectWith(m, true, vols)
	got := smokedByTick(t, m)
	if len(got) != 21 {
		t.Fatalf("samples = %d, want 21 (ticks 100..120)", len(got))
	}
	for tk := 100; tk <= 120; tk++ {
		want := tk >= 110 && tk <= 115
		if got[tk] != want {
			t.Errorf("tick %d smoked = %v, want %v", tk, got[tk], want)
		}
	}
}

// TestSmokeGateCarvedClearQualifies: carved-clear = clear (the ratified HE
// carve in the gate). The cloud fills ticks 110..115 except 112..113,
// which the blast opened: the shot at 112 sees through the hole and the
// window exists ONLY during the carved interval — every enclosing tick is
// swallowed exactly like a wall.
func TestSmokeGateCarvedClearQualifies(t *testing.T) {
	c := &windowCollector{occ: func(int, [3]float64, [3]float64) bool { return false }}
	windowBuildFrames(c)
	m := windowBuildMatch(nil)
	vols := []encounter.SmokeVolume{{
		Round: 1, Start: 110, End: 115, X: 150, Entity: 3,
		Cells: carveCloud{first: 100, lo: 112, hi: 113},
	}}
	gated, st := c.detectWith(m, true, vols)
	if len(gated) != 1 {
		t.Fatalf("gated windows = %d, want 1 (the carve hole qualifies)", len(gated))
	}
	if s, e, n := windowSpan(gated[0]); s != 112 || e != 113 || n != 2 {
		t.Errorf("carved span = [%d..%d] %d samples, want [112..113] 2", s, e, n)
	}
	for _, sm := range gated[0].Samples {
		if sm.Smoked {
			t.Errorf("tick %d flagged smoked inside the carved-clear window", sm.Tick)
		}
	}
	if st.Seeds != 1 {
		t.Errorf("seeds = %d, want 1", st.Seeds)
	}

	base := &windowCollector{occ: func(int, [3]float64, [3]float64) bool { return false }}
	windowBuildFrames(base)
	pre, _ := base.detectWith(m, false, vols)
	if s, e, n := windowSpan(pre[0]); s != 100 || e != 120 || n != 21 {
		t.Errorf("pre-gate span = [%d..%d] %d samples, want [100..120] 21", s, e, n)
	}
}

// TestWindowBuildGateTruncatesAndSplits: smoke blocks a segment exactly
// like a wall, so window truncation and re-seeding fall out of the
// UNCHANGED shot-seeded design — no special window logic. A smoke live
// 110..115 splits the pair's visibility: shot 105's window stops at 109,
// shot 116 (after the smoke expires) seeds a fresh window at 116. The
// pre-gate baseline merges everything into one full-span window (the later
// shot lands inside it and is skipped as covered).
func TestWindowBuildGateTruncatesAndSplits(t *testing.T) {
	m := windowBuildMatchShots([]models.GenericEvent{
		smokeGen("smokegrenade_detonate", 110, 1, `{"entityid":3,"x":150,"y":0,"z":64}`),
		smokeGen("smokegrenade_expired", 115, 1, `{"entityid":3}`),
	}, 105, 116)

	c := &windowCollector{occ: func(int, [3]float64, [3]float64) bool { return false }}
	windowBuildFrames(c)
	gated, st := c.detect(m, true)
	if len(gated) != 2 {
		t.Fatalf("gated windows = %d, want 2 (split by the smoke)", len(gated))
	}
	if s, e, n := windowSpan(gated[0]); s != 100 || e != 109 || n != 10 {
		t.Errorf("first span = [%d..%d] %d samples, want [100..109] 10", s, e, n)
	}
	if s, e, n := windowSpan(gated[1]); s != 116 || e != 120 || n != 5 {
		t.Errorf("second span = [%d..%d] %d samples, want [116..120] 5", s, e, n)
	}
	if st.Seeds != 2 {
		t.Errorf("gated seeds = %d, want 2", st.Seeds)
	}

	base := &windowCollector{occ: func(int, [3]float64, [3]float64) bool { return false }}
	windowBuildFrames(base)
	pre, stPre := base.detect(m, false)
	if len(pre) != 1 {
		t.Fatalf("pre-gate windows = %d, want 1", len(pre))
	}
	if s, e, n := windowSpan(pre[0]); s != 100 || e != 120 || n != 21 {
		t.Errorf("pre-gate span = [%d..%d] %d samples, want [100..120] 21", s, e, n)
	}
	if stPre.Seeds != 1 || stPre.SkippedCovered != 1 {
		t.Errorf("pre-gate stats = %+v, want Seeds=1 SkippedCovered=1", stPre)
	}
}

// TestWindowBuildBlindEventsNeverStamp: the ruling again at the window
// level — flash/blind rows (a flashbang detonating ON the sightline) leave
// every sample unsmoked when no live smoke covers it.
func TestWindowBuildBlindEventsNeverStamp(t *testing.T) {
	c := &windowCollector{occ: func(int, [3]float64, [3]float64) bool { return false }}
	windowBuildFrames(c)
	m := windowBuildMatch([]models.GenericEvent{
		smokeGen("player_blind", 111, 1, `{"userid":4,"blind_duration":3.0}`),
		smokeGen("flashbang_explode", 112, 1, `{"entityid":8,"x":150,"y":0,"z":64}`),
	})
	c.build(m)
	for tk, v := range smokedByTick(t, m) {
		if v {
			t.Errorf("tick %d marked smoked from blind/flash rows alone", tk)
		}
	}
}

// TestWindowBuildRoundScopesSmoke: the same position and span in ANOTHER
// round never stamps this window's samples — and never gates it (the
// occluder resolves the tick's round, so a round-2 cloud cannot swallow a
// round-1 sighting).
func TestWindowBuildRoundScopesSmoke(t *testing.T) {
	c := &windowCollector{occ: func(int, [3]float64, [3]float64) bool { return false }}
	windowBuildFrames(c)
	m := windowBuildMatch([]models.GenericEvent{
		smokeGen("smokegrenade_detonate", 110, 2, `{"entityid":3,"x":150,"y":0,"z":64}`),
		smokeGen("smokegrenade_expired", 115, 2, `{"entityid":3}`),
	})
	c.build(m)
	for tk, v := range smokedByTick(t, m) {
		if v {
			t.Errorf("tick %d marked smoked by a round-2 smoke", tk)
		}
	}
}

// TestSmokeVolumeRoundTripGuard: a window sample's flag survives the shape
// the store reads (models.WindowSample.Smoked is what SaveEncounterWindows
// persists) — pinned here so a future rebuild that drops the field fails at
// the extractor, where it is set.
func TestSmokeVolumeRoundTripGuard(t *testing.T) {
	vols := []encounter.SmokeVolume{{Round: 1, Start: 110, End: 115, X: 150, Z: 64}}
	a := [3]float64{0, 0, 64}
	b := [3]float64{300, 0, 64}
	if !encounter.SmokedAt(1, 112, a, b, vols) || encounter.SmokedAt(1, 116, a, b, vols) {
		t.Fatal("SmokedAt in/outside the live span misreported")
	}
}
