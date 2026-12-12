package metrics

import (
	"database/sql"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/store"
)

// The P3 style and P7 utility cells as stored live-scope builtins (LAZY-METRICS-
// PLAN phase 4, steps 7 and 8). Each stored profile_style_* or profile_utility_*
// metric is the window-minus-baseline statement of one cell, read through the
// read gate. The known answers below were read from the live statements before
// those were removed (phase 4, step 9).

// cellFamilyScopes are the scopes the two family known-answer tests run: each
// baseline (all_other, previous, same_map), a side filter, a map filter, a map
// that matches nothing, an all-window scope whose baseline is empty (NULL), and
// a window of both matches. A scope whose window or baseline set is empty gives
// NULL, so the NULL rows are checked too.
func cellFamilyScopes(steam string) []LiveScope {
	return []LiveScope{
		{SteamID: steam, Window: "1", Map: "all", Side: "all", Baseline: "all_other"},
		{SteamID: steam, Window: "1", Map: "all", Side: "all", Baseline: "previous"},
		{SteamID: steam, Window: "1", Map: "de_test", Side: "all", Baseline: "same_map"},
		{SteamID: steam, Window: "all", Map: "all", Side: "all", Baseline: "all_other"},
		{SteamID: steam, Window: "1", Map: "all", Side: "ct", Baseline: "all_other"},
		{SteamID: steam, Window: "1", Map: "all", Side: "t", Baseline: "all_other"},
		{SteamID: steam, Window: "1", Map: "de_missing", Side: "all", Baseline: "all_other"},
		{SteamID: steam, Window: "2", Map: "all", Side: "all", Baseline: "previous"},
		{SteamID: steam, Window: "2", Map: "de_test", Side: "all", Baseline: "same_map"},
	}
}

// styleCellsKnown is the stored style cell values for a scope with a window
// match and a baseline match (the first, second, third and fifth scopes of
// cellFamilyScopes). Each cell not listed is NULL for that scope.
var styleCellsKnown = map[string]float64{
	// Trade involvement: window (match 2) = (1 trade kill + 0 traded) / 1 round
	// = 1.0; baseline (match 1) = (2 + 0) / 2 = 1.0 → delta 0 (P's match-1
	// trade_kills is the two-deaths-one-kill credit of seedStyleFixture).
	"profile_style_trade_involvement_per_round": 0,
	"profile_style_kill_after_death_share":      0,
	"profile_style_utility_enabled_kill_share":  -0.5,
	"profile_style_damage_share":                -11.0 / 65.0, // P's 30/50 window share minus 100/130
	"profile_style_assist_share":                0,
	"profile_style_opening_attempt_pct":         0,
}

// styleKnown is the known row of each scope of cellFamilyScopes(styleP), in
// order. A nil row is all NULL (an empty window or baseline set).
var styleKnown = []map[string]float64{styleCellsKnown, styleCellsKnown, styleCellsKnown, nil, styleCellsKnown, nil, nil, nil, nil}

// utilityCellsKnown is the stored utility cell values for a scope with a window
// match and a baseline match (the same scopes as styleCellsKnown).
var utilityCellsKnown = map[string]float64{
	"profile_utility_flash_success_rate":         0.8,
	"profile_utility_enemies_blinded_per_flash":  1.6,
	"profile_utility_enemy_blind_time_per_flash": 6.108,
	"profile_utility_he_damage_per_he":           0,
	"profile_utility_utility_damage_per_round":   0,
	"profile_utility_unused_utility_per_round":   0,
	"profile_utility_blind_kills":                0,
	"profile_utility_flash_assists":              -1,
	"profile_utility_self_flashes":               0,
}

// utilityKnown is the known row of each scope of cellFamilyScopes(utilSubject).
var utilityKnown = []map[string]float64{utilityCellsKnown, utilityCellsKnown, utilityCellsKnown, nil, utilityCellsKnown, nil, nil, nil, nil}

// checkCellsKnown reads each named cell's stored metric for every scope and
// compares it with its known row, NULL included. Each cell must also carry a
// value in at least one scope, so the check is not NULL = NULL throughout.
func checkCellsKnown(t *testing.T, st *store.Store, known []map[string]float64, scopes []LiveScope) {
	t.Helper()
	names := map[string]bool{}
	for _, row := range known {
		for name := range row {
			names[name] = true
		}
	}
	nonNull := map[string]bool{}
	for i, lc := range scopes {
		for name := range names {
			var want *float64
			if v, ok := known[i][name]; ok {
				want = &v
			}
			got := deltaMetricValue(t, st, name, deltaScope(lc))
			sameOptFloat(t, name, lc, got, want)
			if got != nil {
				nonNull[name] = true
			}
		}
	}
	for name := range names {
		if !nonNull[name] {
			t.Fatalf("%s is NULL in every scope: the fixture does not exercise it", name)
		}
	}
}

// seedStyleTwoMatches is the style fixture (seedStyleFixture: match 1) plus the
// match 2 of TestLiveProfileStyleBaselines, so window 1 is match 2 and the
// all_other baseline is match 1. It installs the read gate.
func seedStyleTwoMatches(t *testing.T) (*store.Store, *ReadGate) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "style_metric.db")
	st, err := store.Open(path)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() {
		_ = st.CloseRO()
		_ = st.Close()
	})
	seedStyleFixture(t, path)
	storeFlashBlinds(t, st, path, 1, 64)

	db, err := sql.Open("sqlite", path+"?_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatalf("open seed conn: %v", err)
	}
	defer func() { _ = db.Close() }()
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := db.Exec(q, args...); err != nil {
			t.Fatalf("seed %q: %v", q, err)
		}
	}
	exec(`INSERT INTO matches (id, path, sha256, size, map, status, side_switches, tick_rate) VALUES (2, 'style2.dem', 'style-sha-2', 1024, 'de_test', 'ready', 0, 64)`)
	for _, p := range []struct{ steam, side, team string }{
		{styleP, "ct", "Alpha"},
		{styleQ, "ct", "Alpha"},
		{styleR, "t", "Bravo"},
	} {
		exec(`INSERT INTO players (match_id, steam_id, name, is_bot, side) VALUES (2, ?, ?, 0, ?)`, p.steam, p.steam, p.side)
		exec(`INSERT INTO player_stats (match_id, steam_id, side, name, mvps, score, entry_kills, trade_kills, team) VALUES (2, ?, ?, ?, 0, 0, 0, 0, ?)`,
			p.steam, p.side, p.steam, p.team)
	}
	exec(`INSERT INTO player_round_stats (match_id, round, steam_id) VALUES (2, 1, ?)`, styleP)
	for seq, d := range []struct {
		attacker, victim string
		dmg              int
	}{
		{styleP, styleR, 30},
		{styleQ, styleR, 20},
		{styleR, styleP, 10},
	} {
		exec(`INSERT INTO events (match_id, seq, tick, round, kind, attacker, victim, weapon, dmg, capped_dmg) VALUES (2, ?, ?, 1, 'damage', ?, ?, 'AK-47', ?, ?)`,
			seq+1, 100+seq, d.attacker, d.victim, d.dmg, d.dmg)
	}
	// P's one kill of match 2, a trade kill: the kill-after-death cell needs a
	// subject kill in the window (match 2 has none in the fixture above).
	exec(`INSERT INTO events (match_id, seq, tick, round, kind, attacker, victim, weapon) VALUES (2, 10, 110, 1, 'kill', ?, ?, 'AK-47')`, styleP, styleR)
	exec(`UPDATE player_stats SET trade_kills = 1 WHERE match_id = 2 AND steam_id = ?`, styleP)
	// The window half of the share cell reads DISTINCT trade tags now, so the
	// match-2 trade credit needs its tag row too (one credit, one kill).
	exec(`INSERT INTO kill_tags (match_id, seq, tick, round, kind, a_steam, b_steam) VALUES (2, 0, 110, 1, 'trade', ?, ?)`, styleP, styleR)
	// Q's kill of R, assisted by P, in both matches: the assist share is NULL
	// when the team has no counted assist, so each set needs one.
	exec(`INSERT INTO events (match_id, seq, tick, round, kind, attacker, victim, weapon, assister, assisted_flash) VALUES (2, 11, 111, 1, 'kill', ?, ?, 'AK-47', ?, 0)`, styleQ, styleR, styleP)
	exec(`INSERT INTO events (match_id, seq, tick, round, kind, attacker, victim, weapon, assister, assisted_flash) VALUES (1, 100, 3000, 1, 'kill', ?, ?, 'AK-47', ?, 0)`, styleQ, styleR, styleP)
	seedKillCreditAll(t, db)
	// Raw-seeded ready matches model analyzed rows: the import stamps
	// analyzed_rule_version before a match flips to ready, and every
	// analysis-dependent read — the pool probes of AnalysisPending included —
	// gates on the stamp.
	stampReadyAnalyzed(t, st, db)
	return st, InstallReadGate(st)
}

// seedUtilityTwoMatches is the utility fixture (seedUtilityFixture: match 1)
// plus the match 2 of TestLiveProfileUtilityBaselines: a copy of match 1 with
// flashes 3-10 and one teammate kill removed. It installs the read gate.
func seedUtilityTwoMatches(t *testing.T) (*store.Store, *ReadGate) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "utility_metric.db")
	st, err := store.Open(path)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() {
		_ = st.CloseRO()
		_ = st.Close()
	})
	seedUtilityFixture(t, path)

	db, err := sql.Open("sqlite", path+"?_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := db.Exec(q, args...); err != nil {
			t.Fatalf("seed %q: %v", q, err)
		}
	}
	exec(`INSERT INTO matches (id, path, sha256, size, map, status, side_switches, tick_rate, extracted_at) VALUES (2, 'util2.dem', 'util-sha-2', 1024, 'de_test', 'ready', 0, 64, '2026-01-02 00:00:00')`)
	exec(`UPDATE matches SET extracted_at = '2026-01-01 00:00:00' WHERE id = 1`)
	cloneUtilityMatch(t, db, []string{"players", "player_stats", "rounds", "round_player_sides", "player_round_stats", "utility_events", "events"})
	exec(`DELETE FROM utility_events WHERE match_id = 2 AND kind = 'flash' AND seq > 2`)
	exec(`DELETE FROM events WHERE match_id = 2 AND kind = 'kill' AND attacker = ? AND victim = ? AND tick = 1300`, utilMate, utilE3)
	storeFlashBlinds(t, st, path, 1, 64)
	storeFlashBlinds(t, st, path, 2, 64)
	seedKillCreditAll(t, db)
	// Raw-seeded ready matches model analyzed rows: the import stamps
	// analyzed_rule_version before a match flips to ready, and every
	// analysis-dependent read — the pool probes of AnalysisPending included —
	// gates on the stamp.
	stampReadyAnalyzed(t, st, db)
	return st, InstallReadGate(st)
}

// TestProfileStyleMetricsKnownAnswers (was TestProfileStyleMetricsEqualLive):
// each of the six profile_style_* metrics, read through the read gate, equals
// its known answer for every scope of cellFamilyScopes, NULL included.
func TestProfileStyleMetricsKnownAnswers(t *testing.T) {
	st, _ := seedStyleTwoMatches(t)
	checkCellsKnown(t, st, styleKnown, cellFamilyScopes(styleP))
}

// TestProfileUtilityMetricsKnownAnswers (was TestProfileUtilityMetricsEqualLive):
// each of the nine profile_utility_* metrics, read through the read gate, equals
// its known answer for every scope of cellFamilyScopes, NULL included.
func TestProfileUtilityMetricsKnownAnswers(t *testing.T) {
	st, _ := seedUtilityTwoMatches(t)
	checkCellsKnown(t, st, utilityKnown, cellFamilyScopes(utilSubject))
}

// cloneUtilityMatch copies match 1's rows of each table into match 2 (the
// match_id column is rewritten to 2; every other column is copied as is).
func cloneUtilityMatch(t *testing.T, db *sql.DB, tables []string) {
	t.Helper()
	for _, tb := range tables {
		info, err := db.Query(`PRAGMA table_info(` + tb + `)`)
		if err != nil {
			t.Fatalf("table_info %s: %v", tb, err)
		}
		var cols []string
		for info.Next() {
			var cid, notnull, pk int
			var name, typ string
			var dflt any
			if err := info.Scan(&cid, &name, &typ, &notnull, &dflt, &pk); err != nil {
				t.Fatalf("scan table_info %s: %v", tb, err)
			}
			cols = append(cols, name)
		}
		_ = info.Close()
		var names, sel []string
		for _, c := range cols {
			if c == "id" {
				continue // an autoincrement key: the copy takes new ids
			}
			names = append(names, c)
			if c == "match_id" {
				sel = append(sel, "2")
			} else {
				sel = append(sel, c)
			}
		}
		q := `INSERT INTO ` + tb + ` (` + strings.Join(names, ", ") + `) SELECT ` + strings.Join(sel, ", ") + ` FROM ` + tb + ` WHERE match_id = 1`
		if _, err := db.Exec(q); err != nil {
			t.Fatalf("clone %s: %v", tb, err)
		}
	}
}
