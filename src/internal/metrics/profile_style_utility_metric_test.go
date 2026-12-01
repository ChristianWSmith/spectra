package metrics

import (
	"context"
	"database/sql"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/store"
)

// The P3 style and P7 utility cells as live-scope builtins (LAZY-METRICS-PLAN
// phase 4, steps 7 and 8). Each stored profile_style_* or profile_utility_*
// metric is the window-minus-baseline statement of one live cell, so each must
// read the same value as the live CellDeltas entry for the same cell.

// cellFamilyScopes are the scopes the two family equality tests run: each
// baseline (all_other, previous, same_map), a side filter, a map filter, a map
// that matches nothing, an all-window scope whose baseline is empty (NULL), and
// a window of both matches. A scope whose window or baseline set is empty gives
// NULL on both sides, so the NULL case is compared too.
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

// checkCellsEqualLive fails unless each cell's stored metric (its career_ name
// with storedPrefix in place of career_) reads the live CellDeltas value for
// every scope, NULL included. Each cell must also carry a value in at least one
// scope, so the equality is not NULL = NULL throughout.
func checkCellsEqualLive(t *testing.T, st *store.Store, cells []profileCellDelta, storedPrefix string, scopes []LiveScope) {
	t.Helper()
	nonNull := map[string]bool{}
	for _, lc := range scopes {
		live, err := RunProfileLive(context.Background(), st, lc)
		if err != nil {
			t.Fatalf("RunProfileLive(%+v): %v", lc, err)
		}
		for _, c := range cells {
			name := storedPrefix + strings.TrimPrefix(c.Metric, "career_")
			var want *float64
			if v, ok := live.CellDeltas[c.Metric]; ok {
				want = &v
			}
			got := deltaMetricValue(t, st, name, deltaScope(lc))
			sameOptFloat(t, name, lc, got, want)
			if got != nil {
				nonNull[name] = true
			}
		}
	}
	for _, c := range cells {
		name := storedPrefix + strings.TrimPrefix(c.Metric, "career_")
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
	// Q's kill of R, assisted by P, in both matches: the assist share is NULL
	// when the team has no counted assist, so each set needs one.
	exec(`INSERT INTO events (match_id, seq, tick, round, kind, attacker, victim, weapon, assister, assisted_flash) VALUES (2, 11, 111, 1, 'kill', ?, ?, 'AK-47', ?, 0)`, styleQ, styleR, styleP)
	exec(`INSERT INTO events (match_id, seq, tick, round, kind, attacker, victim, weapon, assister, assisted_flash) VALUES (1, 100, 3000, 1, 'kill', ?, ?, 'AK-47', ?, 0)`, styleQ, styleR, styleP)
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
	return st, InstallReadGate(st)
}

// TestProfileStyleMetricsEqualLive: each of the six profile_style_* metrics,
// read through ReadLiveMetricRows, equals the live CellDeltas entry of the same
// cell for every scope of cellFamilyScopes, NULL included.
func TestProfileStyleMetricsEqualLive(t *testing.T) {
	if len(profileStyleCellDeltas) != 6 {
		t.Fatalf("profileStyleCellDeltas = %d cells, want 6", len(profileStyleCellDeltas))
	}
	st, _ := seedStyleTwoMatches(t)
	checkCellsEqualLive(t, st, profileStyleCellDeltas, "profile_style_", cellFamilyScopes(styleP))
}

// TestProfileUtilityMetricsEqualLive: each of the nine profile_utility_* metrics,
// read through ReadLiveMetricRows, equals the live CellDeltas entry of the same
// cell for every scope of cellFamilyScopes, NULL included.
func TestProfileUtilityMetricsEqualLive(t *testing.T) {
	if len(profileUtilityCellDeltas) != 9 {
		t.Fatalf("profileUtilityCellDeltas = %d cells, want 9", len(profileUtilityCellDeltas))
	}
	st, _ := seedUtilityTwoMatches(t)
	checkCellsEqualLive(t, st, profileUtilityCellDeltas, "profile_utility_", cellFamilyScopes(utilSubject))
}
