package mappack

import (
	"math"
	"sort"

	"github.com/ChristianWSmith/spectra/internal/models"
)

// Same-name zone merging (owner ruling, 2026-12-09). The game names zones, and one name often spans
// several hulls (a room split by a pillar, a site split by a corridor). The extracted set holds one
// exact convex hull per zone, so two pieces of one name become ONE zone only when their convex hull
// is a legal zone: it must not cover ground that belongs to another name. Merging runs here, in
// extraction, so the zone set the user edits already holds the merged zones.

// mergeZTol is the slack when two pieces' height ranges count as the same floor: they share a floor
// when their [lo, hi] ranges overlap or come within this many Hammer units.
const mergeZTol = 1.0

// mergeGroundTol is the largest area (square Hammer units) of the merged hull's new ground that may
// overlap another name's zone. It mirrors the frontend's former newGround rule (one square unit):
// slivers from float32 plane data and touching edges do not count.
const mergeGroundTol = 1.0

// maxHullPoints bounds the brute-force hull (O(n^4)). A merge whose pieces together carry more
// distinct vertices is refused, which keeps the pieces apart: a safe default, not a wrong answer.
const maxHullPoints = 160

// mergeCluster is one zone under construction: the places merged into it and its hull.
type mergeCluster struct {
	name   string
	idx    []int // indices into the input places, ascending
	planes [][4]float64
	pts    [][3]float64 // distinct hull vertices of the members
	foot   [][2]float64 // XY footprint (counter-clockwise)
	lo, hi float64      // height range of the hull
}

// MergeSameName merges same-name places into convex zones and returns the resulting places. A place
// without planes (no volume) or without a footprint is never merged and is returned as it was. Two
// clusters of one name merge when (a) they share a floor and (b) the convex hull of their vertices
// adds no ground that overlaps another name's footprint by more than mergeGroundTol. Merging repeats
// until no pair is accepted. The output is ordered by name, then by the zone's centroid, so the
// result does not depend on the input order beyond ties (which keep input order).
func MergeSameName(places []packPlace) []packPlace {
	var clusters []*mergeCluster
	var plain []packPlace
	for i, p := range places {
		c, ok := clusterOf(i, p)
		if !ok {
			plain = append(plain, p)
			continue
		}
		clusters = append(clusters, c)
	}
	for merged := true; merged; {
		merged = false
	scan:
		for i := range clusters {
			for j := i + 1; j < len(clusters); j++ {
				a, b := clusters[i], clusters[j]
				if a.name != b.name {
					continue
				}
				m, ok := tryMerge(a, b, clusters)
				if !ok {
					continue
				}
				clusters[i] = m
				clusters = append(clusters[:j], clusters[j+1:]...)
				merged = true
				break scan
			}
		}
	}
	out := make([]packPlace, 0, len(places))
	for _, c := range clusters {
		out = append(out, placeOf(c, places))
	}
	out = append(out, plain...)
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.Name != b.Name {
			return a.Name < b.Name
		}
		for k := 0; k < 3; k++ {
			if a.Centroid[k] != b.Centroid[k] {
				return a.Centroid[k] < b.Centroid[k]
			}
		}
		return false
	})
	return out
}

// clusterOf makes a single place a cluster, or reports false for a place with no volume or outline.
func clusterOf(i int, p packPlace) (*mergeCluster, bool) {
	if len(p.Planes) < 4 || len(p.Footprint) < 3 || p.Name == "" {
		return nil, false
	}
	pts := distinctVertices(models.HullVertices(p.Planes))
	if len(pts) == 0 {
		return nil, false
	}
	lo, hi := zRangeOf(pts)
	return &mergeCluster{
		name:   p.Name,
		idx:    []int{i},
		planes: p.Planes,
		pts:    pts,
		foot:   p.Footprint,
		lo:     lo,
		hi:     hi,
	}, true
}

// tryMerge returns the cluster of a and b when their merge is accepted. others holds every cluster,
// so the new ground is checked against every other name's current footprint.
func tryMerge(a, b *mergeCluster, all []*mergeCluster) (*mergeCluster, bool) {
	if a.lo > b.hi+mergeZTol || b.lo > a.hi+mergeZTol {
		return nil, false
	}
	pts := distinctVertices(append(append([][3]float64(nil), a.pts...), b.pts...))
	if len(pts) > maxHullPoints {
		return nil, false
	}
	planes, ok := hullFacePlanes(pts)
	if !ok {
		return nil, false
	}
	foot := PlaneFootprint(planes)
	if len(foot) < 3 {
		return nil, false
	}
	for _, c := range all {
		if c.name == a.name {
			continue
		}
		if groundOverlap(foot, a.foot, b.foot, c.foot) > mergeGroundTol {
			return nil, false
		}
	}
	lo, hi := zRangeOf(pts)
	return &mergeCluster{
		name:   a.name,
		idx:    mergeIdx(a.idx, b.idx),
		planes: planes,
		pts:    pts,
		foot:   foot,
		lo:     lo,
		hi:     hi,
	}, true
}

// groundOverlap is the area of the merged footprint's new ground (the merged footprint minus the two
// pieces' footprints) that lies inside another name's footprint q.
func groundOverlap(merged, pa, pb, q [][2]float64) float64 {
	region := [][][2]float64{merged}
	for _, cover := range [][][2]float64{pa, pb} {
		var next [][][2]float64
		for _, r := range region {
			next = append(next, convexMinus(r, cover)...)
		}
		region = next
	}
	total := 0.0
	for _, r := range region {
		total += polyArea2(convexIntersect(r, q))
	}
	return total
}

// placeOf builds the merged zone's place: the first member's name, label and origin, the hull's
// planes, the vertex mean as centroid (the zone's hull centre), and the hull's XY footprint.
func placeOf(c *mergeCluster, places []packPlace) packPlace {
	first := places[c.idx[0]]
	if len(c.idx) == 1 {
		return first
	}
	var mean [3]float64
	verts := models.HullVertices(c.planes)
	for _, v := range verts {
		for k := 0; k < 3; k++ {
			mean[k] += v[k]
		}
	}
	for k := 0; k < 3; k++ {
		mean[k] /= float64(len(verts))
	}
	for k := range mean {
		mean[k] = unsignedZero(mean[k])
	}
	foot := make([][2]float64, len(c.foot))
	for i, p := range c.foot {
		foot[i] = [2]float64{unsignedZero(p[0]), unsignedZero(p[1])}
	}
	return packPlace{
		Name:      first.Name,
		Label:     first.Label,
		Origin:    first.Origin,
		Planes:    c.planes,
		Centroid:  mean,
		Footprint: foot,
	}
}

// hullFacePlanes returns the outward face planes ([nx, ny, nz, d], inside iff n·p <= d) of the
// convex hull of pts: every plane through three points with all the others on one side. ok is false
// when the points do not enclose a volume (fewer than four, or all coplanar) or exceed maxHullPoints.
// The scan is exhaustive, so the result is exact up to the tolerance eps, which scales with the
// coordinates (float32 plane data carries about seven digits).
func hullFacePlanes(pts [][3]float64) ([][4]float64, bool) {
	pts = distinctVertices(pts)
	if len(pts) < 4 || len(pts) > maxHullPoints {
		return nil, false
	}
	scale := 1.0
	for _, p := range pts {
		for k := 0; k < 3; k++ {
			scale = math.Max(scale, math.Abs(p[k]))
		}
	}
	eps := 1e-4 * scale
	var planes [][4]float64
	volume := false
	for i := 0; i < len(pts); i++ {
		for j := i + 1; j < len(pts); j++ {
			for k := j + 1; k < len(pts); k++ {
				u := sub3(pts[j], pts[i])
				v := sub3(pts[k], pts[i])
				n := cross3f(u, v)
				l := math.Sqrt(dot3f(n, n))
				if l <= 1e-9*scale*scale {
					continue
				}
				n = [3]float64{n[0] / l, n[1] / l, n[2] / l}
				d := dot3f(n, pts[i])
				maxS, minS := math.Inf(-1), math.Inf(1)
				for _, p := range pts {
					s := dot3f(n, p) - d
					maxS = math.Max(maxS, s)
					minS = math.Min(minS, s)
				}
				if maxS-minS > eps {
					volume = true
				}
				switch {
				case maxS <= eps:
					planes = addPlane(planes, [4]float64{n[0], n[1], n[2], d}, eps)
				case minS >= -eps:
					planes = addPlane(planes, [4]float64{-n[0], -n[1], -n[2], -d}, eps)
				}
			}
		}
	}
	if !volume || len(planes) < 4 {
		return nil, false
	}
	return planes, true
}

// addPlane appends q unless an equal plane (same normal, same offset within eps) is there.
func addPlane(planes [][4]float64, q [4]float64, eps float64) [][4]float64 {
	for _, p := range planes {
		if math.Abs(p[0]-q[0]) < 1e-6 && math.Abs(p[1]-q[1]) < 1e-6 && math.Abs(p[2]-q[2]) < 1e-6 && math.Abs(p[3]-q[3]) <= eps {
			return planes
		}
	}
	for k := range q {
		q[k] = unsignedZero(q[k])
	}
	return append(planes, q)
}

// unsignedZero maps -0 to 0, so the JSON of a hull does not depend on the sign a negated zero took.
func unsignedZero(v float64) float64 {
	if v == 0 {
		return 0
	}
	return v
}

// distinctVertices drops repeated points (within 1e-3 units) and sorts the rest, so the hull input is
// deterministic whatever order the pieces arrive in.
func distinctVertices(pts [][3]float64) [][3]float64 {
	s := append([][3]float64(nil), pts...)
	sort.Slice(s, func(i, j int) bool {
		for k := 0; k < 3; k++ {
			if s[i][k] != s[j][k] {
				return s[i][k] < s[j][k]
			}
		}
		return false
	})
	out := s[:0]
	for _, p := range s {
		if len(out) > 0 {
			last := out[len(out)-1]
			if math.Abs(p[0]-last[0]) < 1e-3 && math.Abs(p[1]-last[1]) < 1e-3 && math.Abs(p[2]-last[2]) < 1e-3 {
				continue
			}
		}
		out = append(out, p)
	}
	return out
}

func zRangeOf(pts [][3]float64) (lo, hi float64) {
	lo, hi = pts[0][2], pts[0][2]
	for _, p := range pts[1:] {
		lo = math.Min(lo, p[2])
		hi = math.Max(hi, p[2])
	}
	return lo, hi
}

func mergeIdx(a, b []int) []int {
	out := append(append([]int(nil), a...), b...)
	sort.Ints(out)
	return out
}

func sub3(a, b [3]float64) [3]float64 { return [3]float64{a[0] - b[0], a[1] - b[1], a[2] - b[2]} }

func dot3f(a, b [3]float64) float64 { return a[0]*b[0] + a[1]*b[1] + a[2]*b[2] }

func cross3f(a, b [3]float64) [3]float64 {
	return [3]float64{a[1]*b[2] - a[2]*b[1], a[2]*b[0] - a[0]*b[2], a[0]*b[1] - a[1]*b[0]}
}

// polyArea2 is the absolute shoelace area of a 2D outline (0 for fewer than three points).
func polyArea2(poly [][2]float64) float64 {
	if len(poly) < 3 {
		return 0
	}
	s := 0.0
	for i := range poly {
		a, b := poly[i], poly[(i+1)%len(poly)]
		s += a[0]*b[1] - b[0]*a[1]
	}
	return math.Abs(s) / 2
}

// convexIntersect clips the convex counter-clockwise polygon a by the convex counter-clockwise b
// (Sutherland–Hodgman, one edge of b at a time). The result is convex; nil when they do not overlap.
func convexIntersect(a, b [][2]float64) [][2]float64 {
	out := a
	for i := range b {
		if len(out) < 3 {
			return nil
		}
		out = clipHalf(out, b[i], b[(i+1)%len(b)], true)
	}
	if len(out) < 3 {
		return nil
	}
	return out
}

// convexMinus returns a minus b as disjoint convex pieces (both convex, counter-clockwise): each
// edge of b in turn cuts off the part of what remains that lies outside it.
func convexMinus(a, b [][2]float64) [][][2]float64 {
	var pieces [][][2]float64
	rest := a
	for i := range b {
		if len(rest) < 3 {
			break
		}
		p, q := b[i], b[(i+1)%len(b)]
		if out := clipHalf(rest, p, q, false); len(out) >= 3 && polyArea2(out) > 0 {
			pieces = append(pieces, out)
		}
		rest = clipHalf(rest, p, q, true)
	}
	return pieces
}

// clipHalf keeps the part of poly on the left of the directed line p→q (keepLeft) or on its right
// (!keepLeft), clipping the boundary at the line.
func clipHalf(poly [][2]float64, p, q [2]float64, keepLeft bool) [][2]float64 {
	side := func(x [2]float64) float64 {
		s := (q[0]-p[0])*(x[1]-p[1]) - (q[1]-p[1])*(x[0]-p[0])
		if keepLeft {
			return s
		}
		return -s
	}
	var out [][2]float64
	for i := range poly {
		cur := poly[i]
		nxt := poly[(i+1)%len(poly)]
		sc, sn := side(cur), side(nxt)
		if sc >= 0 {
			out = append(out, cur)
		}
		if (sc > 0 && sn < 0) || (sc < 0 && sn > 0) {
			t := sc / (sc - sn)
			out = append(out, [2]float64{cur[0] + t*(nxt[0]-cur[0]), cur[1] + t*(nxt[1]-cur[1])})
		}
	}
	return out
}
