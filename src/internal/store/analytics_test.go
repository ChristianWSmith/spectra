package store

import (
	"database/sql"
	"errors"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/ChristianWSmith/spectra/internal/models"
)

// TestAnalyticsTablesFreshOpen: a fresh Open creates the analytics
// tables; a second Open re-applies the baseline as a no-op (no error) and
// the stored rows survive.
func TestAnalyticsTablesFreshOpen(t *testing.T) {
	s, path := openFileStore(t)
	analyticsTables := []string{
		"round_classifications", "round_side_classes", "player_round_stats", "kill_tags", "trade_kill_tags", "kill_credit", "clutches",
		"utility_events", "match_trade_opps", "match_trade_forced_opps", "player_career", "saved_filters",
		"analysis_config",
	}
	for _, table := range analyticsTables {
		var name string
		if err := s.db.QueryRow(
			`SELECT name FROM sqlite_master WHERE type = 'table' AND name = ?`, table,
		).Scan(&name); err != nil {
			t.Errorf("table %s missing on fresh Open: %v", table, err)
		}
	}
	id := saveTestMatch(t, s, "/d/analytics.dem", "sha-analytics", time.Now())
	if err := s.ReplaceRoundClassifications(id, []models.RoundClassification{
		{Round: 1, Label: "pistol", Confidence: 1, RuleVersion: 1, Explanation: "half start"},
	}); err != nil {
		t.Fatalf("ReplaceRoundClassifications: %v", err)
	}
	if err := s.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	s2, err := Open(path) // second Open: baseline re-applies as a no-op
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer func() { _ = s2.Close() }()
	for _, table := range analyticsTables {
		var name string
		if err := s2.db.QueryRow(
			`SELECT name FROM sqlite_master WHERE type = 'table' AND name = ?`, table,
		).Scan(&name); err != nil {
			t.Errorf("table %s missing after reopen: %v", table, err)
		}
	}
	rows, err := s2.GetRoundClasses(id)
	if err != nil {
		t.Fatalf("GetRoundClasses after reopen: %v", err)
	}
	if len(rows) != 1 || rows[0].Label != "pistol" {
		t.Errorf("rows after reopen = %+v, want the pistol row", rows)
	}
}

func TestConfigSeedAndSet(t *testing.T) {
	s := openMem(t)
	c, err := s.GetConfig()
	if err != nil {
		t.Fatalf("GetConfig: %v", err)
	}
	// The seed version (store.DefaultConfig.RuleVersion): 1 → 2 with the
	// enemy-damage folds (2026-11-18), 2 → 3 with the projectile-link utility pairing,
	// 3 → 4 with the kill-credit rule (kill_credit), 4 → 5 with the stored flash
	// pairing (utility_flash_blinds), 5 → 6 with the trade kills moving to
	// trade_kill_tags (player_stats.trade_kills retired), 6 → 7 with the pistol rule
	// and the stored round verdicts.
	if c.TradeWindowS != 5.0 || c.RuleVersion != 7 {
		t.Errorf("seeded config = %+v, want defaults 5/v7", c)
	}
	if c.TradeOppDistance != 1000 {
		t.Errorf("seeded tradeOppDistance = %d, want the 1000u default", c.TradeOppDistance)
	}
	// Second Get returns the seeded row (idempotent).
	if c2, err := s.GetConfig(); err != nil || c2 != c {
		t.Errorf("second GetConfig = %+v, %v", c2, err)
	}
	// Round-trip the new field with the rest of the config. The values
	// change from the defaults, so the version must move with them (the
	// SetConfig guard: a value change arrives bumped).
	saved, loadouts, err := s.setConfigT(models.AnalysisConfig{
		TradeWindowS: 3.5, TradeOppDistance: 350, RuleVersion: 8,
	}, models.DefaultBuyLoadouts())
	if err != nil {
		t.Fatalf("SetConfig: %v", err)
	}
	if saved.TradeWindowS != 3.5 || saved.RuleVersion != 8 {
		t.Errorf("saved = %+v", saved)
	}
	// The loadout definitions ride the same call: defaults round-trip.
	if len(loadouts.Force.T) != 3 || loadouts.Full.T[2].ID != "AK-47" {
		t.Errorf("saved loadouts = %+v, want the seeded T force/full item lists (spawn pistol first)", loadouts)
	}
	if saved.TradeOppDistance != 350 {
		t.Errorf("saved tradeOppDistance = %d, want 350 (round-trip)", saved.TradeOppDistance)
	}
	if c3, err := s.GetConfig(); err != nil || c3.TradeOppDistance != 350 {
		t.Errorf("re-read tradeOppDistance = %d, %v, want 350", c3.TradeOppDistance, err)
	}
}

// TestSetConfigRefusesAValueChangedWithoutVersionBump pins the guard: CHANGED
// rule values must arrive with a MOVED RuleVersion (upward — a decrease would
// leave matches stamped above the live version, reading pre-edit rows as
// fresh). The refusal happens before any write, so a refused call leaves the
// stored pair untouched. A version move with identical values stays legal
// (a generation bump with no field change), and so does a normal bumped edit.
func TestSetConfigRefusesAValueChangedWithoutVersionBump(t *testing.T) {
	s := openMem(t)
	base, err := s.GetConfig()
	if err != nil {
		t.Fatalf("GetConfig: %v", err)
	}

	// Values changed, version standing → refused, nothing stored.
	next := base
	next.TradeWindowS = base.TradeWindowS + 1
	if _, _, err := s.setConfigT(next, models.DefaultBuyLoadouts()); err == nil {
		t.Fatal("a value change at the standing rule version was accepted, want a refusal")
	}
	if got, err := s.GetConfig(); err != nil || got != base {
		t.Errorf("config after the refused save = %+v (%v), want the untouched %+v", got, err, base)
	}

	// Values changed, version decreased → refused the same way (the
	// decrease would strand every stamped match above the live version).
	next.RuleVersion = base.RuleVersion - 1
	if _, _, err := s.setConfigT(next, models.DefaultBuyLoadouts()); err == nil {
		t.Fatal("a value change with a decreased rule version was accepted, want a refusal")
	}

	// A loadout change rides the same guard (it moves the round classes).
	bumped := base
	bumped.RuleVersion = base.RuleVersion + 1
	load := models.DefaultBuyLoadouts()
	load.Force.T = append(load.Force.T, models.LoadoutItem{ID: "AWP", Qty: 1})
	if _, _, err := s.setConfigT(bumped, load); err != nil {
		t.Fatalf("a bumped loadout edit: %v", err)
	}
	if _, _, err := s.setConfigT(bumped, models.DefaultBuyLoadouts()); err == nil {
		t.Fatal("a loadout change at the standing rule version was accepted, want a refusal")
	}

	// Identical values at the standing version are the normal no-op path
	// (the service returns before SetConfig, but the store must not refuse
	// it either), and a version bump with no value change stays legal.
	if _, _, err := s.setConfigT(bumped, load); err != nil {
		t.Fatalf("an identical-values save: %v", err)
	}
	onlyBump := bumped
	onlyBump.RuleVersion = bumped.RuleVersion + 1
	if _, _, err := s.setConfigT(onlyBump, load); err != nil {
		t.Fatalf("a version-only move: %v", err)
	}
}

// lossOf reads a stored nullable loss bonus; -1 when the row was never stored.
func lossOf(p *int) int {
	if p == nil {
		return -1
	}
	return *p
}

func TestGetEconomyLossBonusFollowsTeams(t *testing.T) {
	s := openMem(t)
	id := saveTestMatch(t, s, "/d/teams.dem", "sha-teams", time.Now())
	em := testExtracted("sha-teams", time.Now())
	em.Match.RealRounds = 4
	em.Match.SideSwitches = 1
	// Two halves: player 100's team (A) opens CT and wins round 1, player
	// 200's team (B) answers round 2; the sides swap before round 3 where A
	// now plays T and wins again, B (now CT) takes round 4.
	em.Rounds = []models.Round{
		{Number: 1, Winner: "ct", EquipCT: 20000, EquipT: 20000, StartTick: 100, EndTick: 2000},
		{Number: 2, Winner: "t", EquipCT: 15000, EquipT: 25000, StartTick: 2001, EndTick: 4000},
		{Number: 3, Winner: "t", EquipCT: 25000, EquipT: 15000, StartTick: 4001, EndTick: 6000},
		{Number: 4, Winner: "ct", EquipCT: 25000, EquipT: 15000, StartTick: 6001, EndTick: 8000},
	}
	// One economy row per side per round, as extraction writes them: the
	// loss bonus is stamped onto these rows at ingest.
	em.RoundEconomy = []models.RoundEconomy{
		{Round: 1, Side: "ct"}, {Round: 1, Side: "t"}, {Round: 2, Side: "ct"}, {Round: 2, Side: "t"},
		{Round: 3, Side: "ct"}, {Round: 3, Side: "t"}, {Round: 4, Side: "ct"}, {Round: 4, Side: "t"},
	}
	em.RoundSides = []models.RoundPlayerSide{
		{Round: 1, SteamID: "100", Side: "ct"}, {Round: 1, SteamID: "200", Side: "t"},
		{Round: 2, SteamID: "100", Side: "ct"}, {Round: 2, SteamID: "200", Side: "t"},
		{Round: 3, SteamID: "100", Side: "t"}, {Round: 3, SteamID: "200", Side: "ct"},
		{Round: 4, SteamID: "100", Side: "t"}, {Round: 4, SteamID: "200", Side: "ct"},
	}
	if err := s.SaveExtracted(id, em); err != nil {
		t.Fatalf("SaveExtracted: %v", err)
	}
	rows, err := s.GetEconomy(id)
	if err != nil {
		t.Fatalf("GetEconomy: %v", err)
	}
	if len(rows) != 4 {
		t.Fatalf("rows = %d, want 4", len(rows))
	}
	// Loss counts follow the TEAM across the side switch and restart at 1
	// for each half (a pistol loss pays $1900); a win steps the count down
	// by one, a loss up one (cap 4 = $3400).
	want := []struct{ ct, t int }{
		{1900, 1900}, // half 1 starts at loss count 1 for both teams
		{1400, 2400}, // A won r1 (step down), B lost twice (count 2)
		{1900, 1900}, // half 2 restarts both counts at 1 — B is now CT
		{2400, 1400}, // A (T) won r3 → count 0; B (CT) lost it → count 2
	}
	for i, w := range want {
		if lossOf(rows[i].LossBonusCT) != w.ct || lossOf(rows[i].LossBonusT) != w.t {
			t.Errorf("round %d bonuses = CT %d / T %d, want %d/%d (team-tracked ladder)",
				rows[i].Round, lossOf(rows[i].LossBonusCT), lossOf(rows[i].LossBonusT), w.ct, w.t)
		}
	}
}

func TestGetEconomyLossBonus(t *testing.T) {
	s := openMem(t)
	id := saveTestMatch(t, s, "/d/econ.dem", "sha-econ", time.Now())
	// saveTestMatch wrote 1 counted round (winner ct); replace it with a
	// fresh extract of 3 counted rounds, all CT wins.
	em := testExtracted("sha-econ", time.Now())
	em.Match.RealRounds = 3
	em.Rounds = []models.Round{
		{Number: 1, Winner: "ct", EquipCT: 4500, EquipT: 4200, StartTick: 100, EndTick: 2000},
		{Number: 2, Winner: "ct", EquipCT: 5000, EquipT: 1500, StartTick: 2001, EndTick: 4000},
		{Number: 3, Winner: "ct", EquipCT: 5000, EquipT: 1500, StartTick: 4001, EndTick: 6000},
	}
	em.RoundEconomy = []models.RoundEconomy{
		{Round: 1, Side: "ct", EquipValue: 4500, MoneySampledSum: 20000, MoneySamples: 4},
		{Round: 1, Side: "t", EquipValue: 4200, MoneySampledSum: 18000, MoneySamples: 4},
		{Round: 2, Side: "ct", EquipValue: 5000, MoneySampledSum: 15000, MoneySamples: 4},
		{Round: 2, Side: "t", EquipValue: 1500, MoneySampledSum: 9000, MoneySamples: 4},
		{Round: 3, Side: "ct", EquipValue: 5000, MoneySampledSum: 16000, MoneySamples: 4},
		{Round: 3, Side: "t", EquipValue: 1500, MoneySampledSum: 3000, MoneySamples: 4},
	}
	if err := s.SaveExtracted(id, em); err != nil {
		t.Fatalf("SaveExtracted: %v", err)
	}
	if err := s.ReplaceRoundClassifications(id, []models.RoundClassification{
		{Round: 1, Label: "pistol", Confidence: 1, RuleVersion: 1, Explanation: "half start"},
	}); err != nil {
		t.Fatalf("ReplaceRoundClassifications: %v", err)
	}
	rows, err := s.GetEconomy(id)
	if err != nil {
		t.Fatalf("GetEconomy: %v", err)
	}
	if len(rows) != 3 {
		t.Fatalf("rows = %d, want 3", len(rows))
	}
	// CS2 loss-count rules: every half starts at loss count 1, a loss
	// steps the count up (+$500 each, cap $3400) and a win steps it DOWN
	// by one (it does not reset). CT wins all three rounds here —
	// no side switch in this fixture.
	//   r1: both teams enter at count 1 → 1900/1900 (pistol rule);
	//   r2: CT won → count 0 → 1400; T lost twice → count 2 → 2400;
	//   r3: CT still 0 → 1400; T count 3 → 2900.
	if lossOf(rows[0].LossBonusCT) != 1900 || lossOf(rows[0].LossBonusT) != 1900 {
		t.Errorf("round 1 bonuses = %d/%d, want 1900/1900 (half starts at loss count 1)",
			lossOf(rows[0].LossBonusCT), lossOf(rows[0].LossBonusT))
	}
	if lossOf(rows[1].LossBonusCT) != 1400 || lossOf(rows[1].LossBonusT) != 2400 {
		t.Errorf("round 2 bonuses = %d/%d, want 1400/2400 (win steps down, 2-loss T)",
			lossOf(rows[1].LossBonusCT), lossOf(rows[1].LossBonusT))
	}
	if lossOf(rows[2].LossBonusCT) != 1400 || lossOf(rows[2].LossBonusT) != 2900 {
		t.Errorf("round 3 bonuses = %d/%d, want 1400/2900 (3-loss T)",
			lossOf(rows[2].LossBonusCT), lossOf(rows[2].LossBonusT))
	}
	for _, r := range rows {
		if !r.WonCT || r.WonT {
			t.Errorf("round %d won = %v/%v", r.Round, r.WonCT, r.WonT)
		}
	}
	if rows[0].Label != "pistol" || !strings.Contains(rows[0].Explanation, "half start") {
		t.Errorf("round 1 classification join = %q / %q", rows[0].Label, rows[0].Explanation)
	}
	if rows[1].MoneyCT != 15000 || rows[1].MoneyT != 9000 {
		t.Errorf("round 2 money = %d/%d, want 15000/9000", rows[1].MoneyCT, rows[1].MoneyT)
	}
}

// TestGetEconomyUnanalyzedClassesAreHonestUnknown pins the pre-change-DB
// read contract of the all-stored eco ruling (2026-11-12): a match with
// NO stored round_side_classes rows reads EMPTY per-side classes — the
// Economy view renders that as its honest "unknown" chip (classChip's
// `cls || 'unknown'` fallback) — and never a read-time re-classification.
// Two shapes: a match never analyzed (no round label either) and the
// PRE-CHANGE-DB match (analyzed before this table existed: its stored
// round label and with it the pistol flag are there, its side classes are
// not — it fills in on the next rules-change re-run or reprocess, never
// by guessing).
func TestGetEconomyUnanalyzedClassesAreHonestUnknown(t *testing.T) {
	s := openMem(t)
	id := saveTestMatch(t, s, "/d/noside.dem", "sha-noside", time.Now())
	em := testExtracted("sha-noside", time.Now())
	em.Match.RealRounds = 1
	em.Rounds = []models.Round{
		{Number: 1, Winner: "ct", EquipCT: 4000, EquipT: 3600, StartTick: 100, EndTick: 2000},
	}
	em.RoundEconomy = []models.RoundEconomy{
		{Round: 1, Side: "ct", EquipValue: 4000, MoneySamples: 5},
		{Round: 1, Side: "t", EquipValue: 3600, MoneySamples: 5},
	}
	if err := s.SaveExtracted(id, em); err != nil {
		t.Fatalf("SaveExtracted: %v", err)
	}
	emptyClasses := func(r models.EconomyRow, shape string) {
		t.Helper()
		if r.ClassCT != "" || r.ClassT != "" || r.ClassWhyCT != "" || r.ClassWhyT != "" {
			t.Errorf("%s: side classes = %q/%q (why %q/%q), want empty (no stored rows → honest unknown, never a read-time classification)",
				shape, r.ClassCT, r.ClassT, r.ClassWhyCT, r.ClassWhyT)
		}
	}

	// Shape 1: never analyzed — no stored round label, no side classes.
	rows, err := s.GetEconomy(id)
	if err != nil || len(rows) != 1 {
		t.Fatalf("GetEconomy = %d rows, %v, want 1", len(rows), err)
	}
	if rows[0].Label != "" || rows[0].Explanation != "" || rows[0].RuleVersion != 0 || rows[0].PistolRound {
		t.Errorf("unanalyzed row label/pistol = %q/%q/v%d/%v, want \"\"/\"\"/0/false",
			rows[0].Label, rows[0].Explanation, rows[0].RuleVersion, rows[0].PistolRound)
	}
	emptyClasses(rows[0], "never analyzed")

	// Shape 2: analyzed BEFORE round_side_classes existed (the pre-change
	// DB): the round label is there — the round chips keep working and
	// PistolRound still derives from it — while the side classes stay
	// empty until a re-run.
	if err := s.ReplaceRoundClassifications(id, []models.RoundClassification{
		{Round: 1, Label: "pistol", Confidence: 1, RuleVersion: 1, Explanation: "half start"},
	}); err != nil {
		t.Fatalf("ReplaceRoundClassifications: %v", err)
	}
	rows, err = s.GetEconomy(id)
	if err != nil || len(rows) != 1 {
		t.Fatalf("GetEconomy (post-label) = %d rows, %v, want 1", len(rows), err)
	}
	if rows[0].Label != "pistol" || !rows[0].PistolRound {
		t.Errorf("pre-change row label/pistol = %q/%v, want pistol/true (stored label still drives the pistol flag)",
			rows[0].Label, rows[0].PistolRound)
	}
	emptyClasses(rows[0], "pre-change DB")
}

// TestRoundSideClassesReachExistingDB pins the shape claim behind the
// table choice (all-stored eco, 2026-11-12): a DB that PREDATES
// round_side_classes — a non-wiped pre-change library — gets the table
// from the baseline at its next Open (no wipe, no ensure/ALTER path),
// reads serve it without error with the old matches' side classes empty
// (the honest "unknown" the Economy view renders), and a later analyze
// pass can write and read them again.
func TestRoundSideClassesReachExistingDB(t *testing.T) {
	s, path := openFileStore(t)
	id := saveTestMatch(t, s, "/d/prechange.dem", "sha-prechange", time.Now())
	em := testExtracted("sha-prechange", time.Now())
	em.Match.RealRounds = 1
	em.Rounds = []models.Round{
		{Number: 1, Winner: "ct", EquipCT: 4000, EquipT: 3600, StartTick: 100, EndTick: 2000},
	}
	em.RoundEconomy = []models.RoundEconomy{
		{Round: 1, Side: "ct", EquipValue: 4000, MoneySamples: 5},
		{Round: 1, Side: "t", EquipValue: 3600, MoneySamples: 5},
	}
	if err := s.SaveExtracted(id, em); err != nil {
		t.Fatalf("SaveExtracted: %v", err)
	}
	// The old build's analyzed shape: round label only.
	if err := s.ReplaceRoundClassifications(id, []models.RoundClassification{
		{Round: 1, Label: "pistol", Confidence: 1, RuleVersion: 1, Explanation: "half start"},
	}); err != nil {
		t.Fatalf("ReplaceRoundClassifications: %v", err)
	}
	if err := s.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	// Simulate the pre-change schema: drop the table an old build never
	// had (second raw connection to the same file — the standard surgery
	// pattern in this repo's tests).
	db2, err := sql.Open("sqlite", path+"?_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatalf("second connection: %v", err)
	}
	if _, err := db2.Exec(`DROP TABLE round_side_classes`); err != nil {
		t.Fatalf("drop round_side_classes: %v", err)
	}
	if err := db2.Close(); err != nil {
		t.Fatalf("close second connection: %v", err)
	}
	// Re-open with the current code: the baseline re-creates the table
	// (CREATE IF NOT EXISTS — the new-table-reaches-existing-DBs claim).
	s2, err := Open(path)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	t.Cleanup(func() { _ = s2.Close() })
	rows, err := s2.GetEconomy(id)
	if err != nil {
		t.Fatalf("GetEconomy on a pre-change DB: %v", err)
	}
	if len(rows) != 1 {
		t.Fatalf("economy rows = %d, want 1", len(rows))
	}
	if rows[0].Label != "pistol" || !rows[0].PistolRound {
		t.Errorf("pre-change label/pistol = %q/%v, want pistol/true (round chips untouched)", rows[0].Label, rows[0].PistolRound)
	}
	if rows[0].ClassCT != "" || rows[0].ClassT != "" {
		t.Errorf("pre-change side classes = %q/%q, want empty until a re-run", rows[0].ClassCT, rows[0].ClassT)
	}
	// The re-run shape works: write the stored classes, read them back.
	if err := s2.ReplaceRoundSideClasses(id, []models.RoundSideClass{
		{Round: 1, Side: "ct", Class: "pistol", Why: "half-start pistol round (equip 4000)"},
		{Round: 1, Side: "t", Class: "pistol", Why: "half-start pistol round (equip 3600)"},
	}); err != nil {
		t.Fatalf("ReplaceRoundSideClasses after reopen: %v", err)
	}
	rows, err = s2.GetEconomy(id)
	if err != nil || len(rows) != 1 {
		t.Fatalf("GetEconomy after write = %d rows, %v", len(rows), err)
	}
	if rows[0].ClassCT != "pistol" || rows[0].ClassT != "pistol" {
		t.Errorf("side classes after write = %q/%q, want pistol/pistol", rows[0].ClassCT, rows[0].ClassT)
	}
}

// TestAnalysisConfigDDLDefaultsMatchGoSeed pins the DDL defaults of
// analysis_config to store.DefaultConfig — the ONE canonical source
// (GetConfig's seed INSERT writes every column, so a DEFAULT is never
// read; it must still not contradict the seed, as the eco pair used to at
// 4000/2000 against the Go seed's 20000/10000). The schema.sql comment
// above the table names the same rule; this test is what makes the mirror
// unable to drift.
func TestAnalysisConfigDDLDefaultsMatchGoSeed(t *testing.T) {
	start := strings.Index(schemaSQL, "CREATE TABLE IF NOT EXISTS analysis_config (")
	if start < 0 {
		t.Fatal("analysis_config DDL missing from schema.sql")
	}
	end := strings.Index(schemaSQL[start:], ");")
	if end < 0 {
		t.Fatal("analysis_config DDL block not terminated")
	}
	block := schemaSQL[start : start+end]

	cols := map[string]float64{
		"trade_window_s":     DefaultConfig.TradeWindowS,
		"trade_opp_distance": float64(DefaultConfig.TradeOppDistance),
		"rule_version":       float64(DefaultConfig.RuleVersion),
	}
	for col, want := range cols {
		re := regexp.MustCompile(`\b` + col + `\s+(?:INTEGER|REAL) NOT NULL DEFAULT ([0-9.]+)`)
		m := re.FindStringSubmatch(block)
		if m == nil {
			t.Errorf("%s: no `NOT NULL DEFAULT` entry in the analysis_config DDL block", col)
			continue
		}
		got, err := strconv.ParseFloat(m[1], 64)
		if err != nil {
			t.Errorf("%s: unpinnable default %q: %v", col, m[1], err)
			continue
		}
		if got != want {
			t.Errorf("%s DDL default = %v, want %v (store.DefaultConfig is canonical)", col, got, want)
		}
	}
}

// TestGetEconomySpent pins the round-trip of round_economy.spent into
// EconomyRow.SpentCT/SpentT — the per-round side spend the Compare
// rounds table plots (the Economy tab's own surfaces read equipment value
// and net worth instead) — including the COALESCE to 0 for a round with
// no economy row.
func TestGetEconomySpent(t *testing.T) {
	s := openMem(t)
	id := saveTestMatch(t, s, "/d/spent.dem", "sha-spent", time.Now())
	em := testExtracted("sha-spent", time.Now())
	em.Match.RealRounds = 2
	em.Rounds = []models.Round{
		{Number: 1, Winner: "ct", EquipCT: 4500, EquipT: 4200, StartTick: 100, EndTick: 2000},
		{Number: 2, Winner: "t", EquipCT: 5000, EquipT: 1500, StartTick: 2001, EndTick: 4000},
	}
	// Round 2 has no round_economy rows on purpose (COALESCE path).
	em.RoundEconomy = []models.RoundEconomy{
		{Round: 1, Side: "ct", EquipValue: 4500, MoneySampledSum: 20000, MoneySamples: 5, Spent: 4000},
		{Round: 1, Side: "t", EquipValue: 4200, MoneySampledSum: 18000, MoneySamples: 5, Spent: 3400},
	}
	if err := s.SaveExtracted(id, em); err != nil {
		t.Fatalf("SaveExtracted: %v", err)
	}
	rows, err := s.GetEconomy(id)
	if err != nil {
		t.Fatalf("GetEconomy: %v", err)
	}
	if len(rows) != 2 {
		t.Fatalf("rows = %d, want 2", len(rows))
	}
	if rows[0].SpentCT != 4000 || rows[0].SpentT != 3400 {
		t.Errorf("round 1 spent = CT %d / T %d, want 4000/3400 (stored round_economy.spent)",
			rows[0].SpentCT, rows[0].SpentT)
	}
	if rows[1].SpentCT != 0 || rows[1].SpentT != 0 {
		t.Errorf("round 2 spent = CT %d / T %d, want 0/0 (no economy row)",
			rows[1].SpentCT, rows[1].SpentT)
	}
	// The round-detail read carries the same column.
	det, err := roundDetailOf(s, id, 1)
	if err != nil {
		t.Fatalf("roundDetailOf: %v", err)
	}
	if len(det.Economy) != 2 || det.Economy[0].Spent != 4000 || det.Economy[1].Spent != 3400 {
		t.Errorf("round detail economy = %+v, want spent 4000/3400", det.Economy)
	}
}

// TestGetEconomyFreePistol pins the round-trip of
// round_economy.free_pistol_value (the side's held free spawn-issued
// default-pistol value at freeze end) into
// EconomyRow.FreePistolCT/FreePistolT and the round-detail read,
// including the COALESCE-to-0 path for a round with no economy row.
func TestGetEconomyFreePistol(t *testing.T) {
	s := openMem(t)
	id := saveTestMatch(t, s, "/d/freep.dem", "sha-freep", time.Now())
	em := testExtracted("sha-freep", time.Now())
	em.Match.RealRounds = 2
	em.Rounds = []models.Round{
		{Number: 1, Winner: "ct", EquipCT: 4000, EquipT: 3600, StartTick: 100, EndTick: 2000},
		{Number: 2, Winner: "t", EquipCT: 5000, EquipT: 1500, StartTick: 2001, EndTick: 4000},
	}
	// Round 2 has no round_economy rows on purpose (COALESCE path).
	em.RoundEconomy = []models.RoundEconomy{
		{Round: 1, Side: "ct", EquipValue: 4000, MoneySampledSum: 600, MoneySamples: 5, Spent: 3400, FreePistolValue: 600},
		{Round: 1, Side: "t", EquipValue: 3600, MoneySampledSum: 1400, MoneySamples: 5, Spent: 2600, FreePistolValue: 1000},
	}
	if err := s.SaveExtracted(id, em); err != nil {
		t.Fatalf("SaveExtracted: %v", err)
	}
	rows, err := s.GetEconomy(id)
	if err != nil {
		t.Fatalf("GetEconomy: %v", err)
	}
	if len(rows) != 2 {
		t.Fatalf("rows = %d, want 2", len(rows))
	}
	if rows[0].FreePistolCT != 600 || rows[0].FreePistolT != 1000 {
		t.Errorf("round 1 free pistols = CT %d / T %d, want 600/1000 (stored round_economy.free_pistol_value)",
			rows[0].FreePistolCT, rows[0].FreePistolT)
	}
	// Net worth the chart plots (frontend lib/econ.js): equip + cash,
	// NEVER the free pistols — subtracting them dropped net worth below
	// equipment value on any side holding less cash than the granted
	// pistols it still had. Both sides here still read their $4000 of
	// cash-flow (equip + cash − free pistols), the column's own round-trip.
	if got := rows[0].EquipCT + rows[0].MoneyCT; got != 4600 {
		t.Errorf("round 1 CT net worth = %d, want 4600 (equip 4000 + cash 600)", got)
	}
	if got := rows[0].EquipT + rows[0].MoneyT; got != 5000 {
		t.Errorf("round 1 T net worth = %d, want 5000 (equip 3600 + cash 1400)", got)
	}
	if got := rows[0].EquipCT + rows[0].MoneyCT - rows[0].FreePistolCT; got != 4000 {
		t.Errorf("round 1 CT equip+cash−free pistols = %d, want 4000 (free_pistol_value round-trip)", got)
	}
	if got := rows[0].EquipT + rows[0].MoneyT - rows[0].FreePistolT; got != 4000 {
		t.Errorf("round 1 T equip+cash−free pistols = %d, want 4000 (free_pistol_value round-trip)", got)
	}
	if rows[1].FreePistolCT != 0 || rows[1].FreePistolT != 0 {
		t.Errorf("round 2 free pistols = CT %d / T %d, want 0/0 (no economy row)",
			rows[1].FreePistolCT, rows[1].FreePistolT)
	}
	det, err := roundDetailOf(s, id, 1)
	if err != nil {
		t.Fatalf("roundDetailOf: %v", err)
	}
	if len(det.Economy) != 2 || det.Economy[0].FreePistolValue != 600 || det.Economy[1].FreePistolValue != 1000 {
		t.Errorf("round detail economy = %+v, want free pistol 600/1000", det.Economy)
	}
}

// TestGetEconomyNetWorthInvariant pins the store-side contract the
// chart's net worth rests on (frontend lib/econ.js: net worth =
// Equip* + Money*): Money* is the freeze-end cash sample and is never
// negative, so net worth can never fall below equipment value — even on
// the golden-demo-shaped rows where a side holds far more free
// spawn-issued default pistols than cash (round 13 CT: $600 of cash
// against $1000 of USP-S). The last assertion documents WHY
// free_pistol_value must not be subtracted: on those rows
// equip + cash − free pistols lands BELOW the equipment value.
func TestGetEconomyNetWorthInvariant(t *testing.T) {
	s := openMem(t)
	id := saveTestMatch(t, s, "/d/netinv.dem", "sha-netinv", time.Now())
	em := testExtracted("sha-netinv", time.Now())
	em.Match.RealRounds = 2
	em.Rounds = []models.Round{
		{Number: 1, Winner: "ct", EquipCT: 4400, EquipT: 20300, StartTick: 100, EndTick: 2000},
		{Number: 2, Winner: "t", EquipCT: 12000, EquipT: 1500, StartTick: 2001, EndTick: 4000},
	}
	// Round 2 has no round_economy rows on purpose (COALESCE path).
	em.RoundEconomy = []models.RoundEconomy{
		{Round: 1, Side: "ct", EquipValue: 4400, MoneySampledSum: 600, MoneySamples: 5, Spent: 3400, FreePistolValue: 1000},
		{Round: 1, Side: "t", EquipValue: 20300, MoneySampledSum: 100, MoneySamples: 5, Spent: 5000, FreePistolValue: 1000},
		{Round: 2, Side: "ct", EquipValue: 12000, MoneySampledSum: 0, MoneySamples: 5, FreePistolValue: 600},
	}
	if err := s.SaveExtracted(id, em); err != nil {
		t.Fatalf("SaveExtracted: %v", err)
	}
	rows, err := s.GetEconomy(id)
	if err != nil {
		t.Fatalf("GetEconomy: %v", err)
	}
	if len(rows) != 2 {
		t.Fatalf("rows = %d, want 2", len(rows))
	}
	for _, r := range rows {
		for _, side := range []struct {
			name        string
			equip, cash int
		}{
			{"CT", r.EquipCT, r.MoneyCT},
			{"T", r.EquipT, r.MoneyT},
		} {
			if side.cash < 0 {
				t.Errorf("round %d %s cash = %d, want >= 0 (negative cash would break the net-worth invariant)",
					r.Round, side.name, side.cash)
			}
			if net := side.equip + side.cash; net < side.equip {
				t.Errorf("round %d %s net worth %d < equipment value %d", r.Round, side.name, net, side.equip)
			}
		}
	}
	// Characterization of the inversion this guards: round 1 CT holds
	// $1000 of free spawn pistols against $600 of cash, so subtracting
	// them reads $4000 — below its $4400 of equipment value.
	r := rows[0]
	if r.MoneyCT >= r.FreePistolCT {
		t.Fatalf("fixture: round 1 CT cash %d must be below free pistols %d", r.MoneyCT, r.FreePistolCT)
	}
	if withSub := r.EquipCT + r.MoneyCT - r.FreePistolCT; withSub >= r.EquipCT {
		t.Errorf("fixture: equip+cash−free pistols = %d, want < equip %d", withSub, r.EquipCT)
	}
}

func TestCareerRebuildMath(t *testing.T) {
	s := openMem(t)
	id := saveTestMatch(t, s, "/d/career.dem", "sha-career", time.Now())
	rebuildAllCareers(t, s)

	alice, err := s.GetCareer("100")
	if err != nil {
		t.Fatalf("GetCareer(alice): %v", err)
	}
	// From testExtracted: alice kills 10, deaths 0, side ct, score CT 1–0
	// → 1 win; bob: side t → 0 wins. (Every derived career number is a
	// stored metric row now — this rollup carries raw counts only.)
	if alice.Matches != 1 || alice.Wins != 1 {
		t.Errorf("alice matches/wins = %d/%d, want 1/1", alice.Matches, alice.Wins)
	}
	if alice.Name != "alice" {
		t.Errorf("alice name = %q, want latest (NUL-scrubbed) name", alice.Name)
	}

	bob, err := s.GetCareer("200")
	if err != nil {
		t.Fatalf("GetCareer(bob): %v", err)
	}
	if bob.Wins != 0 {
		t.Errorf("bob = %+v, want 0 wins", bob)
	}

	id2, err := s.CreateMatchRow("/d/career2.dem", "sha-career2", 5)
	if err != nil {
		t.Fatalf("CreateMatchRow: %v", err)
	}
	em2 := testExtracted("sha-career2", time.Now().Add(time.Hour))
	em2.PlayerStats = []models.PlayerStats{{SteamID: "100", Side: "t", Name: "alice2"}}
	em2.Players = []models.Player{{SteamID: "100", Name: "alice2", Side: "t"}}
	em2.Rounds = nil
	em2.RoundEconomy = nil
	em2.Events = nil
	if err := s.SaveExtracted(id2, em2); err != nil {
		t.Fatalf("SaveExtracted 2: %v", err)
	}
	// The library makes an accepted extraction ready; the trend reads the
	// stored match-scope rows through the series read, which counts ready
	// matches only.
	if err := s.SetMatchStatus(id2, models.StatusReady, ""); err != nil {
		t.Fatalf("SetMatchStatus(ready 2): %v", err)
	}
	rebuildAllCareers(t, s)
	alice, err = s.GetCareer("100")
	if err != nil {
		t.Fatalf("GetCareer(alice) 2: %v", err)
	}
	if alice.Matches != 2 {
		t.Errorf("alice after 2nd match = matches %d, want 2", alice.Matches)
	}
	if alice.Name != "alice2" {
		t.Errorf("alice name = %q, want alice2 (latest match)", alice.Name)
	}

	// ListPlayers + trend. The trend reads the STORED match-scope `match_adr`
	// rows now, so seed the
	// rows a completed sweep would have written — 60 for match 1, 90 for
	// match 2.
	seedFreshMetricValue(t, s, "match_adr", "100", id, 60)
	seedFreshMetricValue(t, s, "match_adr", "100", id2, 90)
	list, err := s.ListPlayers("")
	if err != nil || len(list) != 2 {
		t.Fatalf("ListPlayers = %+v, %v", list, err)
	}
	if list[0].SteamID != "100" {
		t.Errorf("list[0] = %+v, want alice first (most recent match)", list[0])
	}
	if got, err := s.ListPlayers("bob"); err != nil || len(got) != 1 || got[0].SteamID != "200" {
		t.Errorf("ListPlayers(bob) = %+v, %v", got, err)
	}
	trend, err := s.GetTrend("100", "match_adr")
	if err != nil || len(trend) != 2 {
		t.Fatalf("GetTrend = %+v, %v", trend, err)
	}
	if trend[0].Value != 60 || trend[1].Value != 90 || trend[1].Seq != 1 {
		t.Errorf("trend = %+v, want [60 90] oldest first", trend)
	}
	if _, err := s.GetTrend("100", "nope"); err == nil {
		t.Error("GetTrend(nope) err = nil, want unknown-metric error")
	}
}

func TestSavedFiltersCRUD(t *testing.T) {
	s := openMem(t)
	r1, err := s.CreateSavedFilter("opening deaths", "library", `{"kind":"kill"}`)
	if err != nil {
		t.Fatalf("CreateSavedFilter: %v", err)
	}
	if r1.ID == 0 || r1.Name != "opening deaths" || r1.CreatedAt.IsZero() {
		t.Errorf("row = %+v", r1)
	}
	if _, err := s.CreateSavedFilter("opening deaths", "library", "{}"); err == nil {
		t.Error("duplicate name in same scope: err = nil")
	} else if !strings.Contains(err.Error(), "already exists") {
		t.Errorf("duplicate error = %v, want friendly already-exists message", err)
	}
	// Same name, different scope is allowed.
	if _, err := s.CreateSavedFilter("opening deaths", "match", "{}"); err != nil {
		t.Fatalf("same name other scope: %v", err)
	}
	all, err := s.ListSavedFilters()
	if err != nil || len(all) != 2 {
		t.Fatalf("ListSavedFilters = %+v, %v", all, err)
	}
	if err := s.DeleteSavedFilter(r1.ID); err != nil {
		t.Fatalf("DeleteSavedFilter: %v", err)
	}
	if err := s.DeleteSavedFilter(r1.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("second delete err = %v, want ErrNotFound", err)
	}
}

func TestGetEventsAdvancedFilters(t *testing.T) {
	s := openMem(t)
	id, err := s.CreateMatchRow("/d/f.dem", "sha-adv", 1)
	if err != nil {
		t.Fatalf("CreateMatchRow: %v", err)
	}
	em := testExtracted("sha-adv", time.Now())
	em.Match.SHA256 = "sha-adv"
	em.Events = []models.Event{
		{Tick: 100, Round: 1, Kind: models.EventKill, Attacker: "100", Victim: "200",
			Weapon: "AK-47", Headshot: true, Distance: 10, Dmg: 100, PosX: pf(5), PosY: pf(-5), PosZ: pf(1)},
		{Tick: 200, Round: 1, Kind: models.EventDamage, Attacker: "200", Victim: "100",
			Weapon: "AWP", Headshot: false, Distance: 50, Dmg: 30, PosX: pf(100), PosY: pf(100)},
		{Tick: 300, Round: 1, Kind: models.EventDamage, Attacker: "100", Victim: "200",
			Weapon: "HE Grenade", Headshot: false, Distance: 5, Dmg: 15, PosX: pf(-100), PosY: pf(-100)},
	}
	if err := s.SaveExtracted(id, em); err != nil {
		t.Fatalf("SaveExtracted: %v", err)
	}
	get := func(f models.EventFilter) []models.EventRow {
		t.Helper()
		f.MatchID = id
		rows, err := s.GetEvents(f)
		if err != nil {
			t.Fatalf("GetEvents(%+v): %v", f, err)
		}
		return rows
	}
	if got := get(models.EventFilter{Weapon: "AWP"}); len(got) != 1 || got[0].Tick != 200 {
		t.Errorf("weapon=AWP → %+v", got)
	}
	// Distance is a PARTIAL range over the event's own distance column
	// (units of the hit): either side may be open, 0 = open, and the two
	// bounds AND together. Distances in the fixture: 10, 50, 5.
	if got := get(models.EventFilter{DistanceMax: 12}); len(got) != 2 {
		t.Errorf("distance<=12 → %+v", got)
	}
	if got := get(models.EventFilter{DistanceMin: 10}); len(got) != 2 {
		t.Errorf("distance>=10 (open max) → %+v", got)
	}
	if got := get(models.EventFilter{DistanceMin: 6, DistanceMax: 40}); len(got) != 1 || got[0].Tick != 100 {
		t.Errorf("distance 6..40 → %+v", got)
	}
	if got := get(models.EventFilter{DistanceMin: 60}); len(got) != 0 {
		t.Errorf("distance>=60 (open max) → %+v", got)
	}
	if got := get(models.EventFilter{DistanceMin: 0, DistanceMax: 0}); len(got) != 3 {
		t.Errorf("distance 0/0 = both sides open → %+v", got)
	}
	if got := get(models.EventFilter{HeadshotOnly: true}); len(got) != 1 || !got[0].Headshot {
		t.Errorf("headshot only → %+v", got)
	}
	// BBox: pos_x AND pos_y inside [-10, 10] → only seq 0.
	if got := get(models.EventFilter{BBox: &models.BBox{MinX: -10, MaxX: 10, MinY: -10, MaxY: 10}}); len(got) != 1 || got[0].Tick != 100 {
		t.Errorf("bbox ±10 → %+v", got)
	}
	// Combined: kind=kill + bbox far away → empty.
	if got := get(models.EventFilter{Kind: models.EventKill, BBox: &models.BBox{MinX: 90, MaxX: 110, MinY: 90, MaxY: 110}}); len(got) != 0 {
		t.Errorf("kill+bbox far → %+v", got)
	}
	// Positions still scan out of the extended SELECT.
	if got := get(models.EventFilter{Weapon: "AK-47"}); len(got) != 1 || got[0].PosX == nil || *got[0].PosX != 5 {
		t.Errorf("positions not scanned: %+v", got[0])
	}

	// --- EITHER-ENDPOINT bbox (the kills-heatmap region drill) ----------
	// The bbox surrounds what the heatmap RASTERIZED, and the kills
	// heatmap plots the ATTACKER's position (AnalyticsService.GetHeatmap)
	// — so a region click must match when EITHER endpoint falls inside.
	// SaveExtracted clears + rewrites the match's child rows, so the
	// extended fixture below replaces the three rows above (their
	// assertions have already run) with rows that separate the two
	// endpoints and every NULL corner. Rect [40,60]×[40,60]:
	//   400 kill  victim-in / attacker-out      → match (victim side)
	//   500 kill  attacker-in / victim-out      → match (THE heatmap case)
	//   600 kill  both out                      → no match
	//   700 kill  pos_* NULL, apos_* in range   → match (NULL OR TRUE)
	//   800 kill  pos_x in / pos_y NULL (partial NULL), apos out → no match
	//   900 kill  pos out / apos_x in / apos_y NULL (partial NULL) → no match
	//  1000 dmg   victim in, apos_* NULL        → match (non-kill as today)
	//  1100 dmg   victim out, apos_* NULL       → no match (as today)
	//  1200 kill  pos_* AND apos_* NULL         → no match (both NULL)
	bb := &models.BBox{MinX: 40, MaxX: 60, MinY: 40, MaxY: 60}
	em.Events = append(em.Events,
		models.Event{Tick: 400, Round: 1, Kind: models.EventKill, Attacker: "100", Victim: "200",
			Weapon: "AK-47", PosX: pf(50), PosY: pf(50), PosZ: pf(1),
			AttackerPosX: pf(900), AttackerPosY: pf(900)},
		models.Event{Tick: 500, Round: 1, Kind: models.EventKill, Attacker: "100", Victim: "200",
			Weapon: "AWP", PosX: pf(900), PosY: pf(900),
			AttackerPosX: pf(50), AttackerPosY: pf(50)},
		models.Event{Tick: 600, Round: 1, Kind: models.EventKill, Attacker: "100", Victim: "200",
			Weapon: "AWP", PosX: pf(900), PosY: pf(900),
			AttackerPosX: pf(950), AttackerPosY: pf(950)},
		models.Event{Tick: 700, Round: 1, Kind: models.EventKill, Attacker: "100", Victim: "200",
			Weapon: "AK-47", AttackerPosX: pf(50), AttackerPosY: pf(50)},
		models.Event{Tick: 800, Round: 1, Kind: models.EventKill, Attacker: "100", Victim: "200",
			Weapon: "AK-47", PosX: pf(50), /* PosY stays NULL */
			AttackerPosX: pf(900), AttackerPosY: pf(900)},
		models.Event{Tick: 900, Round: 1, Kind: models.EventKill, Attacker: "100", Victim: "200",
			Weapon: "AK-47", PosX: pf(900), PosY: pf(900),
			AttackerPosX: pf(50) /* AttackerPosY stays NULL */},
		models.Event{Tick: 1000, Round: 1, Kind: models.EventDamage, Attacker: "100", Victim: "200",
			Weapon: "HE Grenade", Dmg: 15, PosX: pf(50), PosY: pf(50)},
		models.Event{Tick: 1100, Round: 1, Kind: models.EventDamage, Attacker: "100", Victim: "200",
			Weapon: "HE Grenade", Dmg: 15, PosX: pf(900), PosY: pf(900)},
		models.Event{Tick: 1200, Round: 1, Kind: models.EventKill, Attacker: "100", Victim: "200",
			Weapon: "AK-47"},
	)
	if err := s.SaveExtracted(id, em); err != nil {
		t.Fatalf("SaveExtracted (bbox fixture): %v", err)
	}
	// Guard: the extension really rewrote the match's rows (12 events) —
	// an empty bbox result below must mean "no match", never "no rows".
	if got := get(models.EventFilter{}); len(got) != 12 {
		t.Fatalf("extended fixture rows = %d, want 12", len(got))
	}
	// The matching tick set, ordered by seq (= insertion order here).
	bboxTicks := func(box *models.BBox, f models.EventFilter) []int {
		t.Helper()
		f.BBox = box
		rows := get(f)
		out := make([]int, 0, len(rows))
		for _, r := range rows {
			out = append(out, r.Tick)
		}
		return out
	}
	if got := bboxTicks(bb, models.EventFilter{}); !slices.Equal(got, []int{400, 500, 700, 1000}) {
		t.Errorf("either-endpoint bbox → %v, want [400 500 700 1000]", got)
	}
	// Kills only: both endpoint sides plus the NULL-pos/attacker-in row.
	if got := bboxTicks(bb, models.EventFilter{Kind: models.EventKill}); !slices.Equal(got, []int{400, 500, 700}) {
		t.Errorf("kill + either-endpoint bbox → %v, want [400 500 700]", got)
	}
	// Non-kill rows keep the victim-only behavior (apos_* is NULL):
	// victim in matches, victim out does not.
	if got := bboxTicks(bb, models.EventFilter{Kind: models.EventDamage}); !slices.Equal(got, []int{1000}) {
		t.Errorf("damage + either-endpoint bbox → %v, want [1000]", got)
	}
	// The pre-existing victim-side rect is unchanged by the extension.
	if got := bboxTicks(&models.BBox{MinX: -10, MaxX: 10, MinY: -10, MaxY: 10}, models.EventFilter{}); !slices.Equal(got, []int{100}) {
		t.Errorf("bbox ±10 after the extension → %v, want [100]", got)
	}
}

func TestDeleteMatchRebuildsCareer(t *testing.T) {
	s := openMem(t)
	id := saveTestMatch(t, s, "/d/del.dem", "sha-del", time.Now())
	rebuildAllCareers(t, s)
	if _, err := s.GetCareer("100"); err != nil {
		t.Fatalf("GetCareer before delete: %v", err)
	}
	if err := s.DeleteMatchData(id); err != nil {
		t.Fatalf("DeleteMatchData: %v", err)
	}
	if _, err := s.GetCareer("100"); !errors.Is(err, ErrNotFound) {
		t.Errorf("GetCareer after delete err = %v, want ErrNotFound (career rebuilt without the deleted match)", err)
	}
}

// rebuildAllCareers rebuilds the career rollup for every player that has a
// player_stats row: the whole-table rebuild the store tests need as a fixture.
func rebuildAllCareers(t *testing.T, s *Store) {
	t.Helper()
	rows, err := s.db.Query(`SELECT DISTINCT steam_id FROM player_stats`)
	if err != nil {
		t.Fatalf("list career players: %v", err)
	}
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			t.Fatalf("scan career player: %v", err)
		}
		ids = append(ids, id)
	}
	_ = rows.Close()
	if err := s.RebuildCareerFor(ids); err != nil {
		t.Fatalf("RebuildCareerFor: %v", err)
	}
}

// TestGetEconomyLossBonusNilWhenNotStored: a round with no stored economy
// row reads a nil loss bonus on both sides — unknown, never 0.
func TestGetEconomyLossBonusNilWhenNotStored(t *testing.T) {
	s := openMem(t)
	id := saveTestMatch(t, s, "/d/nostore.dem", "sha-nostore", time.Now())
	em := testExtracted("sha-nostore", time.Now())
	em.Match.RealRounds = 1
	em.Rounds = []models.Round{{Number: 1, Winner: "ct", EquipCT: 20000, EquipT: 20000, StartTick: 100, EndTick: 2000}}
	em.RoundEconomy = nil
	em.RoundSides = nil
	if err := s.SaveExtracted(id, em); err != nil {
		t.Fatalf("SaveExtracted: %v", err)
	}
	rows, err := s.GetEconomy(id)
	if err != nil {
		t.Fatalf("GetEconomy: %v", err)
	}
	if len(rows) != 1 {
		t.Fatalf("rows = %d, want 1", len(rows))
	}
	if rows[0].LossBonusCT != nil || rows[0].LossBonusT != nil {
		t.Errorf("unstored loss bonus = %v/%v, want nil/nil", rows[0].LossBonusCT, rows[0].LossBonusT)
	}
}
