package main

import (
	"testing"

	"github.com/ChristianWSmith/spectra/internal/analytics"
	"github.com/ChristianWSmith/spectra/internal/metrics"
	"github.com/ChristianWSmith/spectra/internal/models"
)

// The ANALYSIS AXIS of metric freshness: a match-bound metric that reads an
// analysis table is fresh only while the match it was computed from carries
// analyzed_rule_version at the live rule version. A rules save bumps the
// generation and the recompute follows; until the match's analysis lands,
// every analysis-dependent number for it reads behind — never the pre-edit
// number stamped fresh. A fact-only metric is exempt: nothing it reads was
// computed under the rules.
//
// The three metrics pin the three cases a rules save creates: a table the
// edit REACHES (marked behind by the save), a table it does NOT reach (only
// its rule stamp moves — the case the axis alone decides), and a fact-only
// metric (unaffected by both).
func TestMatchMetricReadsBehindUntilItsAnalysisLands(t *testing.T) {
	f := newSeededFixture(t)
	metrics.InstallReadGate(f.st)
	matchID := readyMatchIDs(t, f.st)[0]

	marked := f.save(t, models.MetricRow{Name: "analysis_axis_reached",
		Expr: "SELECT '' AS subject_key, '' AS dim, COUNT(*) AS value FROM player_round_stats WHERE match_id = :match_id"})
	unreached := f.save(t, models.MetricRow{Name: "analysis_axis_unreached",
		Expr: "SELECT '' AS subject_key, '' AS dim, COUNT(*) AS value FROM utility_events WHERE match_id = :match_id"})
	facts := f.save(t, models.MetricRow{Name: "analysis_axis_facts",
		Expr: "SELECT '' AS subject_key, '' AS dim, COUNT(*) AS value FROM events WHERE match_id = :match_id"})

	live := func() int {
		t.Helper()
		cfg, err := f.st.GetConfig()
		if err != nil {
			t.Fatalf("GetConfig: %v", err)
		}
		return cfg.RuleVersion
	}
	// served is what the reader gets: the value read runs through the gate,
	// so an empty answer means the unit was refused or is still behind.
	served := func(step string, m models.MetricRow) int {
		t.Helper()
		rows, err := f.st.GetMetricValuesForMatch(matchID, []int64{m.ID})
		if err != nil {
			t.Fatalf("%s: GetMetricValuesForMatch(%s): %v", step, m.Name, err)
		}
		return len(rows)
	}
	fresh := func(step string, m models.MetricRow) bool {
		t.Helper()
		got, err := f.st.MetricFreshForMatch(matchID)
		if err != nil {
			t.Fatalf("%s: MetricFreshForMatch: %v", step, err)
		}
		return got[m.ID] > 0
	}
	eagerCompute(t, f.st)
	for _, m := range []models.MetricRow{marked, unreached, facts} {
		if n := served("baseline", m); n == 0 {
			t.Fatalf("%s served no row at baseline", m.Name)
		}
		if !fresh("baseline", m) {
			t.Fatalf("%s reads behind at baseline", m.Name)
		}
	}

	// A rules save: one value changed, one generation up. The match's
	// analysis stays where it was — the recompute has not run yet.
	cur, err := f.st.GetConfig()
	if err != nil {
		t.Fatalf("GetConfig: %v", err)
	}
	loadouts, err := f.st.GetLoadouts()
	if err != nil {
		t.Fatalf("GetLoadouts: %v", err)
	}
	next := cur
	next.TradeWindowS = cur.TradeWindowS + 1
	next.RuleVersion = cur.RuleVersion + 1
	if _, _, err := setConfigFP(f.st, next, loadouts); err != nil {
		t.Fatalf("SetConfig: %v", err)
	}
	if got := live(); got != next.RuleVersion {
		t.Fatalf("live rule = %d, want %d", got, next.RuleVersion)
	}

	// BEFORE the recompute: both analysis metrics read behind — the one the
	// edit reached and the one only its rule stamp moved — and the value read
	// serves nothing for them. The fact-only metric is untouched.
	// The stamp model: the edit moved the trade window's derivations only, so
	// the reached table's match stamp is stale and it reads behind; the
	// unreached table's derivation (Utility, tick rate only) is still current
	// and its rows keep serving.
	if n := served("before recompute", marked); n != 0 {
		t.Errorf("%s served %d row(s) while its match's analysis is behind, want none", marked.Name, n)
	}
	if fresh("before recompute", marked) {
		t.Errorf("%s reads fresh while its match's analysis is behind", marked.Name)
	}
	if n := served("before recompute", unreached); n == 0 {
		t.Errorf("%s served no row though its derivation did not move", unreached.Name)
	}
	if !fresh("before recompute", unreached) {
		t.Errorf("%s reads behind though its derivation did not move", unreached.Name)
	}
	if n := served("before recompute", facts); n == 0 {
		t.Errorf("the fact-only metric served no row after the rules save, want its row (nothing it reads was computed under the rules)")
	}
	if !fresh("before recompute", facts) {
		t.Errorf("the fact-only metric reads behind after the rules save, want fresh")
	}

	// The recompute: the match's analysis lands at the new generation, and
	// every metric for it reads fresh again — the marked one recomputing on
	// this very read, the unreached one's own stamp already at the live rule.
	in, err := f.st.GetAnalysisInput()
	if err != nil {
		t.Fatalf("GetAnalysisInput: %v", err)
	}
	if err := analytics.Compute(f.st, matchID, analytics.ConfigFrom(in.Config, in.Buy, 0)); err != nil {
		t.Fatalf("Compute: %v", err)
	}
	eagerCompute(t, f.st)
	for _, m := range []models.MetricRow{marked, unreached, facts} {
		if n := served("after recompute", m); n == 0 {
			t.Errorf("%s served no row after the analysis landed", m.Name)
		}
		if !fresh("after recompute", m) {
			t.Errorf("%s reads behind after the analysis landed", m.Name)
		}
	}
}
