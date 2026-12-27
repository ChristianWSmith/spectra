package radartiles

import (
	"math"
	"testing"
)

// Synthetic scenes built from triangles: no game files. Units are world units; the frame is a
// 0.1 scale picture (102.4 units square), so the fine grid is 52 cells square over [0, 104).

// orientUp turns t so that its normal points up (z >= 0 side).
func orientUp(t Tri) Tri {
	if cross(sub(t[1], t[0]), sub(t[2], t[0]))[2] < 0 {
		t[1], t[2] = t[2], t[1]
	}
	return t
}

// slab is a flat, up-facing rectangle at height z.
func slab(x0, y0, x1, y1, z float64) []Tri {
	return []Tri{
		orientUp(Tri{{x0, y0, z}, {x1, y0, z}, {x1, y1, z}}),
		orientUp(Tri{{x0, y0, z}, {x1, y1, z}, {x0, y1, z}}),
	}
}

// box is a closed solid with outward faces.
func box(x0, y0, z0, x1, y1, z1 float64) []Tri {
	c := [3]float64{(x0 + x1) / 2, (y0 + y1) / 2, (z0 + z1) / 2}
	v := func(x, y, z float64) [3]float64 { return [3]float64{x, y, z} }
	quads := [][4][3]float64{
		{v(x0, y0, z0), v(x1, y0, z0), v(x1, y1, z0), v(x0, y1, z0)},
		{v(x0, y0, z1), v(x1, y0, z1), v(x1, y1, z1), v(x0, y1, z1)},
		{v(x0, y0, z0), v(x1, y0, z0), v(x1, y0, z1), v(x0, y0, z1)},
		{v(x0, y1, z0), v(x1, y1, z0), v(x1, y1, z1), v(x0, y1, z1)},
		{v(x0, y0, z0), v(x0, y1, z0), v(x0, y1, z1), v(x0, y0, z1)},
		{v(x1, y0, z0), v(x1, y1, z0), v(x1, y1, z1), v(x1, y0, z1)},
	}
	var out []Tri
	for _, q := range quads {
		for _, t := range []Tri{{q[0], q[1], q[2]}, {q[0], q[2], q[3]}} {
			// faces point away from the box centre
			mid := [3]float64{(t[0][0] + t[1][0] + t[2][0]) / 3, (t[0][1] + t[1][1] + t[2][1]) / 3, (t[0][2] + t[1][2] + t[2][2]) / 3}
			if dot(cross(sub(t[1], t[0]), sub(t[2], t[0])), sub(mid, c)) < 0 {
				t[1], t[2] = t[2], t[1]
			}
			out = append(out, t)
		}
	}
	return out
}

// wall is a vertical rectangle at x = x, from y0 to y1 and z0 to z1.
func wall(x, y0, y1, z0, z1 float64) []Tri {
	return []Tri{
		{{x, y0, z0}, {x, y1, z0}, {x, y1, z1}},
		{{x, y0, z0}, {x, y1, z1}, {x, y0, z1}},
	}
}

// tileAt reports whether a flooded tile centre lies within 1 unit of (x, y) with height z (tol).
func tileAt(out [][3]float64, x, y, z, tol float64) bool {
	for _, p := range out {
		if math.Abs(p[0]-x) < 1 && math.Abs(p[1]-y) < 1 && math.Abs(p[2]-z) <= tol {
			return true
		}
	}
	return false
}

// coarse runs the tile flood over a 128 unit area (8 x 8 tiles) from one spawn.
func coarse(t *testing.T, tris []Tri, spawn [3]float64) ([][3]float64, int) {
	t.Helper()
	return tiles(tris, [][3]float64{spawn}, 0, 0, 8, 8, Tile)
}

func TestCoarseWalkStep(t *testing.T) {
	// A plateau 18 units up is walked onto.
	tris := append(slab(0, 0, 128, 128, 0), box(64, 0, 0, 128, 128, 18)...)
	out, n := coarse(t, tris, [3]float64{24, 56, 0})
	if n == 0 || !tileAt(out, 88, 56, 18, 1) {
		t.Fatalf("18 unit step: plateau tile not reached (seeded %d, %d tiles)", n, len(out))
	}
}

func TestCoarseCrouchJump(t *testing.T) {
	// Up to 64 units is a crouch jump, and a 65 unit ledge is out of reach.
	jump := append(slab(0, 0, 128, 128, 0), box(64, 0, 0, 128, 128, 64)...)
	if out, _ := coarse(t, jump, [3]float64{24, 56, 0}); !tileAt(out, 88, 56, 64, 1) {
		t.Errorf("64 unit crouch jump: plateau tile not reached")
	}
	high := append(slab(0, 0, 128, 128, 0), box(64, 0, 0, 128, 128, 65)...)
	if out, _ := coarse(t, high, [3]float64{24, 56, 0}); tileAt(out, 88, 56, 65, 1) {
		t.Errorf("65 unit ledge reached")
	}
}

func TestCoarseSlopeLimit(t *testing.T) {
	// A ramp at 44 degrees has a normal of cos 44 = 0.719, above the 45.573 degree limit: walked.
	// At 47 degrees the normal is 0.682: it is no ground at all.
	ramp := func(deg float64) []Tri {
		k := math.Tan(deg * math.Pi / 180)
		top := func(x float64) float64 { return (x - 32) * k }
		return []Tri{
			orientUp(Tri{{32, 0, 0}, {96, 0, top(96)}, {96, 128, top(96)}}),
			orientUp(Tri{{32, 0, 0}, {96, 128, top(96)}, {32, 128, 0}}),
		}
	}
	tris := append(slab(0, 0, 32, 128, 0), ramp(44)...)
	out, _ := coarse(t, tris, [3]float64{24, 56, 0})
	if want := (88.0 - 32) * math.Tan(44*math.Pi/180); !tileAt(out, 88, 56, want, 1.5) {
		t.Errorf("44 degree ramp not walked to height %.1f", want)
	}
	tris = append(slab(0, 0, 32, 128, 0), ramp(47)...)
	out, _ = coarse(t, tris, [3]float64{24, 56, 0})
	for _, p := range out {
		if p[0] > 40 && p[2] > 1 {
			t.Fatalf("47 degree ramp walked: tile %v", p)
		}
	}
}

func TestCoarseFall(t *testing.T) {
	// A ledge down 40 units is walked off; 70 units is not a fall anyone takes.
	fall := func(h float64) []Tri {
		return append(slab(0, 0, 64, 128, h), slab(64, 0, 128, 128, 0)...)
	}
	if out, _ := coarse(t, fall(40), [3]float64{24, 56, 40}); !tileAt(out, 88, 56, 0, 1) {
		t.Errorf("40 unit fall: lower ground not reached")
	}
	if out, _ := coarse(t, fall(70), [3]float64{24, 56, 70}); tileAt(out, 88, 56, 0, 1) {
		t.Errorf("70 unit fall: lower ground reached")
	}
}

func TestCoarseRoofTooLow(t *testing.T) {
	// Ground under a roof 30 units up has no head room: a spawn there finds no surface to stand on.
	tris := append(slab(0, 0, 128, 128, 0), box(0, 0, 30, 128, 128, 40)...)
	if _, n := coarse(t, tris, [3]float64{24, 56, 0}); n != 0 {
		t.Errorf("spawn under a low roof seeded %d", n)
	}
}

func TestCoarseLadderLinks(t *testing.T) {
	// The upper platform is behind a wall too tall to climb: only a ladder landing on its ground leads
	// there. The landing on the lower floor is flooded, so the one on the platform becomes a seed.
	in := &Input{Scale: .1, PosX: 0, PosY: 102.4, Z0: -1e9, Z1: 1e9}
	in.Clips = append(append(slab(0, 0, 100, 100, 0), box(40, 0, 0, 44, 100, 200)...), slab(44, 0, 100, 100, 100)...)
	in.Spawns = [][3]float64{{24, 40, 0}}
	in.Landings = [][][3]float64{{{24, 40, 0}, {72, 40, 100}}}
	f, foot, err := ladderFlood(in)
	if err != nil {
		t.Fatal(err)
	}
	if tileAt(foot, 72, 40, 100, 1) {
		t.Fatalf("platform reached without the ladder")
	}
	if !tileAt(f, 72, 40, 100, 1) {
		t.Fatalf("ladder landing did not lead to the platform")
	}
}

// climbScene is a row of cells, one surface each, for the camera.
type climbScene struct {
	nx    int
	Z, C  []float32
	ok    []uint8
	walls []Tri
}

func newScene(nx int) *climbScene {
	s := &climbScene{nx: nx, Z: make([]float32, nx), C: make([]float32, nx), ok: make([]uint8, nx)}
	for i := range s.C {
		s.C[i] = 1e6
	}
	return s
}

// run climbs from cell 0 (the start) and returns the cells the camera got to.
func (s *climbScene) run(t *testing.T) []bool {
	t.Helper()
	s.ok[0] = 2
	// one surface per cell of the first row: cell c owns surface c; the other rows are empty
	n := s.nx
	off := make([]int32, n*n+1)
	for c := range off {
		off[c] = int32(min(c, n))
	}
	flg := make([]uint8, n)
	for i := range flg {
		flg[i] = flUp
	}
	cols := &Columns{N: n, Off: off, Z: s.Z, C: s.C, Flg: flg}
	climbFlood(s.walls, 0, 0, Cell, n, cols, s.ok, Boost, int(Player/Cell), Air)
	got := make([]bool, s.nx)
	for i, v := range s.ok {
		got[i] = v == 3
	}
	return got
}

func TestClimbReach(t *testing.T) {
	// A surface 136 units up is climbed to; 137 is not.
	for _, c := range []struct {
		h    float32
		want bool
	}{{136, true}, {137, false}} {
		s := newScene(2)
		s.Z[1], s.ok[1] = c.h, 1
		if got := s.run(t)[1]; got != c.want {
			t.Errorf("climb %v units: got %v want %v", c.h, got, c.want)
		}
	}
}

func TestClimbRecursion(t *testing.T) {
	// Two crates, 100 units apart: the camera is 200 units up only by way of the first one.
	s := newScene(3)
	s.Z[1], s.ok[1] = 100, 1
	s.Z[2], s.ok[2] = 200, 1
	if got := s.run(t); !got[1] || !got[2] {
		t.Errorf("two crates: got %v, want both reached", got)
	}
}

func TestClimbWallBlocks(t *testing.T) {
	// An upright wall across the way (cell 1 is x in [2, 4)) stops the camera; without it the far cell is reached.
	s := newScene(3)
	s.ok[2], s.Z[2] = 1, 0
	s.walls = wall(3, -1, 5, -10, 200)
	if got := s.run(t)[2]; got {
		t.Errorf("wall: camera passed the wall")
	}
	s = newScene(3)
	s.ok[2], s.Z[2] = 1, 0
	if got := s.run(t)[2]; !got {
		t.Errorf("no wall: camera did not reach the far cell")
	}
}

func TestClimbGap(t *testing.T) {
	// The camera crosses one player width (16 cells of 2 units) in one go, not more.
	for _, c := range []struct {
		far  int
		want bool
	}{{16, true}, {17, false}} {
		s := newScene(c.far + 1)
		s.ok[c.far], s.Z[c.far] = 1, 0
		if got := s.run(t)[c.far]; got != c.want {
			t.Errorf("gap to cell %d: got %v want %v", c.far, got, c.want)
		}
	}
}

func TestClimbOpening(t *testing.T) {
	// Under a lid the opening must be 36 units high for the camera to pass.
	for _, c := range []struct {
		lid  float32
		want bool
	}{{36, true}, {35, false}} {
		s := newScene(2)
		s.ok[1], s.Z[1], s.C[1] = 1, 0, c.lid
		if got := s.run(t)[1]; got != c.want {
			t.Errorf("opening %v units: got %v want %v", c.lid, got, c.want)
		}
	}
}

func TestWalkOpenFloor(t *testing.T) {
	// A plain floor: every cell well inside it is floor at its height, and nothing above it.
	in := &Input{Scale: .1, PosX: 0, PosY: 102.4, Z0: -1e9, Z1: 1e9}
	in.Solids = slab(0, 0, 104, 104, 0)
	in.Clips = in.Solids
	in.Spawns = [][3]float64{{50, 50, 0}}
	w, err := BuildWalk(in)
	if err != nil {
		t.Fatal(err)
	}
	for j := 10; j < w.N-10; j++ {
		for i := 10; i < w.N-10; i++ {
			c := j*w.N + i
			if !w.Floor[c] || w.Z[c] != 0 {
				t.Fatalf("cell (%d,%d): floor %v z %v", i, j, w.Floor[c], w.Z[c])
			}
		}
	}
}

func TestStdSortSorts(t *testing.T) {
	// The libstdc++ port must sort every length, through the introsort, the heap and the insertion steps.
	seed := uint32(7)
	for _, n := range []int{0, 1, 2, 5, 16, 17, 33, 200, 1000} {
		a := make([]float64, n)
		for i := range a {
			seed = seed*1664525 + 1013904223
			a[i] = float64(seed % 50) // many equal keys
		}
		stdSort(a, func(x, y float64) bool { return x < y })
		for i := 1; i < n; i++ {
			if a[i-1] > a[i] {
				t.Fatalf("n=%d: not sorted at %d", n, i)
			}
		}
	}
}
