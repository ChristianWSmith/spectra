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
// view read. Round 1 is a t win, round 2 a ct win, round 3 a t win (no player rows), so
// the stored scores are ct 1 and t 2. Round 1: Ann and Cy on ct (eco), Ben and Dee on t
// (full). Round 2: Ann on ct (force), Cy on t (save).
const matchRoundExtraSQL = `
INSERT INTO rounds (match_id, number, winner) VALUES (1, 1, 't'), (1, 2, 'ct'), (1, 3, 't');
UPDATE matches SET score_ct = 1, score_t = 2 WHERE id = 1;
INSERT INTO round_side_classes (match_id, round, side, class) VALUES
 (1, 1, 'ct', 'eco'), (1, 1, 't', 'full'), (1, 2, 'ct', 'force'), (1, 2, 't', 'save');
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
func TestMatchRoundScoreKnownAnswer(t *testing.T) {
	st := matchRoundStore(t)
	got := runMatchRoundMetric(t, st, "match_round_score")
	checkMatchRoundValues(t, "match_round_score", got, map[string]any{
		"ct|1": 0.0, "ct|2": 1.0, "ct|3": 1.0,
		"t|1": 1.0, "t|2": 1.0, "t|3": 2.0,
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

// TestMatchBuyClassKnownAnswer: rounds, wins, win rate and average equipment per player per
// buy class and side. Ann and Cy: eco on ct in round 1 (lost), force on ct in round 2 (won)
// for Ann and save on t in round 2 (lost) for Cy. Ben and Dee: full on t in round 1 (won).
//
// Round 4 has classified buys but no recorded winner (rounds.winner is empty), so it is not
// counted (owner ruling 2026-11-29): Ann eco on ct (equip 2000) and Ben full on t (equip
// 4500). Excluding it, the expectations are the rounds 1-2 derivation above. Counting it
// would give Ann|eco|ct rounds 2 and avg_equip 2500, and Ben|full|t rounds 2, win rate 0.5
// and avg_equip 4250, so those rows fail if the predicate is dropped.
func TestMatchBuyClassKnownAnswer(t *testing.T) {
	st := matchRoundStoreWith(t, `
INSERT INTO rounds (match_id, number, winner) VALUES (1, 4, '');
INSERT INTO round_player_sides (match_id, round, steam_id, side, team) VALUES
 (1, 4, '76561198000000001', 'ct', ''), (1, 4, '76561198000000002', 't', '');
INSERT INTO round_side_classes (match_id, round, side, class) VALUES (1, 4, 'ct', 'eco'), (1, 4, 't', 'full');
INSERT INTO round_economy (match_id, round, side, equip_value) VALUES (1, 4, 'ct', 2000), (1, 4, 't', 4500);
`)
	const (
		ann = "76561198000000001"
		ben = "76561198000000002"
		cy  = "76561198000000003"
		dee = "76561198000000004"
	)
	rounds := runMatchRoundMetric(t, st, "match_buy_class_rounds")
	checkMatchRoundValues(t, "match_buy_class_rounds", rounds, map[string]any{
		ann + "|eco|ct": 1.0, ann + "|force|ct": 1.0,
		cy + "|eco|ct": 1.0, cy + "|save|t": 1.0,
		ben + "|full|t": 1.0, dee + "|full|t": 1.0,
	})
	wins := runMatchRoundMetric(t, st, "match_buy_class_round_wins")
	checkMatchRoundValues(t, "match_buy_class_round_wins", wins, map[string]any{
		ann + "|eco|ct": 0.0, ann + "|force|ct": 1.0,
		cy + "|eco|ct": 0.0, cy + "|save|t": 0.0,
		ben + "|full|t": 1.0, dee + "|full|t": 1.0,
	})
	rate := runMatchRoundMetric(t, st, "match_buy_class_win_rate")
	checkMatchRoundValues(t, "match_buy_class_win_rate", rate, map[string]any{
		ann + "|eco|ct": 0.0, ann + "|force|ct": 1.0,
		cy + "|eco|ct": 0.0, cy + "|save|t": 0.0,
		ben + "|full|t": 1.0, dee + "|full|t": 1.0,
	})
	equip := runMatchRoundMetric(t, st, "match_buy_class_avg_equip")
	checkMatchRoundValues(t, "match_buy_class_avg_equip", equip, map[string]any{
		ann + "|eco|ct": 3000.0, ann + "|force|ct": 2500.0,
		cy + "|eco|ct": 3000.0, cy + "|save|t": 1000.0,
		ben + "|full|t": 4000.0, dee + "|full|t": 4000.0,
	})
}
