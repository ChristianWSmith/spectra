package radartiles

import (
	"math/rand"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/raster"
)

// oldWindowExtreme is windowExtreme over the whole picture, as it was before the box: the values of
// every pixel, row-major.
func oldWindowExtreme(src []float32, w, h int, k raster.Kernel, isMax bool) []float32 {
	return windowExtreme(src, w, h, pixBox{0, 0, w, h}, k, isMax)
}

// oldLevelCut is levelCut over every pixel, as it was before the box.
func oldLevelCut(v []bool, floor []float32, w, h int, upp float64) []bool {
	k := disc(zoneSlack / upp)
	hi := oldWindowExtreme(floor, w, h, k, true)
	lo := oldWindowExtreme(floor, w, h, k, false)
	out := make([]bool, len(v))
	for i := range out {
		out[i] = v[i] && hi[i]-lo[i] < Step
	}
	return out
}

// TestLevelCutEqualsOld cuts random masks (blobs at the picture's edges and inside) of random floors
// and compares with the whole-picture cut.
func TestLevelCutEqualsOld(t *testing.T) {
	r := rand.New(rand.NewSource(5))
	for k := 0; k < 80; k++ {
		w, h := 1+r.Intn(70), 1+r.Intn(70)
		upp := []float64{1, .35, .5, 2}[r.Intn(4)]
		floor := make([]float32, w*h)
		for i := range floor {
			floor[i] = float32(r.Intn(6)) * Step / 2
		}
		v := make([]bool, w*h)
		for n := r.Intn(4); n >= 0; n-- {
			x0, y0 := r.Intn(w), r.Intn(h)
			bw, bh := 1+r.Intn(w), 1+r.Intn(h)
			for y := y0; y < min(h, y0+bh); y++ {
				for x := x0; x < min(w, x0+bw); x++ {
					v[y*w+x] = r.Intn(4) != 0
				}
			}
		}
		want := oldLevelCut(v, floor, w, h, upp)
		got := levelCut(v, floor, w, h, upp)
		for i := range want {
			if got[i] != want[i] {
				t.Fatalf("case %d (%dx%d, upp %v): pixel %d differs", k, w, h, upp, i)
			}
		}
	}
}
