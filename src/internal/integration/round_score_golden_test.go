package integration_test

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/analytics"
	"github.com/ChristianWSmith/spectra/internal/metrics"
	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// roundScoreFloat reads a stored numeric value (sqlite returns int64 or float64).
func roundScoreFloat(v any) float64 {
	switch x := v.(type) {
	case int64:
		return float64(x)
	case float64:
		return x
	}
	return 0
}

// TestGoldenRoundScoreLastRoundIsFinalScore: on every golden demo, the team round score of the
// last counted round (match_round_score) equals the match's stored final score, both teams, overtime
// included. The score is by team, so the halftime swap (and any overtime swap) cannot skew it.
// A NULL value (a round whose winner has no known team) fails the test: that is no data, not a score.
func TestGoldenRoundScoreLastRoundIsFinalScore(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping golden-demo parse in -short mode")
	}
	files, err := filepath.Glob("../../../golden/*.dem.zst")
	if err != nil {
		t.Fatalf("glob golden demos: %v", err)
	}
	if len(files) == 0 {
		t.Skip("no golden demos present")
	}
	for _, path := range files {
		name := filepath.Base(path)
		if skip, reason := shouldSkip(path); skip {
			t.Logf("%s: %s", name, reason)
			continue
		}
		m := parseGoldenDemo(t, path)
		st, err := store.Open(filepath.Join(t.TempDir(), "round_score.db"))
		if err != nil {
			t.Fatalf("open store: %v", err)
		}
		id, err := st.CreateMatchRow(path, "sha-"+name, 0)
		if err != nil {
			t.Fatalf("CreateMatchRow: %v", err)
		}
		// The analytics pass alone (runGoldenAnalytics also pins the pistol and hero
		// fixtures, which are not this test's concern).
		if err := st.SaveExtracted(id, m); err != nil {
			t.Fatalf("%s: SaveExtracted: %v", name, err)
		}
		cfg := analytics.ConfigFrom(models.AnalysisConfig{
			TradeWindowS:     5.0,
			TradeOppDistance: store.DefaultConfig.TradeOppDistance,
			VisGridN:         store.DefaultConfig.VisGridN, VisRequired: store.DefaultConfig.VisRequired, VisMinTicks: store.DefaultConfig.VisMinTicks, VisGapTicks: store.DefaultConfig.VisGapTicks, VisMaxDistance: store.DefaultConfig.VisMaxDistance,
		}, defaultBuy(), 0)
		if err := analytics.ComputeContextDeferCareer(context.Background(), st, id, cfg, nil); err != nil {
			t.Fatalf("%s: analytics.ComputeContextDeferCareer: %v", name, err)
		}

		mt, err := st.GetMetricByName("match_round_score")
		if err != nil {
			t.Fatalf("%s: GetMetricByName: %v", name, err)
		}
		if err := metrics.RunRaw(context.Background(), st, mt.ID, mt.Version, mt.RunExpr, store.RawScope{MatchID: id}); err != nil {
			t.Fatalf("%s: RunRaw: %v", name, err)
		}
		res, err := st.RunReadOnly(
			`SELECT subject_key, CAST(dim AS INTEGER), value FROM metric_values WHERE metric_id = ? AND match_id = ? AND scope_round = 0 AND scope_steam_id = '' ORDER BY CAST(dim AS INTEGER)`,
			[]any{mt.ID, id}, 100000, 5000)
		if err != nil {
			t.Fatalf("%s: read stored scores: %v", name, err)
		}
		last := map[string]any{}
		rounds, nulls := map[int]bool{}, 0
		lastRound := 0
		for _, r := range res.Rows {
			n := int(roundScoreFloat(r[1]))
			rounds[n] = true
			if r[2] == nil {
				nulls++
				continue
			}
			if n >= lastRound {
				lastRound = n
				last[r[0].(string)] = r[2]
			}
		}
		final, err := st.RunReadOnly(`SELECT score_ct, score_t FROM matches WHERE id = ?`, []any{id}, 1, 5000)
		if err != nil {
			t.Fatalf("%s: read match scores: %v", name, err)
		}
		counted, err := st.RunReadOnly(`SELECT COUNT(*) FROM rounds WHERE match_id = ? AND number >= 1`, []any{id}, 1, 5000)
		if err != nil {
			t.Fatalf("%s: count rounds: %v", name, err)
		}
		t.Logf("%s: %v counted rounds (%d rounds with a row), final %v-%v, last round %d: ct %v t %v, NULL rows %d",
			name, roundScoreFloat(counted.Rows[0][0]), len(rounds), final.Rows[0][0], final.Rows[0][1], lastRound, last["ct"], last["t"], nulls)
		if nulls > 0 {
			t.Errorf("%s: %d NULL round-score rows: a round's winner has no known team", name, nulls)
		}
		if len(rounds) != int(roundScoreFloat(counted.Rows[0][0])) {
			t.Errorf("%s: %d rounds with a row, want %v counted rounds", name, len(rounds), counted.Rows[0][0])
		}
		if last["ct"] == nil || last["t"] == nil {
			t.Errorf("%s: no last-round score", name)
			continue
		}
		if roundScoreFloat(last["ct"]) != roundScoreFloat(final.Rows[0][0]) || roundScoreFloat(last["t"]) != roundScoreFloat(final.Rows[0][1]) {
			t.Errorf("%s: last round team score ct %v t %v, stored final score %v-%v",
				name, last["ct"], last["t"], final.Rows[0][0], final.Rows[0][1])
		}
	}
}
