package metrics

import (
	"database/sql"
	"path/filepath"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/store"
)

// Known-answer fixture for the per-kind thrown counts, the per-kind unused
// utility value at death, and the team utility footers. One match (id 1), two
// rounds, 64 ticks per second.
//
// Players: A (ct, team Alpha) and B (t, team Bravo). Both are humans.
//
// Throws (utility_events, thrower = kind):
//
//	A: smoke 3, he 2, decoy 1
//	B: smoke 1, molotov 1
//
// Hand-derived expectations, per player (A, B):
//
//	smokes_thrown      A 3, B 1
//	he_thrown          A 2, B 0 (a player with no HE throws counts 0, not NULL)
//	molotovs_thrown    A 0, B 1 (the stored molotov kind; incendiaries share it)
//	decoys_thrown      A 1, B 0
//
// Deaths of A (kill rows with victim A): round 1 at tick 1500 and round 2 at
// tick 2500, so A has 2 deaths and B has none. death_inventory rows (kind
// 'util') at those deaths:
//
//	round 1: Smoke Grenade (300), Decoy Grenade (50)
//	round 2: Smoke Grenade (300), Molotov (400)
//
// unused value at death = list price held at each death / deaths:
//
//	unused_smoke_at_death      A (300 + 300) / 2 = 300
//	unused_decoy_at_death      A 50 / 2 = 25
//	unused_molotov_at_death    A 400 / 2 = 200
//	unused_he_at_death         A 0 / 2 = 0
//	unused_incendiary_at_death A 0 / 2 = 0
//	(B has no deaths, so every per-kind value is NULL: a dash.)
//
// Team footers (rolled up over each team's players, subject = team name):
//
//	team_smokes_thrown    Alpha 3, Bravo 1
//	team_he_thrown        Alpha 2, Bravo 0
//	team_molotovs_thrown  Alpha 0, Bravo 1
//	team_decoys_thrown    Alpha 1, Bravo 0
//	team_util_nades       Alpha 6, Bravo 2 (every kind: smokes, HE, molotovs, decoys)
const (
	thrownA = "76561198000000201"
	thrownB = "76561198000000202"
)

func seedThrownFixture(t *testing.T, path string) {
	t.Helper()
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
	exec(`INSERT INTO matches (id, path, sha256, size, map, status, side_switches, tick_rate) VALUES (1, 'thrown.dem', 'thrown-sha-1', 1024, 'de_test', 'ready', 0, 64)`)
	sides := map[string]string{thrownA: "ct", thrownB: "t"}
	teams := map[string]string{"ct": "Alpha", "t": "Bravo"}
	for who, side := range sides {
		exec(`INSERT INTO players (match_id, steam_id, name, is_bot, side) VALUES (1, ?, ?, 0, ?)`, who, who, side)
		exec(`INSERT INTO player_stats (match_id, steam_id, side, name, mvps, score, entry_kills) VALUES (1, ?, ?, ?, 0, 0, 0)`, who, side, who)
	}
	for r := 1; r <= 2; r++ {
		exec(`INSERT INTO rounds (match_id, number, winner) VALUES (1, ?, 'ct')`, r)
		for side, team := range teams {
			exec(`INSERT INTO round_side_classes (match_id, round, side, class, team) VALUES (1, ?, ?, 'full', ?)`, r, side, team)
		}
		for who, side := range sides {
			exec(`INSERT INTO round_player_sides (match_id, round, steam_id, side) VALUES (1, ?, ?, ?)`, r, who, side)
			exec(`INSERT INTO player_round_stats (match_id, round, steam_id) VALUES (1, ?, ?)`, r, who)
		}
	}

	seq := 0
	throw := func(thrower, kind string, n int) {
		for i := 0; i < n; i++ {
			seq++
			exec(`INSERT INTO utility_events (match_id, seq, tick, throw_tick, round, thrower, thrower_name, kind) VALUES (1, ?, ?, 0, 1, ?, ?, ?)`,
				seq, 1000+seq, thrower, thrower, kind)
		}
	}
	throw(thrownA, "smoke", 3)
	throw(thrownA, "he", 2)
	throw(thrownA, "decoy", 1)
	throw(thrownB, "smoke", 1)
	throw(thrownB, "molotov", 1)

	kill := func(tick, round int, attacker, victim string) {
		seq++
		exec(`INSERT INTO events (match_id, seq, tick, round, kind, attacker, victim, weapon) VALUES (1, ?, ?, ?, 'kill', ?, ?, 'AK-47')`,
			seq, tick, round, attacker, victim)
	}
	kill(1500, 1, thrownB, thrownA)
	kill(2500, 2, thrownB, thrownA)

	held := func(tick, round, slot int, item string) {
		exec(`INSERT INTO death_inventory (match_id, tick, round, steam_id, slot, kind, item) VALUES (1, ?, ?, ?, ?, 'util', ?)`,
			tick, round, thrownA, slot, item)
	}
	held(1500, 1, 1, "Smoke Grenade")
	held(1500, 1, 2, "Decoy Grenade")
	held(2500, 2, 1, "Smoke Grenade")
	held(2500, 2, 2, "Molotov")
	// The death_utility rows analytics.DeathUtility derives from those inventories at the
	// fixture prices (Smoke 300, Decoy 50, Molotov 400): one row per counted death.
	// round, smoke_n, molotov_n, decoy_n, smoke_value, molotov_value, decoy_value, util_value
	exec(`INSERT INTO death_utility (match_id, round, steam_id, flash_n, smoke_n, he_n, molotov_n, incendiary_n, decoy_n,
		flash_value, smoke_value, he_value, molotov_value, incendiary_value, decoy_value, util_value)
		VALUES (1, 1, ?, 0, 1, 0, 0, 0, 1, 0, 300, 0, 0, 0, 50, 350)`, thrownA)
	exec(`INSERT INTO death_utility (match_id, round, steam_id, flash_n, smoke_n, he_n, molotov_n, incendiary_n, decoy_n,
		flash_value, smoke_value, he_value, molotov_value, incendiary_value, decoy_value, util_value)
		VALUES (1, 2, ?, 0, 1, 0, 1, 0, 0, 0, 300, 0, 400, 0, 0, 700)`, thrownA)
	seedKillCreditAll(t, db)
}

func thrownStore(t *testing.T) *store.Store {
	t.Helper()
	path := filepath.Join(t.TempDir(), "thrown.db")
	st, err := store.Open(path)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() {
		_ = st.CloseRO()
		_ = st.Close()
	})
	seedThrownFixture(t, path)
	stampSeededMatches(t, st, path)
	return st
}

func TestUtilityThrownCountsKnownAnswer(t *testing.T) {
	st := thrownStore(t)
	f := func(v float64) *float64 { return &v }
	cases := []struct {
		name string
		subj string
		want *float64
	}{
		{"match_smokes_thrown", thrownA, f(3)},
		{"match_smokes_thrown", thrownB, f(1)},
		{"match_he_thrown", thrownA, f(2)},
		{"match_he_thrown", thrownB, f(0)},
		{"match_molotovs_thrown", thrownA, f(0)},
		{"match_molotovs_thrown", thrownB, f(1)},
		{"match_decoys_thrown", thrownA, f(1)},
		{"match_decoys_thrown", thrownB, f(0)},
	}
	cache := map[string]map[string]*float64{}
	for _, c := range cases {
		if cache[c.name] == nil {
			cache[c.name] = runUtilSeed(t, st, c.name)
		}
		wantUtil(t, cache[c.name], c.name, c.subj, c.want)
	}
}

func TestUtilityUnusedAtDeathByKindKnownAnswer(t *testing.T) {
	st := thrownStore(t)
	f := func(v float64) *float64 { return &v }
	cases := []struct {
		name string
		want *float64
	}{
		{"match_unused_smoke_at_death", f(300)},
		{"match_unused_decoy_at_death", f(25)},
		{"match_unused_molotov_at_death", f(200)},
		{"match_unused_he_at_death", f(0)},
		{"match_unused_incendiary_at_death", f(0)},
	}
	for _, c := range cases {
		got := runUtilSeed(t, st, c.name)
		wantUtil(t, got, c.name, thrownA, c.want)
		wantUtil(t, got, c.name, thrownB, nil)
	}
}

// The match item totals (CR3-050): the value held at every counted death summed
// over the match, not divided by the deaths. A has 2 deaths; B has none, so B's
// total is 0 rather than NULL.
func TestUtilityUnusedItemTotalsKnownAnswer(t *testing.T) {
	st := thrownStore(t)
	f := func(v float64) *float64 { return &v }
	cases := []struct {
		name string
		want *float64
	}{
		{"match_unused_smoke_total", f(600)},
		{"match_unused_decoy_total", f(50)},
		{"match_unused_molotov_total", f(400)},
		{"match_unused_he_total", f(0)},
		{"match_unused_incendiary_total", f(0)},
		{"match_unused_utility_total", f(1050)},
	}
	for _, c := range cases {
		got := runUtilSeed(t, st, c.name)
		wantUtil(t, got, c.name, thrownA, c.want)
		wantUtil(t, got, c.name, thrownB, f(0))
	}
}

func TestUtilityThrownTeamFootersKnownAnswer(t *testing.T) {
	st := thrownStore(t)
	f := func(v float64) *float64 { return &v }
	cases := []struct {
		name  string
		alpha float64
		bravo float64
	}{
		{"team_smokes_thrown", 3, 1},
		{"team_he_thrown", 2, 0},
		{"team_molotovs_thrown", 0, 1},
		{"team_decoys_thrown", 1, 0},
		{"team_util_nades", 6, 2},
	}
	for _, c := range cases {
		got := runUtilSeed(t, st, c.name)
		wantUtil(t, got, c.name, "Alpha", f(c.alpha))
		wantUtil(t, got, c.name, "Bravo", f(c.bravo))
	}
}
