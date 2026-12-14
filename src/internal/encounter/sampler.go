package encounter

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/ChristianWSmith/spectra/internal/thresholds"
)

// Bounds of the visible-face grid's density: N points per box edge. The
// values are the threshold registry's (VIS_GRID_N_MIN / VIS_GRID_N_MAX), the
// one place they are written — the Analysis Primitives inputs read the same
// entries through thresholds.generated.js.
const (
	MinGridN = thresholds.VisGridNMin
	MaxGridN = thresholds.VisGridNMax
)

// VisibleFaceGrid is method "visible-face-grid": the enemy's sample points are
// an N×N grid on each face of its hull box that faces the shooter's eye.
//
// The box is hullBox: hullHalfWidth on each
// horizontal side, and vertically the lowest and highest sample heights of the
// target's stance. Per axis, the eye below the box's minimum selects the min
// face, above its maximum the max face, and between them neither, so a view
// sees one to three faces. Each selected face carries an N×N grid whose outer
// points lie on the face edges; a point shared by two selected faces (an edge or
// a corner) is counted once. Interior points and hidden faces are never tested.
//
// When the eye is inside the box on every axis no face is selected, and every
// face of the box is used (the whole surface, so the rule never returns an empty
// set for an eye inside the enemy). N=2 gives 4 to 7 points per view.
//
// Required is the number of points that must be clear, capped per view at the
// number of points the view produced (so a view with 4 points and Required 5
// needs all 4).
type VisibleFaceGrid struct {
	N        int
	Required int
}

// NewVisibleFaceGrid validates the parameters: N in MinGridN..MaxGridN and
// Required of at least 1.
func NewVisibleFaceGrid(n, required int) (VisibleFaceGrid, error) {
	if n < MinGridN || n > MaxGridN {
		return VisibleFaceGrid{}, fmt.Errorf("encounter: visible-face-grid n = %d, want %d..%d", n, MinGridN, MaxGridN)
	}
	if required < 1 {
		return VisibleFaceGrid{}, fmt.Errorf("encounter: visible-face-grid required = %d, want at least 1", required)
	}
	return VisibleFaceGrid{N: n, Required: required}, nil
}

// DefaultSampler is the default visibility method: the visible-face grid at
// the registry's default density (VIS_GRID_N) with its required points
// (VIS_REQUIRED).
func DefaultSampler() Sampler {
	return VisibleFaceGrid{N: thresholds.VisGridN, Required: thresholds.VisRequired}
}

// ID implements Sampler.
func (VisibleFaceGrid) ID() string { return "visible-face-grid" }

// Params implements Sampler.
func (g VisibleFaceGrid) Params() string {
	return fmt.Sprintf("n=%d,required=%d", g.N, g.Required)
}

// Need implements Sampler.
func (g VisibleFaceGrid) Need() int { return g.Required }

// Points implements Sampler: the visible faces' grid points for the eye at from,
// in lexicographic order of their (x, y, z) grid indices.
func (g VisibleFaceGrid) Points(from [3]float64, enemy Pos) [][3]float64 {
	lo, hi := hullBox(enemy)
	n := g.N
	// faces[axis] holds 0 (min face), 1 (max face) or -1 (not selected) per axis.
	// The eye below the minimum selects the min face, above the maximum the max.
	var sel [3][2]bool
	outside := false
	for a := 0; a < 3; a++ {
		if from[a] < lo[a] {
			sel[a][0] = true
			outside = true
		} else if from[a] > hi[a] {
			sel[a][1] = true
			outside = true
		}
	}
	if !outside {
		// Eye inside the box on every axis: every face is used.
		for a := 0; a < 3; a++ {
			sel[a][0], sel[a][1] = true, true
		}
	}
	coord := func(a, idx int) float64 {
		switch idx {
		case 0:
			return lo[a]
		case n - 1:
			return hi[a]
		}
		return lo[a] + (hi[a]-lo[a])*float64(idx)/float64(n-1)
	}
	out := make([][3]float64, 0, 4*n)
	var idx [3]int
	for idx[0] = 0; idx[0] < n; idx[0]++ {
		for idx[1] = 0; idx[1] < n; idx[1]++ {
			for idx[2] = 0; idx[2] < n; idx[2]++ {
				if !onSelectedFace(idx, n, sel) {
					continue
				}
				out = append(out, [3]float64{coord(0, idx[0]), coord(1, idx[1]), coord(2, idx[2])})
			}
		}
	}
	return out
}

// onSelectedFace reports whether the grid index lies on a selected face: on the
// min face of an axis (index 0) or the max face (index n-1) that is selected.
func onSelectedFace(idx [3]int, n int, sel [3][2]bool) bool {
	for a := 0; a < 3; a++ {
		if idx[a] == 0 && sel[a][0] {
			return true
		}
		if idx[a] == n-1 && sel[a][1] {
			return true
		}
	}
	return false
}

// hullBox is the enemy's sample box: hullHalfWidth around the origin on the
// horizontal axes, and from half the top of the stance's box to the top (the
// same bounds Targets uses, so the 2×2×2 grid of this box is Targets' 8 points).
func hullBox(p Pos) (lo, hi [3]float64) {
	top := eyeZ(p) + hullTopOffset
	lo = [3]float64{p.X - hullHalfWidth, p.Y - hullHalfWidth, p.Z + top*0.5}
	hi = [3]float64{p.X + hullHalfWidth, p.Y + hullHalfWidth, p.Z + top}
	return lo, hi
}

// ParseRule parses a rule's canonical text (RuleCanonical's form) into the
// sampling method and the timeline rules, and validates them: the text must
// name a known method with valid parameters, and re-encode to exactly the same
// text (so a stored fingerprint always describes the rule it was built with).
func ParseRule(text string) (Sampler, Timeline, error) {
	parts := strings.Split(text, ";")
	if len(parts) < 2 || !strings.HasPrefix(parts[0], "method=") {
		return nil, Timeline{}, fmt.Errorf("encounter: rule %q has no method", text)
	}
	id := strings.TrimPrefix(parts[0], "method=")
	var params string
	rest := parts[1:]
	if len(rest) > 0 && strings.HasPrefix(rest[0], "params=") {
		params = strings.TrimPrefix(rest[0], "params=")
		rest = rest[1:]
	}
	var m Sampler
	switch id {
	case "visible-face-grid":
		g, err := parseGrid(params)
		if err != nil {
			return nil, Timeline{}, err
		}
		m = g
	default:
		return nil, Timeline{}, fmt.Errorf("encounter: unknown visibility method %q", id)
	}
	var tl Timeline
	if len(rest) != 1 {
		return nil, Timeline{}, fmt.Errorf("encounter: rule %q has no timeline rules", text)
	}
	if _, err := fmt.Sscanf(rest[0], "timeline min=%d gap=%d max=%d", &tl.MinTicks, &tl.GapTicks, &tl.MaxDistance); err != nil {
		return nil, Timeline{}, fmt.Errorf("encounter: rule timeline %q: %w", rest[0], err)
	}
	if tl.MinTicks < 0 || tl.GapTicks < 0 || tl.MaxDistance < 0 {
		return nil, Timeline{}, fmt.Errorf("encounter: rule timeline %q has a negative value", rest[0])
	}
	if got := RuleCanonical(m, tl); got != text {
		return nil, Timeline{}, fmt.Errorf("encounter: rule %q is not canonical (want %q)", text, got)
	}
	return m, tl, nil
}

// parseGrid parses "n=<int>,required=<int>" and validates it.
func parseGrid(params string) (VisibleFaceGrid, error) {
	fields := strings.Split(params, ",")
	if len(fields) != 2 || !strings.HasPrefix(fields[0], "n=") || !strings.HasPrefix(fields[1], "required=") {
		return VisibleFaceGrid{}, fmt.Errorf("encounter: visible-face-grid params %q, want n=<int>,required=<int>", params)
	}
	n, err := strconv.Atoi(strings.TrimPrefix(fields[0], "n="))
	if err != nil {
		return VisibleFaceGrid{}, fmt.Errorf("encounter: visible-face-grid n: %w", err)
	}
	req, err := strconv.Atoi(strings.TrimPrefix(fields[1], "required="))
	if err != nil {
		return VisibleFaceGrid{}, fmt.Errorf("encounter: visible-face-grid required: %w", err)
	}
	return NewVisibleFaceGrid(n, req)
}
