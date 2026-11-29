package metrics

import (
	"context"
	"database/sql"
	"math"
	"path/filepath"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/store"
)

// Known-answer test for the P3 style cells on the live path (profile_style_live.go).
//
// Match 1 is the style fixture (profile_style_test.go): P, Q on Alpha, R, S on
// Bravo. Its damage: P 100 of Alpha's 130, so P's damage share is 100 / 130 = 10/13.
//
// Match 2 is seeded here with three players, P (ct, Alpha), Q (ct, Alpha) and R
// (t, Bravo), two rounds' worth of damage events and no kills:
//
//	P to R 30, Q to R 20, R to P 10
//
// So in match 2 P's damage is 30, Alpha's damage is 30 + 20 = 50, and P's damage
// share is 30 / 50 = 0.6.
//
// Window 1 is match 2 (the most recent by id, no patch or import time is seeded);
// baseline all_other is match 1. Damage share, pooled over the set's matches:
//
//	window     30 / 50 = 3/5
//	baseline  100 / 130 = 10/13
//	delta      3/5 - 10/13 = (39 - 50) / 65 = -11/65 (about -0.1692)
//
// Match 2 also has one round for P (no trade kills, no traded deaths, no kills),
// so P's trade involvement per round is 0 / 1 = 0. Match 1 gives P (1 + 0) / 2 =
// 0.5, so the trade involvement delta is 0 - 0.5 = -0.5.
//
// An all-window scope has an empty all_other baseline, so the delta is NULL.
func TestLiveProfileStyleBaselines(t *testing.T) {
	path := filepath.Join(t.TempDir(), "style_live.db")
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
	_ = db.Close()

	out, err := RunProfileLive(context.Background(), st, LiveScope{SteamID: styleP, Window: "1", Map: "all", Side: "all", Mode: "all", Baseline: "all_other"})
	if err != nil {
		t.Fatalf("RunProfileLive: %v", err)
	}
	got, ok := out.CellDeltas["career_damage_share"]
	want := -11.0 / 65.0
	if !ok || math.Abs(got-want) > 1e-9 {
		t.Fatalf("career_damage_share delta = %v (present %v), want %v", got, ok, want)
	}
	got, ok = out.CellDeltas["career_trade_involvement_per_round"]
	if !ok || math.Abs(got-(-0.5)) > 1e-9 {
		t.Fatalf("career_trade_involvement_per_round delta = %v (present %v), want -0.5", got, ok)
	}

	// An all-window scope leaves the all_other baseline empty: no style delta.
	out, err = RunProfileLive(context.Background(), st, LiveScope{SteamID: styleP, Window: "all", Map: "all", Side: "all", Mode: "all", Baseline: "all_other"})
	if err != nil {
		t.Fatalf("RunProfileLive (all): %v", err)
	}
	for _, name := range []string{"career_damage_share", "career_assist_share", "career_kill_after_death_share", "career_utility_enabled_kill_share", "career_trade_involvement_per_round", "career_opening_attempt_rate"} {
		if _, ok := out.CellDeltas[name]; ok {
			t.Fatalf("%s delta over an empty baseline is present, want NULL", name)
		}
	}
}
