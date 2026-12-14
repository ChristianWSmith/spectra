package store

import (
	"database/sql"
	"fmt"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/ChristianWSmith/spectra/internal/models"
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
// The value is the STORED rollup column now (owner ruling 2026-12-14): the statement reads
// player_career, so the fixture rebuilds the career first and the pin moves to
// CareerRebuild's fold — same number, same order, same NULL rule as the retired read-time
// walk.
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
		// The rollup folds the roster (rebuildCareer joins players): the two
		// subjects need their roster rows the way an import writes them.
		if _, err := s.db.Exec(`INSERT INTO players (match_id, steam_id, name) VALUES (?, 'P1', 'p1'), (?, 'P2', 'p2')`, id, id); err != nil {
			t.Fatalf("players: %v", err)
		}
	}
	if err := s.RebuildCareerFor([]string{"P1", "P2"}); err != nil {
		t.Fatalf("RebuildCareerFor: %v", err)
	}
	expr := recordRunExpr(t, s, "career_record_longest_win_streak")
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

// TestRecordMatchKDCountsAnyRoundCount checks the match-scope K/D the Highest K/D record
// maximises: no minimum round count (owner ruling 2026-11-28), and no deaths floors the
// denominator at one.
func TestRecordMatchKDCountsAnyRoundCount(t *testing.T) {
	s := openMem(t)
	cases := []struct {
		name          string
		rounds        int
		kills, deaths int
		want          sql.NullFloat64
	}{
		{"nine rounds counts: 3 kills / 1 death", 9, 3, 1, sql.NullFloat64{Float64: 3, Valid: true}},
		{"ten rounds counts", 10, 6, 2, sql.NullFloat64{Float64: 3, Valid: true}},
		{"no deaths floors the denominator at one", 12, 4, 0, sql.NullFloat64{Float64: 4, Valid: true}},
	}
	expr := recordRunExpr(t, s, "match_kd")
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
			insertKillCredit(t, s, id, seq, 1, 0, 1, 0, "")
		}
		for d := 0; d < c.deaths; d++ {
			seq++
			if _, err := s.db.Exec(`INSERT INTO events (match_id, seq, tick, round, kind, attacker, victim) VALUES (?, ?, ?, 1, 'kill', 'P9', 'P1')`, id, seq, seq); err != nil {
				t.Fatalf("%s: death: %v", c.name, err)
			}
			insertKillCredit(t, s, id, seq, 1, 0, 1, 0, "")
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
			t.Errorf("%s: match_kd = %+v, want %+v", c.name, got, c.want)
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
	if expr := recordRunExpr(t, s, "career_record_most_clutch_wins"); !strings.Contains(expr, "metric('match_clutch_wins')") {
		t.Errorf("record_most_clutch_wins does not read match_clutch_wins: %s", expr)
	}
}

// TestRecordOpeningSuccessPerMatchNoMinimum checks Highest opening success on a known
// answer. Each opening row is one round's first kill: a killer, a victim, and a player
// is an attempt when on either side. Every match counts (no minimum attempts, owner
// ruling 2026-11-28), so:
//   - O1 match 1: 4 kills, 1 death = 5 attempts, 4 wins -> 0.8
//   - O1 match 2: 4 kills, 0 deaths = 4 attempts, 4 wins -> 1.0 (the record)
//   - O1 match 3: 6 kills, 4 deaths = 10 attempts, 6 wins -> 0.6
//     so the record is 1.0.
//   - O2: one match with 4 attempts, all wins -> 1.0.
//   - O3: one match with 5 attempts, 2 wins -> 0.4.
func TestRecordOpeningSuccessPerMatchNoMinimum(t *testing.T) {
	s := openMem(t)
	type opening struct{ killer, victim string }
	addMatch := func(name string, when int, players []string, rows []opening) {
		id, err := s.CreateMatchRow(name, "sha-"+name, 0)
		if err != nil {
			t.Fatalf("%s: CreateMatchRow: %v", name, err)
		}
		if _, err := s.db.Exec(`UPDATE matches SET extracted_at = ? WHERE id = ?`, time.Date(2026, 11, when, 0, 0, 0, 0, time.UTC), id); err != nil {
			t.Fatalf("%s: extracted_at: %v", name, err)
		}
		// The pooled record reads the match's rows only while the match is
		// ready (only ready matches count), the way an import leaves it.
		if err := s.SetMatchStatus(id, models.StatusReady, ""); err != nil {
			t.Fatalf("%s: SetMatchStatus: %v", name, err)
		}
		for _, p := range players {
			if _, err := s.db.Exec(`INSERT INTO player_stats (match_id, steam_id) VALUES (?, ?)`, id, p); err != nil {
				t.Fatalf("%s: player_stats: %v", name, err)
			}
		}
		for i, r := range rows {
			if _, err := s.db.Exec(`INSERT INTO kill_tags (match_id, seq, kind, a_steam, b_steam) VALUES (?, ?, 'opening', ?, ?)`, id, i+1, r.killer, r.victim); err != nil {
				t.Fatalf("%s: kill_tags: %v", name, err)
			}
		}
	}
	kills := func(killer string, n int, victim string) []opening {
		var out []opening
		for i := 0; i < n; i++ {
			out = append(out, opening{killer, victim})
		}
		return out
	}
	deaths := func(victim string, n int, killer string) []opening {
		return kills(killer, n, victim)
	}
	// O1 match 1: 4 wins, 1 loss.
	addMatch("o1-m1", 1, []string{"O1", "V"}, append(kills("O1", 4, "V"), deaths("O1", 1, "V2")...))
	// O1 match 2: 4 wins only (4 attempts, excluded).
	addMatch("o1-m2", 2, []string{"O1", "V"}, kills("O1", 4, "V"))
	// O1 match 3: 6 wins, 4 losses (10 attempts).
	addMatch("o1-m3", 3, []string{"O1", "V"}, append(kills("O1", 6, "V"), deaths("O1", 4, "V2")...))
	// O2: 4 attempts, all wins.
	addMatch("o2-m1", 4, []string{"O2", "V"}, kills("O2", 4, "V"))
	// O3: 5 attempts, 2 wins.
	addMatch("o3-m1", 5, []string{"O3", "V"}, append(kills("O3", 2, "V"), deaths("O3", 3, "V2")...))

	expr := recordRunExpr(t, s, "career_record_opening_success")
	want := map[string]sql.NullFloat64{
		"O1": {Float64: 1.0, Valid: true},
		"O2": {Float64: 1.0, Valid: true},
		"O3": {Float64: 0.4, Valid: true},
	}
	for steam, w := range want {
		rows, err := s.db.Query(expr, sql.Named("steam_id", steam))
		if err != nil {
			t.Fatalf("run for %s: %v", steam, err)
		}
		var got []sql.NullFloat64
		for rows.Next() {
			var subj, dim string
			var v sql.NullFloat64
			if err := rows.Scan(&subj, &dim, &v); err != nil {
				t.Fatalf("scan: %v", err)
			}
			if subj != steam {
				t.Errorf("subject = %q, want %q", subj, steam)
			}
			got = append(got, v)
		}
		_ = rows.Close()
		if len(got) != 1 || got[0].Valid != w.Valid || math.Abs(got[0].Float64-w.Float64) > 1e-9 {
			t.Errorf("record_opening_success for %s = %+v, want %+v", steam, got, w)
		}
	}
}

// TestRecordStreakMatchIsTheLastMatchOfTheBestRun reads the record_longest_win_streak_match
// companion on the streak fixture above: the best run (six wins) ends at the unknown-patch
// match, the last in the record order, so the companion names that match. The companion is a
// bare match id (an empty dim): the view reads the match's import date from the match row.
func TestRecordStreakMatchIsTheLastMatchOfTheBestRun(t *testing.T) {
	s := openMem(t)
	day := func(d int) time.Time { return time.Date(2026, 11, d, 12, 0, 0, 0, time.UTC) }
	seq := []struct {
		patch int
		at    time.Time
		won   int
	}{
		{14000, day(5), 1},
		{14000, day(1), 0},
		{14000, day(2), 1},
		{14000, day(3), 1},
		{14000, day(4), 1},
		{14001, day(0), 1},
		{0, day(0), 1},
	}
	var ids []int64
	for i, x := range seq {
		id := saveTestMatch(t, s, fmt.Sprintf("/d/companion-%d.dem", i), fmt.Sprintf("sha-companion-%d", i), x.at)
		ids = append(ids, id)
		if _, err := s.db.Exec(`UPDATE matches SET patch_version = ? WHERE id = ?`, x.patch, id); err != nil {
			t.Fatalf("patch: %v", err)
		}
		if _, err := s.db.Exec(`INSERT INTO player_stats (match_id, steam_id, won) VALUES (?, 'P1', ?), (?, 'P2', ?)`,
			id, x.won, id, 1-x.won); err != nil {
			t.Fatalf("player_stats: %v", err)
		}
	}
	expr := recordRunExpr(t, s, "career_record_longest_win_streak_match")
	rows, err := s.db.Query(expr, sql.Named("steam_id", "P1"))
	if err != nil {
		t.Fatalf("run companion: %v", err)
	}
	defer rows.Close()
	if !rows.Next() {
		t.Fatalf("companion returned no row")
	}
	var subj, dim string
	var mid sql.NullFloat64
	if err := rows.Scan(&subj, &dim, &mid); err != nil {
		t.Fatalf("scan: %v", err)
	}
	if mid.Float64 != float64(ids[6]) {
		t.Errorf("companion match = %v, want %d (the last match of the six-win run)", mid.Float64, ids[6])
	}
	if dim != "" {
		t.Errorf("companion dim = %q, want empty", dim)
	}
}
