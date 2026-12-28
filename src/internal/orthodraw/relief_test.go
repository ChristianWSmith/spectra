package orthodraw

import "testing"

func flatRelief(w, h int, z, nz float32, rgb uint8) Relief {
	in := Relief{W: w, H: h, Z: make([]float32, w*h), NZ: make([]float32, w*h), Cap: make([]bool, w*h), RGB: make([]uint8, 3*w*h), Upp: 1}
	for i := range in.Z {
		in.Z[i], in.NZ[i] = z, nz
		in.RGB[3*i], in.RGB[3*i+1], in.RGB[3*i+2] = rgb, rgb, rgb
	}
	return in
}

func TestLightFlatGroundOnlyBrightens(t *testing.T) {
	out := Light(flatRelief(8, 8, 3, 1, 200), nil)
	if out[3*27] != 216 { // 200 x 1.08, no shadow on flat ground
		t.Fatalf("flat up-facing ground: %d, want 216", out[3*27])
	}
	out = Light(flatRelief(8, 8, 3, 0, 200), nil)
	if out[3*27] != 155 { // slope term at nz 0 is .72
		t.Fatalf("flat ground with nz 0: %d, want 155", out[3*27])
	}
}

func TestLightShadowsTheLowSideOfAStep(t *testing.T) {
	const w, h = 60, 8
	in := flatRelief(w, h, 0, 1, 200)
	for y := 0; y < h; y++ {
		for x := 30; x < w; x++ {
			in.Z[y*w+x] = 40
		}
	}
	out := Light(in, nil)
	near, far := out[3*(4*w+29)], out[3*(4*w+1)]
	if near >= far {
		t.Fatalf("the low ground next to the wall must be darker: near %d far %d", near, far)
	}
	if hi := out[3*(4*w+31)]; hi <= near {
		t.Fatalf("the high ground by the wall is not shadowed: %d vs %d", out[3*(4*w+31)], near)
	}
}

func TestLightKeepsCutWalls(t *testing.T) {
	in := flatRelief(4, 4, 3, 1, 100)
	in.Cap[5] = true
	out := Light(in, nil)
	if out[3*5] != 100 {
		t.Fatalf("a cut wall keeps its colour: %d", out[3*5])
	}
}

func TestShrinkHasNoDarkFringe(t *testing.T) {
	// Only the top left of a 2 x 2 block is drawn, at 200 / 100 / 50: its colour is kept, its coverage is 1 of 4.
	rgb := []uint8{200, 100, 50, 9, 9, 9, 9, 9, 9, 9, 9, 9}
	shown := []bool{true, false, false, false}
	out := Shrink(rgb, shown, 2, 2, 1, 1, nil)
	if out[3] != 64 {
		t.Fatalf("coverage: %d, want 64 (63.75 rounded)", out[3])
	}
	for c, want := range []int{200, 100, 50} {
		if d := int(out[c]) - want; d < -1 || d > 1 {
			t.Fatalf("channel %d: %d, want %d within one level", c, out[c], want)
		}
	}
}

func TestShrinkFullCoverageAveragesColour(t *testing.T) {
	rgb := []uint8{0, 0, 0, 100, 100, 100, 200, 200, 200, 255, 255, 255}
	shown := []bool{true, true, true, true}
	out := Shrink(rgb, shown, 2, 2, 1, 1, nil)
	if out[3] != 255 || out[0] != 139 && out[0] != 138 {
		t.Fatalf("full coverage: %v, want alpha 255 and about 139", out)
	}
}

func TestHalfWeightsColourByAlpha(t *testing.T) {
	// Two opaque pixels of 100 and two clear ones: the colour is that of the opaque pair, at half alpha.
	rgba := []uint8{100, 0, 0, 255, 0, 0, 0, 0, 100, 0, 0, 255, 0, 0, 0, 0}
	out := Half(rgba, 2, 2)
	if out[0] != 100 || out[3] != 128 {
		t.Fatalf("half of a half-covered block: %v, want red 100 and alpha 128", out)
	}
}
