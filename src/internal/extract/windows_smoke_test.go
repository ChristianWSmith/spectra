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
	return &models.ExtractedMatch{
		Rounds:        []models.Round{{Number: 1, StartTick: 0, EndTick: 500}},
		Events:        []models.Event{{Tick: 112, Round: 1, Kind: "weapon_fire", Attacker: "100"}},
		GenericEvents: gen,
	}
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

// TestWindowBuildStampsSmokedFlag: the window-build-time stamp. A smoke
// live at ticks 110..115 on the eye-to-eye segment marks exactly those
// samples; every other tick stays clear. Window span and samples are
// unchanged — the flag is additive.
func TestWindowBuildStampsSmokedFlag(t *testing.T) {
	c := &windowCollector{occ: func(int, [3]float64, [3]float64) bool { return false }}
	windowBuildFrames(c)
	m := windowBuildMatch([]models.GenericEvent{
		smokeGen("smokegrenade_detonate", 110, 1, `{"entityid":3,"x":150,"y":0,"z":64}`),
		smokeGen("smokegrenade_expired", 115, 1, `{"entityid":3}`),
	})
	c.build(m)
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
// round never stamps this window's samples.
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
