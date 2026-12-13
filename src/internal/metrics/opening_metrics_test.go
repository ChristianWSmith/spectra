package metrics

import (
	"database/sql"
	"fmt"
	"math"
	"path/filepath"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/store"
)

// openingFixture is a one-match synthetic library with a known answer for every
// opening metric (DESIGN.md 4.3). Thirteen rounds; each row is the round's opening
// kill (kill_tags kind 'opening' plus the matching kill event on the same tick):
//
//	round  killer -> victim  weapon     round  killer -> victim  weapon
//	1-7    A(1) -> B(2)      ak47,awp,   9      C(3) -> B(2)      awp
//	       ak47,ak47,m4a1,                10     C(3) -> A(1)      ak47
//	       ak47,ak47                      11     A(1) -> D(4)      ak47
//	8      C(3) -> A(1)      awp          12     F(6) -> B(2)      deagle
//	                                      13     C(3) -> B(2)      ak47
//
// Expected (attempts = rounds in the opening engagement, rounds = 13):
//
//	player  attempts  kills  deaths  success          death rate  most-killed   best weapon
//	A(1)    10        8      2       0.8              0.2         B:7           ak47:6
//	B(2)    10        0      10      0 (10 attempts)  1.0         none          none
//	C(3)    4         4      0       NULL (gate)      0           A:2, B:2      awp:2, ak47:2
//	D(4)    1         0      1       NULL (gate)      1.0         none          none
//	E(5)    0         0      0       NULL             NULL        none          none
//	F(6)    1         1      0       NULL (gate)      0           B:1           deagle:1
var openingRounds = []struct {
	round          int
	killer, victim int
	weapon         string
}{
	{1, 1, 2, "ak47"}, {2, 1, 2, "awp"}, {3, 1, 2, "ak47"}, {4, 1, 2, "ak47"},
	{5, 1, 2, "m4a1"}, {6, 1, 2, "ak47"}, {7, 1, 2, "ak47"}, {8, 3, 1, "awp"},
	{9, 3, 2, "awp"}, {10, 3, 1, "ak47"}, {11, 1, 4, "ak47"}, {12, 6, 2, "deagle"},
	{13, 3, 2, "ak47"},
}

func openingSteam(n int) string { return fmt.Sprintf("7656119800000000%d", n) }

// openingStore opens a fresh store (builtins seeded by the schema) and writes the
// synthetic match through a second connection, as seededStore does.
func openingStore(t *testing.T) *store.Store {
	t.Helper()
	path := filepath.Join(t.TempDir(), "opening.db")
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
	must(`INSERT INTO matches (id, path, sha256) VALUES (1, '/synthetic/opening.dem', 'synthetic-opening')`)
	for n := 1; n <= 6; n++ {
		must(`INSERT INTO player_stats (match_id, steam_id, side, name) VALUES (1, ?, 'ct', ?)`,
			openingSteam(n), fmt.Sprintf("P%d", n))
	}
	for _, r := range openingRounds {
		must(`INSERT INTO rounds (match_id, number) VALUES (1, ?)`, r.round)
	}
	for _, r := range openingRounds {
		tick := r.round * 100
		must(`INSERT INTO kill_tags (match_id, seq, tick, round, kind, a_steam, b_steam, weapon) VALUES (1, ?, ?, ?, 'opening', ?, ?, ?)`,
			r.round, tick, r.round, openingSteam(r.killer), openingSteam(r.victim), r.weapon)
		must(`INSERT INTO events (match_id, seq, tick, round, kind, attacker, victim, weapon) VALUES (1, ?, ?, ?, 'kill', ?, ?, ?)`,
			r.round, tick, r.round, openingSteam(r.killer), openingSteam(r.victim), r.weapon)
	}
	seedKillCreditAll(t, db)
	return st
}

// openingWant is one expected row: subject (player number), partition (opponent
// or weapon, ” when none) and value (NaN = NULL).
type openingWant struct {
	subject int
	dim     string
	value   float64
}

// TestOpeningMetricsKnownAnswer runs every 4.3 opening builtin against the synthetic
// match and checks each row against the hand-computed answer. There is no minimum
// sample: C(3) with 4 attempts shows its value (4 of 4 won, so 1), and E(5) with no
// attempts is NULL (no denominator). Success is 1 - death rate wherever attempts > 0.
func TestOpeningMetricsKnownAnswer(t *testing.T) {
	st := openingStore(t)
	nan := math.NaN()
	ten13 := 10.0 / 13.0
	cases := map[string][]openingWant{
		"match_opening_attempts": {
			{1, "", 10}, {2, "", 10}, {3, "", 4}, {4, "", 1}, {5, "", 0}, {6, "", 1},
		},
		"match_opening_attempt_pct": {
			{1, "", ten13}, {2, "", ten13}, {3, "", 4.0 / 13.0}, {4, "", 1.0 / 13.0}, {5, "", 0}, {6, "", 1.0 / 13.0},
		},
		"match_opening_success_rate": {
			{1, "", 0.8}, {2, "", 0}, {3, "", 1}, {4, "", 0}, {5, "", nan}, {6, "", 1},
		},
		"match_opening_death_rate": {
			{1, "", 0.2}, {2, "", 1.0}, {3, "", 0}, {4, "", 1.0}, {5, "", nan}, {6, "", 0},
		},
		"match_opening_most_killed": {
			{1, openingSteam(2), 7},
			{3, openingSteam(1), 2}, {3, openingSteam(2), 2},
			{6, openingSteam(2), 1},
		},
		"match_opening_best_weapon": {
			{1, "ak47", 6},
			{3, "ak47", 2}, {3, "awp", 2},
			{6, "deagle", 1},
		},
	}
	for name, want := range cases {
		t.Run(name, func(t *testing.T) {
			def, err := st.GetMetricByName(name)
			if err != nil {
				t.Fatalf("GetMetricByName(%s): %v", name, err)
			}
			rows := rawPreviewRows(t, st, def.RunExpr, "match:1")
			got := openingRowsByKey(rows)
			wantByKey := map[string]float64{}
			for _, w := range want {
				wantByKey[openingKey(openingSteam(w.subject), w.dim)] = w.value
			}
			if len(got) != len(wantByKey) {
				t.Errorf("rows = %v, want %d rows", got, len(wantByKey))
			}
			for k, wv := range wantByKey {
				gv, ok := got[k]
				if !ok {
					t.Errorf("missing row %s", k)
					continue
				}
				if math.IsNaN(wv) != math.IsNaN(gv) || (!math.IsNaN(wv) && math.Abs(gv-wv) > 1e-9) {
					t.Errorf("%s = %v, want %v", k, gv, wv)
				}
			}
		})
	}
}

// TestOpeningSuccessRateSmallSampleShowsValue pins the owner ruling (no sample
// minimum): a player under 10 attempts gets its computed rate. C(3) has 4 attempts
// and won all 4 (death rate 0), so the rate is 1.
func TestOpeningSuccessRateSmallSampleShowsValue(t *testing.T) {
	st := openingStore(t)
	def, err := st.GetMetricByName("match_opening_success_rate")
	if err != nil {
		t.Fatalf("GetMetricByName: %v", err)
	}
	found := false
	for _, r := range rawPreviewRows(t, st, def.RunExpr, "match:1") {
		if r.SubjectKey == openingSteam(3) {
			found = true
			if r.Value == nil || *r.Value != 1 {
				t.Errorf("C(3) has 4 attempts, all won: success rate = %v, want 1", r.Value)
			}
		}
	}
	if !found {
		t.Errorf("C(3) has no opening success row")
	}
}

func openingKey(subject, dim string) string { return subject + "|" + dim }

func openingRowsByKey(rows []store.RawMetricRow) map[string]float64 {
	out := map[string]float64{}
	for _, r := range rows {
		v := math.NaN()
		if r.Value != nil {
			v = *r.Value
		}
		out[openingKey(r.SubjectKey, r.Dim)] = v
	}
	return out
}

// TestEntryPlusMinusKnownAnswers pins the Open +/- metric (open kills minus open
// deaths, the stored entry_kills and entry_deaths) on the synthetic corpus: every
// human's value is its entry_kills minus its entry_deaths in each match, and the
// corpus opens kills, so the metric is not all zero.
func TestEntryPlusMinusKnownAnswers(t *testing.T) {
	st := seededStore(t)
	ids, err := st.RunReadOnly(`SELECT id FROM matches ORDER BY id`, nil, 10, 5000)
	if err != nil {
		t.Fatalf("list matches: %v", err)
	}
	for _, r := range ids.Rows {
		mid := r[0].(int64)
		pm, pmVals := stage1Rows(t, st, "match_entry_plus_minus", mid)
		ks, kVals := stage1Rows(t, st, "match_entry_kills", mid)
		ds, dVals := stage1Rows(t, st, "match_entry_deaths", mid)
		if len(pm) != 8 || !equalStrings(pm, ks) || !equalStrings(pm, ds) {
			t.Fatalf("entry_plus_minus match %d subjects = %v, entry_kills %v, entry_deaths %v; want the 8 humans in each",
				mid, pm, ks, ds)
		}
		nonzero := false
		for i := range pm {
			if want := kVals[i] - dVals[i]; pmVals[i] != want {
				t.Errorf("entry_plus_minus match %d %s = %v, want opening kills-deaths %v", mid, pm[i], pmVals[i], want)
			}
			if pmVals[i] != 0 {
				nonzero = true
			}
		}
		if !nonzero {
			t.Errorf("entry_plus_minus match %d is all zero; the corpus has opening kills", mid)
		}
	}
}
