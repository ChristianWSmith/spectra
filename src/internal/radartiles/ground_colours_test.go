package radartiles

import (
	"math"
	"math/rand"
	"testing"
)

// groundColoursOld is the first version: a copy of the shot, every pixel painted by fillFromGround,
// then the sampled pixels read back. groundColours must give the same bytes without the copy.
func groundColoursOld(q *Shot) []uint8 {
	g := make([]bool, q.W*q.H)
	for i := range g {
		g[i] = q.Dist[i] == 0 && q.ID[i] >= 0 && math.Abs(float64(q.Over[i])) < Step
	}
	all := make([]bool, q.W*q.H)
	for i := range all {
		all[i] = true
	}
	cp := &Shot{W: q.W, H: q.H, RGB: append([]uint8(nil), q.RGB...), Z: append([]float32(nil), q.Z...), NZ: append([]float32(nil), q.NZ...)}
	fillFromGround(cp, all, g, cp.Z)
	const f = 8
	out := make([]uint8, 0, (q.W/f)*(q.H/f)*3)
	for y := 0; y < q.H; y += f {
		for x := 0; x < q.W; x += f {
			i := (y*q.W + x) * 3
			out = append(out, cp.RGB[i], cp.RGB[i+1], cp.RGB[i+2])
		}
	}
	return out
}

func TestGroundColoursEqualOld(t *testing.T) {
	rng := rand.New(rand.NewSource(3))
	for _, dims := range [][2]int{{64, 48}, {128, 136}} {
		W, H := dims[0], dims[1]
		n := W * H
		q := &Shot{W: W, H: H, RGB: make([]uint8, 3*n), Z: make([]float32, n), NZ: make([]float32, n),
			ID: make([]int32, n), Over: make([]float32, n), Dist: make([]float32, n)}
		for i := 0; i < n; i++ {
			q.RGB[3*i], q.RGB[3*i+1], q.RGB[3*i+2] = uint8(rng.Intn(256)), uint8(rng.Intn(256)), uint8(rng.Intn(256))
			q.Z[i] = rng.Float32() * 50
			q.NZ[i] = rng.Float32()*2 - 1
			q.ID[i] = int32(rng.Intn(4)) - 1
			q.Over[i] = float32(rng.Intn(3)-1) * 2
			if rng.Intn(3) == 0 {
				q.Dist[i] = 0
			} else {
				q.Dist[i] = 5
			}
		}
		got, want := groundColours(q), groundColoursOld(q)
		if len(got) != len(want) {
			t.Fatalf("%dx%d: %d bytes, want %d", W, H, len(got), len(want))
		}
		for i := range want {
			if got[i] != want[i] {
				t.Fatalf("%dx%d: byte %d is %d, want %d", W, H, i, got[i], want[i])
			}
		}
	}
}
