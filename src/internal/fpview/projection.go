// Package fpview renders a one-time, non-interactive first-person still of a
// grenade throw: a full 3D world (the map's static render geometry, textured
// from the local CS2 install when it is present) seen from the thrower's eye,
// software-rasterized into a PNG. It is a still, not a replay.
//
// Camera conventions (verified against the stored throws in the spike, see
// the utility-library research evidence/pitch-convention.md):
//   - The stored position is the feet origin; the eye sits EyeHeightStanding
//     above it, or EyeHeightCrouched when the thrower is crouched.
//   - Yaw is degrees with forward = (cos yaw, sin yaw): yaw 0 faces +X and
//     left is +Y.
//   - Stored pitch is positive when the view looks DOWN: the view elevation is
//     -pitch.
//   - The lens is VFOVDegrees vertical at the 16:9 frame; roll is 0.
package fpview

import "math"

const (
	// Width and Height are the still's fixed frame size in pixels.
	Width  = 1280
	Height = 720

	// EyeHeightStanding and EyeHeightCrouched are the CS2 view heights above
	// the feet origin (VEC_VIEW standing and crouched).
	EyeHeightStanding = 64.0
	EyeHeightCrouched = 46.0

	// VFOVDegrees is the vertical field of view (90 horizontal at 4:3 is
	// 73.74 vertical, Hor+).
	VFOVDegrees = 73.74

	nearPlane = 0.1
)

// Camera is the thrower's view at the moment of the throw, as stored on the
// grenade_throw row: pos is the feet origin (detail_json.pos), yaw and pitch
// are detail_json.ang[1] and ang[0] in the stored convention above.
type Camera struct {
	Feet     [3]float64
	Yaw      float64 // degrees, forward = (cos, sin)
	Pitch    float64 // degrees, positive looks down
	Crouched bool
}

// EyeHeight is the view height above the feet origin for the posture.
func EyeHeight(crouched bool) float64 {
	if crouched {
		return EyeHeightCrouched
	}
	return EyeHeightStanding
}

// Basis is the camera's position and orthonormal frame for one frame size.
type Basis struct {
	Eye, Right, Up, Fwd [3]float64
	Focal               float64 // pixels per unit at depth 1
	W, H                int
}

// NewBasis builds the camera frame for cam at a w x h frame.
func NewBasis(cam Camera, w, h int) Basis {
	yaw := cam.Yaw * math.Pi / 180
	elev := -cam.Pitch * math.Pi / 180 // stored pitch positive = down
	fwd := [3]float64{math.Cos(yaw) * math.Cos(elev), math.Sin(yaw) * math.Cos(elev), math.Sin(elev)}
	right := normalize(cross(fwd, [3]float64{0, 0, 1}))
	if right == ([3]float64{}) {
		// Looking straight up or down: keep the frame at the yaw's bearing.
		right = [3]float64{math.Sin(yaw), -math.Cos(yaw), 0}
	}
	up := normalize(cross(right, fwd))
	return Basis{
		Eye:   [3]float64{cam.Feet[0], cam.Feet[1], cam.Feet[2] + EyeHeight(cam.Crouched)},
		Right: right,
		Up:    up,
		Fwd:   fwd,
		Focal: float64(h) / 2 / math.Tan(VFOVDegrees*math.Pi/360),
		W:     w,
		H:     h,
	}
}

// ToCamera expresses a world point in the camera frame: x right, y up, z
// forward (depth).
func (b Basis) ToCamera(p [3]float64) [3]float64 {
	d := [3]float64{p[0] - b.Eye[0], p[1] - b.Eye[1], p[2] - b.Eye[2]}
	return [3]float64{dot(d, b.Right), dot(d, b.Up), dot(d, b.Fwd)}
}

// Project maps a camera-space point (depth > 0) to frame pixels; the frame
// centre is (W/2, H/2) and y grows downward.
func (b Basis) Project(c [3]float64) (x, y float64) {
	s := b.Focal / c[2]
	return float64(b.W)/2 + c[0]*s, float64(b.H)/2 - c[1]*s
}

func dot(a, b [3]float64) float64 { return a[0]*b[0] + a[1]*b[1] + a[2]*b[2] }

func cross(a, b [3]float64) [3]float64 {
	return [3]float64{a[1]*b[2] - a[2]*b[1], a[2]*b[0] - a[0]*b[2], a[0]*b[1] - a[1]*b[0]}
}

func normalize(a [3]float64) [3]float64 {
	l := math.Sqrt(dot(a, a))
	if l == 0 {
		return [3]float64{}
	}
	return [3]float64{a[0] / l, a[1] / l, a[2] / l}
}
