package metrics

import (
	"database/sql"
	"math"
	"path/filepath"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/store"
)

// Known-answer fixture for the match weapon metrics (M10) and the match
// duels matrices (M6). One match (id 1), two rounds, 64 ticks per second.
//
// Players (all humans): A (ct, team Alpha), C (ct, team Alpha), B (t, team
// Bravo). Both rounds have all three players on the same sides.
//
// Weapon fire (kind weapon_fire; the grenade throw is utility):
//
//	A: AK-47 x5, AWP x2, HE Grenade x1
//	B: AK-47 x4, Glock x3
//
// Damage (kind damage; dmg per row is the HP-capped credit: one hit on a full-HP victim):
//
//	A -> B  AWP 100 x1;  AK-47 30 x3;  HE Grenade 40 x1 (utility)
//	A -> C  AK-47 30 x1 (team hit: Alpha on Alpha)
//	B -> A  AK-47 25 x2;  Glock 20 x2
//
// Kills (kind kill; attacker, victim, weapon, headshot):
//
//	round 1 tick 1000  A -> B  AWP,    headshot
//	round 1 tick 1100  B -> A  AK-47,  body
//	round 2 tick 2000  A -> B  AK-47,  headshot
//	round 2 tick 2100  A -> B  AK-47,  body
//	round 2 tick 2200  B -> C  Glock,  headshot
//
// Hand-derived expectations, per (subject, dim) with dim = weapon or steam id.
// Shots exclude utility throws (the aim shot rule), hits exclude utility and
// team damage (the aim hit rule). rounds_played is 2 for every player.
//
//	match_weapon_shots      A/AK-47 5, A/AWP 2, B/AK-47 4, B/Glock 3
//	match_weapon_hits       A/AK-47 3 (the team hit is out), A/AWP 1, B/AK-47 2, B/Glock 2
//	match_weapon_accuracy   A/AK-47 3/5 = 0.6, A/AWP 1/2 = 0.5, B/AK-47 2/4 = 0.5, B/Glock 2/3
//	                        (no HE Grenade row: utility throws are not shots)
//	match_weapon_kills      A/AK-47 2, A/AWP 1, A/HE Grenade 0, B/AK-47 1, B/Glock 1
//	                        (the existing kill rows keep a weapon the player only fired or damaged with, at 0)
//	match_weapon_headshots  A/AK-47 1, A/AWP 1, A/HE Grenade 0, B/AK-47 0, B/Glock 1
//	match_weapon_hs_pct     A/AK-47 1/2 = 0.5, A/AWP 1/1 = 1, A/HE Grenade NULL (0 kills), B/AK-47 0/1 = 0, B/Glock 1/1 = 1
//	match_weapon_dpr        A/AK-47 0/2 = 0, A/AWP 100/2 = 50, A/HE Grenade 0/2 = 0
//	                        (the AWP hit takes B to 0 HP in round 1, so B's later AK-47 and
//	                        HE hits are capped to 0 by the HP replay; A's AK-47 hit on C is
//	                        same-side and out),
//	                        B/AK-47 50/2 = 25, B/Glock 40/2 = 20
//	                        (damage by weapon keeps utility and excludes only same-side damage)
//	match_kill_matrix       A: B 3;  B: A 1, C 1  (C made no kills, so no row)
//	match_killed_by_matrix  B: A 3;  A: B 1;  C: B 1
//
// The hs_pct NULL branch (kills = 0) is reached by the HE Grenade row; the
// shots = 0 and rounds = 0 branches cannot be reached by these grouped rows.
const (
	wdA = "76561198000000301"
	wdB = "76561198000000302"
	wdC = "76561198000000303"
)

func seedWeaponDuelsFixture(t *testing.T, path string) {
	t.Helper()
	db, err := sql.Open("sqlite", path+"?_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatalf("open seed conn: %v", err)
	}
	defer func() { _ = db.Close() }()
	// One transaction for the whole seed: this ad-hoc connection carries no
	// synchronous pragma, so an autocommit INSERT per row costs one full WAL
	// fsync apiece — the trap seedKillCreditAll documents
	// (killcredit_fixture_test.go).
	tx, err := db.Begin()
	if err != nil {
		t.Fatalf("seed begin: %v", err)
	}
	defer func() { _ = tx.Rollback() }()
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := tx.Exec(q, args...); err != nil {
			t.Fatalf("seed %q: %v", q, err)
		}
	}
	exec(`INSERT INTO matches (id, path, sha256, size, map, status, side_switches, tick_rate) VALUES (1, 'wd.dem', 'wd-sha-1', 1024, 'de_test', 'ready', 0, 64)`)
	sides := map[string]string{wdA: "ct", wdC: "ct", wdB: "t"}
	teams := map[string]string{"ct": "Alpha", "t": "Bravo"}
	for who, side := range sides {
		exec(`INSERT INTO players (match_id, steam_id, name, is_bot, side) VALUES (1, ?, ?, 0, ?)`, who, who, side)
		exec(`INSERT INTO player_stats (match_id, steam_id, side, name, mvps, score) VALUES (1, ?, ?, ?, 0, 0)`, who, side, who)
	}
	for r := 1; r <= 2; r++ {
		exec(`INSERT INTO rounds (match_id, number, winner) VALUES (1, ?, 'ct')`, r)
		for side, team := range teams {
			exec(`INSERT INTO round_side_classes (match_id, round, side, class, team) VALUES (1, ?, ?, 'full', ?)`, r, side, team)
		}
		for who, side := range sides {
			exec(`INSERT INTO round_player_sides (match_id, round, steam_id, side) VALUES (1, ?, ?, ?)`, r, who, side)
		}
	}

	seq := 0
	// insert writes one event at tick (the caller's); seq is its row order.
	insert := func(tick, round int, kind, attacker, victim, weapon string, headshot, capped int) {
		seq++
		exec(`INSERT INTO events (match_id, seq, tick, round, kind, attacker, victim, weapon, headshot, dmg) VALUES (1, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			seq, tick, round, kind, attacker, victim, weapon, headshot, capped)
	}
	// fireTicks holds, per shooter and weapon, the ticks of its fire rows not yet matched by a hit.
	// A counted hit shares its shot's tick (the shot-to-hit join), so each hit takes the next one.
	fireTicks := map[string][]int{}
	fire := func(who, weapon string, n int) {
		for i := 0; i < n; i++ {
			tick := (seq + 1) * 10
			insert(tick, 1, "weapon_fire", who, "", weapon, 0, 0)
			k := who + "|" + weapon
			fireTicks[k] = append(fireTicks[k], tick)
		}
	}
	// health is each player's HP as player_hurt would report it after the
	// latest hit (every player starts the round at 100). The damage rows carry
	// it as victim_health, so the HP-capped credit replays the way it does on a
	// real import: a hit on a victim with less HP left than the damage is capped
	// to that HP (the AWP's 100 on B leaves 0, so B's later hits credit 0).
	health := map[string]int{}
	dmg := func(who, victim, weapon string, raw, n int) {
		k := who + "|" + weapon
		for i := 0; i < n; i++ {
			q := fireTicks[k]
			if len(q) == 0 {
				t.Fatalf("damage %s -> %s with %s: no unmatched fire row left", who, victim, weapon)
			}
			fireTicks[k] = q[1:]
			hp, ok := health[victim]
			if !ok {
				hp = 100
			}
			hp = max(0, hp-raw)
			health[victim] = hp
			seq++
			exec(`INSERT INTO events (match_id, seq, tick, round, kind, attacker, victim, weapon, headshot, dmg, victim_health) VALUES (1, ?, ?, 1, 'damage', ?, ?, ?, 0, ?, ?)`,
				seq, q[0], who, victim, weapon, raw, hp)
		}
	}
	fire(wdA, "AK-47", 5)
	fire(wdA, "AWP", 2)
	fire(wdA, "HE Grenade", 1)
	fire(wdB, "AK-47", 4)
	fire(wdB, "Glock", 3)

	dmg(wdA, wdB, "AWP", 100, 1)
	dmg(wdA, wdB, "AK-47", 30, 3)
	dmg(wdA, wdB, "HE Grenade", 40, 1)
	dmg(wdA, wdC, "AK-47", 30, 1)
	dmg(wdB, wdA, "AK-47", 25, 2)
	dmg(wdB, wdA, "Glock", 20, 2)

	kill := func(tick, round int, attacker, victim, weapon string, headshot int) {
		seq++
		exec(`INSERT INTO events (match_id, seq, tick, round, kind, attacker, victim, weapon, headshot) VALUES (1, ?, ?, ?, 'kill', ?, ?, ?, ?)`,
			seq, tick, round, attacker, victim, weapon, headshot)
	}
	kill(1000, 1, wdA, wdB, "AWP", 1)
	kill(1100, 1, wdB, wdA, "AK-47", 0)
	kill(2000, 2, wdA, wdB, "AK-47", 1)
	kill(2100, 2, wdA, wdB, "AK-47", 0)
	kill(2200, 2, wdB, wdC, "Glock", 1)
	if err := tx.Commit(); err != nil {
		t.Fatalf("seed commit: %v", err)
	}
	seedKillCreditAll(t, db)
	seedAimDerivations(t, db, 1)
}

func weaponDuelsStore(t *testing.T) *store.Store {
	t.Helper()
	path := filepath.Join(t.TempDir(), "wd.db")
	st, err := store.Open(path)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() {
		_ = st.CloseRO()
		_ = st.Close()
	})
	seedWeaponDuelsFixture(t, path)
	stampSeededMatches(t, st, path)
	return st
}

// runWeaponDuelsSeed runs a stored builtin for match 1 and returns its rows
// keyed by subject and dim, with "subject|dim" as the key.
func runWeaponDuelsSeed(t *testing.T, st *store.Store, name string) map[string]*float64 {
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
	q, _, rerr := rewriteRawRefsBound(expr, g, nil)
	if rerr != nil {
		t.Fatalf("rewrite %s: %v", name, rerr)
	}
	out, err := st.QueryMetric(t.Context(), q, args)
	if err != nil {
		t.Fatalf("run %s: %v", name, err)
	}
	rows, err := rawResultRows(out)
	if err != nil {
		t.Fatalf("result %s: %v", name, err)
	}
	got := map[string]*float64{}
	for _, r := range rows {
		key := r.SubjectKey + "|" + r.Dim
		if _, dup := got[key]; dup {
			t.Fatalf("%s: duplicate row %q", name, key)
		}
		got[key] = r.Value
	}
	return got
}

// wantWeaponDuels checks a seed's rows against the hand-derived set exactly:
// every expected row present with its value (nil = NULL), and no other rows.
func wantWeaponDuels(t *testing.T, name string, got map[string]*float64, want map[string]*float64) {
	t.Helper()
	for key, w := range want {
		g, ok := got[key]
		switch {
		case !ok:
			t.Errorf("%s[%s]: no row", name, key)
		case w == nil && g != nil:
			t.Errorf("%s[%s] = %v, want NULL", name, key, *g)
		case w != nil && g == nil:
			t.Errorf("%s[%s] = NULL, want %v", name, key, *w)
		case w != nil && math.Abs(*g-*w) > 1e-9:
			t.Errorf("%s[%s] = %v, want %v", name, key, *g, *w)
		}
	}
	for key := range got {
		if _, ok := want[key]; !ok {
			t.Errorf("%s: unexpected row %q", name, key)
		}
	}
}

// storeWeaponDuelsBases stores the per-match values the composite metrics read
// through metric() (the production run path writes them before a dependent
// runs), so the composites see them the way a real match does.
func storeWeaponDuelsBases(t *testing.T, st *store.Store) {
	t.Helper()
	for _, name := range []string{"match_weapon_shots", "match_weapon_hits", "match_weapon_kills", "match_weapon_headshots", "match_weapon_damage", "match_rounds_played"} {
		def, err := st.GetMetricByName(name)
		if err != nil {
			t.Fatalf("GetMetricByName %s: %v", name, err)
		}
		if err := RunRaw(t.Context(), st, def.ID, def.Version, def.RunExpr, store.RawScope{MatchID: 1}); err != nil {
			t.Fatalf("RunRaw(%s): %v", name, err)
		}
	}
}

func TestWeaponDuelsMatchKnownAnswer(t *testing.T) {
	st := weaponDuelsStore(t)
	storeWeaponDuelsBases(t, st)
	f := func(v float64) *float64 { return &v }
	cases := map[string]map[string]*float64{
		"match_weapon_shots": {
			wdA + "|AK-47": f(5), wdA + "|AWP": f(2), wdB + "|AK-47": f(4), wdB + "|Glock": f(3),
		},
		"match_weapon_hits": {
			wdA + "|AK-47": f(3), wdA + "|AWP": f(1), wdB + "|AK-47": f(2), wdB + "|Glock": f(2),
		},
		"match_weapon_accuracy": {
			wdA + "|AK-47": f(0.6), wdA + "|AWP": f(0.5), wdB + "|AK-47": f(0.5), wdB + "|Glock": f(2.0 / 3.0),
		},
		"match_weapon_kills": {
			wdA + "|AK-47": f(2), wdA + "|AWP": f(1), wdA + "|HE Grenade": f(0), wdB + "|AK-47": f(1), wdB + "|Glock": f(1),
		},
		"match_weapon_headshots": {
			wdA + "|AK-47": f(1), wdA + "|AWP": f(1), wdA + "|HE Grenade": f(0), wdB + "|AK-47": f(0), wdB + "|Glock": f(1),
		},
		"match_weapon_hs_pct": {
			wdA + "|AK-47": f(0.5), wdA + "|AWP": f(1), wdA + "|HE Grenade": nil, wdB + "|AK-47": f(0), wdB + "|Glock": f(1),
		},
		"match_weapon_dpr": {
			wdA + "|AK-47": f(0), wdA + "|AWP": f(50), wdA + "|HE Grenade": f(0),
			wdB + "|AK-47": f(25), wdB + "|Glock": f(20),
		},
		"match_kill_matrix": {
			wdA + "|" + wdB: f(3), wdB + "|" + wdA: f(1), wdB + "|" + wdC: f(1),
		},
		"match_killed_by_matrix": {
			wdB + "|" + wdA: f(3), wdA + "|" + wdB: f(1), wdC + "|" + wdB: f(1),
		},
	}
	for name, want := range cases {
		wantWeaponDuels(t, name, runWeaponDuelsSeed(t, st, name), want)
	}
}
