package store

import (
	"strings"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/models"
)

// TestApplyExtractionSplitsPriceAndWeaponChanges pins the invalidation split
// of the extraction's database write: a changed price set is the rule-input
// change — it bumps rule_version EXACTLY once and reports the run as
// rulesChanged (the flag the frontend's extractAll wrapper reads to kick one
// background recompute) — while a weapon-stat change moves nothing else
// (rule_version stays put, rulesChanged stays false: nothing in the analysis
// pass reads weapons). An identical set of either kind is not a change, and a
// price-only run reports the flag too.
func TestApplyExtractionSplitsPriceAndWeaponChanges(t *testing.T) {
	st := openMem(t)
	rule := func() int {
		c, err := st.GetConfig()
		if err != nil {
			t.Fatal(err)
		}
		return c.RuleVersion
	}
	base := rule()
	ak := []WeaponFact{{Key: "weapon_ak47", MaxRunSpeed: 215, MoveInaccuracy: 0.175}}

	moved, err := st.ApplyExtraction(ExtractionWrite{WeaponsSet: true, Weapons: ak})
	if err != nil {
		t.Fatalf("first apply: %v", err)
	}
	if moved {
		t.Error("a weapon-only run reported rulesChanged, want false (weapons never move rule_version)")
	}
	if got := rule(); got != base {
		t.Fatalf("rule_version after the first weapon set = %d, want %d (unchanged)", got, base)
	}
	if moved, err := st.ApplyExtraction(ExtractionWrite{WeaponsSet: true, Weapons: ak}); err != nil || moved {
		t.Errorf("identical apply = (%v, %v), want (false, nil)", moved, err)
	}
	if got := rule(); got != base {
		t.Errorf("identical weapon set bumped rule_version to %d, want no bump", got)
	}
	newAk := []WeaponFact{{Key: "weapon_ak47", MaxRunSpeed: 220, MoveInaccuracy: 0.175}}
	prices := map[string]int{"AK-47": 2700}
	moved, err = st.ApplyExtraction(ExtractionWrite{WeaponsSet: true, Weapons: newAk, PricesSet: true, Prices: prices,
		Fingerprints: extractionFingerprints(t, st)})
	if err != nil {
		t.Fatalf("changed apply: %v", err)
	}
	if !moved {
		t.Error("a changed price set did not report rulesChanged, want true")
	}
	if got := rule(); got != base+1 {
		t.Errorf("rule_version after a changed weapon set and a new price set = %d, want exactly one more bump (%d)", got, base+1)
	}
	if p, err := st.EquipmentPrices(); err != nil || p["AK-47"] != 2700 {
		t.Errorf("prices after apply = %v (%v), want AK-47 2700", p, err)
	}

	// A price-only change reports the flag and bumps once more.
	moved, err = st.ApplyExtraction(ExtractionWrite{PricesSet: true, Prices: map[string]int{"AK-47": 2600},
		Fingerprints: extractionFingerprints(t, st)})
	if err != nil {
		t.Fatalf("price-only apply: %v", err)
	}
	if !moved {
		t.Error("a price-only run did not report rulesChanged, want true")
	}
	if got := rule(); got != base+2 {
		t.Errorf("rule_version after a price-only change = %d, want %d", got, base+2)
	}
}

// TestWeaponOnlyExtractionMarksOnlyWeaponMetrics pins the other half of the
// split: a weapon-stat change marks the weapons-touching metrics behind and
// moves NOTHING else — rule_version stays put (so no match goes behind and
// the run never reports rulesChanged), and a player_stats-touching metric
// stays fresh at the live version.
func TestWeaponOnlyExtractionMarksOnlyWeaponMetrics(t *testing.T) {
	st := openMem(t)
	cfg, err := st.GetConfig()
	if err != nil {
		t.Fatalf("GetConfig: %v", err)
	}
	live := cfg.RuleVersion
	matchID := seedReadyMatch(t, st, "weapons-split")
	weaponMetric := touchedMetric(t, st, "strafe_rate", "match",
		"SELECT '' AS subject_key, '' AS dim, COUNT(*) AS value FROM weapons", []string{"weapons"})
	analysisMetric := touchedMetric(t, st, "damage_total", "match",
		rawCountSQL("player_stats", "match"), []string{"player_stats", "players"})
	insertFreshMatchRow(t, st, weaponMetric, 0, live) // library-wide unit: run at match 0
	insertFreshMatchRow(t, st, analysisMetric, matchID, live)

	moved, err := st.ApplyExtraction(ExtractionWrite{WeaponsSet: true, Weapons: []WeaponFact{
		{Key: "weapon_ak47", MaxRunSpeed: 215, MoveInaccuracy: 0.175},
	}})
	if err != nil {
		t.Fatalf("weapon-only apply: %v", err)
	}
	if moved {
		t.Error("a weapon-only run reported rulesChanged, want false")
	}
	if c, err := st.GetConfig(); err != nil || c.RuleVersion != live {
		t.Errorf("rule_version after a weapon-only apply = %+v (%v), want unchanged %d", c, err, live)
	}
	if c := coverageOf(t, st, weaponMetric.ID, live); !c.Behind {
		t.Errorf("weapons-touching metric after a weapon change = %+v, want behind", c)
	}
	if c := coverageOf(t, st, analysisMetric.ID, live); c.Behind {
		t.Errorf("player_stats metric after a weapon change = %+v, want fresh (weapons reach nothing else)", c)
	}
}

// TestCounterStrafeMetricTouchesWeapons: the counter-strafing metrics read the weapons table, so
// a weapon-stat change reaches them (the bump is only as good as the touched set it pushes behind).
func TestCounterStrafeMetricTouchesWeapons(t *testing.T) {
	st := openMem(t)
	var touched string
	if err := st.db.QueryRow(`SELECT touched FROM metrics WHERE name = 'career_counter_strafe_rate'`).Scan(&touched); err != nil {
		t.Fatalf("read touched: %v", err)
	}
	if !strings.Contains(touched, "weapons") {
		t.Errorf("career_counter_strafe_rate touched = %q, want the weapons table listed", touched)
	}
}

// TestApplyExtractionIsOneTransaction: a failing pack write rolls back the whole payload: no
// weapon rows, no price rows, no rule bump, and the pending record survives until a later apply.
func TestApplyExtractionIsOneTransaction(t *testing.T) {
	st := openMem(t)
	base, _ := st.GetConfig()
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
	if c, _ := st.GetConfig(); c.RuleVersion != base.RuleVersion {
		t.Errorf("rule_version after a failed apply = %d, want %d", c.RuleVersion, base.RuleVersion)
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

// TestRuleVersionBumpDoesNotLoseARacingRuleSave pins the increment's
// atomicity. bumpRuleTx reads rule_version INSIDE the caller's transaction;
// it used to be handed a version the caller snapshotted before Begin, so a
// SetConfig landing in that gap was overwritten — rule_version could land
// BELOW a generation matches were already stamped at, and
// metricValueFreshCond's `>=` then served that older generation as current.
// The snapshot parameter is gone with the fix (ApplyExtraction and
// SetEquipmentPrices no longer read the config before their transaction), so
// the seam a test can reach is bumpRuleTx itself: the racing save is
// simulated landing between a reader's GetConfig and the bump's transaction.
func TestRuleVersionBumpDoesNotLoseARacingRuleSave(t *testing.T) {
	st := openMem(t)
	snapshot, err := st.GetConfig()
	if err != nil {
		t.Fatalf("GetConfig: %v", err)
	}
	matchID := seedReadyMatch(t, st, "rule-bump-race")
	metric := touchedMetric(t, st, "race_source", "match", rawCountSQL("events", "match"), []string{"events"})

	// The racing rule save lands after that read and before the bump's
	// transaction; a recompute then stamps the match and a metric row at the
	// generation it moved to.
	raced := snapshot
	raced.TradeWindowS += 1
	raced.RuleVersion = snapshot.RuleVersion + 1
	if _, _, err := st.setConfigT(raced, models.DefaultBuyLoadouts()); err != nil {
		t.Fatalf("SetConfig: %v", err)
	}
	if err := st.SetMatchRuleVersion(matchID, raced.RuleVersion); err != nil {
		t.Fatalf("SetMatchRuleVersion: %v", err)
	}
	if err := st.InsertMetricValues(metric.ID, metric.Version, raced.RuleVersion, []MetricValueRow{
		{MatchID: matchID, SubjectKey: "76561198000000001", Value: 1},
	}); err != nil {
		t.Fatalf("InsertMetricValues: %v", err)
	}

	// The extraction's / price save's bump, in its own transaction — with no
	// snapshot to hand it.
	tx, err := st.db.Begin()
	if err != nil {
		t.Fatalf("Begin: %v", err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := bumpRuleTx(tx, priceRuleTables); err != nil {
		t.Fatalf("bumpRuleTx: %v", err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatalf("commit: %v", err)
	}

	// Both increments landed: the racing save's bump was not overwritten.
	cur, err := st.GetConfig()
	if err != nil {
		t.Fatalf("GetConfig after the bump: %v", err)
	}
	if cur.RuleVersion != snapshot.RuleVersion+2 {
		t.Errorf("rule_version after the racing save and the bump = %d, want %d (both increments landed)",
			cur.RuleVersion, snapshot.RuleVersion+2)
	}
	// The racing generation's rows rode along to the new one instead of being
	// stranded at a version the counter no longer reaches.
	var rowRule int
	if err := st.db.QueryRow(`SELECT rule_version FROM metric_values WHERE metric_id = ?`, metric.ID).Scan(&rowRule); err != nil {
		t.Fatalf("read the value row's rule stamp: %v", err)
	}
	if rowRule != cur.RuleVersion {
		t.Errorf("metric row rule_version = %d, want %d (restamped onto the live generation)", rowRule, cur.RuleVersion)
	}
	// A match stamped at the racing generation reads behind the bump — the
	// changed rule inputs moved the analysis it was computed under.
	behind, err := st.CountMatches("", MatchListFilter{Behind: true})
	if err != nil {
		t.Fatalf("CountMatches: %v", err)
	}
	if behind != 1 {
		t.Errorf("matches behind the live rules = %d, want 1 (the one stamped at the racing generation)", behind)
	}
}
