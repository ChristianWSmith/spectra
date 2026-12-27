package raster

import (
	"math"
	"math/rand"
	"sort"
	"testing"
)

// randomMask is a seeded mask for the brute-force checks.
func randomMask(seed int64, w, h int, density float64) Grid[bool] {
	r := rand.New(rand.NewSource(seed))
	m := NewGrid[bool](w, h)
	for i := range m.Pix {
		m.Pix[i] = r.Float64() < density
	}
	return m
}

// TestEDTBruteForce checks the exact distance and that the index points at a seed at that distance.
func TestEDTBruteForce(t *testing.T) {
	for seed := int64(1); seed <= 4; seed++ {
		m := randomMask(seed, 23, 17, 0.08)
		m.Pix[0] = true
		d, idx := EDT(m, Grid[float32]{}, Grid[int32]{})
		dd := EDTDistance(m, Grid[float32]{})
		for y := 0; y < m.H; y++ {
			for x := 0; x < m.W; x++ {
				best := math.Inf(1)
				for sy := 0; sy < m.H; sy++ {
					for sx := 0; sx < m.W; sx++ {
						if m.At(sx, sy) {
							best = math.Min(best, math.Hypot(float64(x-sx), float64(y-sy)))
						}
					}
				}
				i := y*m.W + x
				if math.Abs(float64(d.Pix[i])-best) > 1e-5 || math.Abs(float64(dd.Pix[i])-best) > 1e-5 {
					t.Fatalf("seed %d pixel (%d,%d): distance %v, want %v", seed, x, y, d.Pix[i], best)
				}
				j := int(idx.Pix[i])
				if !m.Pix[j] || math.Abs(math.Hypot(float64(x-j%m.W), float64(y-j/m.W))-best) > 1e-5 {
					t.Fatalf("seed %d pixel (%d,%d): index %d is not a nearest seed", seed, x, y, j)
				}
			}
		}
	}
}

// TestEDTNoSeed checks the empty case: infinite distance and no index.
func TestEDTNoSeed(t *testing.T) {
	m := NewGrid[bool](5, 4)
	d, idx := EDT(m, Grid[float32]{}, Grid[int32]{})
	for i := range d.Pix {
		if !math.IsInf(float64(d.Pix[i]), 1) || idx.Pix[i] != -1 {
			t.Fatalf("pixel %d: %v %d, want +Inf -1", i, d.Pix[i], idx.Pix[i])
		}
	}
}

// bruteMorph applies a kernel pixel by pixel, the definition the fast paths must match: dilation
// sees pixels outside the grid as clear, erosion as set.
func bruteMorph(src Grid[bool], k Kernel, erode bool) Grid[bool] {
	out := NewGrid[bool](src.W, src.H)
	for y := 0; y < src.H; y++ {
		for x := 0; x < src.W; x++ {
			hit := erode
			for dy := -k.R; dy <= k.R; dy++ {
				hw := k.Half[dy+k.R]
				for dx := -hw; dx <= hw; dx++ {
					sx, sy := x+dx, y+dy
					var on bool
					if sx < 0 || sy < 0 || sx >= src.W || sy >= src.H {
						on = erode
					} else {
						on = src.At(sx, sy)
					}
					if erode && !on {
						hit = false
					}
					if !erode && on {
						hit = true
					}
				}
			}
			out.Pix[y*src.W+x] = hit
		}
	}
	return out
}

func TestMorphBruteForce(t *testing.T) {
	kernels := []Kernel{Rect(3, 5), Rect(1, 1), Disc(3), Disc(0)}
	for seed := int64(1); seed <= 3; seed++ {
		m := randomMask(seed, 19, 13, 0.6)
		for ki, k := range kernels {
			for _, erode := range []bool{false, true} {
				var got Grid[bool]
				if erode {
					got = Erode(m, k, Grid[bool]{})
				} else {
					got = Dilate(m, k, Grid[bool]{})
				}
				want := bruteMorph(m, k, erode)
				for i := range want.Pix {
					if got.Pix[i] != want.Pix[i] {
						t.Fatalf("kernel %d erode %v seed %d: pixel %d differs", ki, erode, seed, i)
					}
				}
			}
		}
	}
}

// TestComponentsWithinLimits checks the two ends of the limit: an infinite limit gives the plain
// components, and a zero limit cuts every pixel off from its neighbours.
func TestComponentsWithinLimits(t *testing.T) {
	m := randomMask(5, 21, 15, 0.5)
	vals := NewGrid[float32](m.W, m.H)
	r := rand.New(rand.NewSource(6))
	for i := range vals.Pix {
		vals.Pix[i] = float32(r.Intn(10))
	}
	plain, pst := Components(m, 4, Grid[int32]{}, nil)
	all, ast := ComponentsWithin(m, vals, float32(math.Inf(1)), 4, Grid[int32]{}, nil)
	for i := range plain.Pix {
		if plain.Pix[i] != all.Pix[i] {
			t.Fatalf("infinite limit: pixel %d labelled %d, want %d", i, all.Pix[i], plain.Pix[i])
		}
	}
	if len(pst) != len(ast) {
		t.Fatalf("infinite limit: %d labels, want %d", len(ast), len(pst))
	}
	single, sst := ComponentsWithin(m, vals, 0, 8, Grid[int32]{}, nil)
	fg := 0
	for i, on := range m.Pix {
		if on {
			fg++
		}
		if on != (single.Pix[i] != 0) {
			t.Fatalf("zero limit: foreground pixel %d lost", i)
		}
	}
	if len(sst)-1 != fg {
		t.Fatalf("zero limit: %d labels for %d pixels", len(sst)-1, fg)
	}
}

func TestFillHolesRing(t *testing.T) {
	// A 5 x 5 ring around a clear centre, and a clear pixel on the grid edge that is not a hole.
	m := NewGrid[bool](7, 7)
	for y := 1; y <= 5; y++ {
		for x := 1; x <= 5; x++ {
			m.Pix[y*7+x] = x != 3 || y != 3
		}
	}
	got := FillHoles(m, Grid[bool]{})
	if !got.Pix[3*7+3] {
		t.Fatal("the enclosed centre pixel was not filled")
	}
	if got.Pix[0] {
		t.Fatal("the edge pixel became set")
	}
}

func TestBlursKeepFlatPictures(t *testing.T) {
	flat := NewGrid[float32](40, 30)
	for i := range flat.Pix {
		flat.Pix[i] = 7
	}
	for _, s := range []float64{0.8, 2.5, 6, 40} {
		got := GaussianBlur(flat, s, Grid[float32]{})
		for i, v := range got.Pix {
			if math.Abs(float64(v)-7) > 1e-3 {
				t.Fatalf("sigma %g pixel %d: %v, want 7", s, i, v)
			}
		}
	}
	for i, v := range Median5(flat, Grid[float32]{}).Pix {
		if v != 7 {
			t.Fatalf("median pixel %d: %v", i, v)
		}
	}
}

func TestAreaResizeKeepsMean(t *testing.T) {
	src := make([]float32, 30*20*2)
	for i := range src {
		src[i] = float32(i % 37)
	}
	var sum float64
	for _, v := range src {
		sum += float64(v)
	}
	dst := AreaResize(src, 30, 20, 2, 7, 5, nil)
	var dsum float64
	for _, v := range dst {
		dsum += float64(v)
	}
	if math.Abs(sum/float64(len(src))-dsum/float64(len(dst))) > 1e-3 {
		t.Fatalf("mean %v after resize, want %v", dsum/float64(len(dst)), sum/float64(len(src)))
	}
}

func TestHalfTileTransparentStaysClear(t *testing.T) {
	src := make([]uint8, 8*4*4) // 8 x 4 all transparent
	out := HalfTile(src, 8, 4)
	for i, v := range out {
		if v != 0 {
			t.Fatalf("byte %d is %d, want 0", i, v)
		}
	}
	// An opaque grey stays the same grey.
	for i := 0; i < 8*4; i++ {
		src[i*4], src[i*4+1], src[i*4+2], src[i*4+3] = 90, 90, 90, 255
	}
	out = HalfTile(src, 8, 4)
	for i := 0; i < 4*2; i++ {
		if out[i*4] != 90 || out[i*4+3] != 255 {
			t.Fatalf("pixel %d: %v, want grey 90 opaque", i, out[i*4:i*4+4])
		}
	}
}

func TestRemapIdentity(t *testing.T) {
	f := blobFloats(9)
	mx := make([]float32, 81)
	my := make([]float32, 81)
	for y := 0; y < 9; y++ {
		for x := 0; x < 9; x++ {
			mx[y*9+x], my[y*9+x] = float32(x), float32(y)
		}
	}
	got := Remap(f, mx, my, 9, 9, nil)
	for i := range got {
		if got[i] != f.Pix[i] {
			t.Fatalf("pixel %d: %v, want %v", i, got[i], f.Pix[i])
		}
	}
}

// TestMedian5BruteForce checks the flat fast path and the selection against a plain sort of the
// 25 clamped neighbours, on pictures with many ties and long flat runs.
func TestMedian5BruteForce(t *testing.T) {
	for seed := int64(1); seed <= 3; seed++ {
		r := rand.New(rand.NewSource(seed))
		f := NewGrid[float32](17, 11)
		for i := range f.Pix {
			if r.Intn(3) == 0 {
				f.Pix[i] = float32(r.Intn(4))
			}
		}
		got := Median5(f, Grid[float32]{})
		for y := 0; y < f.H; y++ {
			for x := 0; x < f.W; x++ {
				var win []float32
				for dy := -2; dy <= 2; dy++ {
					for dx := -2; dx <= 2; dx++ {
						win = append(win, f.At(clamp(x+dx, 0, f.W-1), clamp(y+dy, 0, f.H-1)))
					}
				}
				sort.Slice(win, func(i, j int) bool { return win[i] < win[j] })
				if want := win[12]; got.At(x, y) != want {
					t.Fatalf("seed %d pixel (%d,%d): %v, want %v", seed, x, y, got.At(x, y), want)
				}
			}
		}
	}
}
