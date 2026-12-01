package metrics

import (
	"context"
	"database/sql"
	"math"
	"path/filepath"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/store"
)

// seedDeltaCells opens a store with the six matches of the P1 known answer
// (seedProfileWindow's rows) and three rounds per match for the player, so the
// KAST and opening cells have data. Ranked most recent first 6..1 (no patch or
// import time is seeded, so id order is the order). The round KAST flags are
// set so the window and the baselines differ. It installs the read gate.
//
//	id  map        side  won  ek  ed  kast flags (of 3 rounds)
//	1   de_mirage  t     0    0   1   1
//	2   de_mirage  ct    1    1   0   3
//	3   de_mirage  t     1    1   1   2
//	4   de_mirage  ct    0    0   2   0
//	5   de_dust2   t     1    2   0   2
//	6   de_dust2   ct    1    1   1   3
func seedDeltaCells(t *testing.T, steam string) (*store.Store, *ReadGate) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "delta_cells.db")
	db, err := sql.Open("sqlite", path+"?_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(path)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() {
		_ = st.CloseRO()
		_ = st.Close()
	})
	seeds := []struct {
		id                int
		mp, side          string
		won, ek, ed       int
		rounds, kastFlags int
	}{
		{1, "de_mirage", "t", 0, 0, 1, 3, 1},
		{2, "de_mirage", "ct", 1, 1, 0, 3, 3},
		{3, "de_mirage", "t", 1, 1, 1, 3, 2},
		{4, "de_mirage", "ct", 0, 0, 2, 3, 0},
		{5, "de_dust2", "t", 1, 2, 0, 3, 2},
		{6, "de_dust2", "ct", 1, 1, 1, 3, 3},
	}
	for _, s := range seeds {
		if _, err := db.Exec(`INSERT INTO matches (id, path, sha256, size, map, status, side_switches) VALUES (?, ?, ?, 1024, ?, 'ready', 0)`, s.id, "dc-"+string(rune('0'+s.id))+".dem", "dc-sha-"+string(rune('0'+s.id)), s.mp); err != nil {
			t.Fatalf("seed match: %v", err)
		}
		if _, err := db.Exec(`INSERT INTO player_stats (match_id, steam_id, side, won, entry_kills, entry_deaths) VALUES (?, ?, ?, ?, ?, ?)`, s.id, steam, s.side, s.won, s.ek, s.ed); err != nil {
			t.Fatalf("seed player_stats: %v", err)
		}
		for r := 1; r <= s.rounds; r++ {
			kast := 0
			if r <= s.kastFlags {
				kast = 1
			}
			if _, err := db.Exec(`INSERT INTO player_round_stats (match_id, round, steam_id, kast, side) VALUES (?, ?, ?, ?, ?)`, s.id, r, steam, kast, s.side); err != nil {
				t.Fatalf("seed player_round_stats: %v", err)
			}
		}
	}
	_ = db.Close()
	return st, InstallReadGate(st)
}

// deltaMetricValue reads a one-row stored cell (dim ”) for one scope and
// returns its value (nil when the row is NULL).
func deltaMetricValue(t *testing.T, st *store.Store, name string, sc store.RawScope) *float64 {
	t.Helper()
	rows, err := st.ReadLiveMetricRows(name, sc)
	if err != nil {
		t.Fatalf("ReadLiveMetricRows(%s, %+v): %v", name, sc, err)
	}
	if len(rows) != 1 {
		t.Fatalf("ReadLiveMetricRows(%s, %+v) = %d rows, want 1", name, sc, len(rows))
	}
	return rows[0].Value
}

// sameOptFloat fails unless got and want are both NULL or both within 1e-9.
func sameOptFloat(t *testing.T, label string, lc LiveScope, got, want *float64) {
	t.Helper()
	switch {
	case got == nil && want == nil:
	case got == nil || want == nil:
		t.Fatalf("%s %+v: metric = %v, live = %v", label, lc, got, want)
	case math.Abs(*got-*want) > 1e-9:
		t.Fatalf("%s %+v: metric = %v, live = %v", label, lc, *got, *want)
	}
}

// deltaScopes are the scopes the four delta equality tests run: each baseline
// value (all_other, previous, same_map) with a window, map and side that give
// the delta a value, plus an empty baseline (all window, all_other) that gives
// NULL.
func deltaScopes(steam string) []LiveScope {
	return []LiveScope{
		{SteamID: steam, Window: "2", Map: "all", Side: "all", Baseline: "all_other"},
		{SteamID: steam, Window: "1", Map: "all", Side: "all", Baseline: "all_other"},
		{SteamID: steam, Window: "3", Map: "all", Side: "t", Baseline: "all_other"},
		{SteamID: steam, Window: "2", Map: "all", Side: "all", Baseline: "previous"},
		{SteamID: steam, Window: "1", Map: "all", Side: "all", Baseline: "previous"},
		{SteamID: steam, Window: "1", Map: "de_mirage", Side: "all", Baseline: "same_map"},
		{SteamID: steam, Window: "2", Map: "de_mirage", Side: "ct", Baseline: "same_map"},
		{SteamID: steam, Window: "2", Map: "de_dust2", Side: "all", Baseline: "same_map"},
		{SteamID: steam, Window: "all", Map: "all", Side: "all", Baseline: "all_other"},
	}
}

// deltaScope is the store scope of a live scope for the delta metrics.
func deltaScope(lc LiveScope) store.RawScope {
	return store.RawScope{SteamID: lc.SteamID, Window: lc.Window, Map: lc.Map, Side: lc.Side, Baseline: lc.Baseline}
}

// TestProfileWinRateDeltaMetricEqualsLive: the window-minus-baseline win rate
// metric, read through the read gate for the same binds, equals the live
// statement's WinRateDelta for every scope of deltaScopes. The known answer
// window 2 against all_other is 1.0 - 0.5 = +0.5 (the baseline {2,1} of the
// window fixture wins 2 of 4 of {4,3,2,1}).
func TestProfileWinRateDeltaMetricEqualsLive(t *testing.T) {
	st, _ := seedDeltaCells(t, steamSets)
	for _, lc := range deltaScopes(steamSets) {
		live, err := RunProfileLive(context.Background(), st, lc)
		if err != nil {
			t.Fatalf("RunProfileLive(%+v): %v", lc, err)
		}
		got := deltaMetricValue(t, st, "profile_winrate_delta", deltaScope(lc))
		sameOptFloat(t, "win rate delta", lc, got, live.WinRateDelta)
	}
	got := deltaMetricValue(t, st, "profile_winrate_delta", deltaScope(LiveScope{SteamID: steamSets, Window: "2", Map: "all", Side: "all", Baseline: "all_other"}))
	if got == nil || math.Abs(*got-0.5) > 1e-9 {
		t.Fatalf("win rate delta (2 vs all_other) = %v, want +0.5", got)
	}
}

// TestProfileWinRateNotableMetricEqualsLive: the notable flag metric equals the
// live statement's WinRateNotable for every scope of deltaScopes, NULL included.
// Known answers: window 1 against all_other is 0 (the window rate 1.0 is 0.4
// from the baseline's 0.6, under one population sd of 0.49), window 2 against
// all_other is 1 (0.5 from 0.5, a full sd).
func TestProfileWinRateNotableMetricEqualsLive(t *testing.T) {
	st, _ := seedDeltaCells(t, steamSets)
	for _, lc := range deltaScopes(steamSets) {
		live, err := RunProfileLive(context.Background(), st, lc)
		if err != nil {
			t.Fatalf("RunProfileLive(%+v): %v", lc, err)
		}
		got := deltaMetricValue(t, st, "profile_winrate_notable", deltaScope(lc))
		sameOptFloat(t, "notable flag", lc, got, live.WinRateNotable)
	}
	flag := func(window string) *float64 {
		return deltaMetricValue(t, st, "profile_winrate_notable", deltaScope(LiveScope{SteamID: steamSets, Window: window, Map: "all", Side: "all", Baseline: "all_other"}))
	}
	if v := flag("1"); v == nil || *v != 0 {
		t.Fatalf("notable (1 vs all_other) = %v, want 0", v)
	}
	if v := flag("2"); v == nil || *v != 1 {
		t.Fatalf("notable (2 vs all_other) = %v, want 1", v)
	}
}

// TestProfileKastDeltaMetricEqualsLive: the KAST delta metric equals the live
// cell career_kast (CellDeltas) for every scope of deltaScopes, NULL when the
// live cell has no entry.
func TestProfileKastDeltaMetricEqualsLive(t *testing.T) {
	st, _ := seedDeltaCells(t, steamSets)
	for _, lc := range deltaScopes(steamSets) {
		live, err := RunProfileLive(context.Background(), st, lc)
		if err != nil {
			t.Fatalf("RunProfileLive(%+v): %v", lc, err)
		}
		var want *float64
		if v, ok := live.CellDeltas["career_kast"]; ok {
			want = &v
		}
		got := deltaMetricValue(t, st, "profile_kast_delta", deltaScope(lc))
		sameOptFloat(t, "career_kast delta", lc, got, want)
	}
}

// TestProfileOpeningDeltaMetricEqualsLive: the opening success delta metric
// equals the live cell career_opening_rate (CellDeltas) for every scope of
// deltaScopes, NULL when the live cell has no entry.
func TestProfileOpeningDeltaMetricEqualsLive(t *testing.T) {
	st, _ := seedDeltaCells(t, steamSets)
	for _, lc := range deltaScopes(steamSets) {
		live, err := RunProfileLive(context.Background(), st, lc)
		if err != nil {
			t.Fatalf("RunProfileLive(%+v): %v", lc, err)
		}
		var want *float64
		if v, ok := live.CellDeltas["career_opening_rate"]; ok {
			want = &v
		}
		got := deltaMetricValue(t, st, "profile_opening_delta", deltaScope(lc))
		sameOptFloat(t, "career_opening_rate delta", lc, got, want)
	}
}
