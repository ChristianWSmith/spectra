package store

import (
	"database/sql"
	"testing"
)

// TestLeaverSelfKillIsDeathNotSuicide pins the disconnect self-kill rule
// (ruling 2026-11-28): a World self-kill on the leaver's disconnect tick is
// the leaver's death (deaths counts it). A World self-kill with no disconnect
// on its tick is a real death too. No self-kill credits anyone's kills. (The
// suicides metric was removed 2026-12-01, so the suicide half is no longer
// pinned here.)
//
//	K  ct  no event: the control player
//	L  t   World self-kill at tick 400, player_disconnect at tick 400 (leaver)
//	M  ct  World self-kill at tick 700, no disconnect (real suicide)
//
// Expected: deaths L=1 M=1 K=0; kills 0 for all.
func TestLeaverSelfKillIsDeathNotSuicide(t *testing.T) {
	s, err := Open(":memory:")
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer func() { _ = s.Close() }()
	id, err := s.CreateMatchRow("leaver-self-kill", "sha-leaver-self-kill", 0)
	if err != nil {
		t.Fatalf("CreateMatchRow: %v", err)
	}
	// The row's save ends at the acknowledgement; the direct INSERTs below bypass
	// the writer's queue, so settle it first (the FK needs the row).
	settlePendingOps(t, s)
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := s.db.Exec(q, args...); err != nil {
			t.Fatalf("seed %q: %v", q, err)
		}
	}
	exec(`INSERT INTO rounds (match_id, number, winner, start_tick, end_tick, equip_ct, equip_t)
		  VALUES (?, 1, 'ct', 0, 1000, 4000, 3000)`, id)
	exec(`INSERT INTO players (match_id, steam_id, name, side) VALUES
		  (?, 'K', 'Kim', 'ct'), (?, 'L', 'Lee', 't'), (?, 'M', 'Max', 'ct')`, id, id, id)
	exec(`INSERT INTO player_stats (match_id, steam_id) VALUES (?, 'K'), (?, 'L'), (?, 'M')`, id, id, id)
	exec(`INSERT INTO round_player_sides (match_id, round, steam_id, side) VALUES
		  (?, 1, 'K', 'ct'), (?, 1, 'L', 't'), (?, 1, 'M', 'ct')`, id, id, id)
	exec(`INSERT INTO events (match_id, seq, tick, round, kind, attacker, victim, weapon) VALUES
		  (?, 1, 400, 1, 'kill', 'L', 'L', 'World'),
		  (?, 2, 400, 1, 'player_disconnect', 'L', '', ''),
		  (?, 3, 700, 1, 'kill', 'M', 'M', 'World')`, id, id, id)
	insertKillCredit(t, s, id, 1, 0, 0, 1, 1, "")
	insertKillCredit(t, s, id, 3, 0, 0, 1, 0, "")

	counts := func(name string) map[string]int {
		t.Helper()
		var expr string
		if err := s.db.QueryRow(`SELECT run_expr FROM metrics WHERE name = ?`, name).Scan(&expr); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		rows, err := s.db.Query(expr, sql.Named("match_id", id))
		if err != nil {
			t.Fatalf("run %s: %v", name, err)
		}
		defer func() { _ = rows.Close() }()
		got := map[string]int{}
		for rows.Next() {
			var subj, dim string
			var v int
			if err := rows.Scan(&subj, &dim, &v); err != nil {
				t.Fatalf("scan %s: %v", name, err)
			}
			got[subj] = v
		}
		return got
	}
	want := map[string]map[string]int{
		"match_deaths": {"K": 0, "L": 1, "M": 1},
		"match_kills":  {"K": 0, "L": 0, "M": 0},
	}
	for name, w := range want {
		got := counts(name)
		for subj, v := range w {
			if got[subj] != v {
				t.Errorf("%s[%s] = %d, want %d (all %v)", name, subj, got[subj], v, got)
			}
		}
	}
}

// TestLeaverSelfKillGivesNoAssist pins the owner ruling 2026-11-28: a
// disconnect self-kill of the leaver is a death for the leaver and gives NO
// assist credit to anyone, even a cross-team assister on the row. The
// assister A is on the other side from the leaver, so the assist would count
// on any other kill row.
//
//	A  ct  assister on the leaver's self-kill, no kill of their own
//	L  t   World self-kill at tick 400, player_disconnect at tick 400 (leaver)
//
// Expected: assists A=0 L=0; deaths L=1; kills A=0 L=0.
func TestLeaverSelfKillGivesNoAssist(t *testing.T) {
	s, err := Open(":memory:")
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer func() { _ = s.Close() }()
	id, err := s.CreateMatchRow("leaver-self-kill-assist", "sha-leaver-self-kill-assist", 0)
	if err != nil {
		t.Fatalf("CreateMatchRow: %v", err)
	}
	// The row's save ends at the acknowledgement; the direct INSERTs below bypass
	// the writer's queue, so settle it first (the FK needs the row).
	settlePendingOps(t, s)
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := s.db.Exec(q, args...); err != nil {
			t.Fatalf("seed %q: %v", q, err)
		}
	}
	exec(`INSERT INTO rounds (match_id, number, winner, start_tick, end_tick, equip_ct, equip_t)
		  VALUES (?, 1, 'ct', 0, 1000, 4000, 3000)`, id)
	exec(`INSERT INTO players (match_id, steam_id, name, side) VALUES
		  (?, 'A', 'Ava', 'ct'), (?, 'L', 'Lee', 't')`, id, id)
	exec(`INSERT INTO player_stats (match_id, steam_id) VALUES (?, 'A'), (?, 'L')`, id, id)
	exec(`INSERT INTO round_player_sides (match_id, round, steam_id, side) VALUES
		  (?, 1, 'A', 'ct'), (?, 1, 'L', 't')`, id, id)
	exec(`INSERT INTO events (match_id, seq, tick, round, kind, attacker, victim, assister, weapon) VALUES
		  (?, 1, 400, 1, 'kill', 'L', 'L', 'A', 'World'),
		  (?, 2, 400, 1, 'player_disconnect', 'L', '', '', '')`, id, id)
	insertKillCredit(t, s, id, 1, 0, 0, 1, 1, "")

	counts := func(name string) map[string]int {
		t.Helper()
		var expr string
		if err := s.db.QueryRow(`SELECT run_expr FROM metrics WHERE name = ?`, name).Scan(&expr); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		rows, err := s.db.Query(expr, sql.Named("match_id", id))
		if err != nil {
			t.Fatalf("run %s: %v", name, err)
		}
		defer func() { _ = rows.Close() }()
		got := map[string]int{}
		for rows.Next() {
			var subj, dim string
			var v int
			if err := rows.Scan(&subj, &dim, &v); err != nil {
				t.Fatalf("scan %s: %v", name, err)
			}
			got[subj] = v
		}
		return got
	}
	want := map[string]map[string]int{
		"match_assists": {"A": 0, "L": 0},
		"match_deaths":  {"A": 0, "L": 1},
		"match_kills":   {"A": 0, "L": 0},
	}
	for name, w := range want {
		got := counts(name)
		for subj, v := range w {
			if got[subj] != v {
				t.Errorf("%s[%s] = %d, want %d (all %v)", name, subj, got[subj], v, got)
			}
		}
	}
}
