package radartiles

import (
	"math"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/orthodraw"
)

// A synthetic level: a 128 unit square of world cut into 64 cells, every cell a floor at height 0,
// nothing cut (the cut is at the given height), no walls.
const synthN = 64

func synthInput() *Input {
	return &Input{Scale: .125, PosX: 0, PosY: 128, Z0: -1e9, Z1: 1e9}
}

func synthWalk() *Walk {
	n := synthN * synthN
	w := &Walk{N: synthN, X0: 0, Y0: 0, Floor: make([]bool, n), Z: make([]float32, n), Base: make([]float32, n)}
	for i := range w.Floor {
		w.Floor[i] = true
	}
	return w
}

func synthHeights(cut float32) *Heights {
	n := synthN * synthN
	h := &Heights{Cut: make([]float32, n), Base: make([]float32, n), Dist: make([]float32, n), Tall: make([]float32, n)}
	for i := range h.Cut {
		h.Cut[i] = cut
	}
	return h
}

// synthGeo puts triangles in the world; mats are per triangle.
func synthGeo(tris []Tri, mat []int32) orthodraw.Geometry {
	g := orthodraw.Geometry{Mat: mat}
	for _, t := range tris {
		for _, p := range t {
			g.Pos = append(g.Pos, float32(p[0]), float32(p[1]), float32(p[2]))
		}
	}
	return g
}

// synthLevel is a level over the geometry with one material table (no textures).
func synthLevel(t *testing.T, tris []Tri, mat []int32, mats []orthodraw.Material, cut float32) *Level {
	t.Helper()
	s, err := orthodraw.NewScene(synthGeo(tris, mat), mats, nil)
	if err != nil {
		t.Fatal(err)
	}
	return &Level{In: synthInput(), W: synthWalk(), H: synthHeights(cut), S: s}
}

// plainMat is an opaque material of one colour (0..1).
func plainMat(r, g, b float32) orthodraw.Material {
	return orthodraw.Material{Color: -1, Color2: -1, Mask: -1, Paint: -1, R: r, G: g, B: b, Amount: 1}
}

// quadTris is the square [x0, x1] x [y0, y1] at height z, as two triangles.
func quadTris(x0, y0, x1, y1, z float64) []Tri {
	return []Tri{
		{{x0, y0, z}, {x1, y0, z}, {x1, y1, z}},
		{{x0, y0, z}, {x1, y1, z}, {x0, y1, z}},
	}
}

// pixelAt is the index of the picture pixel (x, y) of a shot, row 0 north.
func pixelAt(sh *Shot, x, y int) int { return y*sh.W + x }

func TestShootSeesFloorUnderRoof(t *testing.T) {
	floor := quadTris(0, 0, 128, 128, 0)
	roof := quadTris(40, 40, 80, 80, 100)
	tris := append(append([]Tri(nil), floor...), roof...)
	mat := []int32{0, 0, 1, 1}
	mats := []orthodraw.Material{plainMat(1, 0, 0), plainMat(0, 0, 1)}
	lv := synthLevel(t, tris, mat, mats, 54)
	sh := lv.Shoot(Box{0, 0, 1024, 1024}, .25, nil)
	c := pixelAt(sh, 128, 128)
	if sh.Z[c] != 0 || sh.ID[c] < 0 || mat[sh.ID[c]] != 0 {
		t.Fatalf("under the roof: z %v, triangle %d; want the floor at 0", sh.Z[c], sh.ID[c])
	}
	if sh.RGB[3*c] != 255 || sh.RGB[3*c+2] != 0 {
		t.Fatalf("under the roof: colour %v, want the floor's red", sh.RGB[3*c:3*c+3])
	}
}

func TestShootFillsFloorWithoutGeometry(t *testing.T) {
	// the left half has geometry, the right half is floor in the collision world only
	tris := quadTris(0, 0, 64, 128, 0)
	lv := synthLevel(t, tris, []int32{0, 0}, []orthodraw.Material{plainMat(1, 0, 0)}, 54)
	sh := lv.Shoot(Box{0, 0, 1024, 1024}, .25, nil)
	c := pixelAt(sh, 200, 128)
	if sh.ID[c] >= 0 {
		t.Fatalf("right half is seen as triangle %d, want no geometry", sh.ID[c])
	}
	if sh.RGB[3*c] < 240 || sh.RGB[3*c+1] > 20 || sh.RGB[3*c+2] > 20 {
		t.Fatalf("hole coloured %v, want the red of the ground beside it", sh.RGB[3*c:3*c+3])
	}
	if sh.Z[c] != 0 || sh.NZ[c] != 1 {
		t.Fatalf("hole height %v up %v, want the floor (0, up)", sh.Z[c], sh.NZ[c])
	}
}

func TestShootBlocksEqualWhole(t *testing.T) {
	tris := append(quadTris(0, 0, 128, 128, 0), quadTris(40, 40, 80, 80, 100)...)
	mat := []int32{0, 0, 1, 1}
	mats := []orthodraw.Material{plainMat(1, 0, 0), plainMat(0, 0, 1)}
	lv := synthLevel(t, tris, mat, mats, 54)
	whole := lv.Shoot(Box{0, 0, 1024, 1024}, .25, nil)
	left := lv.Shoot(Box{0, 0, 512, 1024}, .25, nil)
	right := lv.Shoot(Box{512, 0, 512, 1024}, .25, nil)
	for y := 0; y < whole.H; y++ {
		for x := 0; x < whole.W; x++ {
			part := left
			xx := x
			if x >= left.W {
				part, xx = right, x-left.W
			}
			w, p := pixelAt(whole, x, y), pixelAt(part, xx, y)
			if whole.ID[w] != part.ID[p] || whole.Z[w] != part.Z[p] || whole.NZ[w] != part.NZ[p] ||
				whole.Inside[w] != part.Inside[p] || whole.Near[w] != part.Near[p] ||
				math.Abs(float64(whole.Over[w]-part.Over[p])) > 1e-4 || whole.RGB[3*w] != part.RGB[3*p] {
				t.Fatalf("pixel %d,%d differs between the whole picture and its block", x, y)
			}
		}
	}
}
