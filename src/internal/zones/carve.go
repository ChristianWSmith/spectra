package zones

// The carved zone region, ported from the frontend (components/zonefootprint.js finalizeZones,
// components/zoneunion.js convex helpers) so the zone a point sits in is decided HERE, once, for
// both the event linkage (analytics.ZoneLinks, written to event_zones) and the heat-events list
// box test (HeatEventList's zone click). A zone's region is its outline minus the smaller zones it
// overlaps; the maximal zones it contains become holes; the loops are drawn even-odd. The carve
// is per floor: only the zones on the event's band take part (zonesInBand).
//
// Membership (Membership): the first carved shape whose loops hold the point, else the nearest
// centroid among the band's shapes (ZoneAt's centroid and z-distance logic). Every constant and
// rule mirrors the frontend; changing one means changing both.

import (
	"encoding/json"
	"math"
	"sort"

	"github.com/ChristianWSmith/spectra/internal/models"
)

const (
	// carveAreaEps and carveEps mirror zoneunion.js AREA_EPS and EPS.
	carveAreaEps = 1e-6
	carveEps     = 1e-9
	// carveSliverArea: a region piece at or under one square unit is a rounding sliver and is
	// dropped (zonefootprint.js finalizeZones, areaOf(p) > 1).
	carveSliverArea = 1.0
)

// Band is a floor's world-Z band, HALF-OPEN [Lo, Hi). A nil bound (either) is an open band: every
// zone is on it (zonesInBand's own no-band rule).
type Band struct {
	Lo, Hi *float64
}

// LayerBand is one map-pack layer's z band (the pack's layers JSON, z_min/z_max). A nil bound is
// unbounded, and an unbounded layer never claims a point (layers.js layerIndexForZ).
type LayerBand struct {
	ZMin *float64 `json:"z_min"`
	ZMax *float64 `json:"z_max"`
}

// ParseLayerBands reads the map pack's layers JSON (map_packs.layers). An empty document is the
// single-floor pack: no layers.
func ParseLayerBands(raw string) ([]LayerBand, error) {
	if raw == "" {
		return nil, nil
	}
	var out []LayerBand
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return nil, err
	}
	return out, nil
}

// FloorBand returns the band a point with height z belongs to (layers.js layerIndexForZ):
//   - no layers: the open band (every zone).
//   - z missing or non-finite: layer 0's band (the default floor claims unknown heights).
//   - z inside a bounded layer's [zMin, zMax): that layer's band.
//   - otherwise (outside every band): ok is false, the point has no floor and no zone.
func FloorBand(layers []LayerBand, z *float64) (Band, bool) {
	if len(layers) == 0 {
		return Band{}, true
	}
	if z == nil || !finite(*z) {
		return bandOf(layers[0]), true
	}
	for _, l := range layers {
		if l.ZMin == nil || l.ZMax == nil {
			continue
		}
		if *z >= *l.ZMin && *z < *l.ZMax {
			return bandOf(l), true
		}
	}
	return Band{}, false
}

func bandOf(l LayerBand) Band {
	if l.ZMin == nil || l.ZMax == nil {
		return Band{}
	}
	return Band{Lo: l.ZMin, Hi: l.ZMax}
}

// Shape is one zone's carved region on a band: its drawn loops (region pieces, then holes) and its
// centroid (the nearest-centroid fallback). Index is the zone's position in the map's zone set,
// which is the zone key the event linkage and the list both store.
type Shape struct {
	Index int
	Loops [][][2]float64
	Cx    float64
	Cy    float64
	Cz    *float64
}

// carveZone is the working record finalizeZones builds per zone.
type carveZone struct {
	idx    int
	poly   [][2]float64
	area   float64
	i      int
	pos    int
	region [][][2]float64
	holes  [][][2]float64
}

// Carve returns the carved shapes of the zones on band, in zone-set order. A zone with fewer than
// three footprint points is not a zone on the radar and is skipped (zoneOutlines).
func Carve(zoneList []models.Zone, band Band) []Shape {
	var cands []carveZone
	for idx, zn := range zoneList {
		poly := footprint(zn)
		if len(poly) < 3 || !onBand(zn, band) {
			continue
		}
		cands = append(cands, carveZone{idx: idx, poly: poly, area: outlineArea(poly), i: len(cands)})
	}
	order := make([]int, len(cands))
	for i := range order {
		order[i] = i
	}
	sort.SliceStable(order, func(a, b int) bool {
		za, zb := cands[order[a]], cands[order[b]]
		if za.area != zb.area {
			return za.area < zb.area
		}
		return za.i < zb.i
	})
	var done []*carveZone
	for _, oi := range order {
		z := &cands[oi]
		var contained, partial []*carveZone
		for _, h := range done {
			if insideOutline(h.poly, z.poly) {
				contained = append(contained, h)
			} else {
				partial = append(partial, h)
			}
		}
		maximal := make([]*carveZone, 0, len(contained))
		for _, h := range contained {
			keep := true
			for _, k := range contained {
				if k == h {
					continue
				}
				if insideOutline(h.poly, k.poly) && (!insideOutline(k.poly, h.poly) || k.pos > h.pos) {
					keep = false
					break
				}
			}
			if keep {
				maximal = append(maximal, h)
			}
		}
		pieces := [][][2]float64{z.poly}
		if isConvexOutline(z.poly) {
			for _, h := range partial {
				for _, r := range h.region {
					if !isConvexOutline(r) {
						continue
					}
					var next [][][2]float64
					for _, c := range pieces {
						next = append(next, convexMinus(c, r)...)
					}
					pieces = next
				}
			}
		}
		z.region = nil
		for _, p := range pieces {
			if areaOf(p) > carveSliverArea {
				z.region = append(z.region, p)
			}
		}
		z.holes = nil
		for _, h := range maximal {
			for _, q := range h.region {
				c := centroidOf(q)
				for _, p := range z.region {
					if pointInConvex(p, c) {
						z.holes = append(z.holes, q)
						break
					}
				}
			}
		}
		z.pos = len(done)
		done = append(done, z)
	}
	out := make([]Shape, 0, len(cands))
	for i := range cands {
		z := &cands[i]
		s := Shape{Index: z.idx, Loops: append(append([][][2]float64{}, z.region...), z.holes...)}
		s.Cx, s.Cy, s.Cz = centreOf(zoneList[z.idx])
		out = append(out, s)
	}
	return out
}

// Resolver names the zone a point is in on one map's effective zone set. A point's
// floor (FloorBand over the map pack's layers) picks the carved shapes it is tested
// against; the shapes are computed once per band. The event linkage (analytics.ZoneLinks)
// and the heat-list zone click both resolve through this one type.
type Resolver struct {
	zoneList []models.Zone
	layers   []LayerBand
	shapes   map[bandKey][]Shape
}

type bandKey struct {
	lo, hi float64
	open   bool
}

// NewResolver returns the resolver of one map's zone set and its pack layers (nil layers: one floor).
func NewResolver(zoneList []models.Zone, layers []LayerBand) *Resolver {
	return &Resolver{zoneList: zoneList, layers: layers, shapes: map[bandKey][]Shape{}}
}

// Resolve returns the zone-set index of the zone the point (x, y, z) is in, or -1: none when
// the set is empty, the point is not finite, or its z is outside every layer band (no floor).
func (r *Resolver) Resolve(x, y float64, z *float64) int {
	if len(r.zoneList) == 0 {
		return -1
	}
	band, ok := FloorBand(r.layers, z)
	if !ok {
		return -1
	}
	key := bandKey{open: band.Lo == nil || band.Hi == nil}
	if !key.open {
		key.lo, key.hi = *band.Lo, *band.Hi
	}
	shapes, ok := r.shapes[key]
	if !ok {
		shapes = Carve(r.zoneList, band)
		r.shapes[key] = shapes
	}
	return Membership(r.zoneList, shapes, x, y, z)
}

// Membership returns the zone-set index of the zone a point is in on the given carved shapes, or -1.
// The carved region wins: the first shape whose loops hold the point (even-odd over its loops).
// A point outside every carved region takes the nearest centroid among the shapes (ZoneAt's rule:
// z+ZoneProbeUp against the centroid z when a band zone carries planes and z is known).
func Membership(zoneList []models.Zone, shapes []Shape, x, y float64, z *float64) int {
	if !finite(x) || !finite(y) || len(shapes) == 0 {
		return -1
	}
	for _, s := range shapes {
		if inLoops(x, y, s.Loops) {
			return s.Index
		}
	}
	hasZ := z != nil && finite(*z)
	var pz float64
	p3 := false
	if hasZ {
		pz = *z + ZoneProbeUp
		for _, s := range shapes {
			if len(zoneList[s.Index].Planes) > 0 {
				p3 = true
				break
			}
		}
	}
	best := -1
	bestD := math.Inf(1)
	for _, s := range shapes {
		dz := 0.0
		if p3 && s.Cz != nil {
			dz = pz - *s.Cz
		}
		d := (x-s.Cx)*(x-s.Cx) + (y-s.Cy)*(y-s.Cy) + dz*dz
		if d < bestD {
			best, bestD = s.Index, d
		}
	}
	return best
}

// footprint is the zone's outline points, finite pairs only (zoneOutlines' isPair filter).
func footprint(zn models.Zone) [][2]float64 {
	out := make([][2]float64, 0, len(zn.Polygon))
	for _, p := range zn.Polygon {
		if finite(p[0]) && finite(p[1]) {
			out = append(out, p)
		}
	}
	return out
}

// onBand is zonesInBand for one zone: a planeless zone with both height bounds is banded by the
// overlap of [ZMin, ZMax) with the band (a zero-height zone by its one Z); any other zone by its
// centroid Z (a zone with no centroid Z is never filtered out). An open band keeps every zone.
func onBand(zn models.Zone, band Band) bool {
	if band.Lo == nil || band.Hi == nil {
		return true
	}
	lo, hi := *band.Lo, *band.Hi
	if len(zn.Planes) == 0 && zn.ZMin != nil && zn.ZMax != nil && finite(*zn.ZMin) && finite(*zn.ZMax) {
		zmin, zmax := *zn.ZMin, *zn.ZMax
		if zmin == zmax {
			return zmin >= lo && zmin < hi
		}
		return zmin < hi && zmax > lo
	}
	if zn.Centroid == nil || !finite(zn.Centroid[2]) {
		return true
	}
	c := zn.Centroid[2]
	return c >= lo && c < hi
}

// centreOf is zoneCentre: the stored centroid, else the mean of the outline's points.
func centreOf(zn models.Zone) (float64, float64, *float64) {
	if zn.Centroid != nil {
		z := zn.Centroid[2]
		return zn.Centroid[0], zn.Centroid[1], &z
	}
	var cx, cy float64
	for _, p := range zn.Polygon {
		cx += p[0]
		cy += p[1]
	}
	n := float64(len(zn.Polygon))
	return cx / n, cy / n, nil
}

// inLoops is zonefootprint.js inLoops: the point is inside an odd number of the loops (ring
// rule per loop: the ray-casting test of inPoly). Loops under three points never count.
func inLoops(x, y float64, loops [][][2]float64) bool {
	n := 0
	for _, loop := range loops {
		if len(loop) >= 3 && inPoly(x, y, loop) {
			n++
		}
	}
	return n%2 == 1
}

func inPoly(x, y float64, poly [][2]float64) bool {
	in := false
	for i, j := 0, len(poly)-1; i < len(poly); j, i = i, i+1 {
		xi, yi := poly[i][0], poly[i][1]
		xj, yj := poly[j][0], poly[j][1]
		if (yi > y) != (yj > y) && x < ((xj-xi)*(y-yi))/(yj-yi)+xi {
			in = !in
		}
	}
	return in
}

// insideOutline: the convex outline inner lies inside the convex outline outer.
func insideOutline(inner, outer [][2]float64) bool {
	return isConvexOutline(inner) && isConvexOutline(outer) && convexContains(outer, inner)
}

// isConvexOutline is zoneunion.js isConvex: every turn of the counter-clockwise outline is a left
// turn (within EPS), after collinear vertices are dropped.
func isConvexOutline(poly [][2]float64) bool {
	p := ccwConvex(poly)
	if len(p) < 3 {
		return false
	}
	for i := range p {
		if sideOf(p[i], p[(i+1)%len(p)], p[(i+2)%len(p)]) < -carveEps {
			return false
		}
	}
	return true
}

// convexMinus is zoneunion.js convexMinus: the half-plane split of a minus b, as convex
// counter-clockwise pieces that are interior-disjoint. No overlap gives [a]; a inside b gives none.
func convexMinus(a, b [][2]float64) [][][2]float64 {
	A := ccwConvex(a)
	B := ccwConvex(b)
	if !convexOverlap(A, B) {
		return [][][2]float64{A}
	}
	var out [][][2]float64
	rest := A
	for i := range B {
		p := B[i]
		q := B[(i+1)%len(B)]
		outside := clipHalf(rest, p, q, -1)
		if len(outside) >= 3 && areaOf(outside) > carveAreaEps {
			out = append(out, outside)
		}
		rest = clipHalf(rest, p, q, 1)
		if len(rest) < 3 || areaOf(rest) <= carveAreaEps {
			break
		}
	}
	return out
}

// convexContains: every vertex of inner lies in outer (both convex; the boundary counts).
func convexContains(outer, inner [][2]float64) bool {
	O := ccwConvex(outer)
	I := ccwConvex(inner)
	for _, v := range I {
		for i := range O {
			if sideOf(O[i], O[(i+1)%len(O)], v) < -carveEps {
				return false
			}
		}
	}
	return true
}

// convexOverlap: the two convex polygons share positive area (touching does not count), by the
// separating-axis test over both polygons' edge normals.
func convexOverlap(a, b [][2]float64) bool {
	A := ccwConvex(a)
	B := ccwConvex(b)
	for _, P := range [][][2]float64{A, B} {
		for i := range P {
			p := P[i]
			q := P[(i+1)%len(P)]
			nx := -(q[1] - p[1])
			ny := q[0] - p[0]
			if nx == 0 && ny == 0 {
				continue
			}
			a0, a1 := project(A, nx, ny)
			b0, b1 := project(B, nx, ny)
			if a1 <= b0+carveEps || b1 <= a0+carveEps {
				return false
			}
		}
	}
	return true
}

// pointInConvex: the point lies in the convex outline (the boundary counts).
func pointInConvex(poly [][2]float64, pt [2]float64) bool {
	P := ccwConvex(poly)
	for i := range P {
		if sideOf(P[i], P[(i+1)%len(P)], pt) < -carveEps {
			return false
		}
	}
	return true
}

// centroidOf is the vertex average (the interior point of a convex outline).
func centroidOf(poly [][2]float64) [2]float64 {
	var sx, sy float64
	for _, p := range poly {
		sx += p[0]
		sy += p[1]
	}
	n := float64(len(poly))
	return [2]float64{sx / n, sy / n}
}

// areaOf is the absolute shoelace area of an outline.
func areaOf(poly [][2]float64) float64 { return outlineArea(poly) }

func outlineArea(poly [][2]float64) float64 {
	s := 0.0
	for i := range poly {
		a := poly[i]
		b := poly[(i+1)%len(poly)]
		s += a[0]*b[1] - b[0]*a[1]
	}
	return math.Abs(s) / 2
}

// sideOf is positive when pt is left of the directed edge p -> q.
func sideOf(p, q, pt [2]float64) float64 {
	return (q[0]-p[0])*(pt[1]-p[1]) - (q[1]-p[1])*(pt[0]-p[0])
}

func project(poly [][2]float64, nx, ny float64) (float64, float64) {
	lo := math.Inf(1)
	hi := math.Inf(-1)
	for _, p := range poly {
		d := p[0]*nx + p[1]*ny
		lo = math.Min(lo, d)
		hi = math.Max(hi, d)
	}
	return lo, hi
}

// clipHalf keeps the part of a convex polygon on one side of the line p -> q: s = 1 the left
// (inner) side, s = -1 the right.
func clipHalf(poly [][2]float64, p, q [2]float64, s float64) [][2]float64 {
	var out [][2]float64
	n := len(poly)
	for i := 0; i < n; i++ {
		a := poly[i]
		b := poly[(i+1)%n]
		sa := s * sideOf(p, q, a)
		sb := s * sideOf(p, q, b)
		if sa >= -carveEps {
			out = append(out, a)
		}
		if (sa > carveEps && sb < -carveEps) || (sa < -carveEps && sb > carveEps) {
			t := sa / (sa - sb)
			out = append(out, [2]float64{a[0] + t*(b[0]-a[0]), a[1] + t*(b[1]-a[1])})
		}
	}
	return ccwConvex(dedupe(out))
}

func dedupe(pts [][2]float64) [][2]float64 {
	n := len(pts)
	var out [][2]float64
	for i, p := range pts {
		q := pts[(i-1+n)%n]
		if math.Abs(p[0]-q[0]) > carveEps || math.Abs(p[1]-q[1]) > carveEps {
			out = append(out, p)
		}
	}
	return out
}

// ccwConvex: the outline counter-clockwise with collinear and repeated vertices removed.
func ccwConvex(poly [][2]float64) [][2]float64 {
	pts := make([][2]float64, len(poly))
	copy(pts, poly)
	if signedArea(pts) < 0 {
		for i, j := 0, len(pts)-1; i < j; i, j = i+1, j-1 {
			pts[i], pts[j] = pts[j], pts[i]
		}
	}
	return dropCollinear(pts)
}

func signedArea(poly [][2]float64) float64 {
	s := 0.0
	for i := range poly {
		a := poly[i]
		b := poly[(i+1)%len(poly)]
		s += a[0]*b[1] - b[0]*a[1]
	}
	return s / 2
}

func dropCollinear(verts [][2]float64) [][2]float64 {
	// Collapse repeated consecutive vertices (including a wrap-around repeat) to one copy first;
	// otherwise each copy's neighbour equals it and the cross product is 0, dropping both.
	var uniq [][2]float64
	for _, p := range verts {
		if len(uniq) > 0 && uniq[len(uniq)-1] == p {
			continue
		}
		uniq = append(uniq, p)
	}
	for len(uniq) > 1 && uniq[0] == uniq[len(uniq)-1] {
		uniq = uniq[:len(uniq)-1]
	}
	verts = uniq
	n := len(verts)
	var out [][2]float64
	for i, p := range verts {
		a := verts[(i-1+n)%n]
		b := verts[(i+1)%n]
		cross := (p[0]-a[0])*(b[1]-p[1]) - (p[1]-a[1])*(b[0]-p[0])
		if cross != 0 {
			out = append(out, p)
		}
	}
	return out
}
