package metrics

import (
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
		if _, err := db.Exec(`INSERT INTO player_stats (match_id, steam_id, side, won) VALUES (?, ?, ?, ?)`, s.id, steam, s.side, s.won); err != nil {
			t.Fatalf("seed player_stats: %v", err)
		}
		if _, err := db.Exec(`INSERT INTO player_streaks (match_id, steam_id, entry_kills, entry_deaths, best_streak) VALUES (?, ?, ?, ?, 0)`, s.id, steam, s.ek, s.ed); err != nil {
			t.Fatalf("seed player_streaks: %v", err)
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
		t.Fatalf("%s %+v: metric = %v, want %v", label, lc, got, want)
	case math.Abs(*got-*want) > 1e-9:
		t.Fatalf("%s %+v: metric = %v, want %v", label, lc, *got, *want)
	}
}

// pf is a known-answer value; a NULL answer is a nil *float64.
func pf(v float64) *float64 { return &v }

// deltaKnown is the known answer of the four stored delta metrics for each
// scope of deltaScopes (same order), on the seedDeltaCells fixture. The values
// were read from the live statements before those were removed (LAZY-METRICS-
// PLAN phase 4, step 9). Each row holds the window-minus-baseline value of the
// win rate, the notable flag, the KAST cell and the opening cell; nil is NULL.
type deltaKnownRow struct {
	winRate, notable, kast, opening *float64
}

var deltaKnown = []deltaKnownRow{
	// window 2, all_other: win 1.0 - 0.5; notable (exactly one sd); KAST and opening.
	{pf(0.5), pf(1), pf(1.0 / 3.0), pf(5.0 / 12.0)},
	// window 1, all_other: win 1.0 - 0.6; not notable; KAST 7/15.
	{pf(0.4), pf(0), pf(7.0 / 15.0), pf(0)},
	// window 3, side t, all_other: the baseline is empty, so every value is NULL.
	{nil, nil, nil, nil},
	// window 2, previous: win 1.0 - 0.5; notable; KAST and opening 0.5.
	{pf(0.5), pf(1), pf(0.5), pf(0.5)},
	// window 1, previous: win 1.0 - 1.0 = 0; one-match baseline has sd 0, so the flag is NULL.
	{pf(0), nil, pf(1.0 / 3.0), pf(-0.5)},
	// window 1 on de_mirage, same_map: win 0 - 2/3; notable; KAST -2/3; opening -0.5.
	{pf(-2.0 / 3.0), pf(1), pf(-2.0 / 3.0), pf(-0.5)},
	// window 2 on de_mirage for side ct, same_map: the baseline is empty.
	{nil, nil, nil, nil},
	// window 2 on de_dust2, same_map: the baseline is empty.
	{nil, nil, nil, nil},
	// window all, all_other: the baseline is empty.
	{nil, nil, nil, nil},
}

// deltaKnownScopes is the scope list deltaKnown rows follow.
func deltaKnownScopes() []LiveScope { return deltaScopes(steamSets) }

// deltaCheck reads one stored delta metric for every scope of deltaKnownScopes
// and compares it with the want column of deltaKnown.
func deltaCheck(t *testing.T, name, label string, want func(deltaKnownRow) *float64) {
	t.Helper()
	st, _ := seedDeltaCells(t, steamSets)
	for i, lc := range deltaKnownScopes() {
		got := deltaMetricValue(t, st, name, deltaScope(lc))
		sameOptFloat(t, label, lc, got, want(deltaKnown[i]))
	}
}

// TestProfileWinRateDeltaKnownAnswers (was TestProfileWinRateDeltaMetricEqualsLive):
// the window-minus-baseline win rate, read through the read gate, for every
// scope of deltaScopes. The known answer window 2 against all_other is
// 1.0 - 0.5 = +0.5 (the baseline {2,1} of the window fixture wins 2 of 4 of {4,3,2,1}).
func TestProfileWinRateDeltaKnownAnswers(t *testing.T) {
	deltaCheck(t, "profile_winrate_delta", "win rate delta", func(r deltaKnownRow) *float64 { return r.winRate })
	st, _ := seedDeltaCells(t, steamSets)
	got := deltaMetricValue(t, st, "profile_winrate_delta", deltaScope(LiveScope{SteamID: steamSets, Window: "2", Map: "all", Side: "all", Baseline: "all_other"}))
	if got == nil || math.Abs(*got-0.5) > 1e-9 {
		t.Fatalf("win rate delta (2 vs all_other) = %v, want +0.5", got)
	}
}

// TestProfileWinRateBaselineSdKnownAnswers: the stored baseline sd is unthresholded
// (profile_winrate_baseline_sd), and the notability decision is applied here as the
// display rule documents it: |delta| >= sd with sd > 0. Known answers: window 1
// against all_other has sd sqrt(0.24) = 0.49 (baseline mean 0.6), window 2 against
// all_other has sd 0.5. The notable column of deltaKnown is the decision's expected value.
func TestProfileWinRateBaselineSdKnownAnswers(t *testing.T) {
	st, _ := seedDeltaCells(t, steamSets)
	for i, lc := range deltaKnownScopes() {
		sd := deltaMetricValue(t, st, "profile_winrate_baseline_sd", deltaScope(lc))
		delta := deltaMetricValue(t, st, "profile_winrate_delta", deltaScope(lc))
		want := deltaKnown[i].notable
		if sd == nil || delta == nil {
			sameOptFloat(t, "notable flag", lc, nil, want)
			continue
		}
		var notable *float64
		if *sd > 1e-9 {
			notable = pf(0)
			if math.Abs(*delta) >= *sd-1e-9 {
				notable = pf(1)
			}
		}
		sameOptFloat(t, "notable flag", lc, notable, want)
	}
	if v := deltaMetricValue(t, st, "profile_winrate_baseline_sd", deltaScope(LiveScope{SteamID: steamSets, Window: "1", Map: "all", Side: "all", Baseline: "all_other"})); v == nil || math.Abs(*v-math.Sqrt(0.24)) > 1e-9 {
		t.Fatalf("baseline sd (1 vs all_other) = %v, want sqrt(0.24)", v)
	}
	if v := deltaMetricValue(t, st, "profile_winrate_baseline_sd", deltaScope(LiveScope{SteamID: steamSets, Window: "2", Map: "all", Side: "all", Baseline: "all_other"})); v == nil || math.Abs(*v-0.5) > 1e-9 {
		t.Fatalf("baseline sd (2 vs all_other) = %v, want 0.5", v)
	}
}

// TestProfileKastDeltaKnownAnswers (was TestProfileKastDeltaMetricEqualsLive):
// the KAST delta cell for every scope of deltaScopes, NULL when the baseline has
// no rounds.
func TestProfileKastDeltaKnownAnswers(t *testing.T) {
	deltaCheck(t, "profile_kast_delta", "career_kast delta", func(r deltaKnownRow) *float64 { return r.kast })
}

// TestProfileOpeningDeltaKnownAnswers (was TestProfileOpeningDeltaMetricEqualsLive):
// the opening success delta cell for every scope of deltaScopes, NULL when a set
// has no opening tags.
func TestProfileOpeningDeltaKnownAnswers(t *testing.T) {
	deltaCheck(t, "profile_opening_delta", "career_opening_rate delta", func(r deltaKnownRow) *float64 { return r.opening })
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
