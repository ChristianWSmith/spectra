package store

import (
	"database/sql"
	"fmt"
	"strings"
	"testing"
	"time"
)

// recordRunExpr returns a builtin's stored run_expr (the statement the engine runs).
func recordRunExpr(t *testing.T, s *Store, name string) string {
	t.Helper()
	var expr string
	if err := s.db.QueryRow(`SELECT run_expr FROM metrics WHERE name = ?`, name).Scan(&expr); err != nil {
		t.Fatalf("metric %s: %v", name, err)
	}
	return expr
}

// TestRecordLongestWinStreakAllTimeInPatchThenImportOrder builds seven matches whose
// insertion (ID) order differs from the match order. Ordered by patch (unknown last),
// then import time, the wins read L W W W W W W: a run of six. Ordered by ID the best run
// is five, and with unknown-patch-first it is four, so the expected six pins the order.
// P2 has the opposite results and a best run of one, which checks the per-player filter.
func TestRecordLongestWinStreakAllTimeInPatchThenImportOrder(t *testing.T) {
	s := openMem(t)
	day := func(d int) time.Time { return time.Date(2026, 11, d, 12, 0, 0, 0, time.UTC) }
	seq := []struct {
		patch int
		at    time.Time
		won   int
	}{
		{14000, day(5), 1}, // inserted first, played last of patch 14000
		{14000, day(1), 0}, // the first match in patch 14000
		{14000, day(2), 1},
		{14000, day(3), 1},
		{14000, day(4), 1},
		{14001, day(0), 1}, // a later patch, imported earliest
		{0, day(0), 1},     // unknown patch: sorts last
	}
	for i, x := range seq {
		id := saveTestMatch(t, s, fmt.Sprintf("/d/streak-%d.dem", i), fmt.Sprintf("sha-streak-%d", i), x.at)
		if _, err := s.db.Exec(`UPDATE matches SET patch_version = ? WHERE id = ?`, x.patch, id); err != nil {
			t.Fatalf("patch: %v", err)
		}
		if _, err := s.db.Exec(`INSERT INTO player_stats (match_id, steam_id, won) VALUES (?, 'P1', ?), (?, 'P2', ?)`,
			id, x.won, id, 1-x.won); err != nil {
			t.Fatalf("player_stats: %v", err)
		}
	}
	expr := recordRunExpr(t, s, "record_longest_win_streak")
	for steam, want := range map[string]float64{"P1": 6, "P2": 1} {
		rows, err := s.db.Query(expr, sql.Named("steam_id", steam))
		if err != nil {
			t.Fatalf("run streak for %s: %v", steam, err)
		}
		var got []float64
		for rows.Next() {
			var subj, dim string
			var v sql.NullFloat64
			if err := rows.Scan(&subj, &dim, &v); err != nil {
				t.Fatalf("scan: %v", err)
			}
			if subj != steam {
				t.Errorf("subject = %q, want %q", subj, steam)
			}
			got = append(got, v.Float64)
		}
		_ = rows.Close()
		if len(got) != 1 || got[0] != want {
			t.Errorf("longest win streak for %s = %v, want [%v]", steam, got, want)
		}
	}
}

// TestRecordMatchKDGateNeedsTenRounds checks the match-scope K/D the Highest K/D record
// maximises: NULL below ten rounds recorded, and NULL with no deaths.
func TestRecordMatchKDGateNeedsTenRounds(t *testing.T) {
	s := openMem(t)
	cases := []struct {
		name          string
		rounds        int
		kills, deaths int
		want          sql.NullFloat64
	}{
		{"nine rounds is gated out", 9, 3, 1, sql.NullFloat64{}},
		{"ten rounds counts", 10, 6, 2, sql.NullFloat64{Float64: 3, Valid: true}},
		{"no deaths has no ratio", 12, 4, 0, sql.NullFloat64{}},
	}
	expr := recordRunExpr(t, s, "match_kd_gated")
	for i, c := range cases {
		id := saveTestMatch(t, s, fmt.Sprintf("/d/kd-%d.dem", i), fmt.Sprintf("sha-kd-%d", i), time.Date(2026, 11, 1+i, 0, 0, 0, 0, time.UTC))
		if _, err := s.db.Exec(`INSERT INTO player_stats (match_id, steam_id) VALUES (?, 'P1')`, id); err != nil {
			t.Fatalf("%s: player_stats: %v", c.name, err)
		}
		for r := 1; r <= c.rounds; r++ {
			if _, err := s.db.Exec(`INSERT INTO player_round_stats (match_id, round, steam_id) VALUES (?, ?, 'P1')`, id, r); err != nil {
				t.Fatalf("%s: round stats: %v", c.name, err)
			}
		}
		seq := 1000 // past the extracted fixture events (testExtracted) so seq stays unique
		for k := 0; k < c.kills; k++ {
			seq++
			if _, err := s.db.Exec(`INSERT INTO events (match_id, seq, tick, round, kind, attacker, victim) VALUES (?, ?, ?, 1, 'kill', 'P1', 'P9')`, id, seq, seq); err != nil {
				t.Fatalf("%s: kill: %v", c.name, err)
			}
		}
		for d := 0; d < c.deaths; d++ {
			seq++
			if _, err := s.db.Exec(`INSERT INTO events (match_id, seq, tick, round, kind, attacker, victim) VALUES (?, ?, ?, 1, 'kill', 'P9', 'P1')`, id, seq, seq); err != nil {
				t.Fatalf("%s: death: %v", c.name, err)
			}
		}
		rows, err := s.db.Query(expr, sql.Named("match_id", id))
		if err != nil {
			t.Fatalf("%s: run: %v", c.name, err)
		}
		// The extracted fixture also writes two other player_stats rows; only P1 is checked.
		var got []sql.NullFloat64
		for rows.Next() {
			var subj, dim string
			var v sql.NullFloat64
			if err := rows.Scan(&subj, &dim, &v); err != nil {
				t.Fatalf("%s: scan: %v", c.name, err)
			}
			if subj == "P1" {
				got = append(got, v)
			}
		}
		_ = rows.Close()
		if len(got) != 1 || got[0] != c.want {
			t.Errorf("%s: match_kd_gated = %+v, want %+v", c.name, got, c.want)
		}
	}
}

// TestRecordMostClutchWinsCountsPerMatch runs the clutch fixture (A wins a 1v2, B loses a
// 1v1) and an empty match. The record is the MAX over the per-match clutch wins, so the
// per-match count must be exact: A 1, B 0, and the empty match yields no row.
func TestRecordMostClutchWinsCountsPerMatch(t *testing.T) {
	s := openMem(t)
	id, err := s.CreateMatchRow("clutch-record", "sha-clutch-record", 0)
	if err != nil {
		t.Fatalf("CreateMatchRow: %v", err)
	}
	seedClutchFixture(t, s, id)
	got := clutchMetric(t, s, "match_clutch_wins", id)
	if got["A"] != 1 || got["B"] != 0 {
		t.Errorf("per-match clutch wins = %v, want A 1 and B 0", got)
	}
	empty, err := s.CreateMatchRow("clutch-empty", "sha-clutch-empty", 0)
	if err != nil {
		t.Fatalf("CreateMatchRow: %v", err)
	}
	if none := clutchMetric(t, s, "match_clutch_wins", empty); len(none) != 0 {
		t.Errorf("empty match clutch rows = %v, want none", none)
	}
	if expr := recordRunExpr(t, s, "record_most_clutch_wins"); !strings.Contains(expr, "metric('match_clutch_wins')") {
		t.Errorf("record_most_clutch_wins does not read match_clutch_wins: %s", expr)
	}
}
