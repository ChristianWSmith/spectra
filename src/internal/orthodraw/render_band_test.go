package orthodraw

import (
	"math/rand"
	"slices"
	"testing"
)

// TestBandsMatchWholeView draws a view taller than two bands in bands (Render) and as one pass over
// the whole frame (renderRows), and wants the same bits in every array, with and without colour, and
// with a cut that hides part of the scene.
func TestBandsMatchWholeView(t *testing.T) {
	rng := rand.New(rand.NewSource(7))
	for trial := 0; trial < 3; trial++ {
		g, mats, tex := randScene(rng, 4, 400)
		s, err := NewScene(g, mats, tex)
		if err != nil {
			t.Fatal(err)
		}
		// three bands and a part of one, from a whole px inside the picture
		v := View{X0: 0, Y1: 600, Upp: 1.5, W: 37 + trial*11, H: 2*bandRows + 100 + 7*trial, Col0: 5 + trial, Row0: 3 * trial}
		cut := &Cut{H: make([]float32, 8*8), GW: 8, GH: 8, GX: -10, GY: -10, Cell: 90}
		for i := range cut.H {
			cut.H[i] = float32(rng.Float64() * 60)
		}
		for _, shade := range []bool{true, false} {
			var banded, whole Frame
			if shade {
				s.Render(v, cut, &banded)
			} else {
				s.RenderGeometry(v, cut, &banded)
			}
			whole.size(v.W, v.H)
			s.renderRows(v, cut, &whole, shade)
			if !slices.Equal(banded.RGBA, whole.RGBA) || !slices.Equal(banded.Z, whole.Z) ||
				!slices.Equal(banded.NZ, whole.NZ) || !slices.Equal(banded.ID, whole.ID) {
				t.Fatalf("trial %d shade %v: banded view differs from the whole view", trial, shade)
			}
		}
	}
}
