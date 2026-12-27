package radartiles

import (
	"math"

	"github.com/ChristianWSmith/spectra/internal/raster"
)

// Port of radar/zones.py: bombsites and buy zones, drawn on the floor a player stands on inside them.
// Decided once on the whole map (DecideZones, at decideK px per radar px), then sampled per block
// (DrawZones): the border is the contour of the decided distance field, so it is sharp at every zoom,
// and the hatch is in map coordinates. Deviation: the floor jump test uses a square window of the
// same radius (the research program uses a disc).
const (
	zoneFill   = .10
	zoneGlow   = .30
	zoneLine   = .95
	zoneLineW  = 5.0  // units: width of the border
	zoneGlowW  = 40.0 // units: width of the glow
	zoneHatch  = 22.0 // units: width of a stripe
	zoneBody   = 72.0 // units: a standing player
	zoneNear   = 16.0 // units: nav areas this close below a zone count as its floor under
	zoneSliver = .1   // a part smaller than this share of the zone is no part of it
	zoneSlack  = 2.0  // units: the floor jump test reaches this far
)

// Zone is one zone entity: its kind ("bombsite" or "buyzone") and the convex hulls of its boxes, world
// units. Zones made for another game mode are left out by the caller.
type Zone struct {
	Kind  string
	Hulls [][][3]float64
}

// zoneColour is per kind, RGB (the research program's BGR (0, 80, 240) and (32, 160, 32)).
var zoneColour = map[string][3]float32{"bombsite": {240, 80, 0}, "buyzone": {32, 160, 32}}

// Region is one zone decided on the whole map: the part the zone covers (Both), the hatched part
// where the zone lies on a floor under the visible one (Under), and the distance to the outside of
// the zone in units (Depth, 0 outside). W, H and K describe the decision grid.
type Region struct {
	Colour      [3]float32
	W, H        int
	K           float64
	Both, Under []bool
	Depth       []float32
}

// DecideZones decides every zone on the whole map. sh and edge are the whole-map shot and its border
// (Apply), areas the nav areas' polygons (world units; those inside the level's heights are used).
func DecideZones(in *Input, sh *Shot, edge *Edge, zones []Zone, areas [][][3]float64) []Region {
	s := in.Scale
	upp := s / decideK
	w, h := sh.W, sh.H
	floor := make([]float32, w*h)
	play := make([]bool, w*h)
	for i := range floor {
		floor[i] = sh.Z[i] - sh.Over[i]
		play[i] = sh.Dist[i] == 0 || edge.Thing[i]
	}
	var nav [][][3]float64
	for _, p := range areas {
		if m := meanZ(p); len(p) > 2 && m >= in.Z0 && m < in.Z1 {
			nav = append(nav, p)
		}
	}
	var out []Region
	for _, z := range zones {
		colour, ok := zoneColour[z.Kind]
		if !ok {
			continue
		}
		here := make([]bool, w*h)
		under := make([]bool, w*h)
		for _, hull := range z.Hulls {
			lo, hi := hullZ(hull)
			z0, z1 := lo-zoneBody, hi
			a := hullMask(in, hull, w, h)
			low := make([]bool, w*h)
			for _, p := range nav {
				if m := meanZ(p); m > z0 && m < z1 {
					fillArea(in, p, low, w, h)
				}
			}
			near := dilateAt(low, w, h, disc(zoneNear/upp))
			for i := range here {
				if !a[i] {
					continue
				}
				if f := floor[i]; f > float32(z0) && f < float32(z1) {
					here[i] = true
				}
				if near[i] && floor[i] >= float32(z1) {
					under[i] = true
				}
			}
		}
		out = append(out, decideRegion(colour, w, h, upp, here, under, play, floor))
	}
	return out
}

// decideRegion is zones.draw's decision for one zone on the whole picture: the parts, the holes filled,
// closed and opened, the hatched part and the distance to the outside.
func decideRegion(colour [3]float32, w, h int, upp float64, here, under, play []bool, floor []float32) Region {
	here = andAll(here, play)
	under = andAll(under, play)
	here = levelCut(here, floor, w, h, upp)
	under = levelCut(under, floor, w, h, upp)
	area := count(here) + count(under)
	here = parts(here, w, h, zoneSliver*float64(area))
	under = parts(under, w, h, zoneSliver*float64(area))
	both := raster.FillHoles(raster.Grid[bool]{W: w, H: h, Pix: or(here, under)}, raster.Grid[bool]{}).Pix
	both = closeAt(both, w, h, disc(8/upp))
	both = openAt(both, w, h, disc(12/upp))
	hatch := andAll(both, not(here), dilateAt(under, w, h, disc(6/upp)))
	depth := raster.EDTDistance(raster.Grid[bool]{W: w, H: h, Pix: not(both)}, raster.Grid[float32]{}).Pix
	for i := range depth {
		if both[i] {
			depth[i] = float32(float64(depth[i]) * upp)
		} else {
			depth[i] = 0
		}
	}
	return Region{Colour: colour, W: w, H: h, K: decideK, Both: both, Under: hatch, Depth: depth}
}

// levelCut is zones.level(): the zone cut where the floor jumps by a step or more within a few px, so
// the top of a wall is not the walkway beside it. The window is square, of the radius of 2 units.
func levelCut(v []bool, floor []float32, w, h int, upp float64) []bool {
	r := max(int(math.RoundToEven(zoneSlack/upp)), 1)
	hi := windowExtreme(floor, w, h, r, true)
	lo := windowExtreme(floor, w, h, r, false)
	out := make([]bool, len(v))
	for i := range out {
		out[i] = v[i] && hi[i]-lo[i] < Step
	}
	return out
}

// windowExtreme is the largest (or smallest) value in a square of radius r around every pixel
// (outside the grid is ignored).
func windowExtreme(src []float32, w, h, r int, max bool) []float32 {
	tmp := make([]float32, len(src))
	out := make([]float32, len(src))
	pick := func(a, b float32) float32 {
		if (a > b) == max {
			return a
		}
		return b
	}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			v := src[y*w+x]
			for d := -r; d <= r; d++ {
				if xx := x + d; xx >= 0 && xx < w && d != 0 {
					v = pick(v, src[y*w+xx])
				}
			}
			tmp[y*w+x] = v
		}
	}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			v := tmp[y*w+x]
			for d := -r; d <= r; d++ {
				if yy := y + d; yy >= 0 && yy < h && d != 0 {
					v = pick(v, tmp[yy*w+x])
				}
			}
			out[y*w+x] = v
		}
	}
	return out
}

// parts keeps the parts of v that are at least least px in area (slivers behind a wall are no part).
func parts(v []bool, w, h int, least float64) []bool {
	lab, st := raster.Components(raster.Grid[bool]{W: w, H: h, Pix: v}, 4, raster.Grid[int32]{}, nil)
	big := make([]bool, len(st))
	for l := 1; l < len(st); l++ {
		big[l] = float64(st[l].Area) >= least
	}
	out := make([]bool, len(v))
	for i := range out {
		out[i] = big[lab.Pix[i]]
	}
	return out
}

func count(a []bool) int {
	n := 0
	for _, v := range a {
		if v {
			n++
		}
	}
	return n
}

// hullZ is the lowest and highest z of a hull.
func hullZ(hull [][3]float64) (lo, hi float64) {
	lo, hi = math.Inf(1), math.Inf(-1)
	for _, p := range hull {
		lo, hi = math.Min(lo, p[2]), math.Max(hi, p[2])
	}
	return lo, hi
}

func meanZ(p [][3]float64) float64 {
	s := 0.0
	for _, v := range p {
		s += v[2]
	}
	return s / float64(len(p))
}

// toPicture is a world position as a point of the whole-map picture in 1/16 px (the fixed point of
// raster.FillPolygon).
func toPicture(in *Input, p [3]float64) [2]int32 {
	x := (p[0] - in.PosX) / in.Scale * decideK * 16
	y := (in.PosY - p[1]) / in.Scale * decideK * 16
	return [2]int32{int32(math.Round(x)), int32(math.Round(y))}
}

// hullMask is the convex hull of the points, filled on the picture.
func hullMask(in *Input, hull [][3]float64, w, h int) []bool {
	pts := make([][2]int32, len(hull))
	for i, p := range hull {
		pts[i] = toPicture(in, p)
	}
	return polygonMask(pts, w, h)
}

// fillArea sets the pixels of a nav area's polygon (world units) in dst.
func fillArea(in *Input, p [][3]float64, dst []bool, w, h int) {
	pts := make([][2]int32, len(p))
	for i, v := range p {
		pts[i] = toPicture(in, v)
	}
	for i, v := range polygonMask(pts, w, h) {
		if v {
			dst[i] = true
		}
	}
}

// polygonMask fills the convex hull of pts on a w x h picture.
func polygonMask(pts [][2]int32, w, h int) []bool {
	out := make([]bool, w*h)
	if len(pts) < 3 {
		return out
	}
	m := raster.FillPolygon(raster.ConvexHull(pts), w, h, raster.NewGrid[uint8](w, h))
	for i, v := range m.Pix {
		out[i] = v != 0
	}
	return out
}

// DrawZones paints the zones into rgb: the block's colours at kb px per radar px (upp units per px),
// with free the pixels where a zone may be painted (shown, not cut, not above the floor, not a thing).
// The regions are sampled at the block's pixels, so the border follows the decided distance field.
func DrawZones(rgb []uint8, W, H int, box Box, kb, upp float64, free []bool, regions []Region) {
	for _, r := range regions {
		n := W * H
		mx := make([]float32, n)
		my := make([]float32, n)
		for y := 0; y < H; y++ {
			for x := 0; x < W; x++ {
				mx[y*W+x] = float32((box.X+(float64(x)+.5)/kb)*r.K - .5)
				my[y*W+x] = float32((box.Y+(float64(y)+.5)/kb)*r.K - .5)
			}
		}
		depth := raster.Remap(raster.Grid[float32]{W: r.W, H: r.H, Pix: r.Depth}, mx, my, W, H, nil)
		for y := 0; y < H; y++ {
			for x := 0; x < W; x++ {
				i := y*W + x
				if !free[i] || depth[i] <= 0 {
					continue
				}
				gx, gy := clampInt(int(math.Floor(float64(mx[i])+.5)), 0, r.W-1), clampInt(int(math.Floor(float64(my[i])+.5)), 0, r.H-1)
				if !r.Under[gy*r.W+gx] && !r.Both[gy*r.W+gx] {
					continue
				}
				d := float64(depth[i])
				wt := zoneFill + zoneGlow*math.Exp(-(d/(zoneGlowW/2))*(d/(zoneGlowW/2)))
				if r.Under[gy*r.W+gx] {
					if hatchStripe(x, y, box, kb, upp) {
						wt += .12
					} else {
						wt = 0
					}
				}
				if d < zoneLineW {
					wt = zoneLine
				}
				for c := 0; c < 3; c++ {
					rgb[3*i+c] = uint8(float64(rgb[3*i+c])*(1-wt) + float64(r.Colour[c])*wt)
				}
			}
		}
	}
}

// hatchStripe is the stripe of the hatch at block pixel (x, y): stripes in map coordinates.
func hatchStripe(x, y int, box Box, kb, upp float64) bool {
	p := math.Mod((float64(x+y))*upp+(box.X+box.Y)*kb*upp, 2*zoneHatch)
	return p < zoneHatch
}
