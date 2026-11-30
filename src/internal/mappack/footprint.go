package mappack

import (
	"math"
	"sort"
)

// PlaneFootprint returns the 2D footprint of a convex volume given by its
// outward half-space planes (each [nx, ny, nz, d], inside iff n·p <= d): the
// convex hull of the volume's corners projected onto the XY plane, which is
// the top-down view the radar shows. The polygon is counter-clockwise, with
// no repeated corner and no closing point. A volume with no corners, or one
// whose projection has no area (a vertical sliver), yields nil.
//
// Corners are found by intersecting every triple of planes and keeping the
// intersections that satisfy all planes. Triples whose normals are (nearly)
// coplanar have no unique intersection and are skipped.
func PlaneFootprint(planes [][4]float64) [][2]float64 {
	if len(planes) < 4 {
		return nil
	}
	var pts [][2]float64
	for i := 0; i < len(planes); i++ {
		for j := i + 1; j < len(planes); j++ {
			for k := j + 1; k < len(planes); k++ {
				p, ok := intersectThree(planes[i], planes[j], planes[k])
				if !ok || !insideAll(planes, p) {
					continue
				}
				pts = append(pts, [2]float64{p[0], p[1]})
			}
		}
	}
	return convexHull2D(pts)
}

// intersectThree solves n_a·p = d_a, n_b·p = d_b, n_c·p = d_c by Cramer's
// rule. ok is false when the three normals are (nearly) linearly dependent.
func intersectThree(a, b, c [4]float64) (p [3]float64, ok bool) {
	det := a[0]*(b[1]*c[2]-b[2]*c[1]) - a[1]*(b[0]*c[2]-b[2]*c[0]) + a[2]*(b[0]*c[1]-b[1]*c[0])
	if math.Abs(det) < 1e-9 {
		return p, false
	}
	// Replace column k of the normal matrix with (d_a, d_b, d_c) per unknown.
	p[0] = (a[3]*(b[1]*c[2]-b[2]*c[1]) - a[1]*(b[3]*c[2]-b[2]*c[3]) + a[2]*(b[3]*c[1]-b[1]*c[3])) / det
	p[1] = (a[0]*(b[3]*c[2]-b[2]*c[3]) - a[3]*(b[0]*c[2]-b[2]*c[0]) + a[2]*(b[0]*c[3]-b[3]*c[0])) / det
	p[2] = (a[0]*(b[1]*c[3]-b[3]*c[1]) - a[1]*(b[0]*c[3]-b[3]*c[0]) + a[3]*(b[0]*c[1]-b[1]*c[0])) / det
	return p, true
}

// insideAll reports whether p satisfies n·p <= d for every plane, with a
// tolerance that scales with the plane offset (Hammer units reach the
// thousands; float32 plane data carries about seven digits).
func insideAll(planes [][4]float64, p [3]float64) bool {
	for _, pl := range planes {
		eps := 1e-4 * (1 + math.Abs(pl[3]))
		if pl[0]*p[0]+pl[1]*p[1]+pl[2]*p[2] > pl[3]+eps {
			return false
		}
	}
	return true
}

// convexHull2D is Andrew's monotone chain over the points, returning the
// hull counter-clockwise. Points closer than a tiny tolerance are merged,
// and fewer than three distinct hull corners yields nil.
func convexHull2D(pts [][2]float64) [][2]float64 {
	if len(pts) < 3 {
		return nil
	}
	sort.Slice(pts, func(i, j int) bool {
		if pts[i][0] != pts[j][0] {
			return pts[i][0] < pts[j][0]
		}
		return pts[i][1] < pts[j][1]
	})
	uniq := pts[:1]
	for _, p := range pts[1:] {
		last := uniq[len(uniq)-1]
		if math.Abs(p[0]-last[0]) > 1e-6 || math.Abs(p[1]-last[1]) > 1e-6 {
			uniq = append(uniq, p)
		}
	}
	if len(uniq) < 3 {
		return nil
	}
	cross := func(o, a, b [2]float64) float64 {
		return (a[0]-o[0])*(b[1]-o[1]) - (a[1]-o[1])*(b[0]-o[0])
	}
	hull := make([][2]float64, 0, 2*len(uniq))
	for _, p := range uniq {
		for len(hull) >= 2 && cross(hull[len(hull)-2], hull[len(hull)-1], p) <= 1e-9 {
			hull = hull[:len(hull)-1]
		}
		hull = append(hull, p)
	}
	lower := len(hull) + 1
	for i := len(uniq) - 2; i >= 0; i-- {
		p := uniq[i]
		for len(hull) >= lower && cross(hull[len(hull)-2], hull[len(hull)-1], p) <= 1e-9 {
			hull = hull[:len(hull)-1]
		}
		hull = append(hull, p)
	}
	hull = hull[:len(hull)-1]
	if len(hull) < 3 {
		return nil
	}
	return hull
}
