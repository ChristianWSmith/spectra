package orthodraw

import (
	"bytes"
	"testing"
)

// relief builds a w x h picture with a ridge, so Light has something to shade, and a cut edge.
func scratchRelief(w, h int, seed int) Relief {
	n := w * h
	in := Relief{W: w, H: h, Z: make([]float32, n), NZ: make([]float32, n), Cap: make([]bool, n),
		RGB: make([]uint8, 3*n), Upp: 4, Top: 300, HasTop: true}
	for i := 0; i < n; i++ {
		x, y := i%w, i/w
		in.Z[i] = float32((x*(seed+3)+y*7)%40) * 2
		in.NZ[i] = float32((x+y+seed)%5) / 4
		in.Cap[i] = (x+seed)%11 == 0
		for c := 0; c < 3; c++ {
			in.RGB[3*i+c] = uint8((x*13 + y*7 + c*50 + seed*31) % 256)
		}
	}
	return in
}

// TestLightAndShrinkReuseScratch draws pictures of two sizes one after the other on one Scratch and
// compares each with the same call on fresh memory.
func TestLightAndShrinkReuseScratch(t *testing.T) {
	sizes := [][3]int{{48, 40, 0}, {64, 32, 1}, {48, 40, 2}}
	shared := &Scratch{}
	// the shared Scratch first holds the largest picture, so the later ones see stale contents
	big := scratchRelief(96, 80, 9)
	Light(big, shared)
	Shrink(make([]uint8, 3*96*80), make([]bool, 96*80), 96, 80, 24, 20, shared)
	for _, sz := range sizes {
		in := scratchRelief(sz[0], sz[1], sz[2])
		shown := make([]bool, sz[0]*sz[1])
		for i := range shown {
			shown[i] = (i*7+sz[2])%5 != 0
		}
		wantLight := append([]uint8(nil), Light(in, nil)...)
		gotLight := append([]uint8(nil), Light(in, shared)...)
		if !bytes.Equal(gotLight, wantLight) {
			t.Fatalf("Light of %dx%d differs on a reused Scratch", sz[0], sz[1])
		}
		want := append([]uint8(nil), Shrink(wantLight, shown, sz[0], sz[1], sz[0]/2, sz[1]/2, nil)...)
		got := append([]uint8(nil), Shrink(gotLight, shown, sz[0], sz[1], sz[0]/2, sz[1]/2, shared)...)
		if !bytes.Equal(got, want) {
			t.Fatalf("Shrink of %dx%d differs on a reused Scratch", sz[0], sz[1])
		}
	}
}
