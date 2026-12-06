package store

import (
	"database/sql"
	"math"
	"testing"
	"time"

	"github.com/ChristianWSmith/spectra/internal/models"
)

// Aim metrics (DESIGN.md 4.8) on a synthetic match with known answers. The match ticks at
// 1000 per second (tick_rate = 1000), so a tick difference reads as milliseconds. The
// shooter stands at the origin (eye 64 up); the enemy's eye is enemyEye. A window samples
// every 100 ticks, and a sample's yaw and pitch come from the window's view functions.

// aimWindow is one encounter window with its shooter, enemy and per-tick view.
type aimWindow struct {
	round      int
	p1, p2     string // window order; the shooter is one of them
	shooter    string
	enemy      string
	start, end int
	enemyEye   [3]float64
	yaw        func(tick int) float64
	pitch      float64
	// smoked stamps EVERY sample of the window as behind a live smoke
	// (encounter_window_samples.smoked = 1): the stored sightline flag the
	// visibility metrics read.
	smoked bool
}

func constYaw(v float64) func(int) float64 { return func(int) float64 { return v } }

// samples returns one sample every 100 ticks over the window, with the shooter's view.
// A tick with no sample (the shot at 30050 in the fixture) is a shot with no pitch.
func (w aimWindow) samples() []models.WindowSample {
	var out []models.WindowSample
	shooterEye := [3]float64{0, 0, 64}
	for tk := w.start; tk <= w.end; tk += 100 {
		sm := models.WindowSample{Tick: tk, Smoked: w.smoked}
		y := w.yaw(tk)
		if w.p1 == w.shooter {
			sm.P1Eye, sm.P2Eye = shooterEye, w.enemyEye
			sm.P1Yaw, sm.P1Pitch = y, w.pitch
		} else {
			sm.P1Eye, sm.P2Eye = w.enemyEye, shooterEye
			sm.P2Yaw, sm.P2Pitch = y, w.pitch
		}
		out = append(out, sm)
	}
	return out
}

// aimEvent is one stored event row.
type aimEvent struct {
	tick, round            int
	kind, attacker, victim string
	weapon, hitgroup       string
}

// seedAimMatch stores one match with the windows and events and returns its id.
func seedAimMatch(t *testing.T, s *Store, wins []aimWindow, evs []aimEvent) {
	t.Helper()
	id := saveTestMatch(t, s, "/d/aim.dem", "sha-aim", time.Now())
	if _, err := s.db.Exec(`UPDATE matches SET tick_rate = 1000 WHERE id = ?`, id); err != nil {
		t.Fatalf("tick rate: %v", err)
	}
	var mw []models.EncounterWindow
	for _, w := range wins {
		mw = append(mw, models.EncounterWindow{
			Round: w.round, P1: w.p1, P2: w.p2, StartTick: w.start, EndTick: w.end,
			Samples: w.samples(),
			Encounters: []models.Encounter{{
				Shooter: w.shooter, Enemy: w.enemy, StartTick: w.start, EndTick: w.end, SeedTick: w.start,
			}},
		})
	}
	if err := s.SaveEncounterWindows(id, mw); err != nil {
		t.Fatalf("SaveEncounterWindows: %v", err)
	}
	// saveTestMatch stores a couple of base events; the fixture owns the event table.
	if _, err := s.db.Exec(`DELETE FROM events WHERE match_id = ?`, id); err != nil {
		t.Fatalf("clear events: %v", err)
	}
	for i, e := range evs {
		if _, err := s.db.Exec(`INSERT INTO events (match_id, seq, tick, round, kind, attacker, victim, weapon, hitgroup, post_match)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, 0)`,
			id, 1000+i, e.tick, e.round, e.kind, e.attacker, e.victim, e.weapon, e.hitgroup); err != nil {
			t.Fatalf("event: %v", err)
		}
	}
}

// aimRow runs a builtin for one player and returns its single value (NULL when the row is NULL).
func aimRow(t *testing.T, s *Store, name, steam string) sql.NullFloat64 {
	t.Helper()
	rows, err := s.db.Query(recordRunExpr(t, s, name), sql.Named("steam_id", steam))
	if err != nil {
		t.Fatalf("run %s for %s: %v", name, steam, err)
	}
	defer rows.Close()
	var out sql.NullFloat64
	n := 0
	for rows.Next() {
		var subj, dim string
		if err := rows.Scan(&subj, &dim, &out); err != nil {
			t.Fatalf("scan %s: %v", name, err)
		}
		if subj != steam {
			t.Errorf("%s subject = %q, want %q", name, subj, steam)
		}
		n++
	}
	if n != 1 {
		t.Fatalf("%s for %s: %d rows, want 1", name, steam, n)
	}
	return out
}

func wantAim(t *testing.T, s *Store, name, steam string, want float64) {
	t.Helper()
	got := aimRow(t, s, name, steam)
	if !got.Valid || math.Abs(got.Float64-want) > 1e-6 {
		t.Errorf("%s for %s = %+v, want %v", name, steam, got, want)
	}
}

func wantAimNull(t *testing.T, s *Store, name, steam string) {
	t.Helper()
	if got := aimRow(t, s, name, steam); got.Valid {
		t.Errorf("%s for %s = %v, want NULL", name, steam, got.Float64)
	}
}

// aimFixture is the shared synthetic match. Shooter "100" (S) against enemy "200" (E) in
// windows W1 to W4 and W7, enemy "050" in W5 (the shooter is the P2 side there), and shooter
// "300" against enemy "400" in W6 with a -45 pitch (the enemy is up and to the front).
func aimFixture() ([]aimWindow, []aimEvent) {
	flat := [3]float64{100, 0, 64}
	wins := []aimWindow{
		// W1: sighting at 10000, aimed (0 degrees). Shot 10500 on target, damage 10800
		// (head, from the shot at 10800), kill 11200.
		{round: 1, p1: "100", p2: "200", shooter: "100", enemy: "200", start: 10000, end: 12000, enemyEye: flat, yaw: constYaw(0)},
		// W2: sighting at 30000 (0 degrees). Shot 30050 has no sample (no pitch): not
		// counted for time to first shot. Shot 30200 on target. Damage 30300 (chest, from the shot at 30300).
		{round: 2, p1: "100", p2: "200", shooter: "100", enemy: "200", start: 30000, end: 31000, enemyEye: flat, yaw: constYaw(0)},
		// W3: an engagement that starts at a shot (40000). Sighting at 15 degrees; the shot
		// at 40000 is 15 degrees off, so it does not count toward time to first shot.
		{round: 3, p1: "100", p2: "200", shooter: "100", enemy: "200", start: 40000, end: 41000, enemyEye: flat, yaw: constYaw(15)},
		// W4: sighting at 30 degrees. Shot 50400 at 30 degrees (no); shot 50700 after the
		// view turns to 0 (yes, 700 ms). Damage 50800 (chest, from the shot at 50800).
		{round: 4, p1: "100", p2: "200", shooter: "100", enemy: "200", start: 50000, end: 51000, enemyEye: flat,
			yaw: func(tk int) float64 {
				if tk < 50600 {
					return 30
				}
				return 0
			}},
		// W5: the shooter is the P2 side. Sighting at 20 degrees; shot 60500 at 20 degrees
		// (no damage, no time to first shot, still an engagement).
		{round: 5, p1: "050", p2: "100", shooter: "100", enemy: "050", start: 60000, end: 61000, enemyEye: flat, yaw: constYaw(20)},
		// W6 belongs to "300": pitch -45 (up) with the enemy 45 degrees up, so the shot at
		// 70500 is on target (0 degrees). With a positive pitch it would be 90 degrees off.
		{round: 6, p1: "300", p2: "400", shooter: "300", enemy: "400", start: 70000, end: 71000,
			enemyEye: [3]float64{100, 0, 164}, yaw: constYaw(0), pitch: -45},
		// W7: no shot and no damage within 2 s of the sighting: not an engagement, and it
		// stays out of the crosshair rows too.
		{round: 7, p1: "100", p2: "200", shooter: "100", enemy: "200", start: 80000, end: 81000, enemyEye: flat, yaw: constYaw(0)},
	}
	evs := []aimEvent{
		{10500, 1, "weapon_fire", "100", "", "AK-47", ""},
		{10800, 1, "weapon_fire", "100", "", "AK-47", ""},
		{10800, 1, "damage", "100", "200", "AK-47", "Head"},
		{11200, 1, "kill", "100", "200", "AK-47", ""},
		{30050, 2, "weapon_fire", "100", "", "AK-47", ""},
		{30200, 2, "weapon_fire", "100", "", "AK-47", ""},
		{30300, 2, "weapon_fire", "100", "", "AK-47", ""},
		{30300, 2, "damage", "100", "200", "AK-47", "Chest"},
		{40000, 3, "weapon_fire", "100", "", "AK-47", ""},
		{50400, 4, "weapon_fire", "100", "", "AK-47", ""},
		{50700, 4, "weapon_fire", "100", "", "AK-47", ""},
		{50800, 4, "weapon_fire", "100", "", "AK-47", ""},
		{50800, 4, "damage", "100", "200", "AK-47", "Chest"},
		{60500, 5, "weapon_fire", "100", "", "AK-47", ""},
		{70500, 6, "weapon_fire", "300", "", "AK-47", ""},
	}
	return wins, evs
}

// TestEncounterAimRowsKnownAnswers checks each 4.8 row for the shooter "100" against hand-computed
// answers, and the pitch convention and the spray rule on their own players.
func TestEncounterAimRowsKnownAnswers(t *testing.T) {
	s := openMem(t)
	wins, evs := aimFixture()
	seedAimMatch(t, s, wins, evs)

	// Engagements: W1 to W5 (each has damage or a shot within 2 s of its sighting); W7 has neither.
	wantAim(t, s, "career_aim_engagements", "100", 5)
	// Time to damage: W1 800, W2 300, W4 800 (W3 and W5 have no damage). Mean 1900/3.
	wantAim(t, s, "career_aim_ttd_ms", "100", 1900.0/3)
	// Time to kill: the one kill at 11200, first damage 10800 (strictly before the kill).
	wantAim(t, s, "career_aim_ttk_ms", "100", 400)
	// Time to first shot: W1 500, W2 200 (the shot without a sample is skipped), W4 700.
	// W3's shot is 15 degrees off and W5's is 20 degrees off.
	wantAim(t, s, "career_aim_ttfs_ms", "100", (500.0+200.0+700.0)/3)
	// Crosshair angles at the sightings of the five engagements: 0, 0, 15, 30, 20.
	// Median 15. Interquartile range: the 25th nearest rank is 0, the 75th is 20.
	wantAim(t, s, "career_aim_crosshair_median_deg", "100", 15)
	wantAim(t, s, "career_aim_crosshair_spread_deg", "100", 20)
	// Accuracy: 3 shots with a counted hit over 10 weapon shots (grenades excluded; none here).
	wantAim(t, s, "career_aim_accuracy", "100", 3.0/10)
	// Head accuracy: 1 headshot hit of 3 hits.
	wantAim(t, s, "career_aim_head_accuracy", "100", 1.0/3)
	// Spray accuracy: no burst (no run of 4 shots), so no shots inside bursts: NULL (no denominator).
	wantAimNull(t, s, "career_aim_spray_accuracy", "100")

	// Pitch convention: pitch -45 (looking up) puts the 45-degree-up enemy on the crosshair.
	wantAim(t, s, "career_aim_crosshair_median_deg", "300", 0)
	wantAim(t, s, "career_aim_ttfs_ms", "300", 500)
	// No encounter for "400" as shooter.
	wantAim(t, s, "career_aim_engagements", "400", 0)
}

// TestEncounterAimRowsSkipSmokedSightings: the smoke flag's consumption
// (owner ruling 2026-12-05: smoke aware, NOT blind aware). W4's samples are
// stamped smoked = 1 (the eye-to-eye segment passed a live smoke over that
// span). The two visibility queries that read window samples drop it:
//
//   - crosshair placement reads the sighting-tick sample → W4's 30-degree
//     sighting leaves the pool: median over [0, 0, 15, 20] = 7.5, spread
//     (q1 0, q3 15) = 15 (was 15 / 20 over five sightings);
//   - time to first shot joins the sighting sample (s0) → W4's 700 ms leaves:
//     (500 + 200) / 2 = 350 (was (500 + 200 + 700) / 3).
//
// The encounter-row metrics (engagements, TTD) do NOT read samples and are
// unchanged — the explicit scope boundary of this wave, pinned here so the
// delta is visible: engagements still 5, TTD still 1900/3.
func TestEncounterAimRowsSkipSmokedSightings(t *testing.T) {
	s := openMem(t)
	wins, evs := aimFixture()
	wins[3].smoked = true // W4: sighting 50000, rounds 4
	seedAimMatch(t, s, wins, evs)

	wantAim(t, s, "career_aim_crosshair_median_deg", "100", 7.5)
	wantAim(t, s, "career_aim_crosshair_spread_deg", "100", 15)
	wantAim(t, s, "career_aim_ttfs_ms", "100", 350)

	id := onlyMatchID(t, s)
	wantMatchAim(t, matchAimRows(t, s, "match_aim_crosshair_median_deg", id),
		"match_aim_crosshair_median_deg", "100", 7.5)
	wantMatchAim(t, matchAimRows(t, s, "match_aim_ttfs_ms", id),
		"match_aim_ttfs_ms", "100", 350)

	// Unchanged by the flag (no sample join): the deferral this wave ships.
	wantAim(t, s, "career_aim_engagements", "100", 5)
	wantAim(t, s, "career_aim_ttd_ms", "100", 1900.0/3)
}

// TestEncounterAimSprayShowsSmallBurst: a burst of 40 shots with 30 hits gives 75%. A
// burst of 10 shots that all hit gives 100% (no minimum burst shots, owner ruling
// 2026-11-28). A run of 3 shots is not a burst.
func TestEncounterAimSprayShowsSmallBurst(t *testing.T) {
	s := openMem(t)
	var evs []aimEvent
	// "500": round 7, 40 shots 100 ticks apart (under the 1 s gap); the first 30 hit.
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
	// "600": round 1, 10 shots all hitting: a burst of 10, all hits.
	for i := 0; i < 10; i++ {
		tk := 5000 + 100*i
		evs = append(evs, aimEvent{tk, 1, "weapon_fire", "600", "", "AK-47", ""})
		evs = append(evs, aimEvent{tk, 1, "damage", "600", "200", "AK-47", "Chest"})
	}
	seedAimMatch(t, s, nil, evs)

	wantAim(t, s, "career_aim_spray_accuracy", "500", 30.0/40)
	wantAim(t, s, "career_aim_spray_accuracy", "600", 1)
}

// TestAimTTDStopsAtWindowEnd: a damage after the encounter's window end does not count toward
// time to damage (CR3-080). Shooter "700": round 1 (window 1000 to 2000) has damage at 1500,
// 500 ms in. Round 2 (window 5000 to 6000) has damage only at 6500, after the window end, so its
// encounter has no time to damage. The mean is 500, not 1000 (the unbounded search).
func TestAimTTDStopsAtWindowEnd(t *testing.T) {
	s := openMem(t)
	flat := [3]float64{100, 0, 64}
	wins := []aimWindow{
		{round: 1, p1: "700", p2: "800", shooter: "700", enemy: "800", start: 1000, end: 2000, enemyEye: flat, yaw: constYaw(0)},
		{round: 2, p1: "700", p2: "800", shooter: "700", enemy: "800", start: 5000, end: 6000, enemyEye: flat, yaw: constYaw(0)},
	}
	evs := []aimEvent{
		{1500, 1, "damage", "700", "800", "AK-47", "Chest"},
		{6500, 2, "damage", "700", "800", "AK-47", "Chest"},
	}
	seedAimMatch(t, s, wins, evs)

	wantAim(t, s, "career_aim_ttd_ms", "700", 500)
	id := onlyMatchID(t, s)
	ttd := matchAimRows(t, s, "match_aim_ttd_ms", id)
	wantMatchAim(t, ttd, "match_aim_ttd_ms", "700", 500)
	byWeapon := matchAimWeaponRows(t, s, "match_aim_ttd_ms_by_weapon", id)
	wantMatchAimDim(t, byWeapon, "match_aim_ttd_ms_by_weapon", "700", "AK-47", 500)
}

// TestAimTTKNeedsOneWindow: a kill counts toward time to kill only when its first damage and the
// kill fall in the same encounter window (owner revision, SPRINT.md). Shooter "900" against "950":
// round 1 has damage at 1200 and the kill at 1800 in one window, so 600 ms. Round 2 has a tag at
// 3100 in one window and the kill at 5400 in another (excluded). Round 3 has a kill outside any
// encounter (excluded). The mean is 600.
func TestAimTTKNeedsOneWindow(t *testing.T) {
	s := openMem(t)
	flat := [3]float64{100, 0, 64}
	win := func(round, start, end int) aimWindow {
		return aimWindow{round: round, p1: "900", p2: "950", shooter: "900", enemy: "950", start: start, end: end, enemyEye: flat, yaw: constYaw(0)}
	}
	wins := []aimWindow{
		win(1, 1000, 2000),
		win(2, 3000, 3500), // the tag
		win(2, 5000, 5500), // the kill, a different window
	}
	evs := []aimEvent{
		{1200, 1, "damage", "900", "950", "AK-47", "Chest"},
		{1800, 1, "kill", "900", "950", "AK-47", ""},
		{3100, 2, "damage", "900", "950", "AK-47", "Chest"},
		{5400, 2, "kill", "900", "950", "AK-47", ""},
		{6900, 3, "damage", "900", "950", "AK-47", "Chest"},
		{7000, 3, "kill", "900", "950", "AK-47", ""},
	}
	seedAimMatch(t, s, wins, evs)

	wantAim(t, s, "career_aim_ttk_ms", "900", 600)
	id := onlyMatchID(t, s)
	wantMatchAim(t, matchAimRows(t, s, "match_aim_ttk_ms", id), "match_aim_ttk_ms", "900", 600)
	wantMatchAimDim(t, matchAimWeaponRows(t, s, "match_aim_ttk_ms_by_weapon", id), "match_aim_ttk_ms_by_weapon", "900", "AK-47", 600)
}

// TestAimTTKKillAfterWindowEnd: a kill ends its fight, so the window closes at the last visible
// tick before the death (the victim has no frame at the kill tick). Shooter "1200" against "1250".
// Round 1: damage at 1200, the window ends at 2000 and the kill is at 2200, 200 ms later (within the
// 250 ms kill grace), so the kill counts: 1000 ms. Round 2: damage at 3100, the window ends at 4000
// and the kill is at 4400, 400 ms later (beyond the grace), so it is excluded. The mean is 1000.
func TestAimTTKKillAfterWindowEnd(t *testing.T) {
	s := openMem(t)
	flat := [3]float64{100, 0, 64}
	wins := []aimWindow{
		{round: 1, p1: "1200", p2: "1250", shooter: "1200", enemy: "1250", start: 1000, end: 2000, enemyEye: flat, yaw: constYaw(0)},
		{round: 2, p1: "1200", p2: "1250", shooter: "1200", enemy: "1250", start: 3000, end: 4000, enemyEye: flat, yaw: constYaw(0)},
	}
	evs := []aimEvent{
		{1200, 1, "damage", "1200", "1250", "AK-47", "Chest"},
		{2200, 1, "kill", "1200", "1250", "AK-47", ""},
		{3100, 2, "damage", "1200", "1250", "AK-47", "Chest"},
		{4400, 2, "kill", "1200", "1250", "AK-47", ""},
	}
	seedAimMatch(t, s, wins, evs)

	wantAim(t, s, "career_aim_ttk_ms", "1200", 1000)
	id := onlyMatchID(t, s)
	wantMatchAim(t, matchAimRows(t, s, "match_aim_ttk_ms", id), "match_aim_ttk_ms", "1200", 1000)
	wantMatchAimDim(t, matchAimWeaponRows(t, s, "match_aim_ttk_ms_by_weapon", id), "match_aim_ttk_ms_by_weapon", "1200", "AK-47", 1000)
}

// TestAimSpottedAccuracy: spotted accuracy is hits over shots, counted only inside the shooter's
// encounter windows (CR3-081, owner definition). Shooter "1000" against "1100" in round 1 has two
// overlapping windows (1000 to 2000 and 1200 to 1800). Inside them: shots at 1100, 1300 and 1500
// (the utility throw at 1400 is not a shot), hits at 1300 (head) and 1500 (chest). The hit at 1300
// is inside both windows and counts once. Outside them, a shot at 2500 and a head hit at 2600 do
// not count. Spotted accuracy 2/3, spotted head accuracy 1/3 (one head hit over three shots).
func TestAimSpottedAccuracy(t *testing.T) {
	s := openMem(t)
	flat := [3]float64{100, 0, 64}
	wins := []aimWindow{
		{round: 1, p1: "1000", p2: "1100", shooter: "1000", enemy: "1100", start: 1000, end: 2000, enemyEye: flat, yaw: constYaw(0)},
		{round: 1, p1: "1000", p2: "1100", shooter: "1000", enemy: "1100", start: 1200, end: 1800, enemyEye: flat, yaw: constYaw(0)},
	}
	evs := []aimEvent{
		{1100, 1, "weapon_fire", "1000", "", "AK-47", ""},
		{1300, 1, "weapon_fire", "1000", "", "AK-47", ""},
		{1300, 1, "damage", "1000", "1100", "AK-47", "Head"},
		{1400, 1, "weapon_fire", "1000", "", "HE Grenade", ""},
		{1500, 1, "weapon_fire", "1000", "", "AK-47", ""},
		{1500, 1, "damage", "1000", "1100", "AK-47", "Chest"},
		{2500, 1, "weapon_fire", "1000", "", "AK-47", ""},
		{2600, 1, "damage", "1000", "1100", "AK-47", "Head"},
	}
	seedAimMatch(t, s, wins, evs)

	wantAim(t, s, "career_aim_spotted_accuracy", "1000", 2.0/3)
	wantAim(t, s, "career_aim_spotted_head_accuracy", "1000", 1.0/3)
	// The enemy has no encounter as shooter: no spotted shots, NULL.
	wantAimNull(t, s, "career_aim_spotted_accuracy", "1100")

	id := onlyMatchID(t, s)
	wantMatchAim(t, matchAimRows(t, s, "match_aim_spotted_accuracy", id), "match_aim_spotted_accuracy", "1000", 2.0/3)
	wantMatchAim(t, matchAimRows(t, s, "match_aim_spotted_head_accuracy", id), "match_aim_spotted_head_accuracy", "1000", 1.0/3)
}

// TestAimShotgunPelletsCountOnce pins the shot rule: a shot is a hit when at least one of its
// pellets lands on the enemy, so three pellet rows on one shot add one hit and one shot, and
// accuracy stays at or below 100%. The head rate reads the same shot set (a shot whose pellets
// include a head hit is a head shot).
func TestAimShotgunPelletsCountOnce(t *testing.T) {
	s := openMem(t)
	flat := [3]float64{100, 0, 64}
	wins := []aimWindow{
		{round: 1, p1: "1000", p2: "1100", shooter: "1000", enemy: "1100", start: 1000, end: 2000, enemyEye: flat, yaw: constYaw(0)},
	}
	evs := []aimEvent{
		{1100, 1, "weapon_fire", "1000", "", "MAG-7", ""},
		{1100, 1, "damage", "1000", "1100", "MAG-7", "Chest"},
		{1100, 1, "damage", "1000", "1100", "MAG-7", "Head"},
		{1100, 1, "damage", "1000", "1100", "MAG-7", "Chest"},
		{1600, 1, "weapon_fire", "1000", "", "MAG-7", ""},
		{1700, 1, "weapon_fire", "1000", "", "MAG-7", ""},
		{1700, 1, "damage", "1000", "1100", "MAG-7", "Chest"},
	}
	seedAimMatch(t, s, wins, evs)

	// Three shots; the first and the third hit (the second is a miss). Two hit shots, one with a head hit.
	wantAim(t, s, "career_aim_accuracy", "1000", 2.0/3)
	wantAim(t, s, "career_aim_head_accuracy", "1000", 1.0/2)
	id := onlyMatchID(t, s)
	wantMatchAim(t, matchAimRows(t, s, "match_aim_accuracy", id), "match_aim_accuracy", "1000", 2.0/3)
	wantMatchAim(t, matchAimRows(t, s, "match_aim_head_accuracy", id), "match_aim_head_accuracy", "1000", 1.0/2)
}
