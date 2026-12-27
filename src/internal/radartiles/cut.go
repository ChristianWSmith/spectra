package radartiles

import (
	"errors"
	"math"

	"github.com/ChristianWSmith/spectra/internal/raster"
)

// Port of radar/cut.py heights(): the cut height the map is opened to, the floor height, the
// distance to the floor and the "tall" weight of walls, per cell (row 0 south). The drawing itself
// (shoot) is not ported; this is the part that the picture is cut and closed with.

// Heights are the per-cell outputs of heights().
type Heights struct {
	Cut  []float32 // the height the map is cut at: floor + HEAD over the floor, the top the camera reaches, or base + BOOST
	Base []float32 // the floor height, median of 5 (cv2.medianBlur, replicate edge)
	Dist []float32 // distance to the floor in units
	Tall []float32 // weight of solid walls, blurred (sigma 1), 0 to 1
}

// errUpscaleMask is returned for a free mask smaller than the grid: the area resize only shrinks.
var errUpscaleMask = errors.New("radartiles: free mask smaller than the grid")

// BuildHeights is cut.heights(place, free). free (optional) marks the picture where nothing was
// cut (objects.uncut): where it is set (rows as the picture, north first) there is no wall. The
// mask is resized to the grid with area averaging and set where the average is 64 or more.
func BuildHeights(in *Input, w *Walk, free *Mask) (*Heights, error) {
	cl := BuildClimb(in, w, Around)
	n := w.N
	nn := n * n
	F := cl.Floor
	dist, idx := raster.EDT(raster.Grid[bool]{W: n, H: n, Pix: F}, raster.Grid[float32]{}, raster.Grid[int32]{})
	// where(F, z, 0) gathered at the nearest floor cell, then a 5 x 5 median.
	base0 := make([]float32, nn)
	for c := range base0 {
		if k := idx.Pix[c]; k >= 0 && F[k] {
			base0[c] = w.Z[k]
		}
	}
	base := raster.Median5(raster.Grid[float32]{W: n, H: n, Pix: base0}, raster.Grid[float32]{}).Pix
	got := make([]bool, nn)
	for c := range got {
		got[c] = !math.IsNaN(float64(cl.Top[c]))
	}
	b32 := float32(Step)
	high := make([]float32, nn)
	tall := make([]bool, nn)
	for c := 0; c < nn; c++ {
		switch {
		case F[c]:
			high[c] = base[c] + float32(Head)
		case got[c]:
			high[c] = cl.Top[c] + b32
		default:
			high[c] = base[c] + float32(Boost)
		}
		tall[c] = !F[c] && !got[c] && !(w.Z[c]-base[c] <= b32)
	}
	if free != nil {
		if free.W < n || free.H < n {
			return nil, errUpscaleMask
		}
		// the picture is flipped (row 0 is the north edge), 255 where nothing was cut
		src := make([]float32, free.W*free.H)
		for y := 0; y < free.H; y++ {
			for x := 0; x < free.W; x++ {
				if free.Pix[(free.H-1-y)*free.W+x] {
					src[y*free.W+x] = 255
				}
			}
		}
		small := raster.AreaResize(src, free.W, free.H, 1, n, n, nil)
		for c := range tall {
			tall[c] = tall[c] && small[c] < 64
		}
	}
	f := make([]float32, nn)
	for c := range tall {
		if tall[c] {
			f[c] = 1
		}
	}
	blurred := raster.GaussianBlur(raster.Grid[float32]{W: n, H: n, Pix: f}, 1.0, raster.Grid[float32]{})
	dst := make([]float32, nn)
	for c := range dst {
		dst[c] = float32(dist.Pix[c]) * Cell
	}
	return &Heights{Cut: high, Base: base, Dist: dst, Tall: blurred.Pix}, nil
}
