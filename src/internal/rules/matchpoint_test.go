package rules

import "testing"

// TestMatchPoint pins the clinch predicate (the cases the replay's former JS clinch rule
// pinned in sfx.test.js): regulation 12-X, the 12-12 tie, the
// overtime blocks, the completed 3-3 block and the unreachable scorelines.
func TestMatchPoint(t *testing.T) {
	cases := []struct {
		a, b     int
		aAt, bAt bool
	}{
		{12, 8, true, false}, {8, 12, false, true}, {12, 11, true, false}, {11, 12, false, true},
		{11, 11, false, false}, {12, 12, false, false}, {10, 10, false, false}, {0, 0, false, false},
		{13, 10, false, false}, {-1, 12, false, false},
		{15, 12, true, false}, {15, 13, true, false}, {15, 14, true, false}, {12, 15, false, true}, {14, 15, false, true},
		{15, 15, false, false}, {13, 12, false, false}, {14, 12, false, false}, {14, 13, false, false},
		{18, 15, true, false}, {18, 17, true, false}, {17, 18, false, true}, {18, 18, false, false},
		{16, 14, false, false}, {19, 15, false, false}, {14, 11, false, false},
	}
	for _, c := range cases {
		aAt, bAt := MatchPoint(c.a, c.b, 24)
		if aAt != c.aAt || bAt != c.bAt {
			t.Errorf("MatchPoint(%d, %d, 24) = (%v, %v), want (%v, %v)", c.a, c.b, aAt, bAt, c.aAt, c.bAt)
		}
	}
}
