package metrics

import (
	"math"
	"sort"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/store"
)

// stage1Expr returns the expanded expr the builtin seed table pins for name.
func stage1Expr(t *testing.T, name string) string {
	t.Helper()
	for _, f := range builtinSeed {
		if f.name == name {
			return f.expr
		}
	}
	t.Fatalf("builtinSeed has no %q", name)
	return ""
}

// stage1Rows runs a match-scope builtin at one corpus match and returns its
// rows keyed by subject (team key or steam id), sorted by subject.
func stage1Rows(t *testing.T, st *store.Store, name string, mid int64) ([]string, []float64) {
	t.Helper()
	rows := rawPreviewRows(t, st, stage1Expr(t, name), "match:"+itoa(mid))
	subs := make([]string, 0, len(rows))
	byKey := map[string]float64{}
	for _, r := range rows {
		subs = append(subs, r.SubjectKey)
		byKey[r.SubjectKey] = rawValue(r)
	}
	sort.Strings(subs)
	vals := make([]float64, 0, len(subs))
	for _, s := range subs {
		vals = append(vals, byKey[s])
	}
	return subs, vals
}

// TestStage1TeamAndPlusMinusKnownAnswers pins the stage-1 Match Summary metrics
// on the synthetic corpus. Corpus facts (testdata/seed.sql header): match 1 has no
// classification rows, matches 2 and 3 carry force classes on rounds 2 to 4 with the
// winners alternating by round parity (ct wins round 3, t wins rounds 2 and 4), the
// corpus has no bomb events. The corpus kills equal its deaths for every human, so
// plus-minus is 0 across the board here: the test pins the subtraction and the join,
// not a spread of values.
func TestStage1TeamAndPlusMinusKnownAnswers(t *testing.T) {
	st := seededStore(t)
	ids, err := st.RunReadOnly(`SELECT id FROM matches ORDER BY id`, nil, 10, 5000)
	if err != nil {
		t.Fatalf("list matches: %v", err)
	}
	if len(ids.Rows) != 3 {
		t.Fatalf("corpus matches = %d, want 3", len(ids.Rows))
	}
	m1, m2, m3 := ids.Rows[0][0].(int64), ids.Rows[1][0].(int64), ids.Rows[2][0].(int64)

	// Team comparison: one row per team (ct, t) on the classified matches; match 1 has none.
	for _, mid := range []int64{m2, m3} {
		subs, vals := stage1Rows(t, st, "team_rounds_won", mid)
		if len(subs) != 2 || subs[0] != "ct" || subs[1] != "t" || vals[0] != 1 || vals[1] != 2 {
			t.Errorf("team_rounds_won match %d = %v %v, want ct 1, t 2", mid, subs, vals)
		}
		subs, vals = stage1Rows(t, st, "team_eco_force_win_rate", mid)
		if len(subs) != 2 || math.Abs(vals[0]-1.0/3) > 1e-9 || math.Abs(vals[1]-2.0/3) > 1e-9 {
			t.Errorf("team_eco_force_win_rate match %d = %v %v, want ct 1/3, t 2/3", mid, subs, vals)
		}
		for _, name := range []string{"team_bomb_plants", "team_bomb_defuses"} {
			subs, vals = stage1Rows(t, st, name, mid)
			if len(subs) != 2 || vals[0] != 0 || vals[1] != 0 {
				t.Errorf("%s match %d = %v %v, want ct 0, t 0", name, mid, subs, vals)
			}
		}
	}
	for _, name := range []string{"team_rounds_won", "team_eco_force_win_rate"} {
		if subs, _ := stage1Rows(t, st, name, m1); len(subs) != 0 {
			t.Errorf("%s match 1 rows = %v, want none (no classification rows)", name, subs)
		}
	}
	for _, mid := range []int64{m2, m3} {
		// Pistol rounds are not in the corpus, so pistol wins are 0 per team. The
		// clutch values are the corpus clutch CTE's own counts (observed, not hand-derived):
		// no clutch is won, and the two teams hold 2 and 1 situations.
		for _, name := range []string{"team_pistol_won", "team_clutch_wins"} {
			if subs, vals := stage1Rows(t, st, name, mid); len(subs) != 2 || vals[0] != 0 || vals[1] != 0 {
				t.Errorf("%s match %d = %v %v, want ct 0, t 0", name, mid, subs, vals)
			}
		}
		if subs, vals := stage1Rows(t, st, "team_clutch_situations", mid); len(subs) != 2 || vals[0] != 2 || vals[1] != 1 {
			t.Errorf("team_clutch_situations match %d = %v %v, want ct 2, t 1", mid, subs, vals)
		}
	}

	// Player rows: plus-minus is kills minus deaths on the pinned kills and deaths
	// seeds, and the per-round rates divide by the 24 rounds each match carries.
	for _, mid := range []int64{m1, m2, m3} {
		pm, pmVals := stage1Rows(t, st, "plus_minus", mid)
		if len(pm) != 8 {
			t.Fatalf("plus_minus match %d rows = %d, want 8 humans", mid, len(pm))
		}
		ks, kVals := stage1Rows(t, st, "kills", mid)
		ds, dVals := stage1Rows(t, st, "deaths", mid)
		if len(ks) != 8 || len(ds) != 8 {
			t.Fatalf("kills/deaths match %d rows = %d/%d, want 8", mid, len(ks), len(ds))
		}
		if !equalStrings(pm, ks) || !equalStrings(pm, ds) {
			t.Fatalf("subject sets differ at match %d: %v / %v / %v", mid, pm, ks, ds)
		}
		_, dpr := stage1Rows(t, st, "match_dpr", mid)
		_, kpr := stage1Rows(t, st, "match_kpr", mid)
		for i := range pm {
			if want := kVals[i] - dVals[i]; pmVals[i] != want {
				t.Errorf("plus_minus match %d %s = %v, want kills-deaths %v", mid, pm[i], pmVals[i], want)
			}
			if math.Abs(dpr[i]-dVals[i]/24) > 1e-9 {
				t.Errorf("match_dpr match %d %s = %v, want deaths/24 = %v", mid, pm[i], dpr[i], dVals[i]/24)
			}
			if math.Abs(kpr[i]-kVals[i]/24) > 1e-9 {
				t.Errorf("match_kpr match %d %s = %v, want kills/24 = %v", mid, pm[i], kpr[i], kVals[i]/24)
			}
		}
	}
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
