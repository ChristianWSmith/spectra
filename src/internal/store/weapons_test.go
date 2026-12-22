package store

import (
	"context"
	"database/sql"
	"maps"
	"math"
	"testing"
	"time"

	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/writeback"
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

// seedWeaponFacts writes facts through the extraction's weapon path
// (ApplyExtraction, the only writer the weapons table has).
func seedWeaponFacts(t *testing.T, s *Store, facts []WeaponFact) {
	t.Helper()
	if _, err := s.ApplyExtraction(ExtractionWrite{WeaponsSet: true, Weapons: facts}); err != nil {
		t.Fatalf("apply weapon facts: %v", err)
	}
	// ApplyExtraction returns at its acknowledgement (Manual mode): the
	// version-bump marking it performs must land before the assertions
	// below read the metric's version (a raw read takes no fence).
	if err := s.Fence(context.Background(), writeback.AllTables); err != nil {
		t.Fatalf("settle the weapons import: %v", err)
	}
}

// TestWeaponFactsReplaceMarksWeaponMetricsBehind pins the weapons write's
// invalidation: replacing the table with a CHANGED set marks the
// weapons-touching metrics behind (bumpRuleAffectedMetrics over
// weaponRuleTables), while the published fingerprints stay put — this write
// carries none (Fingerprints: nil; production's caller supplies them, see
// ApplyExtraction) — and an identical set is a full no-op: no rewrite, no
// marking.
func TestWeaponFactsReplaceMarksWeaponMetricsBehind(t *testing.T) {
	s := openMem(t)
	// A ready match is the library-wide unit's guard: an empty library owes
	// nothing, so the marking below needs one ready row to be observable.
	seedReadyMatch(t, s, "weapons-replace")
	fpsBefore := publishedFps(t, s)
	m := touchedMetric(t, s, "weapons_strafe_rate", "match",
		"SELECT '' AS subject_key, '' AS dim, COUNT(*) AS value FROM weapons", []string{"weapons"})
	insertFreshMatchRow(t, s, m, 0) // library-wide unit: run at match 0
	if c := coverageOf(t, s, m.ID); c.Behind {
		t.Fatalf("weapons metric before any import = %+v, want fresh", c)
	}
	metricVersion := func() int {
		t.Helper()
		var v int
		if err := s.db.QueryRow(`SELECT version FROM metrics WHERE id = ?`, m.ID).Scan(&v); err != nil {
			t.Fatalf("read metric version: %v", err)
		}
		return v
	}
	v0 := metricVersion()

	facts := []WeaponFact{{Key: "weapon_ak47", MaxRunSpeed: 215, MoveInaccuracy: 0.175}}
	seedWeaponFacts(t, s, facts)
	if c := coverageOf(t, s, m.ID); !c.Behind {
		t.Errorf("weapons metric after a changed import = %+v, want behind", c)
	}
	if got := metricVersion(); got != v0+1 {
		t.Errorf("metric version after the import = %d, want %d (one marking)", got, v0+1)
	}
	if got, want := publishedFps(t, s), fpsBefore; !maps.Equal(got, want) {
		t.Errorf("published fingerprints after a weapons import = %v, want unchanged %v", got, want)
	}

	// An identical set is a full no-op: no second marking.
	seedWeaponFacts(t, s, facts)
	if got := metricVersion(); got != v0+1 {
		t.Errorf("metric version after an identical import = %d, want %d (no marking)", got, v0+1)
	}
	// A changed set marks again.
	seedWeaponFacts(t, s, []WeaponFact{{Key: "weapon_ak47", MaxRunSpeed: 220, MoveInaccuracy: 0.175}})
	if got := metricVersion(); got != v0+2 {
		t.Errorf("metric version after a changed import = %d, want %d", got, v0+2)
	}
}

// TestCounterStrafeRateSynthetic: a synthetic match with known shots. 20 AK-47 shots at
// 50 u/s (below its 73.1 threshold), 10 AWP shots at 100 u/s (above its 68 threshold),
// one AK-47 shot with a NULL speed sample, one Glock-18 shot (no weapons row) at a
// speed, and one shot with no window sample at its tick. Expected 20 of 30 judged shots.
func TestCounterStrafeRateSynthetic(t *testing.T) {
	s := openMem(t)
	seedWeaponFacts(t, s, []WeaponFact{
		{Key: "weapon_ak47", MaxRunSpeed: 215, MoveInaccuracy: 0.1},
		{Key: "weapon_awp", MaxRunSpeed: 200, MoveInaccuracy: 0.2},
	})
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
	if err := saveEncounterWindowsForTest(s, id, []models.EncounterWindow{{Round: 1, P1: "100", P2: "200", StartTick: 1, EndTick: 60, Samples: samples}}, testEncounterBuild); err != nil {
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
	// The counter-strafe seed reads the aim_shots table (AimFacts), so the shots
	// are written the way analytics.ComputeContextDeferCareer writes them.
	writeAimDerivations(t, s, id)

	got, ok := counterStrafeRun(t, s, "100")
	if !ok || math.Abs(got-20.0/30.0) > 1e-9 {
		t.Fatalf("counter_strafe_rate = %v (valid %v), want 20/30", got, ok)
	}

	// An empty weapons table: no threshold for any weapon, so NULL. AimFacts writes the
	// flag from the weapons' max run speeds, which a weapon change moves through the AimFacts
	// fingerprint (InWeaponSpeeds); the facts are rewritten here the way the recompute rewrites
	// them (the analytics recompute path is pinned in the root package).
	seedWeaponFacts(t, s, nil)
	writeAimDerivations(t, s, id)
	if _, ok := counterStrafeRun(t, s, "100"); ok {
		t.Error("counter_strafe_rate with an empty weapons table = a value, want NULL")
	}
}

// TestMatchCounterStrafeRateSynthetic: the match-scope counterpart of TestCounterStrafeRateSynthetic
// on the same synthetic match. Player 100 is the shooter (20 of 30 judged shots below threshold);
// the match-scope statement keys its value per player and reads no other subject.
func TestMatchCounterStrafeRateSynthetic(t *testing.T) {
	s := openMem(t)
	seedWeaponFacts(t, s, []WeaponFact{
		{Key: "weapon_ak47", MaxRunSpeed: 215, MoveInaccuracy: 0.1},
		{Key: "weapon_awp", MaxRunSpeed: 200, MoveInaccuracy: 0.2},
	})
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
	if err := saveEncounterWindowsForTest(s, id, []models.EncounterWindow{{Round: 1, P1: "100", P2: "200", StartTick: 1, EndTick: 60, Samples: samples}}, testEncounterBuild); err != nil {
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
	// The match-scope seed reads the aim_shots table (AimFacts).
	writeAimDerivations(t, s, id)

	run := recordRunExpr(t, s, "match_counter_strafe_rate")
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
