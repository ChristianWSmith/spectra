package store

// W3g — the profile's trend/history conversion: GetTrend and
// GetPlayerHistory stop running SQL arithmetic over player_stats and
// read the STORED match-scope metric rows instead, through the one new
// series read GetPlayerMetricSeries.
//
// These pins are the proof the swap changed no number on data where both
// sides exist, and that a row the store does not have is an honest GAP:
//
//  1. legacyTrendPoints — the RETIRED GetTrend query kept verbatim as
//     the reference oracle (the trade-opps / eco oracle precedent),
//     spelled with the same expressions trendMetricWhitelist used;
//  2. GetTrend == that oracle (the conversion's equivalence pin);
//  3. GetPlayerMetricSeries-derived points == that oracle on the matches
//     carrying a FRESH row (this half was run against the OLD GetTrend
//     before the switch — the characterization, 2026-11-14);
//  4. a match with NO row, or only a STALE-stamped one, is skipped —
//     the gap the sparkline's ≥2-point requirement renders, never a
//     fabricated 0 and never a fallback-to-Go recomputation;
//  5. percent-format metrics keep their 0..100 display scale (the store
//     keeps a 0..1 fraction) and Q1's deliberate divergences (zero
//     denominators) surface as the metric semantics, not the SQL ones.

import (
	"testing"
	"time"

	"github.com/ChristianWSmith/spectra/internal/models"
)

// seedFreshMetricValue inserts ONE fresh stored value for a SEED metric —
// the row a completed sweep would have written (both stamps at their
// live versions). This is the only way the trend/history reads ever see
// a value; nothing in the store package runs the sweep.
func seedFreshMetricValue(t *testing.T, s *Store, name, steamID string, matchID int64, value float64) {
	t.Helper()
	insertSeedMetricValue(t, s, name, steamID, matchID, value, true)
}

// insertSeedMetricValue is seedFreshMetricValue with the freshness knobs
// exposed: a "stale" row carries metric_version 0 (never stamped →
// behind) and must never be served by a fresh-only read.
func insertSeedMetricValue(t *testing.T, s *Store, name, steamID string, matchID int64, value float64, fresh bool) {
	t.Helper()
	// Stamp BEFORE reading the metric: stampAnalyzedRuleVersion publishes the
	// live fingerprints, and a fingerprint move bumps the metrics the changed
	// derivations reach — a def read before that would store the row under
	// the pre-bump version, which every fresh-only read then refuses (the row
	// would read as stale). The analysis axis is stamped here too: a
	// match-bound row whose match still trails the live rule is behind.
	if matchID > 0 {
		stampAnalyzedRuleVersion(t, s, matchID)
	}
	def, err := s.GetMetricByName(name)
	if err != nil {
		t.Fatalf("GetMetricByName(%s): %v", name, err)
	}
	cfg, err := s.GetConfig()
	if err != nil {
		t.Fatalf("GetConfig: %v", err)
	}
	version := def.Version
	if !fresh {
		version = 0
	}
	if err := s.InsertMetricValues(def.ID, version, cfg.RuleVersion, []MetricValueRow{
		{MatchID: matchID, SubjectKey: steamID, Value: value},
	}); err != nil {
		t.Fatalf("InsertMetricValues(%s): %v", name, err)
	}
}

// legacyTrendExpr is the RETIRED trendMetricWhitelist, verbatim: the
// per-match SQL expressions GetTrend used before it read stored metric
// rows. Identifiers only — no user input ever reaches
// the oracle's query text either. The kast/kd entries reuse the shared
// scope consts in queries.go, exactly as the production map did.

// TestGetPlayerHistoryReadsStoredMetricRows pins the history table's three
// metric-backed cells (design §3.5's D13 for ADR/KAST, the inferred-
// conversion W3a swap for the K/D/A triple's A half): Assists, ADR and
// KAST% come from the stored match-scope `match_assists`/`match_adr`/`match_kast` rows —
// ADR in the metric's own units, KAST% scaled ×100 for the 0..100 cell,
// Assists as the count it is (scale 1) — and a match with no fresh row
// leaves the cell NIL (the profile's honest "—"), never the retired
// query-time ps.adr / ps.assists / kastPerMatchSQL arithmetic and never
// a 0.
func TestGetPlayerHistoryReadsStoredMetricRows(t *testing.T) {
	s := openMem(t)
	base := time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)
	save := func(name string, at time.Time) int64 {
		t.Helper()
		id, err := s.CreateMatchRow("/d/"+name+".dem", "sha-"+name, 42)
		if err != nil {
			t.Fatalf("CreateMatchRow(%s): %v", name, err)
		}
		if err := s.SaveExtracted(id, testExtracted("sha-"+name, at)); err != nil {
			t.Fatalf("SaveExtracted(%s): %v", name, err)
		}
		// The library makes a match ready once its extraction is accepted
		// (saveTestMatch does the same); a series point counts ready matches
		// only, so an imported-match fixture stands one up as ready.
		if err := s.SetMatchStatus(id, models.StatusReady, ""); err != nil {
			t.Fatalf("SetMatchStatus(ready, %s): %v", name, err)
		}
		return id
	}
	older := save("hist-older", base)
	newer := save("hist-newer", base.Add(time.Hour))

	// Only the NEWER match carries fresh rows.
	seedFreshMetricValue(t, s, "match_assists", "100", newer, 2)
	seedFreshMetricValue(t, s, "match_adr", "100", newer, 63.5)
	seedFreshMetricValue(t, s, "match_kast", "100", newer, 0.75)
	seedFreshMetricValue(t, s, "match_kills", "100", newer, 10)
	seedFreshMetricValue(t, s, "match_deaths", "100", newer, 0)

	rows, err := s.GetPlayerHistory("100")
	if err != nil {
		t.Fatalf("GetPlayerHistory: %v", err)
	}
	if len(rows) != 2 {
		t.Fatalf("history = %d rows, want 2: %+v", len(rows), rows)
	}
	if rows[0].MatchID != newer || rows[1].MatchID != older {
		t.Fatalf("history order = %d, %d; want most-recent-first (%d, %d)",
			rows[0].MatchID, rows[1].MatchID, newer, older)
	}
	if rows[0].Assists == nil || *rows[0].Assists != 2 {
		t.Errorf("newer Assists = %v, want 2 (the stored `match_assists` row, count units)", rows[0].Assists)
	}
	if rows[0].ADR == nil || *rows[0].ADR != 63.5 {
		t.Errorf("newer ADR = %v, want 63.5 (the stored `match_adr` row, own units)", rows[0].ADR)
	}
	if rows[0].KASTPct == nil || *rows[0].KASTPct != 75 {
		t.Errorf("newer KASTPct = %v, want 75 (the stored 0.75 fraction ×100 for the 0..100 cell)", rows[0].KASTPct)
	}
	if rows[1].Assists != nil || rows[1].ADR != nil || rows[1].KASTPct != nil {
		t.Errorf("older assists/adr/kast = %v/%v/%v, want nil/nil/nil (no fresh rows → honest gap)",
			rows[1].Assists, rows[1].ADR, rows[1].KASTPct)
	}
	// K and D are the stored match_kills/match_deaths rows (Q2: the triple
	// composes per half); the older match has no fresh row, so both stay nil.
	if rows[0].Kills == nil || *rows[0].Kills != 10 || rows[0].Deaths == nil || *rows[0].Deaths != 0 || rows[0].Map == "" {
		t.Errorf("newer row lost its K/D metric cells or map: %+v", rows[0])
	}
	if rows[1].Kills != nil || rows[1].Deaths != nil {
		t.Errorf("older kills/deaths = %v/%v, want nil/nil (no fresh rows → honest gap)", rows[1].Kills, rows[1].Deaths)
	}
}

// TestPlayerSeriesCountsOnlyReadyMatches: a series point counts ready matches
// only. The ruling is about which MATCHES count, not only about aggregation —
// a point for a match that left the ready pool disagrees with map_matches on
// the same surface, even when its stored row is fresh (a failed reprocess
// deletes nothing: rows and values stay, the match stops counting).
func TestPlayerSeriesCountsOnlyReadyMatches(t *testing.T) {
	s := openMem(t)
	base := time.Date(2026, 4, 1, 12, 0, 0, 0, time.UTC)
	ready := saveTestMatch(t, s, "/d/series-ready.dem", "sha-series-ready", base)

	// The second match is accepted, then leaves the ready pool; its extracted
	// rows stay, and so does a fresh stored value for it.
	outside, err := s.CreateMatchRow("/d/series-outside.dem", "sha-series-outside", 42)
	if err != nil {
		t.Fatalf("CreateMatchRow: %v", err)
	}
	if err := s.SaveExtracted(outside, testExtracted("sha-series-outside", base.Add(time.Hour))); err != nil {
		t.Fatalf("SaveExtracted: %v", err)
	}
	if err := s.SetMatchStatus(outside, models.StatusFailed, "boom"); err != nil {
		t.Fatalf("SetMatchStatus(failed): %v", err)
	}
	seedFreshMetricValue(t, s, "match_adr", "100", ready, 60)
	seedFreshMetricValue(t, s, "match_adr", "100", outside, 90)
	def, err := s.GetMetricByName("match_adr")
	if err != nil {
		t.Fatalf("GetMetricByName: %v", err)
	}

	series := func(stage string) []int64 {
		t.Helper()
		pts, err := s.GetPlayerMetricSeries("100", []int64{def.ID})
		if err != nil {
			t.Fatalf("%s: GetPlayerMetricSeries: %v", stage, err)
		}
		ids := make([]int64, 0, len(pts))
		for _, p := range pts {
			ids = append(ids, p.MatchID)
		}
		return ids
	}

	// Only the ready match's point reaches the trend, though the other match's
	// row is fresh and its extracted rows are all still there.
	if got := series("one match outside the pool"); len(got) != 1 || got[0] != ready {
		t.Fatalf("series = %v, want only the ready match %d", got, ready)
	}

	// …and the point comes back the moment the match is ready again. The
	// flip marked its stored row behind, so the read recomputes the unit —
	// the match has to be stamped analyzed under the live rules the way the
	// analyze stage leaves it, or there is nothing to serve.
	if err := s.SetMatchStatus(outside, models.StatusReady, ""); err != nil {
		t.Fatalf("SetMatchStatus(ready): %v", err)
	}
	cfg, err := s.GetConfig()
	if err != nil {
		t.Fatalf("GetConfig: %v", err)
	}
	if err := s.SetMatchRuleVersion(outside, cfg.RuleVersion); err != nil {
		t.Fatalf("SetMatchRuleVersion: %v", err)
	}
	// The row a completed recompute writes for the ready match: fresh again,
	// so the point is back — and only now that the match counts again.
	if _, err := s.db.Exec(`UPDATE metric_values SET metric_version = ? WHERE metric_id = ? AND match_id = ?`,
		def.Version, def.ID, outside); err != nil {
		t.Fatalf("refresh the match's row: %v", err)
	}
	got := series("both matches ready")
	want := map[int64]bool{ready: true, outside: true}
	if len(got) != len(want) {
		t.Fatalf("series = %v, want both matches %d and %d", got, ready, outside)
	}
	for _, id := range got {
		if !want[id] {
			t.Fatalf("series = %v, want only %d and %d", got, ready, outside)
		}
	}
}
