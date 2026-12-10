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
// install's equipment prices and delivers them through the registered
// equipmentPriceSink into the equipment_prices table — the SAME sink
// main.go registers for the GUI and cli_extract.go for `spectra -extract`
// — and GetAnalysisConfig reports pricesAvailable with live loadout
// values, with NO import anywhere in the loop. It then pins the
// price-change invalidation under the extraction path: the first price set
// bumps rule_version, an identical re-delivery is a no-op (bump-on-diff),
// a CHANGED set bumps again → the analyzed match goes behind → a recompute
// brings it current. Skipped without a CS2 install (the same real-install
// pattern as mappack's TestEquipmentPricesRealInstall).
func TestExtractionDeliversPricesWithoutImport(t *testing.T) {
	cs2 := mappack.FindCS2("")
	if cs2 == "" {
		t.Skip("no local CS2 install found")
	}
	// A file-backed store: the read session (storedRuleVersion, the behind
	// facet) is a mode=ro connection and cannot read a :memory: database.
	st, err := store.Open(filepath.Join(t.TempDir(), "extractionprices.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	as := &AnalyticsService{st: st}

	// The production wiring, registered here the way main.go does it:
	// extraction → equipmentPriceSink → store.SetEquipmentPrices.
	var delivered []map[string]int
	prev := mappack.SetEquipmentPriceSink(func(prices map[string]int) error {
		delivered = append(delivered, prices)
		return equipmentPriceSink(st)(prices)
	})
	t.Cleanup(func() { mappack.SetEquipmentPriceSink(prev) })

	// Never extracted → the existing unavailable state (no values, no
	// pricesAvailable) — the read-side pins keep this shape.
	before, err := as.GetAnalysisConfig()
	if err != nil {
		t.Fatalf("GetAnalysisConfig (before): %v", err)
	}
	if before.PricesAvailable || before.Values != nil {
		t.Fatalf("pricesAvailable=%v values=%+v before extraction, want unavailable", before.PricesAvailable, before.Values)
	}

	// Extract → the table fills. This is the whole fix in one line: no
	// import, no backfill, no price file.
	weapons := mappack.SetWeaponStatsSink(weaponStatsSink(st))
	t.Cleanup(func() { mappack.SetWeaponStatsSink(weapons) })
	if _, err := mappack.ExtractWeaponData(cs2); err != nil {
		t.Fatalf("ExtractWeaponData: %v", err)
	}
	if len(delivered) != 1 {
		t.Fatalf("price deliveries = %d, want 1", len(delivered))
	}
	after, err := as.GetAnalysisConfig()
	if err != nil {
		t.Fatalf("GetAnalysisConfig (after): %v", err)
	}
	if !after.PricesAvailable || after.Values == nil {
		t.Fatalf("pricesAvailable=%v values=%+v after extraction, want live values (no import needed)", after.PricesAvailable, after.Values)
	}
	if after.RuleVersion == before.RuleVersion {
		t.Fatalf("rule_version = %d after the first price set, want a bump (the rule-input change)", after.RuleVersion)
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
	if err := as.RecomputeAnalysis(id); err != nil {
		t.Fatalf("RecomputeAnalysis: %v", err)
	}
	waitStamp(t, st, id, after.RuleVersion)

	// Identical re-delivery (a re-run over an unchanged install): no bump —
	// the invalidation is bump-on-DIFF, not bump-on-extraction.
	same := map[string]int{}
	for k, v := range delivered[0] {
		same[k] = v
	}
	if err := equipmentPriceSink(st)(same); err != nil {
		t.Fatalf("identical delivery: %v", err)
	}
	current, err := as.GetAnalysisConfig()
	if err != nil {
		t.Fatalf("GetAnalysisConfig (identical): %v", err)
	}
	if current.RuleVersion != after.RuleVersion {
		t.Fatalf("identical price set bumped rule_version to %d (want %d)", current.RuleVersion, after.RuleVersion)
	}

	// A CHANGED price set (the game shipped a new AK price) → bump → the
	// analyzed match reads behind.
	changed := map[string]int{}
	for k, v := range delivered[0] {
		changed[k] = v
	}
	changed["AK-47"] = changed["AK-47"] + 100
	if err := equipmentPriceSink(st)(changed); err != nil {
		t.Fatalf("changed delivery: %v", err)
	}
	bumped, err := as.GetAnalysisConfig()
	if err != nil {
		t.Fatalf("GetAnalysisConfig (changed): %v", err)
	}
	if bumped.RuleVersion != after.RuleVersion+1 {
		t.Fatalf("rule_version after a changed price set = %d, want %d (exactly one bump)", bumped.RuleVersion, after.RuleVersion+1)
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
	if err := as.RecomputeAnalysis(id); err != nil {
		t.Fatalf("RecomputeAnalysis (after price change): %v", err)
	}
	waitStamp(t, st, id, bumped.RuleVersion)
}
