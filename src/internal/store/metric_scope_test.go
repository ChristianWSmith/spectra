package store

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/models"
)

// Scope-aware freshness: the rule
// axis gates on analysis-touching metrics, a rule-value edit recalculates
// exactly the metrics that touch its analysis table (and their dependents),
// and a dependency's change marks behind only the dependents bound to the
// changed unit.

const (
	rawMatchExpr = "SELECT '' AS subject_key, '' AS dim, COUNT(*) AS value FROM events WHERE match_id = :match_id"
	rawSteamExpr = "SELECT '' AS subject_key, '' AS dim, COUNT(*) AS value FROM events WHERE attacker = :steam_id"
	rawLibExpr   = "SELECT '' AS subject_key, '' AS dim, COUNT(*) AS value FROM events"
)

// touchedMetric creates a sugar-or-raw definition with a known touched set,
// and wires its dependency edges (the service derives them from the text).
func touchedMetric(t *testing.T, s *Store, name, scope, expr string, touched []string, deps ...string) models.MetricRow {
	t.Helper()
	m := mustSaveMetricDeps(t, s, models.MetricRow{
		Name: name, Title: name, Expr: expr, Origin: "user",
	}, deps)
	if err := s.SetMetricTouched(m.ID, touched); err != nil {
		t.Fatalf("SetMetricTouched(%s): %v", name, err)
	}
	return m
}

// insertFreshMatchRow stores one fresh sugar row for a match at the given
// stamps.
func insertFreshMatchRow(t *testing.T, s *Store, m models.MetricRow, matchID int64, rule int) {
	t.Helper()
	if err := s.InsertMetricValues(m.ID, m.Version, rule, []MetricValueRow{
		{MatchID: matchID, SubjectKey: "76561198000000001", Value: 1},
	}); err != nil {
		t.Fatalf("InsertMetricValues(%s): %v", m.Name, err)
	}
	stampRun(t, s, m.ID, matchID, m.Version, rule)
}

// TestFactOnlyMetricStaysFreshAcrossAnalysisCodeBump (a): an analysis code
// bump (the rule stamp moves, no value changes) marks analysis-touching
// metrics behind and leaves a fact-only metric fresh. kill_credit is the
// analysis table the analysis-touching metric reads.
func TestFactOnlyMetricStaysFreshAcrossAnalysisCodeBump(t *testing.T) {
	s := mustOpenMemory(t)
	cfg, err := s.GetConfig()
	if err != nil {
		t.Fatalf("GetConfig: %v", err)
	}
	loadouts := models.DefaultBuyLoadouts()
	live := cfg.RuleVersion
	matchID := seedReadyMatch(t, s, "scope-a")
	facts := touchedMetric(t, s, "facts_only", "match", rawCountSQL("events", "match"), []string{"events", "matches", "players"})
	analysis := touchedMetric(t, s, "analysis_touch", "match", rawCountSQL("events", "match"), []string{"kill_tags", "players"})
	insertFreshMatchRow(t, s, facts, matchID, live)
	insertFreshMatchRow(t, s, analysis, matchID, live)
	if c := coverageOf(t, s, facts.ID, live); c.Behind {
		t.Fatalf("before the bump: fact-only = %+v, want fresh", c)
	}

	// A rule-version bump with no fingerprint change moves no stamp: nothing
	// reads behind (the version is no longer a freshness input).
	bumped := live + 1
	if c := coverageOf(t, s, analysis.ID, bumped); c.Behind || c.FreshRows != 1 {
		t.Errorf("analysis-touching across a bare version bump = %+v, want fresh", c)
	}

	// A fingerprint change the analysis touches (the trade window reaches
	// kill_tags) bumps it; the fact-only metric stays fresh.
	edited := cfg
	edited.TradeWindowS += 1
	if err := s.PublishFingerprints(testFingerprints(edited, loadouts)); err != nil {
		t.Fatalf("PublishFingerprints: %v", err)
	}
	if c := coverageOf(t, s, facts.ID, bumped); c.Behind || c.FreshRows != 1 {
		t.Errorf("fact-only across the fingerprint change = %+v, want fresh with its row", c)
	}
	if c := coverageOf(t, s, analysis.ID, bumped); !c.Behind || c.FreshRows != 0 {
		t.Errorf("analysis-touching across the fingerprint change = %+v, want behind", c)
	}
}

// TestRuleValueEditRecalculatesExactlyTheAffected (b): an edit to one rule
// value makes behind the metrics that touch that rule's analysis table and
// their dependents through metric_deps, and nothing else. The rows of the
// untouched analysis metric are restamped, so they stay fresh.
func TestRuleValueEditRecalculatesExactlyTheAffected(t *testing.T) {
	type fixture struct {
		s                   *Store
		live                int
		trade, tradeDep     models.MetricRow
		eco, facts, distOne models.MetricRow
		rounds, tags        models.MetricRow
		clutch              models.MetricRow
		matchID             int64
	}
	build := func(t *testing.T) fixture {
		s := mustOpenMemory(t)
		cfg, err := s.GetConfig()
		if err != nil {
			t.Fatalf("GetConfig: %v", err)
		}
		loadouts, err := s.GetLoadouts()
		if err != nil {
			t.Fatalf("GetLoadouts: %v", err)
		}
		// Seed the live fingerprints the rules imply before any metric is
		// written: the first publish of an unpublished derivation counts as a
		// change, which would bump every metric and blur the edit's precision.
		if err := s.PublishFingerprints(testFingerprints(cfg, loadouts)); err != nil {
			t.Fatalf("PublishFingerprints: %v", err)
		}
		f := fixture{s: s, live: cfg.RuleVersion}
		f.matchID = seedReadyMatch(t, s, "scope-b")
		// The match is stamped current under the live fingerprints: its rows read
		// fresh until an edit moves a fingerprint the match depends on.
		stampMatchAt(t, s, f.matchID, testFingerprints(cfg, loadouts))
		f.trade = touchedMetric(t, s, "trade_kills_rate", "match", rawCountSQL("trade_kill_tags", "match"), []string{"trade_kill_tags", "players"})
		f.tradeDep = touchedMetric(t, s, "trade_dependent", "match", rawCountSQL("events", "match"),
			[]string{"events"}, "trade_kills_rate")
		f.eco = touchedMetric(t, s, "eco_class", "match", rawCountSQL("round_classifications", "match"), []string{"round_classifications"})
		f.facts = touchedMetric(t, s, "events_count", "match", rawCountSQL("events", "match"), []string{"events"})
		f.distOne = touchedMetric(t, s, "trade_opps", "match", rawCountSQL("match_trade_opps", "match"), []string{"match_trade_opps"})
		// traded and kast are folded from the trade window (analytics.rounds.go),
		// so a window edit reaches this table too.
		f.rounds = touchedMetric(t, s, "kast_rate", "match", rawCountSQL("player_round_stats", "match"), []string{"player_round_stats", "players"})
		// the trade kill rows are written by tradeOppCounts (tradeopps.go) into
		// trade_kill_tags, so both trade inputs — window and radius — reach them.
		f.tags = touchedMetric(t, s, "trade_tag_count", "match", rawCountSQL("trade_kill_tags", "match"), []string{"trade_kill_tags"})
		// The Clutches derivation declares NO trade-window (or radius, or
		// loadout) input — its fingerprint moves with none of the edits below —
		// so a clutch metric must stay CURRENT while the trade derivations go
		// behind: the counter-example that keeps these lists honest.
		f.clutch = touchedMetric(t, s, "clutch_wins", "match", rawCountSQL("clutches", "match"), []string{"clutches"})
		for _, m := range []models.MetricRow{f.trade, f.tradeDep, f.eco, f.facts, f.distOne, f.rounds, f.tags, f.clutch} {
			insertFreshMatchRow(t, s, m, f.matchID, f.live)
		}
		return f
	}
	// edit stores the rules with one value changed and the rule stamp bumped,
	// as AnalyticsService.SetAnalysisConfig does — either half of the rules
	// (the trade row or the buy loadouts the thresholds derive from).
	//
	// The fixture's match is then stamped at the NEW version: this pin is
	// about WHICH metrics an edit marks behind (the mark precision, ruling
	// 26), and the read side carries a second, coarser gate — while a
	// match's analyzed_rule_version trails the live rule, every
	// analysis-dependent match metric reads behind (pinned by its own test),
	// which would make every row here "behind" and the precision unobservable.
	edit := func(t *testing.T, f fixture, change func(*models.AnalysisConfig, *models.BuyLoadouts)) {
		t.Helper()
		cur, err := f.s.GetConfig()
		if err != nil {
			t.Fatalf("GetConfig: %v", err)
		}
		loadouts, err := f.s.GetLoadouts()
		if err != nil {
			t.Fatalf("GetLoadouts: %v", err)
		}
		next, nextLoad := cur, loadouts
		change(&next, &nextLoad)
		next.RuleVersion = cur.RuleVersion + 1
		if _, _, err := f.s.setConfigT(next, nextLoad); err != nil {
			t.Fatalf("SetConfig: %v", err)
		}
		// The match is re-analyzed under the edited rules (Compute stamps it
		// with the fingerprints the new rules imply).
		stampMatchAt(t, f.s, f.matchID, testFingerprints(next, nextLoad))
		if err := f.s.SetMatchRuleVersion(f.matchID, next.RuleVersion); err != nil {
			t.Fatalf("SetMatchRuleVersion: %v", err)
		}
	}

	t.Run("trade window reaches kill_tags, trade_kill_tags, match_trade_opps, player_round_stats and their dependents", func(t *testing.T) {
		f := build(t)
		edit(t, f, func(c *models.AnalysisConfig, _ *models.BuyLoadouts) { c.TradeWindowS += 1 })
		next := f.live + 1
		for _, tc := range []struct {
			m      models.MetricRow
			behind bool
		}{
			{f.trade, true}, {f.tradeDep, true}, // the table and its dependent
			// match_trade_opps moves with the window since the forced-
			// opportunity rule (owner, 2026-12-06): a forced opportunity is
			// a window success, so the opps count is window-bound.
			{f.distOne, true},
			// player_round_stats.traded/.kast are folded from the window
			// (analytics.rounds.go), so its metrics read behind too.
			{f.rounds, true},
			// the trade kill tags ride the window half of tradeOppCounts too.
			{f.tags, true},
			{f.eco, false}, {f.facts, false}, // nothing else moves
			// Clutches declares no window input: its fingerprint does not move,
			// so the clutch value stays current while the trade ones go behind.
			{f.clutch, false},
		} {
			if c := coverageOf(t, f.s, tc.m.ID, next); c.Behind != tc.behind {
				t.Errorf("%s behind = %v, want %v (%+v)", tc.m.Name, c.Behind, tc.behind, c)
			}
		}
	})

	t.Run("a buy-loadout edit reaches the round classes only", func(t *testing.T) {
		f := build(t)
		edit(t, f, func(_ *models.AnalysisConfig, l *models.BuyLoadouts) {
			// A loadout edit — the thresholds' new home (the old
			// eco-threshold pair) — reaches the round classes only.
			l.Force.T = append(l.Force.T, models.LoadoutItem{ID: "AWP", Qty: 1})
		})
		next := f.live + 1
		for _, tc := range []struct {
			m      models.MetricRow
			behind bool
		}{
			{f.eco, true}, {f.trade, false}, {f.tradeDep, false}, {f.facts, false}, {f.distOne, false},
			{f.rounds, false}, // the window-derived columns do not move with the loadouts
			{f.tags, false},   // nor do the kill tags
			{f.clutch, false}, // nor does a derivation with no rule input at all
		} {
			if c := coverageOf(t, f.s, tc.m.ID, next); c.Behind != tc.behind {
				t.Errorf("%s behind = %v, want %v (%+v)", tc.m.Name, c.Behind, tc.behind, c)
			}
		}
	})

	// This assertion CHANGED: it used to pin {f.trade, false} — an earlier
	// audit claimed trade tags are radius-invariant (the forced-opportunity
	// pass would cover a radius edit), and this subtest pinned that claim as
	// "match_trade_opps only". The claim is wrong: the radius is the second
	// input of tradeOppCounts (tradeopps.go), whose credited opportunities
	// feed BOTH the trade_kill_tags rows and the trade kill counts,
	// and analytics compute.go's Trade counts note says so outright — "Both
	// gate on the trade window and, for the radius-model half, the
	// opportunity radius (cfg.TradeWindowS, cfg.TradeOppDistance), so a
	// change to either bumps rule_version → RecomputeAll rewrites these
	// rows." Under-marking serves stale numbers as fresh; over-marking only
	// costs a recompute of a few metrics that produce identical values.
	t.Run("trade-opportunity distance reaches match_trade_opps, trade_kill_tags", func(t *testing.T) {
		f := build(t)
		edit(t, f, func(c *models.AnalysisConfig, _ *models.BuyLoadouts) { c.TradeOppDistance += 100 })
		next := f.live + 1
		for _, tc := range []struct {
			m      models.MetricRow
			behind bool
		}{
			{f.distOne, true},
			{f.trade, true}, {f.tradeDep, true}, // the radius feeds trade_kills (and its dependent)
			{f.tags, true}, // and the trade kill tags appended from the same rows
			{f.eco, false}, {f.facts, false},
			{f.rounds, false}, // the window-derived columns do not move with the radius
			{f.clutch, false}, // Clutches declares no radius input either
		} {
			if c := coverageOf(t, f.s, tc.m.ID, next); c.Behind != tc.behind {
				t.Errorf("%s behind = %v, want %v (%+v)", tc.m.Name, c.Behind, tc.behind, c)
			}
		}
	})
}

// TestAffectedRuleTablesCoversEveryRuleField pins the completeness of the
// rule→table map: every rule VALUE on AnalysisConfig (everything except
// RuleVersion, the generation counter itself) must reach at least one
// analysis table when it changes, and so must the buy loadouts. A new rule
// field that lands here unmapped fails this pin rather than silently
// riding only the rule_version bump — though that fallback still degrades
// conservatively (SetAnalysisConfig bumps the version for any change its
// compare sees, and SetConfig refuses a value change that did not move it,
// so the whole library goes behind: over-invalidation, never pre-edit rows
// served fresh). An unsupported field type fails with instructions to
// extend the pin — the flip below must be honest for the new kind too.
func TestAffectedRuleTablesCoversEveryRuleField(t *testing.T) {
	base := models.AnalysisConfig{
		TradeWindowS:     models.DefaultTradeWindowS,
		TradeOppDistance: models.DefaultTradeOppDistance,
		RuleVersion:      3,
	}
	rv := reflect.ValueOf(&base).Elem()
	for i := 0; i < rv.NumField(); i++ {
		f := rv.Type().Field(i)
		if f.Name == "RuleVersion" {
			continue // the generation counter, not a rule value
		}
		cur := base
		field := reflect.ValueOf(&cur).Elem().Field(i)
		switch field.Kind() {
		case reflect.Int:
			field.SetInt(field.Int() + 1)
		case reflect.Float64:
			field.SetFloat(field.Float() + 1)
		default:
			t.Fatalf("AnalysisConfig.%s: kind %s has no flip here — extend this pin alongside the new field", f.Name, field.Kind())
		}
		if got := affectedRuleTables(base, cur, models.DefaultBuyLoadouts(), models.DefaultBuyLoadouts()); len(got) == 0 {
			t.Errorf("a change to %s reaches no analysis table — map it in affectedRuleTables", f.Name)
		}
	}
	// The loadouts are the other rule input (the four team thresholds
	// derive from them): a changed definition reaches the round classes.
	changedLoad := models.DefaultBuyLoadouts()
	changedLoad.Force.T = append(changedLoad.Force.T, models.LoadoutItem{ID: "AWP", Qty: 1})
	if got := affectedRuleTables(base, base, models.DefaultBuyLoadouts(), changedLoad); len(got) == 0 {
		t.Errorf("a buy-loadout change reaches no analysis table, want the round classes")
	}
}

// TestAffectedRuleTablesBranchSets pins the EXACT table set of each branch.
// The completeness pin above only demands ONE table per changed field — the
// "at least one" floor that let a missing table ship (the distance branch
// named match_trade_opps alone while the radius also feeds the trade kills
// and the trade kill tags) — so each branch is asserted here table for
// table: the trade window its window-folded tables, the
// trade-opportunity distance match_trade_opps + trade_kill_tags
// (both gate on cfg.TradeOppDistance, per the Trade counts note in
// analytics compute.go), and the buy loadouts the round classes.
func TestAffectedRuleTablesBranchSets(t *testing.T) {
	base := models.AnalysisConfig{
		TradeWindowS:     models.DefaultTradeWindowS,
		TradeOppDistance: models.DefaultTradeOppDistance,
		RuleVersion:      3,
	}
	windowed := base
	windowed.TradeWindowS++
	distance := base
	distance.TradeOppDistance += 100
	changedLoad := models.DefaultBuyLoadouts()
	changedLoad.Force.T = append(changedLoad.Force.T, models.LoadoutItem{ID: "AWP", Qty: 1})
	for _, tc := range []struct {
		name string
		got  []string
		want []string
	}{
		{
			name: "trade window",
			got: affectedRuleTables(base, windowed,
				models.DefaultBuyLoadouts(), models.DefaultBuyLoadouts()),
			want: []string{"kill_tags", "match_trade_opps", "player_round_stats", "trade_kill_tags"},
		},
		{
			name: "trade-opportunity distance",
			got: affectedRuleTables(base, distance,
				models.DefaultBuyLoadouts(), models.DefaultBuyLoadouts()),
			want: []string{"match_trade_opps", "trade_kill_tags"},
		},
		{
			name: "buy loadouts",
			got:  affectedRuleTables(base, base, models.DefaultBuyLoadouts(), changedLoad),
			want: []string{"round_classifications", "round_side_classes"},
		},
	} {
		counts := map[string]int{}
		for _, g := range tc.got {
			counts[g]++
		}
		for _, w := range tc.want {
			if counts[w] == 0 {
				t.Errorf("%s branch: missing table %q (got %v)", tc.name, w, tc.got)
			}
			counts[w]--
		}
		for g, n := range counts {
			if n != 0 {
				t.Errorf("%s branch: unexpected table %q ×%d (want %v)", tc.name, g, n, tc.want)
			}
		}
	}
}

// analysisComputeWrites is EVERY table analytics.Compute writes, hand-listed
// from the writers it calls: ReplaceRoundClassifications, ReplaceRoundSideClasses,
// ReplacePlayerRounds, ReplaceKillTags, ReplaceTradeOpps (match_trade_opps,
// match_trade_forced_opps, trade_kill_tags), ReplaceUtility, ReplaceGrenadeLinks,
// ReplaceEventZones (both of its tables), RebuildCareerFor and
// SetMatchRuleVersion (the match stamp). It is the oracle the classification
// (tableClasses in table_classes.go) is checked against, both ways: every name
// here carries Producers, and every table with Producers is here.
//
// EXTEND THIS PIN when analytics.Compute starts writing a new table: add it
// here and give its tableClasses row Producers, then either set RuleAxis (and
// keep it metric-readable) or record the reason it needs no rule axis in
// its Reason. Every entry must exist in the schema.
var analysisComputeWrites = []string{
	"round_classifications", "round_side_classes", "player_round_stats",
	"kill_tags", "trade_kill_tags", "kill_credit", "clutches", "match_trade_opps", "match_trade_forced_opps",
	"utility_events", "utility_flash_blinds", "grenade_links", "event_zones",
	"player_career", "matches",
}

// TestAnalysisTablesCoverEveryAnalysisWrite pins the rule axis's table
// vocabulary against the analytics writes: every Compute-written table has a
// classification with Producers; a write on the rule axis is metric-readable
// (so a touched set can hold it); a write off the axis says why.
func TestAnalysisTablesCoverEveryAnalysisWrite(t *testing.T) {
	s := mustOpenMemory(t)
	schemaHas := func(tbl string) bool {
		var exists int
		if err := s.db.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = ?`, tbl).Scan(&exists); err != nil {
			t.Fatalf("schema probe for %s: %v", tbl, err)
		}
		return exists > 0
	}
	for _, tbl := range analysisComputeWrites {
		if !schemaHas(tbl) {
			t.Errorf("table %q is written by analytics.Compute but is not in the schema — the pin's list is stale", tbl)
		}
		c, ok := tableClasses[tbl]
		switch {
		case !ok || len(c.Producers) == 0:
			t.Errorf("table %q is written by analytics.Compute but has no Producers in tableClasses — name the derivation that writes it", tbl)
		case c.RuleAxis && !c.Readable:
			t.Errorf("analysis table %q is not metric-readable — no touched set can ever hold it, so the rule axis can never fire", tbl)
		case !c.RuleAxis && strings.TrimSpace(c.Reason) == "":
			t.Errorf("table %q is written by analytics.Compute, is off the rule axis, and has no reason — say why it needs no rule axis", tbl)
		}
	}
	for name, c := range tableClasses {
		if len(c.Producers) > 0 && !slices.Contains(analysisComputeWrites, name) {
			t.Errorf("tableClasses gives %q Producers %v, but analytics.Compute does not write it — extend analysisComputeWrites or drop the producer", name, c.Producers)
		}
	}
	// The vocabulary itself must be real tables too (a renamed analysis table
	// would make analysisTouchedExpr test for a name nothing stores).
	for _, tbl := range analysisTables {
		if !schemaHas(tbl) {
			t.Errorf("analysisTables names %q, which is not a table in the schema", tbl)
		}
	}
	if len(analysisComputeWrites) < 12 || len(analysisTables) < 8 {
		t.Fatalf("analysisComputeWrites = %d, analysisTables = %d — the hand lists are shorter than the shipped writers", len(analysisComputeWrites), len(analysisTables))
	}
}

// TestMatchBoundChangeLeavesOtherMatchesFresh (c): a change to one match marks
// only the match-bound dependent's rows for that match. Other matches stay
// readable and fresh.
func TestMatchBoundChangeLeavesOtherMatchesFresh(t *testing.T) {
	s := mustOpenMemory(t)
	cfg, err := s.GetConfig()
	if err != nil {
		t.Fatalf("GetConfig: %v", err)
	}
	live := cfg.RuleVersion
	m1 := seedReadyMatch(t, s, "scope-c1")
	m2 := seedReadyMatch(t, s, "scope-c2")
	x := touchedMetric(t, s, "match_source", "match", rawMatchExpr, []string{"events"})
	d := touchedMetric(t, s, "match_dependent", "match", rawMatchExpr, []string{"events"}, "match_source")

	row := []RawMetricRow{{SubjectKey: "", Dim: "", Value: ptrFloat(1)}}
	for _, mid := range []int64{m1, m2} {
		if err := s.ReplaceRawMetricValues(x.ID, x.Version, live, RawScope{MatchID: mid}, row); err != nil {
			t.Fatalf("source run %d: %v", mid, err)
		}
		if err := s.ReplaceRawMetricValues(d.ID, d.Version, live, RawScope{MatchID: mid}, row); err != nil {
			t.Fatalf("dependent run %d: %v", mid, err)
		}
	}
	if c := coverageOf(t, s, d.ID, live); c.Behind {
		t.Fatalf("dependent after its runs = %+v, want fresh", c)
	}

	// The source changes for match 1 only.
	if err := s.ReplaceRawMetricValues(x.ID, x.Version, live, RawScope{MatchID: m1}, row); err != nil {
		t.Fatalf("source change: %v", err)
	}
	if c := coverageOf(t, s, d.ID, live); !c.Behind {
		t.Errorf("dependent after a match-1 change = %+v, want behind", c)
	}
	if rows, _ := s.GetMetricValuesForMatch(m2, []int64{d.ID}); len(rows) != 1 {
		t.Errorf("match 2's dependent rows = %d, want 1 (fresh)", len(rows))
	}
	if rows, _ := s.GetMetricValuesForMatch(m1, []int64{d.ID}); len(rows) != 0 {
		t.Errorf("match 1's dependent rows = %d, want 0 (stale rows hidden)", len(rows))
	}
	// Re-running the dependent for match 1 closes the gap.
	if err := s.ReplaceRawMetricValues(d.ID, d.Version, live, RawScope{MatchID: m1}, row); err != nil {
		t.Fatalf("dependent rerun: %v", err)
	}
	if c := coverageOf(t, s, d.ID, live); c.Behind {
		t.Errorf("dependent after its match-1 rerun = %+v, want fresh", c)
	}
}

// TestPlayerBoundChangeLeavesOtherPlayersFresh (d): a change to one player
// marks only that player's rows of a player-bound dependent.
func TestPlayerBoundChangeLeavesOtherPlayersFresh(t *testing.T) {
	s := mustOpenMemory(t)
	cfg, err := s.GetConfig()
	if err != nil {
		t.Fatalf("GetConfig: %v", err)
	}
	live := cfg.RuleVersion
	const p1, p2 = "76561198000000001", "76561198000000002"
	x := touchedMetric(t, s, "player_source", "profile", rawSteamExpr, []string{"events"})
	d := touchedMetric(t, s, "player_dependent", "profile", rawSteamExpr, []string{"events"}, "player_source")

	row := []RawMetricRow{{SubjectKey: "", Dim: "", Value: ptrFloat(1)}}
	for _, p := range []string{p1, p2} {
		if err := s.ReplaceRawMetricValues(x.ID, x.Version, live, RawScope{SteamID: p}, row); err != nil {
			t.Fatalf("source run: %v", err)
		}
		own := []RawMetricRow{{SubjectKey: p, Dim: "", Value: ptrFloat(2)}}
		if err := s.ReplaceRawMetricValues(d.ID, d.Version, live, RawScope{SteamID: p}, own); err != nil {
			t.Fatalf("dependent run: %v", err)
		}
	}

	if err := s.ReplaceRawMetricValues(x.ID, x.Version, live, RawScope{SteamID: p1}, row); err != nil {
		t.Fatalf("source change: %v", err)
	}
	// No ready match means no player unit to enumerate, so the freshness
	// observable here is the read surface: player 1's stale rows are hidden
	// and player 2's stay visible.
	if rows, _ := s.GetMetricValuesForPlayer(p2, []int64{d.ID}); len(rows) != 1 {
		t.Errorf("player 2's dependent rows = %d, want 1 (fresh)", len(rows))
	}
	if rows, _ := s.GetMetricValuesForPlayer(p1, []int64{d.ID}); len(rows) != 0 {
		t.Errorf("player 1's dependent rows = %d, want 0 (stale rows hidden)", len(rows))
	}
}

// TestUnboundDependentFollowsOnlyTheLibraryChange (e): a dependent with no
// binds reads only its dependency's LIBRARY unit (refScopeSQL's default
// scope), so a match-unit change its reference cannot read leaves it fresh —
// the pairing rule (RefPairReads) skips it — while the dependency's
// library-unit change marks it behind.
func TestUnboundDependentFollowsOnlyTheLibraryChange(t *testing.T) {
	s := mustOpenMemory(t)
	cfg, err := s.GetConfig()
	if err != nil {
		t.Fatalf("GetConfig: %v", err)
	}
	live := cfg.RuleVersion
	m1 := seedReadyMatch(t, s, "scope-e")
	x := touchedMetric(t, s, "unit_source", "match", rawMatchExpr, []string{"events"})
	d := touchedMetric(t, s, "library_dependent", "match", rawLibExpr, []string{"events"}, "unit_source")

	row := []RawMetricRow{{SubjectKey: "", Dim: "", Value: ptrFloat(1)}}
	if err := s.ReplaceRawMetricValues(x.ID, x.Version, live, RawScope{MatchID: m1}, row); err != nil {
		t.Fatalf("source run: %v", err)
	}
	// The dependency's first run is itself a change to its unit, so the
	// dependent is read at its version after that run, as a read does.
	if err := s.ReplaceRawMetricValues(x.ID, x.Version, live, RawScope{MatchID: m1}, row); err != nil {
		t.Fatalf("source run: %v", err)
	}
	if err := s.ReplaceRawMetricValues(d.ID, currentVersion(t, s, d.ID), live, RawScope{}, row); err != nil {
		t.Fatalf("dependent run: %v", err)
	}
	if c := coverageOf(t, s, d.ID, live); c.Behind || c.FreshRows != 1 {
		t.Fatalf("dependent after its run = %+v, want fresh", c)
	}
	// The source's MATCH-unit change is not readable by a reference that
	// binds nothing (it reads the library unit), so the dependent stays
	// fresh instead of taking a needless whole bump.
	if err := s.ReplaceRawMetricValues(x.ID, x.Version, live, RawScope{MatchID: m1}, row); err != nil {
		t.Fatalf("source change: %v", err)
	}
	if c := coverageOf(t, s, d.ID, live); c.Behind {
		t.Errorf("unbound dependent after a match-unit change = %+v, want fresh (its reference cannot read it)", c)
	}

	// A dependency's LIBRARY-unit change reaches an unbound dependent: its
	// version bumps, so every one of its rows reads behind.
	lib := touchedMetric(t, s, "library_source", "profile", rawLibExpr, []string{"events"})
	e := touchedMetric(t, s, "library_follow", "profile", rawLibExpr, []string{"events"}, "library_source")
	if err := s.ReplaceRawMetricValues(lib.ID, lib.Version, live, RawScope{}, row); err != nil {
		t.Fatalf("library source run: %v", err)
	}
	if err := s.ReplaceRawMetricValues(e.ID, currentVersion(t, s, e.ID), live, RawScope{}, row); err != nil {
		t.Fatalf("library dependent run: %v", err)
	}
	if c := coverageOf(t, s, e.ID, live); c.Behind || c.FreshRows != 1 {
		t.Fatalf("library dependent after its run = %+v, want fresh", c)
	}
	if err := s.ReplaceRawMetricValues(lib.ID, lib.Version, live, RawScope{}, row); err != nil {
		t.Fatalf("library source change: %v", err)
	}
	if c := coverageOf(t, s, e.ID, live); !c.Behind || c.FreshRows != 0 {
		t.Errorf("unbound dependent after a library change = %+v, want behind with its rows hidden", c)
	}
}

// TestCareerRebuildInvalidatesOnlyChangedPlayers: a per-player career metric
// keeps the values of players the rebuild did not touch.
func TestCareerRebuildInvalidatesOnlyChangedPlayers(t *testing.T) {
	s := mustOpenMemory(t)
	cfg, err := s.GetConfig()
	if err != nil {
		t.Fatalf("GetConfig: %v", err)
	}
	live := cfg.RuleVersion
	const p1, p2 = "76561198000000001", "76561198000000002"
	career := touchedMetric(t, s, "career_player", "profile", rawSteamExpr, []string{"events"})
	for _, p := range []string{p1, p2} {
		own := []RawMetricRow{{SubjectKey: p, Dim: "", Value: ptrFloat(1)}}
		if err := s.ReplaceRawMetricValues(career.ID, career.Version, live, RawScope{SteamID: p}, own); err != nil {
			t.Fatalf("run: %v", err)
		}
	}
	if err := s.RebuildCareerFor([]string{p1}); err != nil {
		t.Fatalf("RebuildCareerFor: %v", err)
	}
	if rows, _ := s.GetMetricValuesForPlayer(p2, []int64{career.ID}); len(rows) != 1 {
		t.Errorf("untouched player's career rows = %d, want 1", len(rows))
	}
	if rows, _ := s.GetMetricValuesForPlayer(p1, []int64{career.ID}); len(rows) != 0 {
		t.Errorf("changed player's career rows = %d, want 0", len(rows))
	}
}

func ptrFloat(v float64) *float64 { return &v }

// storedStamps reads a metric's stored metric_version for every round of one
// match (match 0 = the career/map/library bucket's scope_round 0 rows), from
// BOTH stores: the mark stamps values and run records alike.
func storedStamps(t *testing.T, s *Store, metricID, matchID int64) (values, runs map[int]int) {
	t.Helper()
	read := func(table string) map[int]int {
		t.Helper()
		out := map[int]int{}
		rows, err := s.db.Query(`SELECT scope_round, metric_version FROM `+table+` WHERE metric_id = ? AND match_id = ?`, metricID, matchID)
		if err != nil {
			t.Fatalf("read %s: %v", table, err)
		}
		defer rows.Close()
		for rows.Next() {
			var r, v int
			if err := rows.Scan(&r, &v); err != nil {
				t.Fatalf("scan %s: %v", table, err)
			}
			out[r] = v
		}
		if err := rows.Err(); err != nil {
			t.Fatalf("scan %s: %v", table, err)
		}
		return out
	}
	return read("metric_values"), read("metric_runs")
}

// rawRoundExpr is the round-grain fixture statement: it binds :match_id and
// :round, so its reference shape is the round shape.
const rawRoundExpr = "SELECT '' AS subject_key, '' AS dim, COUNT(*) AS value FROM rounds WHERE match_id = :match_id AND number = :round"

// (f) A change that names ONE round marks only that round's rows of a
// round-bound dependent: the dependent's other rounds of the same match keep
// their fresh stamps, in both stores. A change that names no round (the
// ordinary match-unit write) still marks every round of the match. The stamps
// are read straight from metric_values / metric_runs — the mark itself, not
// the read that hides a behind row.
func TestRoundUnitChangeLeavesOtherRoundsFresh(t *testing.T) {
	s := mustOpenMemory(t)
	cfg, err := s.GetConfig()
	if err != nil {
		t.Fatalf("GetConfig: %v", err)
	}
	live := cfg.RuleVersion
	m1 := seedReadyMatch(t, s, "scope-round")
	x := touchedMetric(t, s, "round_source", "match", rawMatchExpr, []string{"events"})
	d := touchedMetric(t, s, "round_dependent", "match", rawRoundExpr, []string{"events"}, "round_source")
	xv, dv := currentVersion(t, s, x.ID), currentVersion(t, s, d.ID)

	row := []RawMetricRow{{SubjectKey: "", Dim: "", Value: ptrFloat(1)}}
	for r := 1; r <= 3; r++ {
		if err := s.ReplaceRawMetricValues(d.ID, dv, live, RawScope{MatchID: m1, Round: r}, row); err != nil {
			t.Fatalf("dependent round %d run: %v", r, err)
		}
	}

	// The source's data changes for round 2 only.
	if err := s.ReplaceRawMetricValues(x.ID, xv, live, RawScope{MatchID: m1, Round: 2}, row); err != nil {
		t.Fatalf("source round-2 change: %v", err)
	}
	values, runs := storedStamps(t, s, d.ID, m1)
	for _, r := range []int{1, 2, 3} {
		want := dv
		if r == 2 {
			want = 0
		}
		if values[r] != want {
			t.Errorf("round %d value stamp = %d, want %d (a round-2 change marks round 2 only)", r, values[r], want)
		}
		if runs[r] != want {
			t.Errorf("round %d run stamp = %d, want %d (a round-2 change marks round 2 only)", r, runs[r], want)
		}
	}

	// A change that names no round is the match-unit write: every round of
	// the match goes behind.
	if err := s.ReplaceRawMetricValues(x.ID, xv, live, RawScope{MatchID: m1}, row); err != nil {
		t.Fatalf("source match change: %v", err)
	}
	values, runs = storedStamps(t, s, d.ID, m1)
	for _, r := range []int{1, 2, 3} {
		if values[r] != 0 || runs[r] != 0 {
			t.Errorf("round %d after the match-unit change = value %d / run %d, want both stamped 0", r, values[r], runs[r])
		}
	}
}

// (g) A change that names one round carries the ROUND unit shape only
// (changeUnitShapes narrows {MatchID, Round} to {Round}), so it does not
// reach a map-bound dependent — the map's pool of matches did not move with
// one round. The same source's match-unit change DOES reach it (the match is
// in the map's pool), and that contrast is what pins the narrowing: a
// fall-back to {Match} for a round change would mark the map unit below and
// fail the first assertion.
func TestRoundUnitChangeDoesNotReachMapDependent(t *testing.T) {
	s := mustOpenMemory(t)
	cfg, err := s.GetConfig()
	if err != nil {
		t.Fatalf("GetConfig: %v", err)
	}
	live := cfg.RuleVersion
	m1 := seedReadyMatch(t, s, "scope-map-round")
	// Name the match's map, so the match-unit change below can name the map
	// unit precisely (a blank map would fall through to the whole bump).
	if _, err := s.db.Exec(`UPDATE matches SET map = 'de_scope' WHERE id = ?`, m1); err != nil {
		t.Fatalf("set the match's map: %v", err)
	}
	x := touchedMetric(t, s, "map_pool_source", "match", rawMatchExpr, []string{"events"})
	dm := touchedMetric(t, s, "map_pool_dependent", "match",
		"SELECT '' AS subject_key, '' AS dim, COUNT(*) AS value FROM matches WHERE status = 'ready' AND map = :map_name",
		[]string{"events"}, "map_pool_source")
	xv, dmv := currentVersion(t, s, x.ID), currentVersion(t, s, dm.ID)

	row := []RawMetricRow{{SubjectKey: "", Dim: "", Value: ptrFloat(1)}}
	if err := s.ReplaceRawMetricValues(dm.ID, dmv, live, RawScope{Map: "de_scope"}, row); err != nil {
		t.Fatalf("map unit run: %v", err)
	}
	if c := coverageOf(t, s, dm.ID, live); c.Behind {
		t.Fatalf("map dependent after its run = %+v, want fresh", c)
	}

	// The round-unit change must not move the map unit.
	if err := s.ReplaceRawMetricValues(x.ID, xv, live, RawScope{MatchID: m1, Round: 2}, row); err != nil {
		t.Fatalf("source round change: %v", err)
	}
	if c := coverageOf(t, s, dm.ID, live); c.Behind {
		t.Errorf("map dependent after a ROUND-unit change = %+v, want fresh (a round change carries no map)", c)
	}

	// The match-unit change reaches it: the match names its map.
	if err := s.ReplaceRawMetricValues(x.ID, xv, live, RawScope{MatchID: m1}, row); err != nil {
		t.Fatalf("source match change: %v", err)
	}
	if c := coverageOf(t, s, dm.ID, live); !c.Behind {
		t.Errorf("map dependent after a MATCH-unit change = %+v, want behind", c)
	}
}

// currentVersion reads a metric's version as the store holds it now.
func currentVersion(t *testing.T, s *Store, id int64) int {
	t.Helper()
	m, err := s.GetMetric(id)
	if err != nil {
		t.Fatalf("GetMetric(%d): %v", id, err)
	}
	return m.Version
}
