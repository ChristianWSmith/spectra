package radartiles

import (
	"math"

	"github.com/ChristianWSmith/spectra/internal/raster"
)

// Port of radar/zones.py: bombsites and buy zones, drawn on the floor a player stands on inside them.
// Decided once on the whole map (DecideZones, at decideK px per radar px), then sampled per block
// (DrawZones): the border is the contour of the decided distance field, so it is sharp at every zoom,
// and the hatch is in map coordinates.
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
	Colour [3]float32
	W, H   int
	K      float64
	// Both, Under and Depth are stored for the box [X0, X0+BW) x [Y0, Y0+BH) of the decision grid only:
	// outside it Both and Under are false and Depth is 0 (Under lies in Both, and Depth is 0 outside
	// Both), so the rest of the whole-map grid is not kept. Read them with the methods below.
	X0, Y0, BW, BH int
	Both, Under    []bool
	Depth          []float32
}

// inBox reports whether decision grid cell (x, y) is inside the stored box.
func (r *Region) inBox(x, y int) bool {
	return x >= r.X0 && y >= r.Y0 && x < r.X0+r.BW && y < r.Y0+r.BH
}

// both, under and depthAt read the decision grid at a cell of the whole grid (no clamping here).
func (r *Region) both(x, y int) bool {
	return r.inBox(x, y) && r.Both[(y-r.Y0)*r.BW+x-r.X0]
}

func (r *Region) under(x, y int) bool {
	return r.inBox(x, y) && r.Under[(y-r.Y0)*r.BW+x-r.X0]
}

func (r *Region) depthAt(x, y int) float32 {
	if !r.inBox(x, y) {
		return 0
	}
	return r.Depth[(y-r.Y0)*r.BW+x-r.X0]
}

// cropRegion keeps the box of the cells that are Both (and their Under and Depth) of a whole-grid region.
func cropRegion(colour [3]float32, w, h int, both, under []bool, depth []float32) Region {
	x0, y0, x1, y1 := w, h, -1, -1
	for i, b := range both {
		if b {
			x, y := i%w, i/w
			x0, y0, x1, y1 = min(x0, x), min(y0, y), max(x1, x), max(y1, y)
		}
	}
	r := Region{Colour: colour, W: w, H: h, K: decideK}
	if x1 < 0 {
		return r
	}
	r.X0, r.Y0, r.BW, r.BH = x0, y0, x1-x0+1, y1-y0+1
	r.Both = make([]bool, r.BW*r.BH)
	r.Under = make([]bool, r.BW*r.BH)
	r.Depth = make([]float32, r.BW*r.BH)
	for y := 0; y < r.BH; y++ {
		for x := 0; x < r.BW; x++ {
			i := (y+r.Y0)*w + x + r.X0
			r.Both[y*r.BW+x] = both[i]
			r.Under[y*r.BW+x] = under[i]
			r.Depth[y*r.BW+x] = depth[i]
		}
	}
	return r
}

// DecideZones decides every zone on the whole map. sh and edge are the whole-map shot and its border
// (Apply), areas the nav areas' polygons (world units; those inside the level's heights are used).
func DecideZones(in *Input, sh *Shot, edge *Edge, zones []Zone, areas [][][3]float64) []Region {
	s := in.Scale
	upp := s / decideK
	w, h := sh.W, sh.H
	n := w * h
	floor := make([]float32, n)
	play := make([]bool, n)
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
	// the buffers of every zone and hull: each is cleared or fully written before it is read
	var (
		here, under, low, near []bool
		hullA, areaA           = make([]bool, n), make([]bool, n)
		grid                   raster.Grid[uint8]
	)
	here, under = make([]bool, n), make([]bool, n)
	low, near = make([]bool, n), make([]bool, n)
	var out []Region
	for _, z := range zones {
		colour, ok := zoneColour[z.Kind]
		if !ok {
			continue
		}
		clear(here)
		clear(under)
		for _, hull := range z.Hulls {
			lo, hi := hullZ(hull)
			z0, z1 := lo-zoneBody, hi
			hb := hullMaskInto(in, hull, w, h, hullA, &grid)
			clear(low)
			for _, p := range nav {
				if m := meanZ(p); m > z0 && m < z1 {
					fillAreaInto(in, p, low, w, h, areaA, &grid)
				}
			}
			near = raster.Dilate(raster.Grid[bool]{W: w, H: h, Pix: low}, disc(zoneNear/upp), raster.Grid[bool]{W: w, H: h, Pix: near}).Pix
			for y := hb.y0; y < hb.y1; y++ {
				for x := hb.x0; x < hb.x1; x++ {
					i := y*w + x
					if !hullA[i] {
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
			clearBox(hullA, w, hb)
		}
		// decideRegion reads its inputs and makes new arrays, so the buffers are free after it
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
	return cropRegion(colour, w, h, both, hatch, depth)
}

// levelCut is zones.level(): the zone cut where the floor jumps by a step or more within a few px, so
// the top of a wall is not the walkway beside it. The window is the disc of the radius of 2 units
// (cv2.dilate and cv2.erode of the floor, outside the grid ignored). Only the box of v is looked at:
// the cut is v there and clear elsewhere.
func levelCut(v []bool, floor []float32, w, h int, upp float64) []bool {
	k := disc(zoneSlack / upp)
	out := make([]bool, len(v))
	b := maskBox(v, w)
	if b.x1 <= b.x0 {
		return out
	}
	hi := windowExtreme(floor, w, h, b, k, true)
	lo := windowExtreme(floor, w, h, b, k, false)
	bw := b.x1 - b.x0
	for y := b.y0; y < b.y1; y++ {
		for x := b.x0; x < b.x1; x++ {
			i := y*w + x
			j := (y-b.y0)*bw + x - b.x0
			out[i] = v[i] && hi[j]-lo[j] < Step
		}
	}
	return out
}

// windowExtreme is the largest (or smallest) value under the kernel k around every pixel of the box b
// (outside the grid ignored), as cv2.dilate (or cv2.erode) of a float image; isMax picks the largest.
// The values are in b's rows, row-major.
func windowExtreme(src []float32, w, h int, b pixBox, k raster.Kernel, isMax bool) []float32 {
	bw := b.x1 - b.x0
	out := make([]float32, bw*(b.y1-b.y0))
	for y := b.y0; y < b.y1; y++ {
		for x := b.x0; x < b.x1; x++ {
			v := src[y*w+x]
			for dy := -k.R; dy <= k.R; dy++ {
				yy := y + dy
				if yy < 0 || yy >= h {
					continue
				}
				hw := k.Half[dy+k.R]
				for xx := max(0, x-hw); xx <= min(w-1, x+hw); xx++ {
					if s := src[yy*w+xx]; (s > v) == isMax {
						v = s
					}
				}
			}
			out[(y-b.y0)*bw+x-b.x0] = v
		}
	}
	return out
}

// maskBox is the box of the set pixels of a w-wide mask (empty when there are none).
func maskBox(v []bool, w int) pixBox {
	b := pixBox{x0: w, y0: len(v) / w, x1: -1, y1: -1}
	for i, on := range v {
		if on {
			x, y := i%w, i/w
			b.x0, b.y0, b.x1, b.y1 = min(b.x0, x), min(b.y0, y), max(b.x1, x+1), max(b.y1, y+1)
		}
	}
	if b.x1 < 0 {
		return pixBox{}
	}
	return b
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

// pixBox is a half-open rectangle of picture pixels [x0, x1) x [y0, y1).
type pixBox struct{ x0, y0, x1, y1 int }

// clearBox clears the pixels of b in a w-wide picture.
func clearBox(out []bool, w int, b pixBox) {
	for y := b.y0; y < b.y1; y++ {
		clear(out[y*w+b.x0 : y*w+b.x1])
	}
}

// hullMaskInto is the convex hull of the points, filled on the picture into out. Only the box it
// returns is written: out must be clear outside it on entry, and the caller clears the box after use
// (clearBox). grid is the scratch of the rasterizer.
func hullMaskInto(in *Input, hull [][3]float64, w, h int, out []bool, grid *raster.Grid[uint8]) pixBox {
	pts := make([][2]int32, len(hull))
	for i, p := range hull {
		pts[i] = toPicture(in, p)
	}
	return polygonMaskInto(pts, w, h, out, grid)
}

// fillAreaInto sets the pixels of a nav area's polygon (world units) in dst. tmp (w*h) is clear on
// entry and on return, and holds the polygon's mask while it is read; grid is the rasterizer's scratch.
func fillAreaInto(in *Input, p [][3]float64, dst []bool, w, h int, tmp []bool, grid *raster.Grid[uint8]) {
	pts := make([][2]int32, len(p))
	for i, v := range p {
		pts[i] = toPicture(in, v)
	}
	b := polygonMaskInto(pts, w, h, tmp, grid)
	for y := b.y0; y < b.y1; y++ {
		for x := b.x0; x < b.x1; x++ {
			if i := y*w + x; tmp[i] {
				dst[i] = true
			}
		}
	}
	clearBox(tmp, w, b)
}

// polygonMaskInto fills the convex hull of pts on a w x h picture into out, inside the returned box
// only (out must be clear there on entry, see hullMaskInto). The rasterizer runs on the box alone:
// its rows and columns are the picture's shifted by whole px, which FillPolygon does not see, so
// the pixels are the ones it would set on the whole picture.
func polygonMaskInto(pts [][2]int32, w, h int, out []bool, grid *raster.Grid[uint8]) pixBox {
	if len(pts) < 3 {
		return pixBox{}
	}
	minX, minY, maxX, maxY := pts[0][0], pts[0][1], pts[0][0], pts[0][1]
	for _, p := range pts[1:] {
		minX, minY, maxX, maxY = min(minX, p[0]), min(minY, p[1]), max(maxX, p[0]), max(maxY, p[1])
	}
	// one px of margin each side: the spans of FillPolygon stay inside the hull's extent
	b := pixBox{
		x0: max(0, int(floorDiv16(minX))-1), y0: max(0, int(floorDiv16(minY))-1),
		x1: min(w, int(floorDiv16(maxX))+2), y1: min(h, int(floorDiv16(maxY))+2),
	}
	if b.x1 <= b.x0 || b.y1 <= b.y0 {
		return pixBox{}
	}
	bw, bh := b.x1-b.x0, b.y1-b.y0
	shifted := make([][2]int32, len(pts))
	for i, p := range pts {
		shifted[i] = [2]int32{p[0] - int32(16*b.x0), p[1] - int32(16*b.y0)}
	}
	if cap(grid.Pix) < bw*bh {
		grid.Pix = make([]uint8, bw*bh)
	}
	m := raster.FillPolygon(raster.ConvexHull(shifted), bw, bh, raster.Grid[uint8]{W: bw, H: bh, Pix: grid.Pix[:bw*bh]})
	for y := 0; y < bh; y++ {
		row := out[(b.y0+y)*w+b.x0 : (b.y0+y)*w+b.x1]
		for x, v := range m.Pix[y*bw : (y+1)*bw] {
			row[x] = v != 0
		}
	}
	return b
}

// floorDiv16 is floor(v / 16) for a 1/16 px coordinate.
func floorDiv16(v int32) int32 {
	q := v / 16
	if v%16 != 0 && v < 0 {
		q--
	}
	return q
}

// DrawZones paints the zones into rgb: the block's colours at kb px per radar px (upp units per px),
// with free the pixels where a zone may be painted (shown, not cut, not above the floor, not a thing).
// The regions are sampled at the block's pixels, so the border follows the decided distance field.
func DrawZones(rgb []uint8, W, H int, box Box, kb, upp float64, free []bool, regions []Region) {
	// the sample positions and the depth are read row by row: the x of every px is the same on
	// every row and the y is one per row, so no whole-block arrays are needed
	mx := make([]float32, W)
	depth := make([]float32, W)
	c0, r0 := blockPx(box, kb)
	for _, r := range regions {
		for x := range mx {
			mx[x] = float32(((float64(c0+x)+.5)/kb)*r.K - .5)
		}
		for y := 0; y < H; y++ {
			my := float32(((float64(r0+y)+.5)/kb)*r.K - .5)
			for x := range depth {
				depth[x] = r.remapDepth(mx[x], my)
			}
			for x := 0; x < W; x++ {
				i := y*W + x
				if !free[i] || depth[x] <= 0 {
					continue
				}
				gx, gy := clampInt(int(math.Floor(float64(mx[x])+.5)), 0, r.W-1), clampInt(int(math.Floor(float64(my)+.5)), 0, r.H-1)
				if !r.under(gx, gy) && !r.both(gx, gy) {
					continue
				}
				d := float64(depth[x])
				wt := zoneFill + zoneGlow*math.Exp(-(d/(zoneGlowW/2))*(d/(zoneGlowW/2)))
				if r.under(gx, gy) {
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

// remapDepth is raster.Remap of the whole decision grid's Depth at (x, y), bit for bit: the bilinear
// sample with the edges clamped to the grid, read through depthAt.
func (r *Region) remapDepth(x, y float32) float32 {
	x0, y0 := math.Floor(float64(x)), math.Floor(float64(y))
	fx, fy := float32(float64(x)-x0), float32(float64(y)-y0)
	xa, ya := clampInt(int(x0), 0, r.W-1), clampInt(int(y0), 0, r.H-1)
	xb, yb := clampInt(int(x0)+1, 0, r.W-1), clampInt(int(y0)+1, 0, r.H-1)
	top := r.depthAt(xa, ya)*(1-fx) + r.depthAt(xb, ya)*fx
	bot := r.depthAt(xa, yb)*(1-fx) + r.depthAt(xb, yb)*fx
	return top*(1-fy) + bot*fy
}

// hatchStripe is the stripe of the hatch at block pixel (x, y): stripes in map coordinates.
func hatchStripe(x, y int, box Box, kb, upp float64) bool {
	c0, r0 := blockPx(box, kb)
	p := math.Mod(float64(c0+r0+x+y)*upp, 2*zoneHatch)
	return p < zoneHatch
}
