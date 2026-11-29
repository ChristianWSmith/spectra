package metrics

import (
	"context"
	"database/sql"
	"math"
	"path/filepath"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/store"
)

// TestLiveProfileCellBaselines: the per-cell baselines on the live path (win %,
// KAST, opening success). The player has four matches, ranked most recent
// first by id (no patch or import time is seeded): 4, 3, 2, 1.
//
//	id  map        won  entry_kills  entry_deaths  rounds  kast flags
//	1   de_mirage  1    0            1             4       3
//	2   de_mirage  1    1            0             2       1
//	3   de_dust2   1    2            0             3       2
//	4   de_dust2   0    1            2             5       2
//
// Window 2 is {4,3}; baseline all_other is {2,1}.
//
//	win %:        window 1/2 = 0.5;  baseline 2/2 = 1.0;  delta 0.5 - 1.0 = -0.5
//	KAST:         window 4/8 = 0.5 (flags 2+2 over rounds 5+3);
//	              baseline 4/6 = 2/3 (flags 1+3 over rounds 2+4);
//	              delta 0.5 - 2/3 = -1/6 (about -0.1667)
//	opening:      window (1+2)/((1+2)+(2+0)) = 3/5 = 0.6;
//	              baseline (1+0)/((1+0)+(0+1)) = 1/2 = 0.5;
//	              delta 0.6 - 0.5 = +0.1
//
// The cells are pooled over the matches (sum over sum), not a mean of per-match
// rates: the pooled opening delta is 0.1, where a mean of per-match rates
// would give (1/3 + 1)/2 - (1 + 0)/2 = 1/6.
//
// Same-map on de_dust2 with window 1: the window is {4}, the baseline
// same_map is {3} (rank 2 on that map).
//
//	KAST:    window 2/5 = 0.4;  baseline 2/3;  delta 0.4 - 2/3 = -4/15 (about -0.2667)
//	opening: window 1/(1+2) = 1/3;  baseline 2/(2+0) = 1.0;  delta 1/3 - 1 = -2/3
//	win %:   window 0;  baseline 1;  delta -1.0
func TestLiveProfileCellBaselines(t *testing.T) {
	const steam = "76561198000000002"
	path := filepath.Join(t.TempDir(), "profile_cells.db")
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
		{1, "de_mirage", "t", 1, 0, 1, 4, 3},
		{2, "de_mirage", "ct", 1, 1, 0, 2, 1},
		{3, "de_dust2", "t", 1, 2, 0, 3, 2},
		{4, "de_dust2", "ct", 0, 1, 2, 5, 2},
	}
	for _, s := range seeds {
		if _, err := db.Exec(`INSERT INTO matches (id, path, sha256, size, map, status, side_switches) VALUES (?, ?, ?, 1024, ?, 'ready', 0)`, s.id, "cell-"+string(rune('0'+s.id))+".dem", "cell-sha-"+string(rune('0'+s.id)), s.mp); err != nil {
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

	run := func(window, mp, baseline string) ProfileScopeValues {
		t.Helper()
		out, err := RunProfileLive(context.Background(), st, LiveScope{SteamID: steam, Window: window, Map: mp, Side: "all", Mode: "all", Baseline: baseline})
		if err != nil {
			t.Fatalf("RunProfileLive(%s, %s, %s): %v", window, mp, baseline, err)
		}
		return out
	}
	check := func(name string, got float64, ok bool, want float64) {
		t.Helper()
		if !ok || math.Abs(got-want) > 1e-9 {
			t.Fatalf("%s = %v (present %v), want %v", name, got, ok, want)
		}
	}
	cell := func(out ProfileScopeValues, name string) (float64, bool) {
		v, ok := out.CellDeltas[name]
		return v, ok
	}

	// Window 2 against all_other.
	out := run("2", "all", "all_other")
	v, ok := cell(out, "win_pct")
	check("win_pct delta (2 vs all_other)", v, ok, -0.5)
	v, ok = cell(out, "career_kast")
	check("career_kast delta (2 vs all_other)", v, ok, -1.0/6.0)
	v, ok = cell(out, "career_opening_rate")
	check("career_opening_rate delta (2 vs all_other)", v, ok, 0.1)

	// Same-map baseline on de_dust2 with a one-match window.
	out = run("1", "de_dust2", "same_map")
	v, ok = cell(out, "win_pct")
	check("win_pct delta (dust2 1 vs same_map)", v, ok, -1.0)
	v, ok = cell(out, "career_kast")
	check("career_kast delta (dust2 1 vs same_map)", v, ok, -4.0/15.0)
	v, ok = cell(out, "career_opening_rate")
	check("career_opening_rate delta (dust2 1 vs same_map)", v, ok, -2.0/3.0)

	// Window all against an empty all_other baseline: every delta is NULL, so no
	// cell carries a value.
	out = run("all", "all", "all_other")
	for _, name := range []string{"win_pct", "career_kast", "career_opening_rate"} {
		if _, ok := cell(out, name); ok {
			t.Fatalf("%s delta over an empty baseline is present, want NULL", name)
		}
	}

	// Baseline none: no baseline, so no cell deltas.
	out = run("2", "all", "none")
	if len(out.CellDeltas) != 0 {
		t.Fatalf("cell deltas with baseline none = %v, want none", out.CellDeltas)
	}
}
