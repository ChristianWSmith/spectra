package metrics

import (
	"database/sql"
	"fmt"
	"math"
	"path/filepath"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/store"
)

// aimCoverageStore is a one-match synthetic library at 64 ticks per second. Player 1
// has four encounters as the shooter: two engaged with a sampled window (one by a
// weapon fire, one by a damage row), one engaged with no window samples, and one with
// no engagement (no fire, no damage) that the engagement rule drops. Player 2 has one
// encounter with no engagement, so its coverage is NULL.
func aimCoverageStore(t *testing.T) *store.Store {
	t.Helper()
	path := filepath.Join(t.TempDir(), "aimcov.db")
	st, err := store.Open(path)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() {
		_ = st.CloseRO()
		_ = st.Close()
	})
	db, err := sql.Open("sqlite", path+"?_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatalf("open write conn: %v", err)
	}
	defer func() { _ = db.Close() }()
	must := func(q string, args ...any) {
		t.Helper()
		if _, err := db.Exec(q, args...); err != nil {
			t.Fatalf("exec %q: %v", q, err)
		}
	}
	must(`INSERT INTO matches (id, path, sha256, tick_rate) VALUES (1, '/synthetic/aimcov.dem', 'synthetic-aimcov', 64)`)
	// windows: 1 and 2 are sampled; 3 and 4 have no sample rows.
	for w := 1; w <= 4; w++ {
		round := 1
		if w == 4 {
			round = 2 // window 4 belongs to the round with no engagement events
		}
		must(`INSERT INTO encounter_windows (id, match_id, round, p1, p2, start_tick, end_tick) VALUES (?, 1, ?, ?, ?, 100, 1000)`,
			w, round, aimCoverageSteam(1), aimCoverageSteam(2))
	}
	for _, w := range []int{1, 2} {
		for tick := 100; tick <= 1000; tick += 100 {
			must(`INSERT INTO encounter_window_samples (window_id, match_id, tick, p1_eye_x, p1_eye_y, p1_eye_z, p1_world_x, p1_world_y, p1_world_z, p2_eye_x, p2_eye_y, p2_eye_z, p2_world_x, p2_world_y, p2_world_z) VALUES (?, 1, ?, 0, 0, 64, 0, 0, 0, 100, 0, 64, 100, 0, 0)`, w, tick)
		}
	}
	// encounters: id, window, shooter, start tick. Ids 1-3 are player 1's, 4 is player 2's.
	type enc struct {
		id, window int
		shooter    string
		start      int
	}
	encs := []enc{
		{1, 1, aimCoverageSteam(1), 100}, // covered, engaged by a weapon fire
		{2, 2, aimCoverageSteam(1), 100}, // covered, engaged by a damage row
		{3, 3, aimCoverageSteam(1), 100}, // not covered (no samples), engaged by a weapon fire
		{4, 4, aimCoverageSteam(1), 100}, // round 2, not engaged (no fire, no damage): drops out of both counts
		{5, 1, aimCoverageSteam(2), 100}, // player 2: not engaged, so its coverage is NULL
	}
	for _, e := range encs {
		round := 1
		if e.id == 4 {
			round = 2
		}
		must(`INSERT INTO encounters (id, match_id, window_id, round, shooter, enemy, start_tick, end_tick, seed_tick) VALUES (?, 1, ?, ?, ?, ?, ?, 1000, ?)`,
			e.id, e.window, round, e.shooter, otherAimSteam(e.shooter), e.start, e.start)
	}
	// engagement events: a weapon fire 20 ticks after the sighting for encounter 1 and 3,
	// a damage row for encounter 2, nothing for 4 and 5.
	must(`INSERT INTO events (match_id, seq, tick, round, kind, attacker, victim, weapon, post_match) VALUES (1, 1, 120, 1, 'weapon_fire', ?, '', 'ak47', 0)`, aimCoverageSteam(1))
	must(`INSERT INTO events (match_id, seq, tick, round, kind, attacker, victim, weapon, post_match) VALUES (1, 2, 120, 1, 'damage', ?, ?, 'ak47', 0)`, aimCoverageSteam(1), aimCoverageSteam(2))
	must(`INSERT INTO events (match_id, seq, tick, round, kind, attacker, victim, weapon, post_match) VALUES (1, 3, 120, 1, 'weapon_fire', ?, '', 'ak47', 0)`, aimCoverageSteam(1))
	return st
}

func aimCoverageSteam(n int) string { return fmt.Sprintf("7656119800000000%d", n) }

// otherAimSteam returns the enemy of a shooter in the synthetic match.
func otherAimSteam(shooter string) string {
	if shooter == aimCoverageSteam(1) {
		return aimCoverageSteam(2)
	}
	return aimCoverageSteam(1)
}

// TestAimWindowCoverageKnownAnswer checks the share of engagements that have a sampled
// encounter window: 2 of the 3 engagements of player 1, and NULL for player 2 (no
// engagements).
func TestAimWindowCoverageKnownAnswer(t *testing.T) {
	st := aimCoverageStore(t)
	def, err := st.GetMetricByName("aim_window_coverage")
	if err != nil {
		t.Fatalf("GetMetricByName: %v", err)
	}
	rows := rawPreviewSteamRows(t, st, def.RunExpr, aimCoverageSteam(1))
	if len(rows) != 1 || rows[0].Value == nil {
		t.Fatalf("player 1 rows = %+v, want one non-NULL value", rows)
	}
	if got, want := *rows[0].Value, 2.0/3; math.Abs(got-want) > 1e-9 {
		t.Errorf("player 1 coverage = %v, want %v", got, want)
	}
	rows = rawPreviewSteamRows(t, st, def.RunExpr, aimCoverageSteam(2))
	if len(rows) != 1 || rows[0].Value != nil {
		t.Errorf("player 2 rows = %+v, want one NULL value (no engagements)", rows)
	}
}
