package metrics

import (
	"fmt"
	"math"
	"testing"
)

// The round-grain scoreline, kill total and side money mean (2026-11-28: the
// Match round detail reads them as metrics, never a view aggregate). Each
// statement runs through the sweep's own unit on the synthetic corpus and every
// stored (match, round) value is compared with an independent oracle written
// directly against the rounds, events and round_economy tables.

func TestRoundScoreThroughMatchesOracle(t *testing.T) {
	st := seededStore(t)
	m, err := st.GetMetricByName("raw_round_score_through")
	if err != nil {
		t.Fatalf("GetMetricByName: %v", err)
	}
	if err := runRawMetric(t.Context(), st, m, 0); err != nil {
		t.Fatalf("runRawMetric: %v", err)
	}
	keys, err := st.ReadyRounds()
	if err != nil {
		t.Fatalf("ReadyRounds: %v", err)
	}
	checked := 0
	for _, k := range keys {
		// Oracle: counted rounds 1..round, wins per side, ties and unknown winners to neither.
		orc, err := st.RunReadOnly(
			`SELECT winner, COUNT(*) FROM rounds WHERE match_id = ? AND number >= 1 AND number <= ? GROUP BY winner`,
			[]any{k.MatchID, k.Round}, 10, 5000)
		if err != nil {
			t.Fatalf("oracle (match %d round %d): %v", k.MatchID, k.Round, err)
		}
		want := map[string]float64{"ct": 0, "t": 0}
		for _, r := range orc.Rows {
			if w, _ := r[0].(string); w == "ct" || w == "t" {
				want[w] = toFloat(r[1])
			}
		}
		stored, err := st.RunReadOnly(
			`SELECT subject_key, value FROM metric_values WHERE metric_id = ? AND match_id = ? AND scope_round = ? AND scope_steam_id = ''`,
			[]any{m.ID, k.MatchID, k.Round}, 10, 5000)
		if err != nil {
			t.Fatalf("read stored (match %d round %d): %v", k.MatchID, k.Round, err)
		}
		if len(stored.Rows) != 2 {
			t.Fatalf("match %d round %d: %d stored rows, want 2 (ct and t)", k.MatchID, k.Round, len(stored.Rows))
		}
		for _, r := range stored.Rows {
			side, _ := r[0].(string)
			if r[1] == nil {
				t.Errorf("match %d round %d side %s: NULL score, want %v", k.MatchID, k.Round, side, want[side])
				continue
			}
			if got := toFloat(r[1]); got != want[side] {
				t.Errorf("match %d round %d side %s: stored %v, oracle %v", k.MatchID, k.Round, side, got, want[side])
			}
		}
		checked++
	}
	if checked == 0 {
		t.Fatal("the synthetic corpus has no ready rounds")
	}
}

func TestRoundKillTotalMatchesOracle(t *testing.T) {
	st := seededStore(t)
	m, err := st.GetMetricByName("raw_round_kills_total")
	if err != nil {
		t.Fatalf("GetMetricByName: %v", err)
	}
	if err := runRawMetric(t.Context(), st, m, 0); err != nil {
		t.Fatalf("runRawMetric: %v", err)
	}
	keys, err := st.ReadyRounds()
	if err != nil {
		t.Fatalf("ReadyRounds: %v", err)
	}
	checked := 0
	for _, k := range keys {
		orc, err := st.RunReadOnly(
			`SELECT COUNT(*) FROM events WHERE match_id = ? AND round = ? AND kind = 'kill'`,
			[]any{k.MatchID, k.Round}, 1, 5000)
		if err != nil {
			t.Fatalf("oracle (match %d round %d): %v", k.MatchID, k.Round, err)
		}
		want := toFloat(orc.Rows[0][0])
		stored, err := st.RunReadOnly(
			`SELECT value FROM metric_values WHERE metric_id = ? AND match_id = ? AND scope_round = ? AND scope_steam_id = ''`,
			[]any{m.ID, k.MatchID, k.Round}, 10, 5000)
		if err != nil {
			t.Fatalf("read stored (match %d round %d): %v", k.MatchID, k.Round, err)
		}
		if len(stored.Rows) != 1 || stored.Rows[0][0] == nil {
			t.Fatalf("match %d round %d: stored rows %v, want one non-NULL total", k.MatchID, k.Round, stored.Rows)
		}
		if got := toFloat(stored.Rows[0][0]); got != want {
			t.Errorf("match %d round %d: stored kill total %v, oracle %v", k.MatchID, k.Round, got, want)
		}
		checked++
	}
	if checked == 0 {
		t.Fatal("the synthetic corpus has no ready rounds")
	}
}

func TestRoundSideMoneyMeanMatchesOracle(t *testing.T) {
	st := seededStore(t)
	m, err := st.GetMetricByName("raw_round_side_money_mean")
	if err != nil {
		t.Fatalf("GetMetricByName: %v", err)
	}
	if err := runRawMetric(t.Context(), st, m, 0); err != nil {
		t.Fatalf("runRawMetric: %v", err)
	}
	keys, err := st.ReadyRounds()
	if err != nil {
		t.Fatalf("ReadyRounds: %v", err)
	}
	checked := 0
	for _, k := range keys {
		orc, err := st.RunReadOnly(
			`SELECT side, money_sampled_sum, money_samples FROM round_economy WHERE match_id = ? AND round = ?`,
			[]any{k.MatchID, k.Round}, 10, 5000)
		if err != nil {
			t.Fatalf("oracle (match %d round %d): %v", k.MatchID, k.Round, err)
		}
		stored, err := st.RunReadOnly(
			`SELECT subject_key, value FROM metric_values WHERE metric_id = ? AND match_id = ? AND scope_round = ? AND scope_steam_id = ''`,
			[]any{m.ID, k.MatchID, k.Round}, 10, 5000)
		if err != nil {
			t.Fatalf("read stored (match %d round %d): %v", k.MatchID, k.Round, err)
		}
		got := map[string]any{}
		for _, r := range stored.Rows {
			got[fmt.Sprint(r[0])] = r[1]
		}
		for _, r := range orc.Rows {
			side := fmt.Sprint(r[0])
			samples := toFloat(r[2])
			if samples <= 0 {
				continue
			}
			want := toFloat(r[1]) / samples
			if got[side] == nil {
				t.Errorf("match %d round %d side %s: NULL mean, oracle %v", k.MatchID, k.Round, side, want)
				continue
			}
			if v := toFloat(got[side]); math.Abs(v-want) > 1e-9 {
				t.Errorf("match %d round %d side %s: stored mean %v, oracle %v", k.MatchID, k.Round, side, v, want)
			}
			checked++
		}
	}
	if checked == 0 {
		t.Fatal("no side-rounds with money samples were compared")
	}
}
