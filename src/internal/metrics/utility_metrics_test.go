package metrics

import (
	"database/sql"
	"math"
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
// (40/5). Utility damage per round 10 (40 / 4 over the stored utility_events.damage;
// the old damage_credit basis gave 41 / 4 = 10.25).
const ()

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
