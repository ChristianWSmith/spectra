package fpview

import (
	"math"
	"testing"
)

const eps = 1e-9

func near(a, b, tol float64) bool { return math.Abs(a-b) <= tol }

// TestProjectionEyeHeight pins the view heights above the feet origin.
func TestProjectionEyeHeight(t *testing.T) {
	if got := EyeHeight(false); got != 64 {
		t.Fatalf("standing eye height = %v, want 64", got)
	}
	if got := EyeHeight(true); got != 46 {
		t.Fatalf("crouched eye height = %v, want 46", got)
	}
	b := NewBasis(Camera{Feet: [3]float64{10, 20, 30}}, Width, Height)
	if b.Eye != [3]float64{10, 20, 94} {
		t.Fatalf("standing eye = %v, want feet + 64 on z", b.Eye)
	}
	b = NewBasis(Camera{Feet: [3]float64{10, 20, 30}, Crouched: true}, Width, Height)
	if b.Eye != [3]float64{10, 20, 76} {
		t.Fatalf("crouched eye = %v, want feet + 46 on z", b.Eye)
	}
}

// TestProjectionYawConvention pins forward = (cos yaw, sin yaw), with screen
// right at yaw 0 being -Y (left is +Y).
func TestProjectionYawConvention(t *testing.T) {
	cases := []struct {
		yaw  float64
		fwd  [3]float64
		name string
	}{
		{0, [3]float64{1, 0, 0}, "yaw 0 faces +X"},
		{90, [3]float64{0, 1, 0}, "yaw 90 faces +Y"},
		{180, [3]float64{-1, 0, 0}, "yaw 180 faces -X"},
	}
	for _, c := range cases {
		b := NewBasis(Camera{Yaw: c.yaw}, Width, Height)
		for k := 0; k < 3; k++ {
			if !near(b.Fwd[k], c.fwd[k], eps) {
				t.Fatalf("%s: fwd = %v, want %v", c.name, b.Fwd, c.fwd)
			}
		}
	}
	b := NewBasis(Camera{Yaw: 0}, Width, Height)
	if !near(b.Right[0], 0, eps) || !near(b.Right[1], -1, eps) || !near(b.Right[2], 0, eps) {
		t.Fatalf("yaw 0 right = %v, want (0,-1,0)", b.Right)
	}
	if !near(b.Up[2], 1, eps) {
		t.Fatalf("level camera up = %v, want +Z", b.Up)
	}
}

// TestProjectionPitchPositiveIsDown pins the stored pitch sign: positive pitch
// looks down (forward z = -sin(pitch)), negative looks up.
func TestProjectionPitchPositiveIsDown(t *testing.T) {
	down := NewBasis(Camera{Pitch: 30}, Width, Height)
	if !near(down.Fwd[2], -0.5, 1e-9) {
		t.Fatalf("pitch +30 fwd.z = %v, want -0.5 (looking down)", down.Fwd[2])
	}
	up := NewBasis(Camera{Pitch: -30}, Width, Height)
	if !near(up.Fwd[2], 0.5, 1e-9) {
		t.Fatalf("pitch -30 fwd.z = %v, want +0.5 (looking up)", up.Fwd[2])
	}
	// A point on the horizon ahead appears above centre when the view looks
	// down, and below centre when it looks up.
	ahead := [3]float64{100, 0, 64}
	for _, c := range []struct {
		pitch float64
		above bool
	}{{30, true}, {-30, false}} {
		b := NewBasis(Camera{Pitch: c.pitch}, Width, Height)
		_, y := b.Project(b.ToCamera(ahead))
		if c.above && !(y < Height/2) {
			t.Fatalf("pitch %v: horizon point at y=%v, want above centre", c.pitch, y)
		}
		if !c.above && !(y > Height/2) {
			t.Fatalf("pitch %v: horizon point at y=%v, want below centre", c.pitch, y)
		}
	}
}

// TestProjectionVerticalFOV pins the 73.74 degree vertical lens: a point at
// exactly half the vertical FOV above the axis projects onto the top edge, and
// one the same angle below projects onto the bottom edge.
func TestProjectionVerticalFOV(t *testing.T) {
	b := NewBasis(Camera{}, Width, Height)
	half := math.Tan(VFOVDegrees * math.Pi / 360)
	const d = 500.0
	top := [3]float64{b.Eye[0] + d, b.Eye[1], b.Eye[2] + d*half}
	bottom := [3]float64{b.Eye[0] + d, b.Eye[1], b.Eye[2] - d*half}
	_, yTop := b.Project(b.ToCamera(top))
	_, yBot := b.Project(b.ToCamera(bottom))
	if !near(yTop, 0, 1e-6) {
		t.Fatalf("top edge y = %v, want 0", yTop)
	}
	if !near(yBot, Height, 1e-6) {
		t.Fatalf("bottom edge y = %v, want %v", yBot, Height)
	}
}

// TestProjectionScreenRight pins that a point to the view's right (-Y at yaw
// 0) lands right of centre, and a point to the left lands left of centre.
func TestProjectionScreenRight(t *testing.T) {
	b := NewBasis(Camera{Yaw: 0}, Width, Height)
	x, _ := b.Project(b.ToCamera([3]float64{100, -10, 64}))
	if !(x > Width/2) {
		t.Fatalf("point at -Y: x=%v, want right of centre (> %v)", x, Width/2)
	}
	x, _ = b.Project(b.ToCamera([3]float64{100, 10, 64}))
	if !(x < Width/2) {
		t.Fatalf("point at +Y: x=%v, want left of centre (< %v)", x, Width/2)
	}
}

// TestProjectionCentreIsCrosshair pins that the view axis projects to the
// frame centre, for a non-trivial yaw and pitch.
func TestProjectionCentreIsCrosshair(t *testing.T) {
	cam := Camera{Feet: [3]float64{-300, 120, 0}, Yaw: -73.2, Pitch: -33.1, Crouched: true}
	b := NewBasis(cam, Width, Height)
	axis := [3]float64{b.Eye[0] + 700*b.Fwd[0], b.Eye[1] + 700*b.Fwd[1], b.Eye[2] + 700*b.Fwd[2]}
	x, y := b.Project(b.ToCamera(axis))
	if !near(x, Width/2, 1e-6) || !near(y, Height/2, 1e-6) {
		t.Fatalf("axis point projects to (%v,%v), want the centre (%v,%v)", x, y, Width/2, Height/2)
	}
}
