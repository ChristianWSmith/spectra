package main

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/ChristianWSmith/spectra/internal/analytics"
	"github.com/ChristianWSmith/spectra/internal/encounter"
	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// counterStrafeShot stores one AK-47 shot by player 100 at tick 10 under a
// stored AK-47 max run speed of speed, with the shooter moving at 50 units/s
// for the whole encounter window. The shot is a counter-strafe when 50 is below
// the threshold (speed × 0.34), so the flag follows the weapon's speed.
func counterStrafeShot(t *testing.T, st *store.Store, speed float64) int64 {
	t.Helper()
	if _, err := st.ApplyExtraction(store.ExtractionWrite{WeaponsSet: true, Weapons: []store.WeaponFact{{Key: "weapon_ak47", MaxRunSpeed: speed, MoveInaccuracy: 0.1}}}); err != nil {
		t.Fatalf("apply weapon facts: %v", err)
	}
	em := &models.ExtractedMatch{
		Match: models.Match{
			Path: "/d/weapon-speed.dem", SHA256: "sha-weapon-speed", Size: 1,
			Map: "de_test", TickRate: 64, DurationTicks: 1000, Frames: 100,
			PlaybackTimeS: 15.625, RealRounds: 1, ExtractedAt: time.Now(), ParseMS: 1,
		},
		Players: []models.Player{
			{SteamID: "100", Name: "a", Side: "ct", FinalStatePresent: true},
			{SteamID: "200", Name: "b", Side: "t", FinalStatePresent: true},
		},
		Rounds: []models.Round{{Number: 1, Winner: "ct", StartTick: 0, EndTick: 1000}},
		RoundSides: []models.RoundPlayerSide{
			{Round: 1, SteamID: "100", Side: "ct"},
			{Round: 1, SteamID: "200", Side: "t"},
		},
		Events: []models.Event{{Seq: 1, Tick: 10, Round: 1, Kind: "weapon_fire", Attacker: "100", Weapon: "AK-47"}},
	}
	id, err := st.CreateMatchRow(em.Match.Path, em.Match.SHA256, 1)
	if err != nil {
		t.Fatalf("CreateMatchRow: %v", err)
	}
	if err := st.SaveExtracted(id, em); err != nil {
		t.Fatalf("SaveExtracted: %v", err)
	}
	var samples []models.WindowSample
	for tick := 1; tick <= 60; tick++ {
		v := 50.0
		samples = append(samples, models.WindowSample{Tick: tick, P1Speed: &v,
			P1Eye: [3]float64{1, 2, 64}, P1World: [3]float64{1, 2, 0}, P2Eye: [3]float64{3, 4, 64}, P2World: [3]float64{3, 4, 0}})
	}
	fp, err := analytics.EncounterBuildFingerprintFor(encounter.DefaultRuleCanonical())
	if err != nil {
		t.Fatalf("EncounterBuildFingerprint: %v", err)
	}
	if err := saveEncounterWindowsForTest(st, id, []models.EncounterWindow{{Round: 1, P1: "100", P2: "200", StartTick: 1, EndTick: 60, Samples: samples}}, fp); err != nil {
		t.Fatalf("SaveEncounterWindows: %v", err)
	}
	if err := st.SetMatchStatus(id, models.StatusReady, ""); err != nil {
		t.Fatalf("ready: %v", err)
	}
	return id
}

// analysedCounterStrafe reads the stored counter_strafed flag of the match's one shot.
func analysedCounterStrafe(t *testing.T, st *store.Store, id int64) any {
	t.Helper()
	res, err := st.RunReadOnly(`SELECT counter_strafed FROM aim_shots WHERE match_id = ?`, []any{id}, -1, 0)
	if err != nil {
		t.Fatalf("read aim_shots: %v", err)
	}
	if len(res.Rows) != 1 {
		t.Fatalf("aim_shots rows = %d, want 1", len(res.Rows))
	}
	return res.Rows[0][0]
}

// TestWeaponSpeedChangeReachesCounterStrafeShots: the counter-strafe flag AimFacts stores
// follows the stored weapon speed. A speed change moves the AimFacts fingerprint (publish), so
// the analysed match reads behind and a recompute rewrites the flag; the encounter build is not
// touched (only the aim derivations go stale).
func TestWeaponSpeedChangeReachesCounterStrafeShots(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "weaponspeedchange.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	id := counterStrafeShot(t, st, 215) // threshold 73.1: 50 is a counter-strafe
	if err := analytics.PublishLiveFingerprints(st); err != nil {
		t.Fatalf("PublishLiveFingerprints: %v", err)
	}
	// The import stamps the encounter build (its stamp is current here, so the
	// match reads current only when that stamp is written too).
	stampEncounterBuildLive(t, st, id)
	computeNow := func() {
		t.Helper()
		in, err := st.GetAnalysisInput()
		if err != nil {
			t.Fatalf("GetAnalysisInput: %v", err)
		}
		if err := analytics.ComputeContextDeferCareer(context.Background(), st, id, analytics.ConfigFrom(in.Config, in.Buy, 0), nil); err != nil {
			t.Fatalf("ComputeContextDeferCareer: %v", err)
		}
	}
	computeNow()
	if !stampsCurrent(t, st, id) {
		t.Fatal("match behind after the first compute, want current")
	}
	if got := analysedCounterStrafe(t, st, id); got != int64(1) {
		t.Fatalf("counter_strafed at speed 215 = %v, want 1", got)
	}

	// Speed 100: the threshold drops to 34, so 50 is no longer a counter-strafe.
	if _, err := st.ApplyExtraction(store.ExtractionWrite{WeaponsSet: true, Weapons: []store.WeaponFact{{Key: "weapon_ak47", MaxRunSpeed: 100, MoveInaccuracy: 0.1}}}); err != nil {
		t.Fatalf("apply weapon facts (100): %v", err)
	}
	if err := analytics.PublishLiveFingerprints(st); err != nil {
		t.Fatalf("PublishLiveFingerprints(100): %v", err)
	}
	if stampsCurrent(t, st, id) {
		t.Fatal("match still current after a weapon speed change, want behind (AimFacts stale)")
	}
	stale, err := st.EncounterBuildStale(id)
	if err != nil {
		t.Fatalf("EncounterBuildStale: %v", err)
	}
	if stale {
		t.Fatal("a weapon speed change made the encounter build stale, want only the aim derivations behind")
	}
	computeNow()
	if !stampsCurrent(t, st, id) {
		t.Fatal("match behind after the recompute, want current")
	}
	if got := analysedCounterStrafe(t, st, id); got != int64(0) {
		t.Fatalf("counter_strafed at speed 100 = %v, want 0 (the recompute must rewrite the flag)", got)
	}
}
