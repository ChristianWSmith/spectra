package orthodraw

import "testing"

func TestAlphaTestLetsTheBelowShow(t *testing.T) {
	for _, alpha := range []uint8{0, 255} {
		tex := []Texture{{Pix: []uint8{0, 0, 0, alpha}, W: 1, H: 1}}
		m := plain([3]float32{1, 1, 1}, KindAlphaTest)
		m.Color = 0
		mats := []Material{m, plain([3]float32{0, 1, 0}, KindOpaque)}
		s := world(t, [][]float32{flat(9, false), flat(5, false)}, []int32{0, 1}, mats, tex)
		s.geo.UV = repeat([]float32{0, 0, 0, 0, 0, 0}, 2)
		var f Frame
		s.Render(view, noCut(), &f)
		rgba, _, _, id := pixel(&f, 5, 5)
		if alpha == 0 && (id != 1 || rgba[1] != 255) {
			t.Fatalf("alpha 0 is cut: the green below must show: id %d colour %v", id, rgba)
		}
		if alpha == 255 && (id != 0 || rgba != [4]uint8{0, 0, 0, 255}) {
			t.Fatalf("alpha 255 passes: the black texel above must show: id %d colour %v", id, rgba)
		}
	}
}
