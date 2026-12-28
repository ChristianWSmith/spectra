package store

import (
	"maps"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/models"
)

// publishedFps snapshots the default-rate published analysis fingerprints —
// the freshness rows a rule-input change must move for the library's matches
// to read behind.
func publishedFps(t *testing.T, st *Store) map[string]string {
	t.Helper()
	// This reads the raw write handle, and the publishes it snapshots
	// are ops (ApplyExtraction returns at the acknowledgement): settle them first.
	settlePendingOps(t, st)
	rows, err := st.db.Query(`SELECT derivation, fingerprint FROM analysis_fingerprints WHERE tick_rate = ?`, defaultTickRate)
	if err != nil {
		t.Fatalf("read the published fingerprints: %v", err)
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var d, fp string
		if err := rows.Scan(&d, &fp); err != nil {
			t.Fatalf("scan the published fingerprints: %v", err)
		}
		out[d] = fp
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("read the published fingerprints: %v", err)
	}
	return out
}

// TestApplyExtractionSplitsPriceAndWeaponChanges pins the invalidation split
// of the extraction's database write: a changed price set is the rule-input
// change — it PUBLISHES the fingerprints it carries EXACTLY once and
// reports the run as rulesChanged (the flag the frontend's extractAll wrapper
// reads to kick one background recompute) — while a weapon-stat change never
// reports rulesChanged (only a price change does) and, in these tests, the
// write carries no fingerprints (Fingerprints: nil — the seam that publishes
// nothing; production's caller computes them from the new weapon speeds and
// they move the AimFacts fingerprint, see ApplyExtraction). An identical set
// of either kind is not a change, and a price-only run reports the flag too.
func TestApplyExtractionSplitsPriceAndWeaponChanges(t *testing.T) {
	st := openMem(t)
	base := publishedFps(t, st)
	// markFps tags the prospective map so "published exactly what it carried"
	// is observable: the fixture fingerprints themselves are
	// price-independent (testFingerprints), the production ones are not
	// (analytics.Fingerprints derives the buy thresholds from the prices).
	markFps := func(marker string) map[float64]map[string]string {
		t.Helper()
		out := map[float64]map[string]string{}
		for rate, m := range extractionFingerprints(t, st) {
			tagged := make(map[string]string, len(m))
			for name, fp := range m {
				tagged[name] = fp + marker
			}
			out[rate] = tagged
		}
		return out
	}
	wantFps := func(m map[float64]map[string]string) map[string]string {
		t.Helper()
		// The publish drops the derivations outside the stamp check
		// (stampExcludedDerivations) — that is its contract, not a gap.
		out := map[string]string{}
		for name, fp := range m[defaultTickRate] {
			if stampFreshnessDerivation(name) {
				out[name] = fp
			}
		}
		return out
	}
	ak := []WeaponFact{{Key: "weapon_ak47", MaxRunSpeed: 215, MoveInaccuracy: 0.175}}

	moved, err := st.ApplyExtraction(ExtractionWrite{WeaponsSet: true, Weapons: ak})
	if err != nil {
		t.Fatalf("first apply: %v", err)
	}
	if moved {
		t.Error("a weapon-only run reported rulesChanged, want false (only a price change sets it; this write carried no fingerprints)")
	}
	if got := publishedFps(t, st); !maps.Equal(got, base) {
		t.Errorf("fingerprints after the first weapon set = %v, want unchanged %v", got, base)
	}
	if moved, err := st.ApplyExtraction(ExtractionWrite{WeaponsSet: true, Weapons: ak}); err != nil || moved {
		t.Errorf("identical apply = (%v, %v), want (false, nil)", moved, err)
	}
	if got := publishedFps(t, st); !maps.Equal(got, base) {
		t.Errorf("identical weapon set moved the fingerprints: %v", got)
	}
	newAk := []WeaponFact{{Key: "weapon_ak47", MaxRunSpeed: 220, MoveInaccuracy: 0.175}}
	prices := map[string]int{"AK-47": 2700}
	carried := markFps("|p1")
	moved, err = st.ApplyExtraction(ExtractionWrite{WeaponsSet: true, Weapons: newAk, PricesSet: true, Prices: prices,
		Fingerprints: carried})
	if err != nil {
		t.Fatalf("changed apply: %v", err)
	}
	if !moved {
		t.Error("a changed price set did not report rulesChanged, want true")
	}
	if got, want := publishedFps(t, st), wantFps(carried); !maps.Equal(got, want) {
		t.Errorf("fingerprints after a price-moving apply = %v, want exactly what it carried %v", got, want)
	}
	if p, err := st.EquipmentPrices(); err != nil || p["AK-47"] != 2700 {
		t.Errorf("prices after apply = %v (%v), want AK-47 2700", p, err)
	}
	afterPrice := publishedFps(t, st)

	// A price-only change reports the flag and publishes its own map again.
	carried = markFps("|p2")
	moved, err = st.ApplyExtraction(ExtractionWrite{PricesSet: true, Prices: map[string]int{"AK-47": 2600},
		Fingerprints: carried})
	if err != nil {
		t.Fatalf("price-only apply: %v", err)
	}
	if !moved {
		t.Error("a price-only run did not report rulesChanged, want true")
	}
	if got, want := publishedFps(t, st), wantFps(carried); !maps.Equal(got, want) {
		t.Errorf("fingerprints after a price-only change = %v, want exactly what it carried %v (not %v)", got, want, afterPrice)
	}
}

// TestWeaponOnlyExtractionMarksOnlyWeaponMetrics pins the other half of the
// split: a weapon-stat change marks the weapons-touching metrics behind and
// moves NOTHING else in THIS write — the test calls ApplyExtraction with
// Fingerprints: nil (the seam that publishes nothing, so the published set
// stays put and no match goes behind HERE; production's caller, extractdb.go,
// carries prospective fingerprints and a speed change moves AimFacts) — and
// the run never reports rulesChanged (only a price change sets it). A
// player_stats-touching metric stays fresh.
func TestWeaponOnlyExtractionMarksOnlyWeaponMetrics(t *testing.T) {
	st := openMem(t)
	matchID := seedReadyMatch(t, st, "weapons-split")
	base := publishedFps(t, st)
	weaponMetric := touchedMetric(t, st, "strafe_rate", "match",
		"SELECT '' AS subject_key, '' AS dim, COUNT(*) AS value FROM weapons", []string{"weapons"})
	analysisMetric := touchedMetric(t, st, "damage_total", "match",
		rawCountSQL("player_stats", "match"), []string{"player_stats", "players"})
	insertFreshMatchRow(t, st, weaponMetric, 0) // library-wide unit: run at match 0
	insertFreshMatchRow(t, st, analysisMetric, matchID)

	moved, err := st.ApplyExtraction(ExtractionWrite{WeaponsSet: true, Weapons: []WeaponFact{
		{Key: "weapon_ak47", MaxRunSpeed: 215, MoveInaccuracy: 0.175},
	}})
	if err != nil {
		t.Fatalf("weapon-only apply: %v", err)
	}
	if moved {
		t.Error("a weapon-only run reported rulesChanged, want false")
	}
	if got := publishedFps(t, st); !maps.Equal(got, base) {
		t.Errorf("fingerprints after a weapon-only apply = %v, want unchanged", got)
	}
	if c := coverageOf(t, st, weaponMetric.ID); !c.Behind {
		t.Errorf("weapons-touching metric after a weapon change = %+v, want behind", c)
	}
	if c := coverageOf(t, st, analysisMetric.ID); c.Behind {
		t.Errorf("player_stats metric after a weapon change = %+v, want fresh (weapons reach nothing else)", c)
	}
}

// TestCounterStrafeMetricTouchesAimShots: the counter-strafing metrics read the aim_shots table
// (AimFacts) and no longer the weapons table, so their touched set is aim_shots and matches. A
// weapon-stat change reaches them through the AimFacts fingerprint (InWeaponSpeeds): the publish
// bumps the aim_shots readers and the AimFacts stamp goes stale, so the recompute rewrites the
// flag. Pinned as the touched set the seed reads.
func TestCounterStrafeMetricTouchesAimShots(t *testing.T) {
	st := openMem(t)
	var touched string
	if err := st.db.QueryRow(`SELECT touched FROM metrics WHERE name = 'career_counter_strafe_rate'`).Scan(&touched); err != nil {
		t.Fatalf("read touched: %v", err)
	}
	if want := "aim_shots,matches"; touched != want {
		t.Errorf("career_counter_strafe_rate touched = %q, want %q (the aim_shots table, not weapons)", touched, want)
	}
}

// TestApplyExtractionIsOneTransaction: a failing pack write rolls back the whole payload: no
// weapon rows, no price rows, no fingerprint publish, and the pending record survives until a later apply.
func TestApplyExtractionIsOneTransaction(t *testing.T) {
	st := openMem(t)
	base := publishedFps(t, st)
	if err := st.MarkExtractionPending("apply failed earlier"); err != nil {
		t.Fatal(err)
	}
	bad := ExtractionWrite{
		Packs:      []MapPackWrite{{Pack: models.MapPack{Map: "not_an_official_map"}}},
		WeaponsSet: true,
		Weapons:    []WeaponFact{{Key: "weapon_ak47", MaxRunSpeed: 215}},
		PricesSet:  true,
		Prices:     map[string]int{"AK-47": 2700},
		// Carried so the failure lands INSIDE the transaction (the
		// price-changing write would otherwise be refused up front) and
		// rolls back with the price rows.
		Fingerprints: extractionFingerprints(t, st),
	}
	if moved, err := st.ApplyExtraction(bad); err == nil {
		t.Fatal("apply with an invalid pack succeeded, want an error")
	} else if moved {
		t.Error("a rolled-back apply reported rulesChanged")
	}
	if facts, _ := st.WeaponFacts(); len(facts) != 0 {
		t.Errorf("weapon rows after a failed apply = %+v, want none", facts)
	}
	if p, _ := st.EquipmentPrices(); len(p) != 0 {
		t.Errorf("price rows after a failed apply = %v, want none", p)
	}
	if got := publishedFps(t, st); !maps.Equal(got, base) {
		t.Errorf("fingerprints after a failed apply = %v, want the pre-apply rows (rolled back)", got)
	}
	if _, pending, _ := st.ExtractionPending(); !pending {
		t.Error("pending record cleared by a failed apply, want it kept")
	}
	if _, err := st.ApplyExtraction(ExtractionWrite{WeaponsSet: true, Weapons: []WeaponFact{{Key: "weapon_ak47", MaxRunSpeed: 215}}}); err != nil {
		t.Fatalf("good apply: %v", err)
	}
	if _, pending, _ := st.ExtractionPending(); pending {
		t.Error("pending record kept after a complete apply, want it cleared")
	}
}

// TestApplyExtractionWritesSidesWithoutMovingRules pins the sides write: the extracted purchase
// sides are stored with the prices, a side-only change lands with NO fingerprint move (sides feed
// no analysis value), and a write with no sides reads back empty (both sides).
func TestApplyExtractionWritesSidesWithoutMovingRules(t *testing.T) {
	st := openMem(t)
	prices := map[string]int{"AK-47": 2700, "MP9": 1250}
	if _, err := st.ApplyExtraction(ExtractionWrite{PricesSet: true, Prices: prices,
		Sides: map[string]string{"AK-47": "t", "MP9": "ct"}, Fingerprints: extractionFingerprints(t, st)}); err != nil {
		t.Fatalf("first extraction: %v", err)
	}
	got, err := st.EquipmentSides()
	if err != nil {
		t.Fatalf("EquipmentSides: %v", err)
	}
	if got["AK-47"] != "t" || got["MP9"] != "ct" {
		t.Fatalf("sides = %v, want AK-47 t and MP9 ct", got)
	}

	before := publishedFps(t, st)
	moved, err := st.ApplyExtraction(ExtractionWrite{PricesSet: true, Prices: prices,
		Sides: map[string]string{"AK-47": "t", "MP9": ""}})
	if err != nil {
		t.Fatalf("side-only extraction: %v", err)
	}
	if moved {
		t.Error("a side-only change reported a moved rule fingerprint")
	}
	if !maps.Equal(before, publishedFps(t, st)) {
		t.Error("a side-only change moved the published fingerprints")
	}
	got, err = st.EquipmentSides()
	if err != nil {
		t.Fatalf("EquipmentSides: %v", err)
	}
	if got["MP9"] != "" {
		t.Errorf("MP9 side = %q after a both-sides write, want empty", got["MP9"])
	}
	if p, err := st.EquipmentPrices(); err != nil || p["AK-47"] != 2700 {
		t.Errorf("prices after a side-only write = %v (%v), want unchanged", p, err)
	}
}

// TestApplyExtractionRecordsAssetVersionOnlyWhenSet: a payload with an asset version writes one record per
// asset family in its transaction; a payload without one writes none, and a family with no record reads
// as absent.
func TestApplyExtractionRecordsAssetVersionOnlyWhenSet(t *testing.T) {
	st := openMem(t)
	if _, ok, err := st.AssetExtractorVersion("icons"); err != nil || ok {
		t.Fatalf("icons record before any write = ok %v, err %v; want absent", ok, err)
	}
	if _, err := st.ApplyExtraction(ExtractionWrite{}); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := st.AssetExtractorVersion("icons"); ok {
		t.Fatal("an empty payload wrote an icons record")
	}
	if _, err := st.ApplyExtraction(ExtractionWrite{AssetVersion: 1}); err != nil {
		t.Fatal(err)
	}
	for _, family := range AssetFamilies() {
		if v, ok, err := st.AssetExtractorVersion(family); err != nil || !ok || v != 1 {
			t.Errorf("%s record = %d (ok %v, err %v), want 1", family, v, ok, err)
		}
	}
}
