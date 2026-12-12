package metrics

import (
	"fmt"
	"math"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/store"
)

// The round-grain scoreline, kill total and side money mean (2026-11-28: the
// Match round detail reads them as metrics, never a view aggregate). Each
// statement runs through the sweep's own unit on the synthetic corpus and every
// stored (match, round) value is compared with an independent oracle written
// directly against the rounds, events and round_economy tables.

// roundTeamsSQL stamps every synthetic (round, side) with its team (rows the seed lacks are added): the team that finished CT
// keeps CT through round 12 and plays T from round 13 (the halftime swap), so the side and the
// team scores differ from round 13 on. The oracle below applies the same rule independently.
const roundTeamsSQL = `
-- rounds.winner_team (stamped at ingest in production) follows the same rule: the winning side's team.
UPDATE rounds SET winner_team = CASE WHEN winner = 'ct' THEN CASE WHEN number <= 12 THEN 'ct' ELSE 't' END WHEN winner = 't' THEN CASE WHEN number <= 12 THEN 't' ELSE 'ct' END ELSE '' END WHERE true;
INSERT INTO round_side_classes (match_id, round, side, class, team)
SELECT match_id, number, 'ct', '', CASE WHEN number <= 12 THEN 'ct' ELSE 't' END FROM rounds WHERE true
ON CONFLICT (match_id, round, side) DO UPDATE SET team = excluded.team;
INSERT INTO round_side_classes (match_id, round, side, class, team)
SELECT match_id, number, 't', '', CASE WHEN number <= 12 THEN 't' ELSE 'ct' END FROM rounds WHERE true
ON CONFLICT (match_id, round, side) DO UPDATE SET team = excluded.team;
`

// oracleTeamScore is the team scoreline through round r of one match, from the rounds'
// winners and the halftime rule above: each winning side's team wins the round.
func oracleTeamScore(t *testing.T, st *store.Store, matchID int64, round int) map[string]float64 {
	t.Helper()
	res, err := st.RunReadOnly(
		`SELECT number, winner FROM rounds WHERE match_id = ? AND number >= 1 AND number <= ? ORDER BY number`,
		[]any{matchID, round}, 100, 5000)
	if err != nil {
		t.Fatalf("oracle rounds (match %d round %d): %v", matchID, round, err)
	}
	want := map[string]float64{"ct": 0, "t": 0}
	for _, r := range res.Rows {
		n := int(toFloat(r[0]))
		w, _ := r[1].(string)
		if w != "ct" && w != "t" {
			continue
		}
		team := w
		if n > 12 {
			team = map[string]string{"ct": "t", "t": "ct"}[w]
		}
		want[team]++
	}
	return want
}

func TestRoundScoreThroughMatchesOracle(t *testing.T) {
	st := seededStoreWith(t, roundTeamsSQL)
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
	checked, swapped := 0, false
	for _, k := range keys {
		want := oracleTeamScore(t, st, k.MatchID, k.Round)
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
			team, _ := r[0].(string)
			if r[1] == nil {
				t.Errorf("match %d round %d team %s: NULL score, want %v", k.MatchID, k.Round, team, want[team])
				continue
			}
			if got := toFloat(r[1]); got != want[team] {
				t.Errorf("match %d round %d team %s: stored %v, oracle %v", k.MatchID, k.Round, team, got, want[team])
			}
		}
		if k.Round > 12 {
			side := oracleSideScore(t, st, k.MatchID, k.Round)
			if side["ct"] != want["ct"] {
				swapped = true
			}
		}
		checked++
	}
	if checked == 0 {
		t.Fatal("the synthetic corpus has no ready rounds")
	}
	if !swapped {
		t.Fatal("the halftime swap never changed a team score: the fixture does not test the team rule")
	}
}

// oracleSideScore is the side scoreline through round r (the pre-team rule), used only to show
// that the fixture's halftime swap makes the team and side scores differ.
func oracleSideScore(t *testing.T, st *store.Store, matchID int64, round int) map[string]float64 {
	t.Helper()
	res, err := st.RunReadOnly(
		`SELECT winner, COUNT(*) FROM rounds WHERE match_id = ? AND number >= 1 AND number <= ? GROUP BY winner`,
		[]any{matchID, round}, 10, 5000)
	if err != nil {
		t.Fatalf("side oracle (match %d round %d): %v", matchID, round, err)
	}
	want := map[string]float64{"ct": 0, "t": 0}
	for _, r := range res.Rows {
		if w, _ := r[0].(string); w == "ct" || w == "t" {
			want[w] = toFloat(r[1])
		}
	}
	return want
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
