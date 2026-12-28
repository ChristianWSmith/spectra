package radartiles

import (
	"math/rand"
	"testing"
)

// oldAndAll is the pixel-by-pixel AND that andAll replaced: the same booleans.
func oldAndAll(a ...[]bool) []bool {
	out := make([]bool, len(a[0]))
	for i := range out {
		v := true
		for _, s := range a {
			v = v && s[i]
		}
		out[i] = v
	}
	return out
}

// TestAndAllSameAsPixelByPixel checks andAll against the pixel-by-pixel AND for one, two and several
// masks of random content.
func TestAndAllSameAsPixelByPixel(t *testing.T) {
	rng := rand.New(rand.NewSource(3))
	for _, n := range []int{1, 2, 3, 5} {
		for _, size := range []int{1, 7, 300} {
			masks := make([][]bool, n)
			for k := range masks {
				masks[k] = make([]bool, size)
				for i := range masks[k] {
					masks[k][i] = rng.Intn(4) != 0
				}
			}
			want := oldAndAll(masks...)
			got := andAll(masks...)
			for i := range want {
				if got[i] != want[i] {
					t.Fatalf("%d masks of %d: pixel %d = %v, want %v", n, size, i, got[i], want[i])
				}
			}
		}
	}
}
