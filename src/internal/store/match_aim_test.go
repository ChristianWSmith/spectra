package store

import (
	"database/sql"
	"math"
	"testing"
)

// Match-scope aim rows (DESIGN.md 6.13, M11). Two synthetic matches, both at tick_rate 1000.
// The match value of a player is its profile value when the match is the only one, so the
// expectations below are the 4.8 answers of aim_metrics_test.go and the spray fixture, read
// per player. A player with no qualifying row has no row (the view shows it as NULL).
//
// Match A (aimFixture, one match):
//   100: engagements 5 (W1 to W5). Time to damage (800+300+800)/3 = 1900/3. Time to kill 400.
//        Time to first shot (500+200+700)/3 = 1400/3. Crosshair median 15 (angles 0,0,15,20,30).
//        Accuracy 3 hit shots / 10 shots = 3/10 (hit shots at 10800, 30300, 50800; shots at 10500,
//        10800, 30050, 30200, 30300, 40000, 50400, 50700, 50800, 60500). Head accuracy 1 head
//        shot / 3 hit shots = 1/3.
//        Spray: no burst of 4 shots, so no row.
//   300: engagements 1 (W6: the shot at 70500 is within 2 s of the sighting at 70000).
//        Time to first shot 500. Crosshair median 0. Accuracy 0 / 1 (one shot, no hit).
//        No damage, so no time to damage, time to kill, head accuracy or spray row.
//   400: no shot and no encounter as shooter: no row.
//
// Match B (the spray events of TestEncounterAimSprayShowsSmallBurst, one match):
//   500: round 7 has 40 shots 100 ticks apart, the first 30 hit (a burst of 40); round 8 has 3
//        shots that all hit (a run of 3, not a burst). Spray 30 / 40 = 3/4. Accuracy 33 hits /
//        43 shots (30 + 3 hits; 40 + 3 shots). Head accuracy 0 (every hit is Chest).
//   600: round 1 has 10 shots 100 ticks apart, all hit (a burst of 10). Spray 10 / 10 = 1.
//        Accuracy 1. Head accuracy 0.
//
// Per-weapon split (M11, TestMatchAimPerWeaponSplit), on match A with two weapon changes made
// in that test's own copy of aimFixture (every event of the fixture is AK-47):
//   the damage at 30300 (W2) is with an AWP, and the kill at 11200 (W1) is with an M4A1.
//   Time to damage by weapon: the weapon of each engagement's first damage. W1 first damage
//   10800 AK-47 (800); W2 first damage 30300 AWP (300); W4 first damage 50800 AK-47 (800).
//   AK-47 (800 + 800) / 2 = 800; AWP 300; no row for "300" (no damage).
//   Time to kill by weapon: the kill's weapon. The one kill at 11200 is an M4A1: M4A1 400, no AK-47 row.
//   The weighted mean of the AK-47 and AWP time to damage rows over their engagements is the
//   unsplit 1900/3: (800*2 + 300) / 3.

// matchAimWeaponRows runs a match-scope per-weapon builtin for one match and returns each
// subject's value per dim (the weapon name). A subject and dim pair that appears twice fails.
func matchAimWeaponRows(t *testing.T, s *Store, name string, matchID int64) map[string]map[string]sql.NullFloat64 {
	t.Helper()
	rows, err := s.db.Query(recordRunExpr(t, s, name), sql.Named("match_id", matchID))
	if err != nil {
		t.Fatalf("run %s for match %d: %v", name, matchID, err)
	}
	defer rows.Close()
	out := map[string]map[string]sql.NullFloat64{}
	for rows.Next() {
		var subj, dim string
		var v sql.NullFloat64
		if err := rows.Scan(&subj, &dim, &v); err != nil {
			t.Fatalf("scan %s: %v", name, err)
		}
		if out[subj] == nil {
			out[subj] = map[string]sql.NullFloat64{}
		}
		if _, dup := out[subj][dim]; dup {
			t.Errorf("%s has two rows for %s weapon %q", name, subj, dim)
		}
		out[subj][dim] = v
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("rows %s: %v", name, err)
	}
	return out
}

// matchAimRows runs a match-scope builtin for one match and returns each subject's value.
// A subject that appears twice, or a dim that is not empty, fails the test.
func matchAimRows(t *testing.T, s *Store, name string, matchID int64) map[string]sql.NullFloat64 {
	t.Helper()
	rows, err := s.db.Query(recordRunExpr(t, s, name), sql.Named("match_id", matchID))
	if err != nil {
		t.Fatalf("run %s for match %d: %v", name, matchID, err)
	}
	defer rows.Close()
	out := map[string]sql.NullFloat64{}
	for rows.Next() {
		var subj, dim string
		var v sql.NullFloat64
		if err := rows.Scan(&subj, &dim, &v); err != nil {
			t.Fatalf("scan %s: %v", name, err)
		}
		if dim != "" {
			t.Errorf("%s dim = %q, want empty (no partition)", name, dim)
		}
		if _, dup := out[subj]; dup {
			t.Errorf("%s has two rows for %s", name, subj)
		}
		out[subj] = v
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("rows %s: %v", name, err)
	}
	return out
}

// onlyMatchID returns the id of the single match in the store.
func onlyMatchID(t *testing.T, s *Store) int64 {
	t.Helper()
	var id int64
	if err := s.db.QueryRow(`SELECT id FROM matches`).Scan(&id); err != nil {
		t.Fatalf("match id: %v", err)
	}
	return id
}

// wantMatchAim asserts that subject has a row in name with value want.
func wantMatchAim(t *testing.T, got map[string]sql.NullFloat64, name, steam string, want float64) {
	t.Helper()
	v, ok := got[steam]
	if !ok {
		t.Errorf("%s has no row for %s, want %v", name, steam, want)
		return
	}
	if !v.Valid || math.Abs(v.Float64-want) > 1e-6 {
		t.Errorf("%s for %s = %+v, want %v", name, steam, v, want)
	}
}

// wantNoMatchAim asserts that subject has no row in name (no qualifying encounter, shot or hit).
func wantNoMatchAim(t *testing.T, got map[string]sql.NullFloat64, name, steam string) {
	t.Helper()
	if v, ok := got[steam]; ok {
		t.Errorf("%s has a row for %s (%+v), want none", name, steam, v)
	}
}

// TestMatchAimKnownAnswers checks each match-scope aim row on match A (see the header).
func TestMatchAimKnownAnswers(t *testing.T) {
	s := openMem(t)
	wins, evs := aimFixture()
	seedAimMatch(t, s, wins, evs)
	id := onlyMatchID(t, s)

	eng := matchAimRows(t, s, "match_aim_engagements", id)
	wantMatchAim(t, eng, "match_aim_engagements", "100", 5)
	wantMatchAim(t, eng, "match_aim_engagements", "300", 1)
	wantNoMatchAim(t, eng, "match_aim_engagements", "400")

	ttd := matchAimRows(t, s, "match_aim_ttd_ms", id)
	wantMatchAim(t, ttd, "match_aim_ttd_ms", "100", 1900.0/3)
	wantNoMatchAim(t, ttd, "match_aim_ttd_ms", "300")

	ttk := matchAimRows(t, s, "match_aim_ttk_ms", id)
	wantMatchAim(t, ttk, "match_aim_ttk_ms", "100", 400)
	wantNoMatchAim(t, ttk, "match_aim_ttk_ms", "300")

	ttfs := matchAimRows(t, s, "match_aim_ttfs_ms", id)
	wantMatchAim(t, ttfs, "match_aim_ttfs_ms", "100", 1400.0/3)
	wantMatchAim(t, ttfs, "match_aim_ttfs_ms", "300", 500)

	cross := matchAimRows(t, s, "match_aim_crosshair_median_deg", id)
	wantMatchAim(t, cross, "match_aim_crosshair_median_deg", "100", 15)
	wantMatchAim(t, cross, "match_aim_crosshair_median_deg", "300", 0)

	acc := matchAimRows(t, s, "match_aim_accuracy", id)
	wantMatchAim(t, acc, "match_aim_accuracy", "100", 3.0/10)
	wantMatchAim(t, acc, "match_aim_accuracy", "300", 0)

	head := matchAimRows(t, s, "match_aim_head_accuracy", id)
	wantMatchAim(t, head, "match_aim_head_accuracy", "100", 1.0/3)
	wantNoMatchAim(t, head, "match_aim_head_accuracy", "300")

	spray := matchAimRows(t, s, "match_aim_spray_accuracy", id)
	wantNoMatchAim(t, spray, "match_aim_spray_accuracy", "100")
	wantNoMatchAim(t, spray, "match_aim_spray_accuracy", "300")
}

// TestMatchAimMatchesProfileOnOneMatch: with one match in the store, each player's match value
// equals the profile value of the same 4.8 row. A player with no match row has a NULL profile value.
func TestMatchAimMatchesProfileOnOneMatch(t *testing.T) {
	s := openMem(t)
	wins, evs := aimFixture()
	seedAimMatch(t, s, wins, evs)
	id := onlyMatchID(t, s)

	pairs := []struct{ profile, match string }{
		{"career_aim_engagements", "match_aim_engagements"},
		{"career_aim_ttd_ms", "match_aim_ttd_ms"},
		{"career_aim_ttk_ms", "match_aim_ttk_ms"},
		{"career_aim_ttfs_ms", "match_aim_ttfs_ms"},
		{"career_aim_crosshair_median_deg", "match_aim_crosshair_median_deg"},
		{"career_aim_accuracy", "match_aim_accuracy"},
		{"career_aim_head_accuracy", "match_aim_head_accuracy"},
		{"career_aim_spray_accuracy", "match_aim_spray_accuracy"},
	}
	for _, p := range pairs {
		m := matchAimRows(t, s, p.match, id)
		for _, steam := range []string{"100", "300"} {
			want := aimRow(t, s, p.profile, steam)
			got, ok := m[steam]
			if !ok {
				got = sql.NullFloat64{}
			}
			if want.Valid != got.Valid || (want.Valid && math.Abs(want.Float64-got.Float64) > 1e-9) {
				t.Errorf("%s for %s = %+v, profile %s = %+v", p.match, steam, got, p.profile, want)
			}
		}
	}
}

// TestMatchAimSprayAndAccuracyPerShooter checks match B: two shooters in one match, each keyed
// by its own shots and bursts (a burst is only a run of one shooter's shots).
func TestMatchAimSprayAndAccuracyPerShooter(t *testing.T) {
	s := openMem(t)
	var evs []aimEvent
	// "500": round 7, 40 shots 100 ticks apart; the first 30 hit.
	for i := 0; i < 40; i++ {
		tk := 1000 + 100*i
		evs = append(evs, aimEvent{tk, 7, "weapon_fire", "500", "", "AK-47", ""})
		if i < 30 {
			evs = append(evs, aimEvent{tk, 7, "damage", "500", "200", "AK-47", "Chest"})
		}
	}
	// "500": round 8, a run of 3 shots that all hit. Not a burst.
	for _, tk := range []int{100, 200, 300} {
		evs = append(evs, aimEvent{tk, 8, "weapon_fire", "500", "", "AK-47", ""})
		evs = append(evs, aimEvent{tk, 8, "damage", "500", "200", "AK-47", "Chest"})
	}
	// "600": round 1, 10 shots all hitting, 100 ticks apart at ticks that coincide with "500"'s.
	for i := 0; i < 10; i++ {
		tk := 1000 + 100*i
		evs = append(evs, aimEvent{tk, 1, "weapon_fire", "600", "", "AK-47", ""})
		evs = append(evs, aimEvent{tk, 1, "damage", "600", "200", "AK-47", "Chest"})
	}
	seedAimMatch(t, s, nil, evs)
	id := onlyMatchID(t, s)

	spray := matchAimRows(t, s, "match_aim_spray_accuracy", id)
	wantMatchAim(t, spray, "match_aim_spray_accuracy", "500", 30.0/40)
	wantMatchAim(t, spray, "match_aim_spray_accuracy", "600", 1)

	acc := matchAimRows(t, s, "match_aim_accuracy", id)
	wantMatchAim(t, acc, "match_aim_accuracy", "500", 33.0/43)
	wantMatchAim(t, acc, "match_aim_accuracy", "600", 1)

	head := matchAimRows(t, s, "match_aim_head_accuracy", id)
	wantMatchAim(t, head, "match_aim_head_accuracy", "500", 0)
	wantMatchAim(t, head, "match_aim_head_accuracy", "600", 0)

	// No encounter windows in this match: no engagement, time or crosshair row.
	wantNoMatchAim(t, matchAimRows(t, s, "match_aim_engagements", id), "match_aim_engagements", "500")
}

// TestMatchAimPerWeaponSplit checks the per-weapon time to damage and time to kill rows (M11) on
// match A with the two weapon changes described in the header. The unsplit rows are unchanged.
func TestMatchAimPerWeaponSplit(t *testing.T) {
	s := openMem(t)
	wins, evs := aimFixture()
	for i := range evs {
		if evs[i].tick == 30300 {
			evs[i].weapon = "AWP"
		}
		if evs[i].kind == "kill" {
			evs[i].weapon = "M4A1"
		}
	}
	seedAimMatch(t, s, wins, evs)
	id := onlyMatchID(t, s)

	ttd := matchAimWeaponRows(t, s, "match_aim_ttd_ms_by_weapon", id)
	wantMatchAimDim(t, ttd, "match_aim_ttd_ms_by_weapon", "100", "AK-47", 800)
	wantMatchAimDim(t, ttd, "match_aim_ttd_ms_by_weapon", "100", "AWP", 300)
	if _, ok := ttd["100"]["M4A1"]; ok {
		t.Errorf("match_aim_ttd_ms_by_weapon has an M4A1 row for 100, want none (no M4A1 damage)")
	}
	if _, ok := ttd["300"]; ok {
		t.Errorf("match_aim_ttd_ms_by_weapon has a row for 300, want none (no damage)")
	}

	ttk := matchAimWeaponRows(t, s, "match_aim_ttk_ms_by_weapon", id)
	wantMatchAimDim(t, ttk, "match_aim_ttk_ms_by_weapon", "100", "M4A1", 400)
	if _, ok := ttk["100"]["AK-47"]; ok {
		t.Errorf("match_aim_ttk_ms_by_weapon has an AK-47 row for 100, want none (the only kill is an M4A1)")
	}
	if _, ok := ttk["300"]; ok {
		t.Errorf("match_aim_ttk_ms_by_weapon has a row for 300, want none (no kill)")
	}

	// The unsplit rows still count the same engagements and kills (the weapon changes do not move them).
	wantMatchAim(t, matchAimRows(t, s, "match_aim_ttd_ms", id), "match_aim_ttd_ms", "100", 1900.0/3)
	wantMatchAim(t, matchAimRows(t, s, "match_aim_ttk_ms", id), "match_aim_ttk_ms", "100", 400)
}

// wantMatchAimDim asserts that subject has a row for dim in name with value want.
func wantMatchAimDim(t *testing.T, got map[string]map[string]sql.NullFloat64, name, steam, dim string, want float64) {
	t.Helper()
	v, ok := got[steam][dim]
	if !ok {
		t.Errorf("%s has no row for %s weapon %q, want %v", name, steam, dim, want)
		return
	}
	if !v.Valid || math.Abs(v.Float64-want) > 1e-6 {
		t.Errorf("%s for %s weapon %q = %+v, want %v", name, steam, dim, v, want)
	}
}
