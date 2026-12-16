package metrics

import (
	"fmt"
	"testing"
)

// TestMatchRoundSideDeathsMatchesOracle runs match_round_side_deaths on the synthetic corpus and
// compares every stored (match, side, round) value with an independent oracle: the counted deaths
// (kill_credit counts_as_death, the victim being the player) summed over the human players sampled
// on that side in the round. A side with no sampled human in a round has no stored row.
func TestMatchRoundSideDeathsMatchesOracle(t *testing.T) {
	st := seededStore(t)
	m, err := st.GetMetricByName("match_round_side_deaths")
	if err != nil {
		t.Fatalf("GetMetricByName: %v", err)
	}
	stores, err := runRawMetric(t.Context(), st, m)
	if err := finishRawStores(t.Context(), st, stores, err); err != nil {
		t.Fatalf("runRawMetric: %v", err)
	}
	keys, err := st.ReadyRounds()
	if err != nil {
		t.Fatalf("ReadyRounds: %v", err)
	}
	matches := map[int64]bool{}
	for _, k := range keys {
		matches[k.MatchID] = true
	}
	if len(matches) == 0 {
		t.Fatal("the synthetic corpus has no ready matches")
	}
	checked := 0
	for matchID := range matches {
		stored, err := st.RunReadOnly(
			`SELECT subject_key, dim, value FROM metric_values
			 WHERE metric_id = ? AND match_id = ? AND scope_round = 0 AND scope_steam_id = ''`,
			[]any{m.ID, matchID}, 500, 5000,
		)
		if err != nil {
			t.Fatalf("read stored rows (match %d): %v", matchID, err)
		}
		got := map[string]float64{}
		for _, r := range stored.Rows {
			if r[2] == nil {
				t.Errorf("match %d subject %v dim %v: NULL value", matchID, r[0], r[1])
				continue
			}
			got[fmt.Sprintf("%v|%v", r[0], r[1])] = toFloat(r[2])
		}
		oracle, err := st.RunReadOnly(`
			SELECT prs.side, CAST(prs.round AS TEXT), SUM(COALESCE(dc.n, 0))
			FROM player_round_stats prs
			JOIN players p ON p.match_id = prs.match_id AND p.steam_id = prs.steam_id AND p.is_bot = 0
			LEFT JOIN (
			  SELECT e.round AS round, e.victim AS victim, COUNT(*) AS n
			  FROM events e JOIN kill_credit kc ON kc.match_id = e.match_id AND kc.seq = e.seq
			  WHERE e.match_id = ? AND e.kind = 'kill' AND kc.counts_as_death = 1
			  GROUP BY e.round, e.victim
			) dc ON dc.round = prs.round AND dc.victim = prs.steam_id
			WHERE prs.match_id = ? AND prs.side IN ('ct', 't')
			GROUP BY prs.side, prs.round`,
			[]any{matchID, matchID}, 500, 5000,
		)
		if err != nil {
			t.Fatalf("oracle (match %d): %v", matchID, err)
		}
		if len(oracle.Rows) != len(got) {
			t.Errorf("match %d: %d stored rows, oracle has %d side-rounds", matchID, len(got), len(oracle.Rows))
		}
		for _, r := range oracle.Rows {
			key := fmt.Sprintf("%v|%v", r[0], r[1])
			want := toFloat(r[2])
			v, ok := got[key]
			if !ok {
				t.Errorf("match %d %s: no stored row (want %v)", matchID, key, want)
				continue
			}
			if v != want {
				t.Errorf("match %d %s: stored %v, oracle %v", matchID, key, v, want)
			}
			checked++
		}
	}
	if checked == 0 {
		t.Fatal("no side-rounds were compared")
	}
}
