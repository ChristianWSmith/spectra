// Package zones resolves a world point to a zone: the point-in-zone rule the frontend's
// zonefootprint.js zoneAt implements, kept byte-identical in Go so the shared vectors
// (models/testdata/zone_vectors.json) are the contract both implementations are checked
// against. Production code resolves HERE, at analyze time — analytics.ComputeContextProgress stores the
// result (store event_zones), so nothing resolves a zone at read time — and every consumer
// reads the stored linkage instead. Changing a constant or a rule here means changing
// zonefootprint.js to match.
package zones

import (
	"math"

	"github.com/ChristianWSmith/spectra/internal/models"
)

// ZoneProbeUp is how far above a known z the point is tested: a player's feet are on the
// floor and a zone's hull starts at its floor. Mirrors zonefootprint.js ZONE_PROBE_UP.
const ZoneProbeUp = 8.0

// zonePlaneEps is the slack a point gets against a hull plane. Mirrors zonefootprint.js PLANE_EPS.
const zonePlaneEps = 0.5

// hullBoxVolume is the bounding-box volume of a hull (zonefootprint.js hullBoxVolume).
func hullBoxVolume(planes [][4]float64) float64 {
	verts := models.HullVertices(planes)
	if len(verts) == 0 {
		return 0
	}
	var box [3]float64
	for t := 0; t < 3; t++ {
		lo, hi := verts[0][t], verts[0][t]
		for _, v := range verts[1:] {
			lo = math.Min(lo, v[t])
			hi = math.Max(hi, v[t])
		}
		box[t] = hi - lo
	}
	return box[0] * box[1] * box[2]
}

// polygonArea is the shoelace area (signed: positive for counter-clockwise).
func polygonArea(poly [][2]float64) float64 {
	s := 0.0
	for i := range poly {
		a := poly[i]
		b := poly[(i+1)%len(poly)]
		s += a[0]*b[1] - b[0]*a[1]
	}
	return s / 2
}

// containsXY reports whether (x, y) lies in the polygon. A convex outline (either winding)
// uses the edge half-plane test, like zonefootprint.js pointInConvex; any other outline uses
// even-odd ray casting.
func containsXY(poly [][2]float64, x, y float64) bool {
	if len(poly) < 3 {
		return false
	}
	if isConvex(poly) {
		sign := 1.0
		if polygonArea(poly) < 0 {
			sign = -1
		}
		for i := range poly {
			p := poly[i]
			q := poly[(i+1)%len(poly)]
			side := (q[0]-p[0])*(y-p[1]) - (q[1]-p[1])*(x-p[0])
			if sign*side < -1e-9 {
				return false
			}
		}
		return true
	}
	in := false
	for i, j := 0, len(poly)-1; i < len(poly); j, i = i, i+1 {
		pi, pj := poly[i], poly[j]
		if (pi[1] > y) != (pj[1] > y) && x < (pj[0]-pi[0])*(y-pi[1])/(pj[1]-pi[1])+pi[0] {
			in = !in
		}
	}
	return in
}

// isConvex reports whether every turn of the outline has the same sign.
func isConvex(poly [][2]float64) bool {
	pos, neg := false, false
	for i := range poly {
		a := poly[i]
		b := poly[(i+1)%len(poly)]
		c := poly[(i+2)%len(poly)]
		cr := (b[0]-a[0])*(c[1]-b[1]) - (b[1]-a[1])*(c[0]-b[0])
		if cr > 1e-12 {
			pos = true
		} else if cr < -1e-12 {
			neg = true
		}
	}
	return !pos || !neg
}

// zoneCentre is the point a nearest-centroid fallback measures from and its z (nil when unknown).
func zoneCentre(zn models.Zone) (cx, cy float64, cz *float64) {
	if zn.Centroid != nil {
		z := zn.Centroid[2]
		return zn.Centroid[0], zn.Centroid[1], &z
	}
	for _, p := range zn.Polygon {
		cx += p[0]
		cy += p[1]
	}
	n := float64(len(zn.Polygon))
	return cx / n, cy / n, nil
}

// ZoneAt names the zone a point stands in, mirroring zonefootprint.js zoneAt. It returns the
// index into zones; ok is false when no zone is found (no zones, or x/y not finite).
//
// With z known and any zone carrying planes, the point is tested at z+ZoneProbeUp against
// each zone's planes (a planeless zone is never inside, as in the JS). Otherwise the point is
// tested in 2D against each polygon, and a zone's z bounds (ZMin/ZMax, when both set) must
// also contain z. Several containing zones: the smallest (bounding-box volume for a hull, polygon
// area otherwise) wins, first wins ties. None: the zone with the nearest centroid, first wins ties.
func ZoneAt(zones []models.Zone, x, y float64, z *float64) (int, bool) {
	if !finite(x) || !finite(y) || len(zones) == 0 {
		return -1, false
	}
	hasZ := z != nil && finite(*z)
	var pz float64
	if hasZ {
		pz = *z + ZoneProbeUp
	}
	p3 := false
	if hasZ {
		for _, zn := range zones {
			if len(zn.Planes) > 0 {
				p3 = true
				break
			}
		}
	}
	best := -1
	bestSize := 0.0
	for i, zn := range zones {
		var inside bool
		if p3 {
			inside = len(zn.Planes) > 0
			for _, q := range zn.Planes {
				if !(q[0]*x+q[1]*y+q[2]*pz <= q[3]+zonePlaneEps) {
					inside = false
					break
				}
			}
		} else {
			inside = containsXY(zn.Polygon, x, y) && zRangeHolds(zn, z, hasZ)
		}
		if !inside {
			continue
		}
		size := math.Abs(polygonArea(zn.Polygon))
		if len(zn.Planes) > 0 {
			size = hullBoxVolume(zn.Planes)
		}
		if best < 0 || size < bestSize {
			best, bestSize = i, size
		}
	}
	if best >= 0 {
		return best, true
	}
	near := -1
	nd := math.Inf(1)
	for i, zn := range zones {
		cx, cy, cz := zoneCentre(zn)
		dz := 0.0
		if p3 && cz != nil {
			dz = pz - *cz
		}
		d := (x-cx)*(x-cx) + (y-cy)*(y-cy) + dz*dz
		if d < nd {
			near, nd = i, d
		}
	}
	return near, near >= 0
}

// zRangeHolds reports whether z lies in the zone's height bounds. Unbounded (either bound nil)
// or no z: true.
func zRangeHolds(zn models.Zone, z *float64, hasZ bool) bool {
	if !hasZ || zn.ZMin == nil || zn.ZMax == nil {
		return true
	}
	return *z >= *zn.ZMin && *z <= *zn.ZMax
}

func finite(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) }
