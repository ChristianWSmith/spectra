package analytics

import "testing"

// TestAttributedRound pins the boundary rule: a row on the start tick of the
// next stored round moves to it, except kill and damage rows, and a row with
// no next round stays where it is.
func TestAttributedRound(t *testing.T) {
	starts := map[int]int{1: 1000, 2: 2000, 3: 3000}
	cases := []struct {
		name     string
		observed int
		tick     int
		keeps    bool
		want     int
	}{
		{"boundary row moves to the next round", 1, 2000, false, 2},
		{"kill on the boundary keeps its round", 1, 2000, true, 1},
		{"row before the boundary stays", 1, 1999, false, 1},
		{"row on its own round start stays", 2, 2000, false, 2},
		{"last round has no next round", 3, 3000, false, 3},
	}
	for _, c := range cases {
		if got := AttributedRound(c.observed, c.tick, c.keeps, starts); got != c.want {
			t.Errorf("%s: AttributedRound(%d, %d, %v) = %d, want %d", c.name, c.observed, c.tick, c.keeps, got, c.want)
		}
	}
}
