package metrics

import (
	"database/sql"
	"fmt"
	"math"
	"path/filepath"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/store"
)

// DESIGN.md 4.7 utility fixture (flash, HE and en-route rows). One match, 64
// ticks per second, 4 rounds. Round 1 carries the flash fixture; the flasher F
// is ct, the teammate M is ct, the enemies E1-E3 are t.
//
// Flash detonations (utility_events kind 'flash', thrower F, round 1):
//
//	flash 1: thrown at 990, detonates at tick 1000. Window [1000, 1320].
//	flash 2: detonates at tick 1100.                 Window [1100, 1420].
//	flashes 3-10: eight more, no blinds (ticks 5000+). Total flashes 10.
//
// Blind events (kind 'blind', attacker F unless noted, round 1):
//
//	E1 @1010 2000 ms        (flash 1)
//	E1 @1200  200 ms        (both windows; below the 0.3 s floor)
//	E2 @1150 4000 ms        (both windows: the overlap case)
//	E3 @1005 3000 ms and E3 @1006 3000 ms (flash 1; the cap case)
//	M  @1050 3000 ms        (teammate, flash 1)
//	F  @1030 1000 ms        (self, flash 1)
//
// Kills (round 1):
//
//	F kills E2 @1250 (counted once, two flashes)  -> blind kill
//	F kills E1 @1500 (after both windows)         -> not counted
//	F kills E3 @1200                              -> blind kill
//	M kills E1 @1100, M kills E3 @1300, M kills E2 @1400 -> flash assists to F (3)
//
// HE: five HE detonations, one with 40 damage to enemies (round 2).
// En-route: F's flash 1 was thrown at 990; F's Flashbang hit E1 for 1 at 995.
// Rounds: F and M each played rounds 1-4.
//
// Expected (F): flashes thrown 10; success 0.2 (2/10); enemies blinded per
// flash 0.4 (4 distinct enemy blinds/10); blind time per flash 1.527 s
// (flash 1: E1 2200 + E2 4000 + E3 min(6000, 4870) = 11070; flash 2: E2 4000
// + E1 200 = 4200; total 15270 / 10). Blind kills 2. Flash assists 3. Team
// flashes 1, team flash time 3000 ms, self-flashes 1. HE damage per HE 8.0
// (40/5). Utility damage per round 10 (40 / 4: the stored utility_events.damage;
// the flashbang's 1 is a blind, not stored utility damage).
const (
	utilSubject = "76561198000000101" // F
	utilMate    = "76561198000000102" // M
	utilE1      = "76561198000000103"
	utilE2      = "76561198000000104"
	utilE3      = "76561198000000105"
)

func seedUtilityFixture(t *testing.T, path string) {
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
	exec(`INSERT INTO matches (id, path, sha256, size, map, status, side_switches, tick_rate) VALUES (1, 'util.dem', 'util-sha-1', 1024, 'de_test', 'ready', 0, 64)`)
	sides := map[string]string{utilSubject: "ct", utilMate: "ct", utilE1: "t", utilE2: "t", utilE3: "t"}
	for who, side := range sides {
		exec(`INSERT INTO players (match_id, steam_id, name, is_bot, side) VALUES (1, ?, ?, 0, ?)`, who, who, side)
		exec(`INSERT INTO player_stats (match_id, steam_id, side, name, mvps, score) VALUES (1, ?, ?, ?, 0, 0)`, who, side, who)
	}
	for r := 1; r <= 4; r++ {
		exec(`INSERT INTO rounds (match_id, number, winner) VALUES (1, ?, 'ct')`, r)
		for who, side := range sides {
			exec(`INSERT INTO round_player_sides (match_id, round, steam_id, side) VALUES (1, ?, ?, ?)`, r, who, side)
			exec(`INSERT INTO player_round_stats (match_id, round, steam_id) VALUES (1, ?, ?)`, r, who)
		}
	}

	// Flash and HE detonations.
	type util struct {
		seq, tick, throwTick, round int
		kind                        string
		damage                      int
	}
	utils := []util{
		{1, 1000, 990, 1, "flash", 0},
		{2, 1100, 0, 1, "flash", 0},
	}
	for i := 0; i < 8; i++ {
		utils = append(utils, util{3 + i, 5000 + 100*i, 0, 1, "flash", 0})
	}
	for i := 0; i < 5; i++ {
		dmg := 0
		if i == 0 {
			dmg = 40
		}
		utils = append(utils, util{11 + i, 6000 + 100*i, 0, 2, "he", dmg})
	}
	for _, u := range utils {
		exec(`INSERT INTO utility_events (match_id, seq, tick, throw_tick, round, thrower, thrower_name, kind, damage, flash_ms) VALUES (1, ?, ?, ?, ?, ?, ?, ?, ?, 0)`,
			u.seq, u.tick, u.throwTick, u.round, utilSubject, utilSubject, u.kind, u.damage)
	}

	seq := 0
	nextSeq := func() int { seq++; return seq }
	blind := func(tick, round int, attacker, victim string, ms int) {
		exec(`INSERT INTO events (match_id, seq, tick, round, kind, attacker, victim, detail_json) VALUES (1, ?, ?, ?, 'blind', ?, ?, ?)`,
			nextSeq(), tick, round, attacker, victim, fmt.Sprintf(`{"flashDurationMs":%d}`, ms))
	}
	kill := func(tick, round int, attacker, victim string) {
		exec(`INSERT INTO events (match_id, seq, tick, round, kind, attacker, victim, weapon) VALUES (1, ?, ?, ?, 'kill', ?, ?, 'AK-47')`,
			nextSeq(), tick, round, attacker, victim)
	}
	blind(1010, 1, utilSubject, utilE1, 2000)
	blind(1200, 1, utilSubject, utilE1, 200)
	blind(1150, 1, utilSubject, utilE2, 4000)
	blind(1005, 1, utilSubject, utilE3, 3000)
	blind(1006, 1, utilSubject, utilE3, 3000)
	blind(1050, 1, utilSubject, utilMate, 3000)
	blind(1030, 1, utilSubject, utilSubject, 1000)
	kill(1250, 1, utilSubject, utilE2)
	kill(1500, 1, utilSubject, utilE1)
	kill(1200, 1, utilSubject, utilE3)
	kill(1100, 1, utilMate, utilE1)
	kill(1300, 1, utilMate, utilE3)
	kill(1400, 1, utilMate, utilE2)

	// En-route hit: F's Flashbang on E1 for 1, between throw (990) and detonation (1000).
	exec(`INSERT INTO events (match_id, seq, tick, round, kind, attacker, victim, weapon, dmg) VALUES (1, ?, 995, 1, 'damage', ?, ?, 'Flashbang', 1)`,
		nextSeq(), utilSubject, utilE1)
	// The HE damage (40) is in utility_events.damage (post-detonation window).
	seedKillCreditAll(t, db)
}

// runUtilSeed runs one seeded match-scope builtin's stored expr for match 1
// (the :match_id bind) and returns its value per subject. A NULL value is kept
// as nil so a test can assert the dash rows.
func runUtilSeed(t *testing.T, st *store.Store, name string) map[string]*float64 {
	t.Helper()
	res, err := st.RunReadOnly(`SELECT run_expr FROM metrics WHERE name = ?`, []any{name}, 5, 5000)
	if err != nil {
		t.Fatalf("read %s expr: %v", name, err)
	}
	if len(res.Rows) != 1 {
		t.Fatalf("%s: %d stored rows, want 1", name, len(res.Rows))
	}
	expr := res.Rows[0][0].(string)
	scope := store.RawScope{MatchID: 1}
	g, gperr, err := GateSQL(expr, rawExists(st), rawSuppliedFor(scope))
	if err != nil {
		t.Fatalf("gate %s: %v", name, err)
	}
	if gperr != nil {
		t.Fatalf("gate %s: %s", name, gperr.Message)
	}
	var args []any
	for _, b := range g.Binds {
		if b == rawBindMatch {
			args = append(args, sql.Named("match_id", int64(1)))
		}
	}
	out, err := st.QueryMetric(t.Context(), expr, args)
	if err != nil {
		t.Fatalf("run %s: %v", name, err)
	}
	rows, err := rawResultRows(out)
	if err != nil {
		t.Fatalf("result %s: %v", name, err)
	}
	got := map[string]*float64{}
	for _, r := range rows {
		if _, dup := got[r.SubjectKey]; dup {
			t.Fatalf("%s: duplicate subject %q", name, r.SubjectKey)
		}
		got[r.SubjectKey] = r.Value
	}
	return got
}

func utilStore(t *testing.T) *store.Store {
	t.Helper()
	path := filepath.Join(t.TempDir(), "util.db")
	st, err := store.Open(path)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() {
		_ = st.CloseRO()
		_ = st.Close()
	})
	seedUtilityFixture(t, path)
	storeFlashBlinds(t, st, path, 1, 64)
	stampSeededMatches(t, st, path)
	return st
}

// wantUtil asserts one metric's value for a subject (nil = NULL, a dash); a
// subject with no row fails.
func wantUtil(t *testing.T, got map[string]*float64, name, subject string, want *float64) {
	t.Helper()
	g, ok := got[subject]
	if !ok {
		t.Errorf("%s: no row for %s", name, subject)
		return
	}
	switch {
	case want == nil && g != nil:
		t.Errorf("%s[%s] = %v, want NULL", name, subject, *g)
	case want != nil && g == nil:
		t.Errorf("%s[%s] = NULL, want %v", name, subject, *want)
	case want != nil && math.Abs(*g-*want) > 1e-9:
		t.Errorf("%s[%s] = %v, want %v", name, subject, *g, *want)
	}
}

func TestUtilityFlashMetricsFixture(t *testing.T) {
	st := utilStore(t)
	f := func(v float64) *float64 { return &v }
	cases := []struct {
		name string
		subj string
		want *float64
	}{
		{"match_flashes_thrown", utilSubject, f(10)},
		{"match_flashes_thrown", utilMate, f(0)},
		{"match_flash_success_rate", utilSubject, f(0.2)},
		{"match_flash_success_rate", utilMate, nil},
		{"match_enemies_blinded_per_flash", utilSubject, f(0.4)},
		{"match_enemy_blind_time_per_flash", utilSubject, f(1.527)},
		{"match_blind_kills", utilSubject, f(2)},
		{"match_flash_assists", utilSubject, f(3)},
		{"team_flashes", utilSubject, f(1)},
		{"team_flash_time", utilSubject, f(3000)},
		{"match_self_flashes", utilSubject, f(1)},
	}
	cache := map[string]map[string]*float64{}
	for _, c := range cases {
		if cache[c.name] == nil {
			cache[c.name] = runUtilSeed(t, st, c.name)
		}
		wantUtil(t, cache[c.name], c.name, c.subj, c.want)
	}
}

func TestUtilityHEAndEnRouteMetrics(t *testing.T) {
	st := utilStore(t)
	f := func(v float64) *float64 { return &v }
	he := runUtilSeed(t, st, "match_he_damage_per_he")
	wantUtil(t, he, "match_he_damage_per_he", utilSubject, f(8))
	wantUtil(t, he, "match_he_damage_per_he", utilMate, nil)
	udr := runUtilSeed(t, st, "match_utility_damage_per_round")
	wantUtil(t, udr, "match_utility_damage_per_round", utilSubject, f(10))
	wantUtil(t, udr, "match_utility_damage_per_round", utilMate, f(0))
}
