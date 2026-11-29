package metrics

import "testing"

// TestMatchClutchWinRate is the known answer for match_clutch_win_rate on the
// clutch fixture (clutch_size_metrics_test.go header), subject S only.
//
// Match 1: S has 10 clutch situations (size 1: 3, size 2: 2, size 3: 1, size 4: 4)
// and wins 4 (size 1: 2, size 3: 1, size 4: 1), so the rate is 4 / 10 = 0.4.
// Match 2: S has 4 situations (size 1: 2, size 2: 1, size 3: 1) and wins 2
// (size 1: 1, size 3: 1), so the rate is 2 / 4 = 0.5.
//
// The per-match counts are the same as match_clutch_situations_by_size and
// match_clutch_wins_by_size, summed over size, which pins the shared clutch CTE.
func TestMatchClutchWinRate(t *testing.T) {
	st := clutchFixtureStore(t)
	expr := clutchRunExpr(t, st, "match_clutch_win_rate", "", "")

	got1 := clutchValues(rawPreviewRows(t, st, expr, "match:1"), clutchS)
	wantClutch(t, "match 1 win rate", got1, clutchDims(clutchS+"|", 0.4))

	got2 := clutchValues(rawPreviewRows(t, st, expr, "match:2"), clutchS)
	wantClutch(t, "match 2 win rate", got2, clutchDims(clutchS+"|", 0.5))
}
