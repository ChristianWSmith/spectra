package models

import (
	"encoding/json"
	"fmt"
	"math"
	"time"
)

// ZoneSet is a named, atomic collection of zones for ONE map (schema.sql zone_sets).
// Origin is 'extracted' (the game's zones for the map), 'user' (editable) or
// 'plugin' (read-only). Zones is empty in summaries (ListZoneSets).
type ZoneSet struct {
	ID        int64     `json:"id"`
	Name      string    `json:"name"`
	Map       string    `json:"map"`
	Origin    string    `json:"origin"`
	PluginID  string    `json:"pluginId"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
	// Edited is true when an extracted set has an override (its zones are the user's edit).
	Edited bool   `json:"edited"`
	Zones  []Zone `json:"zones"`
}

// Zone is one zone of a set. Polygon is the XY outline (counter-clockwise for extracted
// zones). Planes is the exact convex hull (outward; inside iff n·p <= d), set for extracted
// zones only. ZMin/ZMax bound a zone's height (nil = unbounded). Centroid is the hull centre
// a nearest-centroid fallback measures from; nil means the polygon's vertex mean.
type Zone struct {
	Name     string       `json:"name"`
	Label    string       `json:"label"`
	Polygon  [][2]float64 `json:"polygon"`
	ZMin     *float64     `json:"zMin,omitempty"`
	ZMax     *float64     `json:"zMax,omitempty"`
	Planes   [][4]float64 `json:"planes,omitempty"`
	Centroid *[3]float64  `json:"centroid,omitempty"`

	// badShape names a malformed polygon point, plane or centroid found while decoding JSON ("" when
	// none). It is never encoded; store.ValidateZoneSet refuses a zone that carries one.
	badShape string
}

// zoneShape is a zone as it arrives in JSON, with each array's length unchecked. Go decodes a
// short JSON array into a fixed-size one by zero-padding it, and drops the extra entries of a long
// one, so UnmarshalJSON reads the lengths here and records a malformed shape on the zone.
type zoneShape struct {
	Name     string      `json:"name"`
	Label    string      `json:"label"`
	Polygon  [][]float64 `json:"polygon"`
	ZMin     *float64    `json:"zMin,omitempty"`
	ZMax     *float64    `json:"zMax,omitempty"`
	Planes   [][]float64 `json:"planes,omitempty"`
	Centroid *[]float64  `json:"centroid,omitempty"`
}

// BadShape returns why the zone decoded from JSON is malformed (a polygon point, plane or centroid of
// the wrong length), or "" when it is not.
func (z Zone) BadShape() string { return z.badShape }

// UnmarshalJSON decodes a zone. A polygon point that is not two numbers, a plane that is not four,
// or a centroid that is not three is recorded (badShape) rather than padded or truncated; the store
// refuses such a zone (store.ValidateZoneSet), so the malformed shape never reaches ZoneAt.
func (z *Zone) UnmarshalJSON(b []byte) error {
	var w zoneShape
	if err := json.Unmarshal(b, &w); err != nil {
		return err
	}
	*z = Zone{Name: w.Name, Label: w.Label, ZMin: w.ZMin, ZMax: w.ZMax}
	z.Polygon = make([][2]float64, 0, len(w.Polygon))
	for i, p := range w.Polygon {
		if len(p) != 2 {
			z.badShape = fmt.Sprintf("outline point %d is not two numbers", i+1)
			return nil
		}
		z.Polygon = append(z.Polygon, [2]float64{p[0], p[1]})
	}
	if len(w.Planes) > 0 {
		z.Planes = make([][4]float64, 0, len(w.Planes))
	}
	for i, q := range w.Planes {
		if len(q) != 4 {
			z.badShape = fmt.Sprintf("plane %d is not four numbers", i+1)
			return nil
		}
		z.Planes = append(z.Planes, [4]float64{q[0], q[1], q[2], q[3]})
	}
	if w.Centroid != nil {
		c := *w.Centroid
		if len(c) != 3 {
			z.badShape = "centroid is not three numbers"
			return nil
		}
		z.Centroid = &[3]float64{c[0], c[1], c[2]}
	}
	return nil
}

// ZoneProbeUp is how far above a known z the point is tested: a player's feet are on the
// floor and a zone's hull starts at its floor. Mirrors zonefootprint.js ZONE_PROBE_UP.
const ZoneProbeUp = 8.0

// zonePlaneEps is the slack a point gets against a hull plane. Mirrors zonefootprint.js PLANE_EPS.
const zonePlaneEps = 0.5

// hullVertexTol is the slack when a plane-triple intersection is kept as a hull vertex.
const hullVertexTol = 1e-3

// HullVertices returns the vertices of the convex hull the planes bound: every intersection
// of three planes that satisfies all of them. Mirrors zonefootprint.js hullBoxVolume's search.
func HullVertices(planes [][4]float64) [][3]float64 {
	var verts [][3]float64
	n := len(planes)
	for i := 0; i < n; i++ {
		for j := i + 1; j < n; j++ {
			for k := j + 1; k < n; k++ {
				a, b, c := planes[i], planes[j], planes[k]
				bc := cross3(b, c)
				det := dot3(a[:3], bc[:])
				if math.Abs(det) < 1e-9 {
					continue
				}
				ca := cross3(c, a)
				ab := cross3(a, b)
				var p [3]float64
				for t := 0; t < 3; t++ {
					p[t] = (a[3]*bc[t] + b[3]*ca[t] + c[3]*ab[t]) / det
				}
				if allPlanesHold(planes, p) {
					verts = append(verts, p)
				}
			}
		}
	}
	return verts
}

// HullZRange returns the lowest and highest z over the hull's vertices; ok is false when the
// planes bound no volume.
func HullZRange(planes [][4]float64) (lo, hi float64, ok bool) {
	verts := HullVertices(planes)
	if len(verts) == 0 {
		return 0, 0, false
	}
	lo, hi = verts[0][2], verts[0][2]
	for _, v := range verts[1:] {
		lo = math.Min(lo, v[2])
		hi = math.Max(hi, v[2])
	}
	return lo, hi, true
}

func allPlanesHold(planes [][4]float64, p [3]float64) bool {
	for _, q := range planes {
		if dot3(q[:3], p[:]) > q[3]+hullVertexTol {
			return false
		}
	}
	return true
}

// hullBoxVolume is the bounding-box volume of a hull (zonefootprint.js hullBoxVolume).
func hullBoxVolume(planes [][4]float64) float64 {
	verts := HullVertices(planes)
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

func dot3(a, b []float64) float64 { return a[0]*b[0] + a[1]*b[1] + a[2]*b[2] }

func cross3(a, b [4]float64) [3]float64 {
	return [3]float64{a[1]*b[2] - a[2]*b[1], a[2]*b[0] - a[0]*b[2], a[0]*b[1] - a[1]*b[0]}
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
func zoneCentre(zn Zone) (cx, cy float64, cz *float64) {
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
func ZoneAt(zones []Zone, x, y float64, z *float64) (int, bool) {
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
func zRangeHolds(zn Zone, z *float64, hasZ bool) bool {
	if !hasZ || zn.ZMin == nil || zn.ZMax == nil {
		return true
	}
	return *z >= *zn.ZMin && *z <= *zn.ZMax
}

func finite(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) }
