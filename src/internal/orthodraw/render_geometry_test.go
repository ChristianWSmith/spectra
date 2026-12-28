package orthodraw

import "testing"

// TestRenderGeometrySameIDZNZ checks that RenderGeometry sees what Render sees: the same ID, Z and NZ
// for opaque, alpha tested, see-through and back side triangles, under a cut, and that its RGBA is clear.
func TestRenderGeometrySameIDZNZ(t *testing.T) {
	tex := []Texture{{Pix: []uint8{0, 0, 0, 128, 255, 255, 255, 0}, W: 2, H: 1}}
	red := plain([3]float32{1, 0, 0}, KindOpaque)
	cutout := plain([3]float32{0, 1, 0}, KindAlphaTest)
	cutout.Color = 0
	glass := plain([3]float32{1, 1, 1}, KindSeeThrough)
	glass.Color = 0
	tris := [][]float32{flat(5, false), flat(6, true), flat(7, false), flat(4, false)}
	s := world(t, tris, []int32{0, 1, 2, 0}, []Material{red, cutout, glass}, tex)
	s.geo.UV = repeat([]float32{0, 0, 1, 0, 0, 0, 0, 0, 0, 0, 0, 0}, 4)
	cut := &Cut{H: []float32{6.5, 1e6}, GW: 2, GH: 1, GX: 0, GY: -1000, Cell: 15}
	var a, b Frame
	s.Render(view, cut, &a)
	s.RenderGeometry(view, cut, &b)
	for i := range a.ID {
		if a.ID[i] != b.ID[i] || a.Z[i] != b.Z[i] || a.NZ[i] != b.NZ[i] {
			t.Fatalf("pixel %d: Render id %d z %v nz %v, RenderGeometry id %d z %v nz %v",
				i, a.ID[i], a.Z[i], a.NZ[i], b.ID[i], b.Z[i], b.NZ[i])
		}
		if b.RGBA[4*i+3] != 0 || b.RGBA[4*i] != 0 {
			t.Fatalf("pixel %d: RenderGeometry shaded a colour", i)
		}
	}
}
