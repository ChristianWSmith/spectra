package metrics

import (
	"fmt"
	"math"
	"strings"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/store"
)

// zRowsOver runs a match z-score builtin with its base metric('base') read replaced by
// a literal (subject, value) list, so the mean and population sd are the test's own.
// The statement keeps its :match_id join, so only the listed humans of match mid count.
func zRowsOver(t *testing.T, st *store.Store, name, base string, subs []string, vals []float64, mid int64) map[string]*float64 {
	t.Helper()
	expr := stage1Expr(t, name)
	ref := "metric('" + base + "')"
	if !strings.Contains(expr, ref) {
		t.Fatalf("%s does not read %s", name, ref)
	}
	var lits []string
	for i, s := range subs {
		lits = append(lits, fmt.Sprintf("('%s', %g)", s, vals[i]))
	}
	literal := "(SELECT column1 AS subject_key, '' AS dim, column2 AS value FROM (VALUES " + strings.Join(lits, ", ") + "))"
	expr = strings.Replace(expr, ref, literal, 1)
	rows := rawPreviewRows(t, st, expr, "match:"+itoa(mid))
	out := map[string]*float64{}
	for _, r := range rows {
		out[r.SubjectKey] = r.Value
	}
	return out
}

// TestMatchZScoreKnownAnswer pins the favourable-signed z-score metrics on five humans of
// one corpus match, with the base values set by the test.
//
// Hand derivation. The base values are 1, 2, 3, 4, 5 for the five humans, so the mean is
// 3 and the population variance is ((1-3)^2 + (2-3)^2 + 0 + (4-3)^2 + (5-3)^2) / 5 =
// (4 + 1 + 0 + 1 + 4) / 5 = 2, so the population sd is sqrt(2) = 1.41421356. The z-scores
// (x - 3) / sqrt(2) are -sqrt(2), -1/sqrt(2), 0, 1/sqrt(2), sqrt(2), that is
// -1.41421356, -0.70710678, 0, 0.70710678, 1.41421356. match_dpr_fz is (mean - x) / sd, so
// with the same values as deaths it is the negation: +1.41421356 for x = 1 down to
// -1.41421356 for x = 5. A constant set (all 7) has sd 0, so every z-score is NULL.
func TestMatchZScoreKnownAnswer(t *testing.T) {
	st := seededStore(t)
	ids, err := st.RunReadOnly(`SELECT id FROM matches ORDER BY id`, nil, 10, 5000)
	if err != nil || len(ids.Rows) != 3 {
		t.Fatalf("list matches: %v (%d rows)", err, len(ids.Rows))
	}
	m1 := ids.Rows[0][0].(int64)
	humans, _ := stage1Rows(t, st, "match_kills", m1)
	if len(humans) < 5 {
		t.Fatalf("match 1 humans = %d, want at least 5", len(humans))
	}
	subs := humans[:5]
	root2 := math.Sqrt(2)
	vals := []float64{1, 2, 3, 4, 5}

	cases := []struct {
		name, base string
		want       []float64
	}{
		{"match_adr_z", "match_adr", []float64{-root2, -1 / root2, 0, 1 / root2, root2}},
		{"match_kpr_z", "match_kpr", []float64{-root2, -1 / root2, 0, 1 / root2, root2}},
		{"match_dpr_fz", "match_dpr", []float64{root2, 1 / root2, 0, -1 / root2, -root2}},
	}
	for _, c := range cases {
		got := zRowsOver(t, st, c.name, c.base, subs, vals, m1)
		if len(got) != 5 {
			t.Fatalf("%s rows = %d, want 5", c.name, len(got))
		}
		for i, s := range subs {
			v := got[s]
			if v == nil {
				t.Errorf("%s %s = NULL, want %v", c.name, s, c.want[i])
				continue
			}
			if math.Abs(*v-c.want[i]) > 1e-9 {
				t.Errorf("%s %s = %v, want %v", c.name, s, *v, c.want[i])
			}
		}
	}

	// A constant base (sd 0) gives NULL for every human, never a division by zero.
	same := []float64{7, 7, 7, 7, 7}
	for s, v := range zRowsOver(t, st, "match_adr_z", "match_adr", subs, same, m1) {
		if v != nil {
			t.Errorf("match_adr_z constant set %s = %v, want NULL", s, *v)
		}
	}
}

// TestStage2TeamSumsMatchPlayers checks the team rollups against their player metrics on
// the two classified corpus matches: team clutches won sum to the match's per-player
// clutch totals (the rollup partitions the players, it adds nothing). The stage's
// team_flash_assists / team_opening_kills pins retired with those seeds 2026-12-14.
func TestStage2TeamSumsMatchPlayers(t *testing.T) {
	st := seededStore(t)
	ids, err := st.RunReadOnly(`SELECT id FROM matches ORDER BY id`, nil, 10, 5000)
	if err != nil || len(ids.Rows) != 3 {
		t.Fatalf("list matches: %v (%d rows)", err, len(ids.Rows))
	}
	for _, mid := range []int64{ids.Rows[1][0].(int64), ids.Rows[2][0].(int64)} {
		for _, pair := range [][2]string{{"team_clutch_wins", "match_clutch_wins"}} {
			_, teamVals := stage1Rows(t, st, pair[0], mid)
			if len(teamVals) != 2 {
				t.Fatalf("%s match %d rows = %d, want 2 teams", pair[0], mid, len(teamVals))
			}
			_, playerVals := stage1Rows(t, st, pair[1], mid)
			var tsum, psum float64
			for _, v := range teamVals {
				tsum += v
			}
			for _, v := range playerVals {
				psum += v
			}
			if tsum != psum {
				t.Errorf("%s match %d sums to %v, want the %s total %v", pair[0], mid, tsum, pair[1], psum)
			}
		}
	}
}
