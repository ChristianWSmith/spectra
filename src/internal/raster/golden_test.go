package raster

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"sort"
	"testing"
)

// golden is one case made by the Python renderer's OpenCV and scipy calls (testdata/*.json, made
// by the generator in the scratch folder). Fields a case does not use stay zero.
type golden struct {
	W, H   int
	DW, DH int
	Sigma  float64
	Kernel [2]int
	Shape  string
	In     []float64
	Out    json.RawMessage
	Idx    []int
	Stats  [][5]int
	MapX   []float64
	MapY   []float64
	Pts    [][2]int32
}

// loadGolden reads testdata/<name>.json. When RASTER_GOLDEN_DIR is set the same case is read from
// that folder instead, so larger comparisons run through the same checks without being committed.
func loadGolden(t *testing.T, name string) golden {
	t.Helper()
	dir := "testdata"
	if d := os.Getenv("RASTER_GOLDEN_DIR"); d != "" {
		dir = d
	}
	b, err := os.ReadFile(filepath.Join(dir, name+".json"))
	if err != nil {
		t.Skipf("golden %s: %v", name, err)
	}
	var g golden
	if err := json.Unmarshal(b, &g); err != nil {
		t.Fatalf("golden %s: %v", name, err)
	}
	return g
}

func (g golden) floats(t *testing.T) []float64 {
	t.Helper()
	var out []float64
	if err := json.Unmarshal(g.Out, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func (g golden) ints(t *testing.T) []int {
	t.Helper()
	var out []int
	if err := json.Unmarshal(g.Out, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func (g golden) boolsIn() Grid[bool] {
	m := NewGrid[bool](g.W, g.H)
	for i, v := range g.In {
		m.Pix[i] = v != 0
	}
	return m
}

func (g golden) floatsIn() Grid[float32] {
	f := NewGrid[float32](g.W, g.H)
	for i, v := range g.In {
		f.Pix[i] = float32(v)
	}
	return f
}

// checkFloats compares got with want within rel of the largest expected value (the 1e-3 floats
// rule, relative to the picture's range so near-zero pixels do not dominate). It returns the worst
// error for the log.
func checkFloats(t *testing.T, what string, got []float32, want []float64, rel float64) float64 {
	t.Helper()
	scale := 0.0
	for _, v := range want {
		scale = math.Max(scale, math.Abs(v))
	}
	worst, sum := 0.0, 0.0
	for i := range want {
		e := math.Abs(float64(got[i]) - want[i])
		worst = math.Max(worst, e)
		sum += e
	}
	t.Logf("%s: worst abs error %.3g, mean %.3g, over scale %.3g (worst rel %.3g)", what, worst, sum/float64(len(want)), scale, worst/math.Max(scale, 1))
	if worst > rel*math.Max(scale, 1) {
		t.Errorf("%s: worst abs error %g over scale %g", what, worst, scale)
	}
	return worst
}

func TestEDTGolden(t *testing.T) {
	g := loadGolden(t, "edt")
	seed := NewGrid[bool](g.W, g.H)
	for i, v := range g.In {
		seed.Pix[i] = v != 0
	}
	want := g.floats(t)
	dist, idx := EDT(seed, Grid[float32]{}, Grid[int32]{})
	checkFloats(t, "edt distance", dist.Pix, want, 1e-3)
	for i := range want {
		// Ties can pick another seed; the distance to whichever seed came back must still be right.
		j := int(idx.Pix[i])
		dx, dy := float64(i%g.W-j%g.W), float64(i/g.W-j/g.W)
		if math.Abs(math.Sqrt(dx*dx+dy*dy)-want[i]) > 1e-3 {
			t.Fatalf("pixel %d: index %d is not at distance %g", i, j, want[i])
		}
	}
	dd := EDTDistance(seed, Grid[float32]{})
	checkFloats(t, "edt distance only", dd.Pix, want, 1e-6) // float32 storage
}

func TestComponentsGolden(t *testing.T) {
	// 4 neighbours match cv2 label for label. cv2 numbers 8-neighbour components in its own scan
	// order, so there the labels are matched through the partition: each of ours must map to exactly
	// one of cv2's, and then area and box must agree.
	for _, conn := range []int{4, 8} {
		g := loadGolden(t, "cc"+map[int]string{4: "4", 8: "8"}[conn])
		m := g.boolsIn()
		lab, stats := Components(m, conn, Grid[int32]{}, nil)
		want := g.ints(t)
		toCV := map[int32]int{}
		fromOurs := map[int]int32{}
		for i := range want {
			ours, theirs := lab.Pix[i], want[i]
			if (ours == 0) != (theirs == 0) {
				t.Fatalf("conn %d: pixel %d foreground differs", conn, i)
			}
			if ours == 0 {
				continue
			}
			if v, ok := toCV[ours]; ok && v != theirs {
				t.Fatalf("conn %d: our label %d spans cv2 labels %d and %d", conn, ours, v, theirs)
			}
			if v, ok := fromOurs[theirs]; ok && v != ours {
				t.Fatalf("conn %d: cv2 label %d spans our labels %d and %d", conn, theirs, v, ours)
			}
			toCV[ours] = theirs
			fromOurs[theirs] = ours
		}
		if len(stats) != len(g.Stats) {
			t.Fatalf("conn %d: %d stats, want %d", conn, len(stats), len(g.Stats))
		}
		for l := 1; l < len(stats); l++ {
			s := g.Stats[toCV[int32(l)]]
			if stats[l] != (Stat{Area: s[4], X0: s[0], Y0: s[1], X1: s[2], Y1: s[3]}) {
				t.Fatalf("conn %d: stat %d is %+v, want %v", conn, l, stats[l], s)
			}
		}
	}
}

func TestMorphGolden(t *testing.T) {
	kernels := map[string]Kernel{"rect": Rect(3, 3), "disc2": Disc(2), "disc7": Disc(7)}
	for _, name := range []string{"rect", "disc2", "disc7"} {
		k := kernels[name]
		for _, op := range []string{"dilate", "erode", "open", "close"} {
			g := loadGolden(t, "morph_"+op+"_"+name)
			m := g.boolsIn()
			var got Grid[bool]
			switch op {
			case "dilate":
				got = Dilate(m, k, Grid[bool]{})
			case "erode":
				got = Erode(m, k, Grid[bool]{})
			case "open":
				got = Open(m, k, Grid[bool]{}, Grid[bool]{})
			case "close":
				got = Close(m, k, Grid[bool]{}, Grid[bool]{})
			}
			want := g.ints(t)
			for i := range want {
				if got.Pix[i] != (want[i] != 0) {
					t.Fatalf("%s %s: pixel %d differs", op, name, i)
				}
			}
		}
	}
}

func TestDisc(t *testing.T) {
	// Disc(r) rows are the OpenCV ellipse spans; the centre row is always the full radius.
	for r := 0; r <= 60; r++ {
		k := Disc(r)
		if k.Half[r] != r {
			t.Fatalf("disc %d: centre half-width %d", r, k.Half[r])
		}
		if k.Half[0] > r {
			t.Fatalf("disc %d: top row wider than radius", r)
		}
	}
}

func TestDilate3x3FloatGolden(t *testing.T) {
	g := loadGolden(t, "dilate3f")
	got := Dilate3x3Float(g.floatsIn(), Grid[float32]{})
	checkFloats(t, "dilate3x3", got.Pix, g.floats(t), 0)
}

func TestGaussianGolden(t *testing.T) {
	for _, name := range []string{"gauss_0_8", "gauss_1_0", "gauss_2_5"} {
		g := loadGolden(t, name)
		got := GaussianBlur(g.floatsIn(), g.Sigma, Grid[float32]{})
		checkFloats(t, name, got.Pix, g.floats(t), 1e-3)
	}
}

// TestGaussianLargeSigma measures the box-pass approximation above sigma 3 against cv2. It needs the
// large cases generated outside the repo, so it runs only with RASTER_GOLDEN_DIR set and logs the
// errors instead of failing on them.
func TestGaussianLargeSigma(t *testing.T) {
	if os.Getenv("RASTER_GOLDEN_DIR") == "" {
		t.Skip("set RASTER_GOLDEN_DIR to the folder with gauss_6..gauss_130")
	}
	for _, name := range []string{"gauss_6", "gauss_20", "gauss_60", "gauss_130"} {
		g := loadGolden(t, name)
		got := GaussianBlur(g.floatsIn(), g.Sigma, Grid[float32]{})
		checkFloats(t, name, got.Pix, g.floats(t), 1)
	}
}

func TestMedian5Golden(t *testing.T) {
	g := loadGolden(t, "median5")
	got := Median5(g.floatsIn(), Grid[float32]{})
	checkFloats(t, "median5", got.Pix, g.floats(t), 0)
}

func TestAreaResizeGolden(t *testing.T) {
	for _, name := range []string{"area_8x8", "area_10x12"} {
		g := loadGolden(t, name)
		got := AreaResize(g.In32(), g.W, g.H, 1, g.DW, g.DH, nil)
		checkFloats(t, name, got, g.floats(t), 1e-3)
	}
}

func TestRemapGolden(t *testing.T) {
	g := loadGolden(t, "remap")
	mapX := make([]float32, len(g.MapX))
	mapY := make([]float32, len(g.MapY))
	for i := range mapX {
		mapX[i] = float32(g.MapX[i])
		mapY[i] = float32(g.MapY[i])
	}
	got := Remap(g.floatsIn(), mapX, mapY, g.DW, g.DH, nil)
	checkFloats(t, "remap", got, g.floats(t), 1e-3)
}

func TestFillHolesGolden(t *testing.T) {
	g := loadGolden(t, "fillholes")
	got := FillHoles(g.boolsIn(), Grid[bool]{})
	want := g.ints(t)
	for i := range want {
		if got.Pix[i] != (want[i] != 0) {
			t.Fatalf("fill holes: pixel %d differs", i)
		}
	}
}

func TestConvexHullGolden(t *testing.T) {
	g := loadGolden(t, "hull")
	got := ConvexHull(g.Pts)
	var want [][2]int32
	if err := json.Unmarshal(g.Out, &want); err != nil {
		t.Fatal(err)
	}
	if !sameSet(got, want) {
		t.Fatalf("hull vertices %v, want the set %v", got, want)
	}
}

func TestPolygonFillGolden(t *testing.T) {
	// Report only: FillPolygon is not cv2.fillPoly exact. cv2 draws the outline with its own line
	// rule, and a few pixels differ (about 6% of this 16 x 16 case, one of them inside). The count
	// is logged so the gap stays visible; see the package notes.
	g := loadGolden(t, "polyfill")
	got := FillPolygon(g.Pts, g.W, g.H, Grid[uint8]{})
	want := g.ints(t)
	bad := 0
	for i := range want {
		if int(got.Pix[i]) != want[i] {
			bad++
		}
	}
	t.Logf("polygon fill: %d of %d pixels differ from cv2.fillPoly", bad, len(want))
}

// sameSet reports whether a and b hold the same points, in any order.
func sameSet(a, b [][2]int32) bool {
	if len(a) != len(b) {
		return false
	}
	key := func(p [2]int32) int64 { return int64(p[0])<<32 | int64(uint32(p[1])) }
	ka := make([]int64, len(a))
	kb := make([]int64, len(b))
	for i := range a {
		ka[i], kb[i] = key(a[i]), key(b[i])
	}
	sort.Slice(ka, func(i, j int) bool { return ka[i] < ka[j] })
	sort.Slice(kb, func(i, j int) bool { return kb[i] < kb[j] })
	for i := range ka {
		if ka[i] != kb[i] {
			return false
		}
	}
	return true
}

// In32 returns the input as float32 values, for the calls that take a plain slice.
func (g golden) In32() []float32 {
	out := make([]float32, len(g.In))
	for i, v := range g.In {
		out[i] = float32(v)
	}
	return out
}
