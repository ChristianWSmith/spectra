package main

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/ChristianWSmith/spectra/internal/mappack"
	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// TestExtractionDeliversPricesWithoutImport pins the owner's flow end to
// end (v3 wiring, owner ruling 2026-12-07): a REAL extraction decodes the
// install's equipment prices and the run's batch apply writes them into the
// equipment_prices table (applyExtraction, the same write a promoted run makes
// after promote), and GetAnalysisConfig reports pricesAvailable with live loadout
// values, with NO import anywhere in the loop. It then pins the
// price-change invalidation under the extraction path: the first price set
// moves the published fingerprints, an identical re-delivery is a no-op
// (publish-on-diff), a CHANGED set moves them again → the analyzed match
// goes behind → a recompute brings it current. Skipped without a CS2 install (the same real-install
// pattern as mappack's TestEquipmentPricesRealInstall).
func TestExtractionDeliversPricesWithoutImport(t *testing.T) {
	cs2 := mappack.FindCS2("")
	if cs2 == "" {
		t.Skip("no local CS2 install found")
	}
	// A file-backed store: the read session (the behind facet, the
	// fingerprint read-back) is a mode=ro connection and cannot read a
	// :memory: database.
	st, err := store.Open(filepath.Join(t.TempDir(), "extractionprices.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	as := newTestAnalytics(t, st)

	// The run's database write, the way a promoted extraction makes it.
	deliver := func(w mappack.WeaponData) error {
		_, err := applyExtraction(st, &extractBatch{weapons: &w})
		return err
	}

	// Never extracted → the existing unavailable state (no values, no
	// pricesAvailable) — the read-side pins keep this shape.
	before, err := as.GetAnalysisConfig()
	if err != nil {
		t.Fatalf("GetAnalysisConfig (before): %v", err)
	}
	if before.PricesAvailable || before.Values != nil {
		t.Fatalf("pricesAvailable=%v values=%+v before extraction, want unavailable", before.PricesAvailable, before.Values)
	}
	beforeFps, err := fingerprintRows(st)
	if err != nil {
		t.Fatalf("fingerprintRows (before): %v", err)
	}

	// Extract → the table fills. This is the whole fix in one line: no
	// import, no backfill, no price file.
	res, err := mappack.ExtractWeaponData(cs2)
	if err != nil {
		t.Fatalf("ExtractWeaponData: %v", err)
	}
	if err := deliver(res); err != nil {
		t.Fatalf("deliver: %v", err)
	}
	after, err := as.GetAnalysisConfig()
	if err != nil {
		t.Fatalf("GetAnalysisConfig (after): %v", err)
	}
	if !after.PricesAvailable || after.Values == nil {
		t.Fatalf("pricesAvailable=%v values=%+v after extraction, want live values (no import needed)", after.PricesAvailable, after.Values)
	}
	afterFps, err := fingerprintRows(st)
	if err != nil {
		t.Fatalf("fingerprintRows (after): %v", err)
	}
	if afterFps == beforeFps {
		t.Fatal("the published fingerprints did not move with the first price set (the rule-input change)")
	}
	catalog, err := as.GetEquipmentCatalog()
	if err != nil || len(catalog) == 0 {
		t.Fatalf("GetEquipmentCatalog = %d items, %v; want the extracted catalog", len(catalog), err)
	}

	// Seed ONE analyzed match under the current prices, so "behind →
	// recompute" is observable. (The fixture mirrors the eco-loop match in
	// analyticservice_test.go: two counted rounds with economy samples.)
	em := &models.ExtractedMatch{
		Match: models.Match{
			Path: "/d/prices-sync.dem", SHA256: "sha-prices-sync", Size: 1,
			Map: "de_cache", TickRate: 64, RealRounds: 2,
			ScoreCT: 2, ScoreT: 0, ParserVersion: "v6", ExtractedAt: time.Now(),
		},
		Players: []models.Player{
			{SteamID: "100", Name: "alice", Side: "ct", FinalStatePresent: true},
			{SteamID: "200", Name: "bob", Side: "t", FinalStatePresent: true},
		},
		PlayerStats: []models.PlayerStats{
			{SteamID: "100", Side: "ct", Name: "alice"},
			{SteamID: "200", Side: "t", Name: "bob"},
		},
		Rounds: []models.Round{
			{Number: 1, Winner: "ct", StartTick: 64, EndTick: 3600, FreezeEndTick: 96,
				EquipCT: 4000, EquipT: 3600},
			{Number: 2, Winner: "ct", StartTick: 3600, EndTick: 7200, FreezeEndTick: 3632,
				EquipCT: 12000, EquipT: 8000},
		},
		RoundEconomy: []models.RoundEconomy{
			{Round: 1, Side: "ct", EquipValue: 4000, MoneySamples: 5},
			{Round: 1, Side: "t", EquipValue: 3600, MoneySamples: 5},
			{Round: 2, Side: "ct", EquipValue: 12000, MoneySamples: 5},
			{Round: 2, Side: "t", EquipValue: 8000, MoneySamples: 5},
		},
	}
	id, err := st.CreateMatchRow(em.Match.Path, em.Match.SHA256, 1)
	if err != nil {
		t.Fatalf("CreateMatchRow: %v", err)
	}
	if err := st.SaveExtracted(id, em); err != nil {
		t.Fatalf("SaveExtracted: %v", err)
	}
	if err := st.SetMatchStatus(id, models.StatusReady, ""); err != nil {
		t.Fatalf("ready: %v", err)
	}
	stampEncounterBuildLive(t, st, id)
	if err := as.RecomputeAnalysis(id); err != nil {
		t.Fatalf("RecomputeAnalysis: %v", err)
	}
	waitStamp(t, st, id)

	// Identical re-delivery (a re-run over an unchanged install): no bump —
	// the invalidation is bump-on-DIFF, not bump-on-extraction.
	same := map[string]int{}
	for k, v := range res.Prices {
		same[k] = v
	}
	if err := deliver(mappack.WeaponData{Stats: res.Stats, Prices: same}); err != nil {
		t.Fatalf("identical delivery: %v", err)
	}
	current, err := as.GetAnalysisConfig()
	if err != nil {
		t.Fatalf("GetAnalysisConfig (identical): %v", err)
	}
	if !current.PricesAvailable || current.Values == nil {
		t.Fatalf("pricesAvailable=%v values=%+v after an identical delivery, want the live values", current.PricesAvailable, current.Values)
	}
	currentFps, err := fingerprintRows(st)
	if err != nil {
		t.Fatalf("fingerprintRows (identical): %v", err)
	}
	if currentFps != afterFps {
		t.Fatalf("an identical price set moved the published fingerprints:\n%s\nwant unchanged:\n%s", currentFps, afterFps)
	}

	// A CHANGED price set (the game shipped a new AK price) → bump → the
	// analyzed match reads behind.
	changed := map[string]int{}
	for k, v := range res.Prices {
		changed[k] = v
	}
	changed["AK-47"] = changed["AK-47"] + 100
	if err := deliver(mappack.WeaponData{Stats: res.Stats, Prices: changed}); err != nil {
		t.Fatalf("changed delivery: %v", err)
	}
	bumped, err := as.GetAnalysisConfig()
	if err != nil {
		t.Fatalf("GetAnalysisConfig (changed): %v", err)
	}
	if !bumped.PricesAvailable || bumped.Values == nil {
		t.Fatalf("pricesAvailable=%v values=%+v after a changed delivery, want the live values", bumped.PricesAvailable, bumped.Values)
	}
	bumpedFps, err := fingerprintRows(st)
	if err != nil {
		t.Fatalf("fingerprintRows (changed): %v", err)
	}
	if bumpedFps == afterFps {
		t.Fatal("a changed price set did not move the published fingerprints")
	}
	behind, err := st.ListMatches("", "", false, store.MatchListFilter{Behind: true})
	if err != nil {
		t.Fatalf("ListMatches(behind): %v", err)
	}
	found := false
	for _, m := range behind {
		found = found || m.ID == id
	}
	if !found {
		t.Fatal("match not behind after the price change")
	}

	// …and the recompute brings it current under the new prices (the same
	// contract the old import-time sync provided — now extraction's alone).
	// The first run's stamps land before its runner slot is released, and a
	// submit for a match still in flight is a no-op by design, so wait for the
	// runner to go idle first.
	waitUntil(t, "the first analysis run to release its slot", func() bool {
		return as.rc.inFlight() == 0
	})
	if err := as.RecomputeAnalysis(id); err != nil {
		t.Fatalf("RecomputeAnalysis (after price change): %v", err)
	}
	waitStamp(t, st, id)
}
