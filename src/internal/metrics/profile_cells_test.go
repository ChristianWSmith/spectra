package metrics

import (
	"context"
	"database/sql"
	"math"
	"path/filepath"
	"strings"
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

// TestLiveProfileSetFoldCells: the set-form cells on the live path (KPR, DPR,
// K/D, ADR, clutch win %), over the clutch fixture of clutch_size_metrics_test.go.
// The subject is clutchS in matches 1 and 2. extracted_at is set so match 2 is
// the most recent: the window 1 is {2} and the baseline all_other is {1}.
//
// The subject's counted kills and deaths follow the fixture's round templates
// (clutchKills): a win round kills five and never dies; a lose round kills 5-N
// (N the clutch size) and dies once.
//
//	match 1, 10 rounds (win(1), win(1), lose(1), lose(2), lose(2), win(3),
//	win(4), lose(4), lose(4), lose(4)): kills 5+5+4+3+3+5+5+1+1+1 = 33, deaths 6
//	match 2, 4 rounds (win(1), lose(2), win(3), lose(1)): kills 5+3+5+4 = 17, deaths 2
//	rounds recorded (player_round_stats): match 1 10, match 2 4
//	clutches won / situations: match 1 4 of 10 (R1, R2, R6, R7); match 2 2 of 4
//
//	KPR:          window 17/4 = 4.25;  baseline 33/10 = 3.3;   delta 0.95
//	DPR:          window 2/4 = 0.5;    baseline 6/10 = 0.6;    delta -0.1
//	K/D:          window 17/max(2,1) = 8.5;  baseline 33/max(6,1) = 5.5;  delta 3.0
//	clutch win %: window 2/4 = 0.5;    baseline 4/10 = 0.4;    delta 0.1
//	ADR:          the fixture has no damage events: window 0/4, baseline 0/10, delta 0
//
// Window all against the empty all_other baseline: every cell delta is NULL.
func TestLiveProfileSetFoldCells(t *testing.T) {
	const steam = clutchS
	path := filepath.Join(t.TempDir(), "profile_setfold.db")
	st, err := store.Open(path)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() {
		_ = st.CloseRO()
		_ = st.Close()
	})
	seedClutchFixture(t, path)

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
	exec(`UPDATE matches SET extracted_at = ? WHERE id = 1`, "2026-01-01 00:00:00")
	exec(`UPDATE matches SET extracted_at = ? WHERE id = 2`, "2026-01-02 00:00:00")
	for _, m := range []struct {
		id     int
		rounds int
	}{{1, 10}, {2, 4}} {
		exec(`INSERT INTO player_stats (match_id, steam_id, side, won, entry_kills, entry_deaths) VALUES (?, ?, 'ct', 0, 0, 0)`, m.id, steam)
		for r := 1; r <= m.rounds; r++ {
			exec(`INSERT INTO player_round_stats (match_id, round, steam_id, kast, side) VALUES (?, ?, ?, 0, 'ct')`, m.id, r, steam)
		}
	}

	out, err := RunProfileLive(context.Background(), st, LiveScope{SteamID: steam, Window: "1", Map: "all", Side: "all", Mode: "all", Baseline: "all_other"})
	if err != nil {
		t.Fatalf("RunProfileLive(1, all_other): %v", err)
	}
	check := func(name string, want float64) {
		t.Helper()
		got, ok := out.CellDeltas[name]
		if !ok || math.Abs(got-want) > 1e-9 {
			t.Fatalf("%s delta = %v (present %v), want %v", name, got, ok, want)
		}
	}
	check("career_kpr", 0.95)
	check("career_dpr", -0.1)
	check("career_kd", 3.0)
	check("career_adr", 0)
	check("career_clutch_win_rate", 0.1)

	out, err = RunProfileLive(context.Background(), st, LiveScope{SteamID: steam, Window: "all", Map: "all", Side: "all", Mode: "all", Baseline: "all_other"})
	if err != nil {
		t.Fatalf("RunProfileLive(all, all_other): %v", err)
	}
	for _, name := range []string{"career_kpr", "career_dpr", "career_kd", "career_adr", "career_clutch_win_rate"} {
		if v, ok := out.CellDeltas[name]; ok {
			t.Fatalf("%s delta over an empty baseline = %v, want NULL", name, v)
		}
	}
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

// TestLiveProfileUtilityBaselines: the P7 utility cells on the live path. The
// baseline is match 1 of the utility fixture (utility_metrics_test.go header).
// The window is match 2, a copy of match 1 with the flashes 3-10 (no blinds)
// removed from utility_events and the teammate's kill of E3 at tick 1300
// removed from events. Match 2 is the most recent (extracted_at), so window 1 is
// {2} and baseline all_other is {1}.
//
// Match 1 (baseline) for F: flashes 10, successes 2, enemy blinds 4, blind time
// 15270 ms, HE damage 40 over 5 HE, utility damage 41 over 4 rounds, blind kills
// 2, flash assists 3, self-flashes 1, unused utility 0 (F is never killed).
// Match 2 (window) for F: flashes 2 (flashes 1 and 2 only), successes 2, enemy
// blinds 4, blind time 15270 ms, HE damage 40 over 5 HE, utility damage 41 over
// 4 rounds, blind kills 2, flash assists 2 (the (1300, E3) kill is gone; the
// (1100, E1) and (1400, E2) kills remain), self-flashes 1, unused 0.
//
//	flash success rate:          window 2/2 = 1.0;   baseline 2/10 = 0.2;   delta 0.8
//	enemies blinded per flash:   window 4/2 = 2.0;   baseline 4/10 = 0.4;   delta 1.6
//	enemy blind time per flash:  window 15.270/2 = 7.635; baseline 15.270/10 = 1.527; delta 6.108
//	utility damage per round:    window 41/4 = 10.25; baseline 41/4 = 10.25; delta 0
//	unused utility per round:    window 0/4 = 0;     baseline 0/4 = 0;      delta 0
//	blind kills (count):         window 2;           baseline 2;            delta 0
//	flash assists (count):       window 2;           baseline 3;            delta -1
//	self-flashes (count):        window 1;           baseline 1;            delta 0
func TestLiveProfileUtilityBaselines(t *testing.T) {
	path := filepath.Join(t.TempDir(), "profile_util.db")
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

	out, err := RunProfileLive(context.Background(), st, LiveScope{SteamID: utilSubject, Window: "1", Map: "all", Side: "all", Mode: "all", Baseline: "all_other"})
	if err != nil {
		t.Fatalf("RunProfileLive: %v", err)
	}
	want := map[string]float64{
		"career_flash_success_rate":         0.8,
		"career_enemies_blinded_per_flash":  1.6,
		"career_enemy_blind_time_per_flash": 6.108,
		"career_utility_damage_per_round":   0,
		"career_unused_utility_per_round":   0,
		"career_blind_kills":                0,
		"career_flash_assists":              -1,
		"career_self_flashes":               0,
	}
	for name, w := range want {
		got, ok := out.CellDeltas[name]
		if !ok || math.Abs(got-w) > 1e-9 {
			t.Fatalf("%s delta = %v (present %v), want %v", name, got, ok, w)
		}
	}

	// Window all against the empty baseline (match 1 and 2 are both in the window
	// of 'all', so all_other is empty): no utility cell carries a value.
	out, err = RunProfileLive(context.Background(), st, LiveScope{SteamID: utilSubject, Window: "all", Map: "all", Side: "all", Mode: "all", Baseline: "all_other"})
	if err != nil {
		t.Fatalf("RunProfileLive(all): %v", err)
	}
	for name := range want {
		if _, ok := out.CellDeltas[name]; ok {
			t.Fatalf("%s delta over an empty baseline is present, want NULL", name)
		}
	}
}
