package orthodraw

import (
	"math/rand"
	"testing"
)

// TestSetupDoesNotDependOnTheShownPart: a triangle has the same setup, bit for bit, whatever part of
// the picture is drawn. Where two surfaces lie at the same height the last bits pick the one that is
// seen, so a setup that depended on the part would let the size of the blocks and bands change the
// picture (seen on de_overpass, de_anubis and de_train with bands of 512 rows).
func TestSetupDoesNotDependOnTheShownPart(t *testing.T) {
	rng := rand.New(rand.NewSource(11))
	g, mats, tex := randScene(rng, 4, 500)
	s, err := NewScene(g, mats, tex)
	if err != nil {
		t.Fatal(err)
	}
	for _, upp := range []float64{.7, .35, 4096. / 4505} {
		whole := View{X0: -3.1, Y1: 811.7, Upp: upp, W: 1200, H: 1200}
		part := whole
		part.Col0, part.Row0, part.W, part.H = 129, 512, 300, 512
		for tri := range g.Mat {
			a, okA := s.setupFor(int32(tri), whole)
			b, okB := s.setupFor(int32(tri), part)
			if okA != okB || a != b {
				t.Fatalf("upp %v triangle %d: whole %+v, part %+v", upp, tri, a, b)
			}
			for y := part.Row0; y < part.Row0+5; y++ {
				u, v, w, _ := a.bary(part.Col0+3, y)
				if u2, v2, w2, _ := b.bary(part.Col0+3, y); u != u2 || v != v2 || w != w2 {
					t.Fatalf("upp %v triangle %d: weights differ", upp, tri)
				}
			}
		}
	}
}
