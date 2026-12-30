package encounter

import (
	"reflect"
	"testing"
)

// boxPos is a standing enemy at the origin: its box is x,y in [-16, 16] and
// z in [36, 72] (top = eye 64 + 8, lowest sample at half the top).
func boxPos() Pos { return Pos{Side: "t", Eye: 64} }

// boxCorners are the 8 corners of the sample box (the retired HullCorners set).
func boxCorners(p Pos) [][3]float64 {
	lo, hi := hullBox(p)
	var out [][3]float64
	for _, z := range []float64{lo[2], hi[2]} {
		for _, x := range []float64{lo[0], hi[0]} {
			for _, y := range []float64{lo[1], hi[1]} {
				out = append(out, [3]float64{x, y, z})
			}
		}
	}
	return out
}

func sameSet(a, b [][3]float64) bool {
	if len(a) != len(b) {
		return false
	}
	seen := map[[3]float64]int{}
	for _, p := range a {
		seen[p]++
	}
	for _, p := range b {
		if seen[p] == 0 {
			return false
		}
		seen[p]--
	}
	return true
}

// TestHullBoxMatchesTargets: the 2×2×2 grid over the sample box is exactly the
// 8 box corners (the bounds of the retired hull-corners rule), bit for bit,
// standing and crouched.
func TestHullBoxMatchesTargets(t *testing.T) {
	for _, p := range []Pos{{X: 12.5, Y: -3, Z: 7, Eye: 64}, {X: 12.5, Y: -3, Z: 7, Duck: true, Eye: 46}} {
		lo, hi := hullBox(p)
		if lo[0] != p.X-hullHalfWidth || hi[1] != p.Y+hullHalfWidth {
			t.Fatalf("box x/y = %v..%v for %+v", lo, hi, p)
		}
		// Inside the box on every axis: every face is used, so the grid is the surface.
		eyeIn := [3]float64{p.X, p.Y, lo[2] + 1}
		got := VisibleFaceGrid{N: 2, Required: 1}.Points(eyeIn, p)
		want := boxCorners(p)
		if !sameSet(got, want) {
			t.Fatalf("2×2×2 box points = %v, want the 8 corners %v", got, want)
		}
	}
}

// TestFaceSelectionOctants: the visible faces follow the eye's side of each
// axis. N=2 gives 4 points per face, 6 for two faces, 7 for three.
func TestFaceSelectionOctants(t *testing.T) {
	g := VisibleFaceGrid{N: 2, Required: 1}
	p := boxPos()
	cases := []struct {
		name string
		eye  [3]float64
		want int
	}{
		{"one face (x below)", [3]float64{-100, 0, 50}, 4},
		{"one face (z above)", [3]float64{0, 0, 100}, 4},
		{"two faces (x below, z above)", [3]float64{-100, 0, 100}, 6},
		{"two faces (x above, y above)", [3]float64{100, 100, 50}, 6},
		{"three faces (x below, y above, z above)", [3]float64{-100, 100, 100}, 7},
		{"three faces (x above, y below, z below)", [3]float64{100, -100, 0}, 7},
	}
	for _, c := range cases {
		got := g.Points(c.eye, p)
		if len(got) != c.want {
			t.Errorf("%s: %d points, want %d", c.name, len(got), c.want)
		}
	}
}

// TestFaceSelectionOnTheBound: an eye exactly on a bound is not outside that
// axis, so the face on that side is not selected.
func TestFaceSelectionOnTheBound(t *testing.T) {
	g := VisibleFaceGrid{N: 2, Required: 1}
	p := boxPos()
	// x equals the box minimum (-16): only the y face (eye above 16) is visible.
	got := g.Points([3]float64{-16, 100, 50}, p)
	if len(got) != 4 {
		t.Fatalf("points = %d, want 4 (one face)", len(got))
	}
	for _, pt := range got {
		if pt[1] != 16 {
			t.Errorf("point %v is off the y max face", pt)
		}
	}
	// z equals the box top (72) and the eye is inside on x and y: nothing is
	// outside, so the whole surface is used (8 points for N=2).
	if n := len(g.Points([3]float64{0, 0, 72}, p)); n != 8 {
		t.Errorf("eye on the top bound, inside on x and y: %d points, want 8 (whole surface)", n)
	}
}

// TestInsideBoxUsesWholeSurface: an eye inside the box on every axis sees every
// face (the documented rule), so the point count is the surface's N³−(N−2)³.
func TestInsideBoxUsesWholeSurface(t *testing.T) {
	p := boxPos()
	inside := [3]float64{0, 0, 50}
	for n, want := range map[int]int{2: 8, 3: 26, 4: 56, 5: 98} {
		got := VisibleFaceGrid{N: n, Required: 1}.Points(inside, p)
		if len(got) != want {
			t.Errorf("N=%d inside: %d points, want %d", n, len(got), want)
		}
	}
}

// TestPointCountRanges: over a sweep of eye positions the counts stay in the
// documented ranges (N=2 → 4..7, N=3 → 9..19, N=4 → 16..37), and the exact
// formulas for 1, 2 and 3 faces hold: N², 2N²−N, 3N²−3N+1.
func TestPointCountRanges(t *testing.T) {
	p := boxPos()
	coords := []float64{-100, -16, 0, 16, 36, 50, 72, 100}
	ranges := map[int][2]int{2: {4, 7}, 3: {9, 19}, 4: {16, 37}}
	for n, r := range ranges {
		g := VisibleFaceGrid{N: n, Required: 1}
		lo, hi := 1<<30, 0
		for _, x := range coords {
			for _, y := range coords {
				for _, z := range coords {
					eye := [3]float64{x, y, z}
					if inBox(eye, p) {
						continue // inside on every axis: the whole surface, tested separately
					}
					got := len(g.Points(eye, p))
					if got < r[0] || got > r[1] {
						t.Fatalf("N=%d eye %v: %d points, want %d..%d", n, eye, got, r[0], r[1])
					}
					lo, hi = min(lo, got), max(hi, got)
				}
			}
		}
		if lo != r[0] || hi != r[1] {
			t.Errorf("N=%d: observed %d..%d, want the documented %d..%d", n, lo, hi, r[0], r[1])
		}
	}
	for n := 2; n <= 4; n++ {
		g := VisibleFaceGrid{N: n, Required: 1}
		one := n * n
		two := 2*n*n - n
		three := 3*n*n - 3*n + 1
		if got := len(g.Points([3]float64{-100, 0, 50}, p)); got != one {
			t.Errorf("N=%d one face: %d, want %d", n, got, one)
		}
		if got := len(g.Points([3]float64{-100, -100, 50}, p)); got != two {
			t.Errorf("N=%d two faces: %d, want %d", n, got, two)
		}
		if got := len(g.Points([3]float64{-100, 100, 100}, p)); got != three {
			t.Errorf("N=%d three faces: %d, want %d", n, got, three)
		}
	}
}

// TestDedupeSharedEdgesAndCorners: points on shared edges and the shared corner
// are counted once, so no view repeats a point, and every point lies on a
// selected face.
func TestDedupeSharedEdgesAndCorners(t *testing.T) {
	p := boxPos()
	lo, hi := hullBox(p)
	for n := 2; n <= 5; n++ {
		g := VisibleFaceGrid{N: n, Required: 1}
		eye := [3]float64{-100, 100, 100} // three faces
		pts := g.Points(eye, p)
		seen := map[[3]float64]bool{}
		for _, pt := range pts {
			if seen[pt] {
				t.Fatalf("N=%d: duplicate point %v", n, pt)
			}
			seen[pt] = true
			onFace := pt[0] == lo[0] || pt[1] == hi[1] || pt[2] == hi[2]
			if !onFace {
				t.Fatalf("N=%d: point %v is on no selected face", n, pt)
			}
		}
	}
}

// TestPointOrderIsDeterministic: the same view gives the same points in the same
// order every call, and the order is lexicographic in (x, y, z).
func TestPointOrderIsDeterministic(t *testing.T) {
	p := boxPos()
	g := VisibleFaceGrid{N: 3, Required: 1}
	eye := [3]float64{-100, 100, 100}
	a := g.Points(eye, p)
	b := g.Points(eye, p)
	if !reflect.DeepEqual(a, b) {
		t.Fatal("two calls gave different points")
	}
	for i := 1; i < len(a); i++ {
		if !lexLess(a[i-1], a[i]) {
			t.Fatalf("point %d %v is not after %v", i, a[i], a[i-1])
		}
	}
}

// inBox reports whether the eye is inside the box on every axis (bounds inclusive).
func inBox(eye [3]float64, p Pos) bool {
	lo, hi := hullBox(p)
	for a := 0; a < 3; a++ {
		if eye[a] < lo[a] || eye[a] > hi[a] {
			return false
		}
	}
	return true
}

func lexLess(a, b [3]float64) bool {
	for i := range a {
		if a[i] != b[i] {
			return a[i] < b[i]
		}
	}
	return false
}

// TestRequiredCappedPerView: Required counts clear points, capped at the view's
// point count. A view with 4 points and Required 5 needs all 4.
func TestRequiredCappedPerView(t *testing.T) {
	p := boxPos()
	eye := [3]float64{-100, 0, 50} // one face: 4 points at x = -16
	pts := VisibleFaceGrid{N: 2, Required: 1}.Points(eye, p)
	if len(pts) != 4 {
		t.Fatalf("view has %d points, want 4", len(pts))
	}
	blockOne := func(blocked [3]float64) Occluder {
		return func(_ int, _ [3]float64, b [3]float64) bool { return b == blocked }
	}
	blockNone := func(int, [3]float64, [3]float64) bool { return false }
	cases := []struct {
		name string
		g    VisibleFaceGrid
		occ  Occluder
		want bool
	}{
		{"required 1, one blocked", VisibleFaceGrid{N: 2, Required: 1}, blockOne(pts[0]), true},
		{"required 2, one blocked", VisibleFaceGrid{N: 2, Required: 2}, blockOne(pts[0]), true},
		{"required 5 (capped at 4), one blocked", VisibleFaceGrid{N: 2, Required: 5}, blockOne(pts[0]), false},
		{"required 5 (capped at 4), none blocked", VisibleFaceGrid{N: 2, Required: 5}, blockNone, true},
	}
	for _, c := range cases {
		if got := anyClear(eye, p, c.occ, 0, c.g); got != c.want {
			t.Errorf("%s: visible = %v, want %v", c.name, got, c.want)
		}
	}
}

// TestAnyClearStopsEarly: once the count is met, or cannot be met, the segment
// tests stop.
func TestAnyClearStopsEarly(t *testing.T) {
	p := boxPos()
	eye := [3]float64{-100, 0, 50}
	calls := 0
	allBlocked := func(int, [3]float64, [3]float64) bool { calls++; return true }
	if anyClear(eye, p, allBlocked, 0, VisibleFaceGrid{N: 2, Required: 1}) {
		t.Fatal("all blocked: visible")
	}
	if calls != 4 {
		t.Errorf("all blocked, required 1: %d tests, want 4", calls)
	}
	calls = 0
	if anyClear(eye, p, allBlocked, 0, VisibleFaceGrid{N: 2, Required: 4}) {
		t.Fatal("all blocked, required 4: visible")
	}
	if calls != 1 {
		t.Errorf("all blocked, required 4: %d tests, want 1 (cannot be met after the first)", calls)
	}
	calls = 0
	first := true
	clearFirst := func(int, [3]float64, [3]float64) bool { calls++; r := !first; first = false; return r }
	if !anyClear(eye, p, clearFirst, 0, VisibleFaceGrid{N: 2, Required: 1}) {
		t.Fatal("first clear: not visible")
	}
	if calls != 1 {
		t.Errorf("first point clear, required 1: %d tests, want 1", calls)
	}
}

// TestNewVisibleFaceGridValidates: N in 2..5 and Required of at least 1.
func TestNewVisibleFaceGridValidates(t *testing.T) {
	for _, n := range []int{1, 6, 0, -2} {
		if _, err := NewVisibleFaceGrid(n, 1); err == nil {
			t.Errorf("n = %d: no error", n)
		}
	}
	if _, err := NewVisibleFaceGrid(2, 0); err == nil {
		t.Error("required 0: no error")
	}
	if _, err := NewVisibleFaceGrid(5, 25); err != nil {
		t.Errorf("n 5, required 25 (capped per view, not bounded here): %v", err)
	}
}

// TestParseRuleRoundTrip: the canonical text parses back to the same rule, and
// anything that does not re-encode to the same text is refused.
func TestParseRuleRoundTrip(t *testing.T) {
	text := RuleCanonical(VisibleFaceGrid{N: 3, Required: 2}, Timeline{})
	m, tl, err := ParseRule(text)
	if err != nil {
		t.Fatalf("ParseRule(%q): %v", text, err)
	}
	if m != (VisibleFaceGrid{N: 3, Required: 2}) || tl != (Timeline{}) {
		t.Fatalf("ParseRule = %+v %+v", m, tl)
	}
	bad := []string{
		"method=unknown;timeline min=0 gap=0 max=0",
		"method=visible-face-grid;params=n=1,required=1;timeline min=0 gap=0 max=0",
		"method=visible-face-grid;params=n=2,required=0;timeline min=0 gap=0 max=0",
		"method=visible-face-grid;params=n=02,required=1;timeline min=0 gap=0 max=0",
		"method=visible-face-grid;params=required=1,n=2;timeline min=0 gap=0 max=0",
		"method=visible-face-grid;params=n=2,required=1;timeline min=-1 gap=0 max=0",
		"method=visible-face-grid;params=n=2,required=1",
		"timeline min=0 gap=0 max=0",
	}
	for _, s := range bad {
		if _, _, err := ParseRule(s); err == nil {
			t.Errorf("ParseRule(%q): no error", s)
		}
	}
}
