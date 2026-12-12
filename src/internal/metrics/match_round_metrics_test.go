package metrics

import (
	"context"
	"database/sql"
	"fmt"
	"math"
	"path/filepath"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/store"
)

// matchRoundExtraSQL extends the round grid fixture (round_grid_test.go) with the rounds
// table, the buy classes and the round economy that the M4 round flow and the M5 economy
// view read. Round 1 is a t win, round 2 a ct win, round 3 a t win (no player rows). The teams
// swap at the halftime after round 2 (team ct finished CT, so it played T in round 3): the
// side scores would read ct 1 and t 2, the team scores (match_round_score) read ct 2 and t 1.
// Round 1: Ann and Cy on ct (eco), Ben and Dee on t (full). Round 2: Ann on ct (force), Cy on
// t (eco). Round 3 has no buy class, only its team mapping.
const matchRoundExtraSQL = `
INSERT INTO rounds (match_id, number, winner, winner_team) VALUES (1, 1, 't', 't'), (1, 2, 'ct', 'ct'), (1, 3, 't', 'ct');
UPDATE matches SET score_ct = 2, score_t = 1 WHERE id = 1;
INSERT INTO round_side_classes (match_id, round, side, class, team) VALUES
 (1, 1, 'ct', 'eco', 'ct'), (1, 1, 't', 'full', 't'), (1, 2, 'ct', 'force', 'ct'), (1, 2, 't', 'eco', 't'),
 (1, 3, 'ct', '', 't'), (1, 3, 't', '', 'ct');
INSERT INTO round_economy (match_id, round, side, equip_value) VALUES
 (1, 1, 'ct', 3000), (1, 1, 't', 4000), (1, 2, 'ct', 2500), (1, 2, 't', 1000);
`

// matchRoundStore opens a file-backed store holding the round grid fixture plus matchRoundExtraSQL.
func matchRoundStore(t *testing.T) *store.Store {
	t.Helper()
	return matchRoundStoreWith(t, "")
}

// matchRoundStoreWith is matchRoundStore with extra SQL appended after matchRoundExtraSQL.
func matchRoundStoreWith(t *testing.T, extra string) *store.Store {
	t.Helper()
	path := filepath.Join(t.TempDir(), "match_round.db")
	st, err := store.Open(path)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() {
		_ = st.CloseRO()
		_ = st.Close()
	})
	db, err := sql.Open("sqlite", path+"?_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatalf("open fixture conn: %v", err)
	}
	defer func() { _ = db.Close() }()
	if _, err := db.Exec(roundGridSQL + matchRoundExtraSQL + extra); err != nil {
		t.Fatalf("load match round fixture: %v", err)
	}
	seedKillCreditAll(t, db)
	return st
}

// runMatchRoundMetric stores one match-scope builtin for match 1 and returns its stored
// values keyed "subject|dim". A NULL value is recorded as nil.
func runMatchRoundMetric(t *testing.T, st *store.Store, name string) map[string]any {
	t.Helper()
	m, err := st.GetMetricByName(name)
	if err != nil {
		t.Fatalf("GetMetricByName(%s): %v", name, err)
	}
	cfg, err := st.GetConfig()
	if err != nil {
		t.Fatalf("GetConfig: %v", err)
	}
	if err := RunRaw(context.Background(), st, m.ID, m.Version, cfg.RuleVersion, m.RunExpr, store.RawScope{MatchID: 1}); err != nil {
		t.Fatalf("RunRaw(%s): %v", name, err)
	}
	res, err := st.RunReadOnly(
		`SELECT subject_key, dim, value FROM metric_values
		 WHERE metric_id = ? AND match_id = 1 AND scope_round = 0 AND scope_steam_id = ''`,
		[]any{m.ID}, 200, 5000,
	)
	if err != nil {
		t.Fatalf("read stored %s: %v", name, err)
	}
	out := map[string]any{}
	for _, r := range res.Rows {
		out[fmt.Sprintf("%v|%v", r[0], r[1])] = r[2]
	}
	if len(out) != len(res.Rows) {
		t.Fatalf("%s: %d stored rows for %d keys, want one row per key", name, len(res.Rows), len(out))
	}
	return out
}

// checkMatchRoundValues compares stored values with the hand-computed expectations, and
// that no row is stored beyond them.
func checkMatchRoundValues(t *testing.T, name string, got map[string]any, want map[string]any) {
	t.Helper()
	for key, w := range want {
		g, ok := got[key]
		if !ok {
			t.Errorf("%s: no stored row %s", name, key)
			continue
		}
		if w == nil {
			if g != nil {
				t.Errorf("%s %s = %v, want NULL", name, key, g)
			}
			continue
		}
		if g == nil {
			t.Errorf("%s %s = NULL, want %v", name, key, w)
			continue
		}
		if math.Abs(toFloat(g)-toFloat(w)) > 1e-9 {
			t.Errorf("%s %s = %v, want %v", name, key, g, w)
		}
	}
	for key := range got {
		if _, ok := want[key]; !ok {
			t.Errorf("%s: unexpected stored row %s = %v", name, key, got[key])
		}
	}
}

// TestMatchRoundScoreKnownAnswer: the running count of counted round wins per side. The last
// round's value is the match's stored side score (matches.score_ct and score_t).
// TestMatchRoundScoreKnownAnswer: the running score is by TEAM (subject = the team's final side),
// so the halftime swap after round 2 counts round 3's t-side win for team ct. The last round equals
// the match's stored final score (ct 2, t 1).
func TestMatchRoundScoreKnownAnswer(t *testing.T) {
	st := matchRoundStore(t)
	got := runMatchRoundMetric(t, st, "match_round_score")
	checkMatchRoundValues(t, "match_round_score", got, map[string]any{
		"ct|1": 0.0, "ct|2": 1.0, "ct|3": 2.0,
		"t|1": 1.0, "t|2": 1.0, "t|3": 1.0,
	})
	res, err := st.RunReadOnly(`SELECT score_ct, score_t FROM matches WHERE id = 1`, nil, 1, 5000)
	if err != nil {
		t.Fatalf("read match scores: %v", err)
	}
	if toFloat(got["ct|3"]) != toFloat(res.Rows[0][0]) || toFloat(got["t|3"]) != toFloat(res.Rows[0][1]) {
		t.Errorf("last round values ct %v t %v, stored match score ct %v t %v", got["ct|3"], got["t|3"], res.Rows[0][0], res.Rows[0][1])
	}
}

// TestMatchRoundKillDiffKnownAnswer: cumulative kills less deaths per player through each
// round, on the round grid fixture (Ann 2 kills in round 1; Cy's World self-kill in round 2
// is a death; a player absent from a round has no row for it).
func TestMatchRoundKillDiffKnownAnswer(t *testing.T) {
	st := matchRoundStore(t)
	const (
		ann = "76561198000000001"
		ben = "76561198000000002"
		cy  = "76561198000000003"
		dee = "76561198000000004"
	)
	got := runMatchRoundMetric(t, st, "match_round_kill_diff")
	checkMatchRoundValues(t, "match_round_kill_diff", got, map[string]any{
		ann + "|1": 2.0,
		ann + "|2": 2.0,
		ben + "|1": -1.0,
		cy + "|1":  0.0,
		cy + "|2":  -1.0,
		dee + "|1": -1.0,
	})
}

// TestMatchRoundPlayerCountsKnownAnswer: the match-grain round counts (one read per match,
// dim = round, subject = player) carry the raw_round_* rules for every round: Ann 2 kills in
// round 1 (Ben and Dee are her victims); Ben and Dee each die once in round 1; Cy's World
// self-kill in round 2 is his death; Cy's round 1 assist on Ann's kill of Ben is plain (his
// assist on the flash-credited kill of Dee is not counted). Every roster row of a round is
// stored, a zero when the player earned none.
func TestMatchRoundPlayerCountsKnownAnswer(t *testing.T) {
	st := matchRoundStore(t)
	const (
		ann = "76561198000000001"
		ben = "76561198000000002"
		cy  = "76561198000000003"
		dee = "76561198000000004"
	)
	checks := map[string]map[string]any{
		"match_round_player_kills": {
			ann + "|1": 2.0, ben + "|1": 0.0, cy + "|1": 0.0, dee + "|1": 0.0,
			ann + "|2": 0.0, cy + "|2": 0.0,
		},
		"match_round_player_assists": {
			ann + "|1": 0.0, ben + "|1": 0.0, cy + "|1": 1.0, dee + "|1": 0.0,
			ann + "|2": 0.0, cy + "|2": 0.0,
		},
		"match_round_player_deaths": {
			ann + "|1": 0.0, ben + "|1": 1.0, cy + "|1": 0.0, dee + "|1": 1.0,
			ann + "|2": 0.0, cy + "|2": 1.0,
		},
	}
	for name, want := range checks {
		checkMatchRoundValues(t, name, runMatchRoundMetric(t, st, name), want)
	}
}

// TestTeamBuyClassKnownAnswer: rounds, win rate and average equipment per team (subject) and buy
// class (dim). Team = side here. Round 4 has classified buys but no recorded winner: it is a round
// played, so the count includes it (ct|eco 2), while the win rate keeps the recorded-winner rule
// (ct|eco stays 0.0 from round 2 alone) and the average equipment keeps it out (equip 2000).
func TestTeamBuyClassKnownAnswer(t *testing.T) {
	st := matchRoundStoreWith(t, `
UPDATE round_side_classes SET team = side WHERE match_id = 1;
INSERT INTO rounds (match_id, number, winner, winner_team) VALUES (1, 4, '', '');
INSERT INTO round_side_classes (match_id, round, side, class, team) VALUES (1, 4, 'ct', 'eco', 'ct');
INSERT INTO round_economy (match_id, round, side, equip_value) VALUES (1, 4, 'ct', 2000);
`)
	rounds := runMatchRoundMetric(t, st, "team_buy_class_rounds")
	checkMatchRoundValues(t, "team_buy_class_rounds", rounds, map[string]any{
		"ct|eco": 2.0, "ct|force": 1.0, "t|full": 1.0, "t|eco": 1.0,
	})
	rate := runMatchRoundMetric(t, st, "team_buy_class_win_rate")
	checkMatchRoundValues(t, "team_buy_class_win_rate", rate, map[string]any{
		"ct|eco": 0.0, "ct|force": 1.0, "t|full": 1.0, "t|eco": 0.0,
	})
	equip := runMatchRoundMetric(t, st, "team_buy_class_avg_equip")
	checkMatchRoundValues(t, "team_buy_class_avg_equip", equip, map[string]any{
		"ct|eco": 3000.0, "ct|force": 2500.0, "t|full": 4000.0, "t|eco": 1000.0,
	})
}

// TestMatchRoundScoreOvertimeSwapKnownAnswer: the overtime swap. After the fixture's halftime
// swap, the teams swap sides again from round 4 (an overtime half), so team ct plays T and team t
// plays CT. Side wins would read ct 3 and t 2 through round 5; the team scores read ct 2 and t 3,
// and the last round equals the stored final score (set to ct 2, t 3 here).
func TestMatchRoundScoreOvertimeSwapKnownAnswer(t *testing.T) {
	st := matchRoundStoreWith(t, `
INSERT INTO rounds (match_id, number, winner, winner_team) VALUES (1, 4, 'ct', 't'), (1, 5, 'ct', 't');
UPDATE matches SET score_ct = 2, score_t = 3 WHERE id = 1;
INSERT INTO round_side_classes (match_id, round, side, class, team) VALUES
 (1, 4, 'ct', '', 't'), (1, 4, 't', '', 'ct'), (1, 5, 'ct', '', 't'), (1, 5, 't', '', 'ct');
`)
	got := runMatchRoundMetric(t, st, "match_round_score")
	checkMatchRoundValues(t, "match_round_score", got, map[string]any{
		"ct|1": 0.0, "ct|2": 1.0, "ct|3": 2.0, "ct|4": 2.0, "ct|5": 2.0,
		"t|1": 1.0, "t|2": 1.0, "t|3": 1.0, "t|4": 2.0, "t|5": 3.0,
	})
	res, err := st.RunReadOnly(`SELECT score_ct, score_t FROM matches WHERE id = 1`, nil, 1, 5000)
	if err != nil {
		t.Fatalf("read match scores: %v", err)
	}
	if toFloat(got["ct|5"]) != toFloat(res.Rows[0][0]) || toFloat(got["t|5"]) != toFloat(res.Rows[0][1]) {
		t.Errorf("last round ct %v t %v, stored match score ct %v t %v", got["ct|5"], got["t|5"], res.Rows[0][0], res.Rows[0][1])
	}
}
