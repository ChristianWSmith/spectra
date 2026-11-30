package store

import (
	"database/sql"
	"math"
	"testing"
	"time"

	"github.com/ChristianWSmith/spectra/internal/models"
)

// counterStrafeRun returns the stored counter_strafe_rate statement's run form and
// evaluates it for one player.
func counterStrafeRun(t *testing.T, s *Store, steam string) (float64, bool) {
	t.Helper()
	var run string
	if err := s.db.QueryRow(`SELECT run_expr FROM metrics WHERE name = 'career_counter_strafe_rate'`).Scan(&run); err != nil {
		t.Fatalf("read counter_strafe_rate: %v", err)
	}
	var v sql.NullFloat64
	err := s.db.QueryRow(run, sql.Named("steam_id", steam)).Scan(new(string), new(string), &v)
	if err != nil {
		t.Fatalf("run counter_strafe_rate: %v", err)
	}
	return v.Float64, v.Valid
}

// TestCounterStrafeRateSynthetic: a synthetic match with known shots. 20 AK-47 shots at
// 50 u/s (below its 73.1 threshold), 10 AWP shots at 100 u/s (above its 68 threshold),
// one AK-47 shot with a NULL speed sample, one Glock-18 shot (no weapons row) at a
// speed, and one shot with no window sample at its tick. Expected 20 of 30 judged shots.
func TestCounterStrafeRateSynthetic(t *testing.T) {
	s := openMem(t)
	if err := s.ReplaceWeaponFacts([]WeaponFact{
		{Key: "weapon_ak47", MaxRunSpeed: 215, MoveInaccuracy: 0.1},
		{Key: "weapon_awp", MaxRunSpeed: 200, MoveInaccuracy: 0.2},
	}); err != nil {
		t.Fatalf("ReplaceWeaponFacts: %v", err)
	}
	id := saveTestMatch(t, s, "/d/cs.dem", "sha-cs", time.Now())
	f := func(v float64) *float64 { return &v }
	var samples []models.WindowSample
	for tick := 1; tick <= 60; tick++ {
		sm := models.WindowSample{Tick: tick, P1Eye: [3]float64{1, 2, 64}, P1World: [3]float64{1, 2, 0}, P2Eye: [3]float64{3, 4, 64}, P2World: [3]float64{3, 4, 0}}
		switch {
		case tick <= 30:
			sm.P1Speed = f(50)
			if tick > 20 {
				sm.P1Speed = f(100)
			}
		case tick == 31:
			sm.P1Speed = nil
		case tick == 32:
			sm.P1Speed = f(10)
		default:
			sm.P1Speed = f(10)
		}
		samples = append(samples, sm)
	}
	if err := s.SaveEncounterWindows(id, []models.EncounterWindow{{Round: 1, P1: "100", P2: "200", StartTick: 1, EndTick: 60, Samples: samples}}); err != nil {
		t.Fatalf("SaveEncounterWindows: %v", err)
	}
	seq := 1000000
	insert := func(tick int, weapon string) {
		seq++
		if _, err := s.db.Exec(`INSERT INTO events (match_id, seq, tick, round, kind, attacker, weapon) VALUES (?, ?, ?, 1, 'weapon_fire', '100', ?)`, id, seq, tick, weapon); err != nil {
			t.Fatalf("insert shot: %v", err)
		}
	}
	for tick := 1; tick <= 20; tick++ {
		insert(tick, "AK-47")
	}
	for tick := 21; tick <= 30; tick++ {
		insert(tick, "AWP")
	}
	insert(31, "AK-47")    // NULL speed: excluded
	insert(32, "Glock-18") // no weapons row: excluded
	insert(99, "AK-47")    // no window sample at this tick: excluded

	got, ok := counterStrafeRun(t, s, "100")
	if !ok || math.Abs(got-20.0/30.0) > 1e-9 {
		t.Fatalf("counter_strafe_rate = %v (valid %v), want 20/30", got, ok)
	}

	// An empty weapons table: no threshold for any weapon, so NULL.
	if err := s.ReplaceWeaponFacts(nil); err != nil {
		t.Fatalf("ReplaceWeaponFacts(nil): %v", err)
	}
	if _, ok := counterStrafeRun(t, s, "100"); ok {
		t.Error("counter_strafe_rate with an empty weapons table = a value, want NULL")
	}
}

// TestMatchCounterStrafeRateSynthetic: the match-scope counterpart of TestCounterStrafeRateSynthetic
// on the same synthetic match. Player 100 is the shooter (20 of 30 judged shots below threshold);
// the match-scope statement keys its value per player and reads no other subject.
func TestMatchCounterStrafeRateSynthetic(t *testing.T) {
	s := openMem(t)
	if err := s.ReplaceWeaponFacts([]WeaponFact{
		{Key: "weapon_ak47", MaxRunSpeed: 215, MoveInaccuracy: 0.1},
		{Key: "weapon_awp", MaxRunSpeed: 200, MoveInaccuracy: 0.2},
	}); err != nil {
		t.Fatalf("ReplaceWeaponFacts: %v", err)
	}
	id := saveTestMatch(t, s, "/d/mcs.dem", "sha-mcs", time.Now())
	f := func(v float64) *float64 { return &v }
	var samples []models.WindowSample
	for tick := 1; tick <= 60; tick++ {
		sm := models.WindowSample{Tick: tick, P1Eye: [3]float64{1, 2, 64}, P1World: [3]float64{1, 2, 0}, P2Eye: [3]float64{3, 4, 64}, P2World: [3]float64{3, 4, 0}}
		switch {
		case tick <= 30:
			sm.P1Speed = f(50)
			if tick > 20 {
				sm.P1Speed = f(100)
			}
		case tick == 31:
			sm.P1Speed = nil
		default:
			sm.P1Speed = f(10)
		}
		samples = append(samples, sm)
	}
	if err := s.SaveEncounterWindows(id, []models.EncounterWindow{{Round: 1, P1: "100", P2: "200", StartTick: 1, EndTick: 60, Samples: samples}}); err != nil {
		t.Fatalf("SaveEncounterWindows: %v", err)
	}
	seq := 1000000
	insert := func(tick int, weapon string) {
		seq++
		if _, err := s.db.Exec(`INSERT INTO events (match_id, seq, tick, round, kind, attacker, weapon) VALUES (?, ?, ?, 1, 'weapon_fire', '100', ?)`, id, seq, tick, weapon); err != nil {
			t.Fatalf("insert shot: %v", err)
		}
	}
	for tick := 1; tick <= 20; tick++ {
		insert(tick, "AK-47")
	}
	for tick := 21; tick <= 30; tick++ {
		insert(tick, "AWP")
	}
	insert(31, "AK-47")
	insert(32, "Glock-18")
	insert(99, "AK-47")

	var run string
	if err := s.db.QueryRow(`SELECT run_expr FROM metrics WHERE name = 'match_counter_strafe_rate'`).Scan(&run); err != nil {
		t.Fatalf("read match_counter_strafe_rate: %v", err)
	}
	rows, err := s.db.Query(run, sql.Named("match_id", id))
	if err != nil {
		t.Fatalf("run match_counter_strafe_rate: %v", err)
	}
	defer func() { _ = rows.Close() }()
	got := map[string]float64{}
	for rows.Next() {
		var subj, dim string
		var v float64
		if err := rows.Scan(&subj, &dim, &v); err != nil {
			t.Fatalf("scan: %v", err)
		}
		got[subj] = v
	}
	if len(got) != 1 || math.Abs(got["100"]-20.0/30.0) > 1e-9 {
		t.Fatalf("match_counter_strafe_rate = %v, want only 100 at 20/30", got)
	}
}
