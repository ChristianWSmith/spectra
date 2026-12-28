package orthodraw

import (
	"math/rand"
	"testing"
)

// TestWrapMatchesModulo wants the mask of a power of two size to be the modulo for every index, the
// negative ones too, and the modulo for the other sizes.
func TestWrapMatchesModulo(t *testing.T) {
	rng := rand.New(rand.NewSource(3))
	for _, n := range []int{1, 2, 3, 5, 8, 64, 100, 1024} {
		for i := 0; i < 2000; i++ {
			a := rng.Intn(20000) - 10000
			want := a % n
			if want < 0 {
				want += n
			}
			if got := wrap(a, n); got != want {
				t.Fatalf("wrap(%d, %d) = %d, want %d", a, n, got, want)
			}
		}
	}
}
