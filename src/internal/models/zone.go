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
	// Name is the game's place key for an extracted zone — for a duplicated key only the member
	// nearest the map center keeps it, the others are renamed with a direction prefix at
	// extraction; a user or plugin zone is named by its Label (the store writes Name = Label), so a
	// bundle and a plugin carry the label alone.
	Name    string       `json:"name,omitempty"`
	Label   string       `json:"label"`
	Polygon [][2]float64 `json:"polygon"`
	ZMin    *float64     `json:"zMin,omitempty"`
	ZMax    *float64     `json:"zMax,omitempty"`
	Planes  [][4]float64 `json:"planes,omitempty"`
	// HullZMin/HullZMax are the height span of the game hull (HullZRange over Planes), set by the
	// zone read for a hull zone; nil for an outline zone. The zone editor reads them, never re-solves.
	HullZMin *float64    `json:"hullZMin,omitempty"`
	HullZMax *float64    `json:"hullZMax,omitempty"`
	Centroid *[3]float64 `json:"centroid,omitempty"`

	// badShape names a malformed polygon point, plane or centroid found while decoding JSON ("" when
	// none). It is never encoded; store.ValidateZoneSet refuses a zone that carries one.
	badShape string
}

// EventZoneSrc names which table an event-zone linkage's Seq points into
// (schema.sql event_zones). The two sources cannot share a seq space: an event's
// seq is its insert order in events, while a utility row's seq is the post-sort
// slice index store.ReplaceUtility writes (internal/analytics/utility.go), so
// src + seq is the key, never seq alone.
const (
	EventZoneSrcEvent   = "event"
	EventZoneSrcUtility = "utility"
)

// EventZoneRole names which party of the row a linkage describes: attacker and
// victim for an event (one row can need both — a kill is a kill and a death),
// throw and det for a utility row (one row carries both).
const (
	EventZoneRoleAttacker = "attacker"
	EventZoneRoleVictim   = "victim"
	EventZoneRoleThrow    = "throw"
	EventZoneRoleDet      = "det"
)

// EventZone is one zone-event linkage (schema.sql event_zones): the zone the
// named party of one stored event or grenade row sits in, resolved against the
// map's ACTIVE zone set at analyze time (analytics.ComputeContextDeferCareer) and never at read
// time. Zone is the resolved zone's label; ZoneKey is its position in the
// effective set — the unique-within-a-fingerprint discriminator, because a set
// may repeat a zone name. ZoneKey < 0 (with Zone "") is the honest unknown: no
// zone set for the map, or no stored position for the party — never a guess.
type EventZone struct {
	MatchID int64  `json:"matchId"`
	Src     string `json:"src"`
	Seq     int    `json:"seq"`
	Role    string `json:"role"`
	Zone    string `json:"zone"`
	ZoneKey int    `json:"zoneKey"`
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
// refuses such a zone (store.ValidateZoneSet), so the malformed shape never reaches zones.ZoneAt.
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

func dot3(a, b []float64) float64 { return a[0]*b[0] + a[1]*b[1] + a[2]*b[2] }

func cross3(a, b [4]float64) [3]float64 {
	return [3]float64{a[1]*b[2] - a[2]*b[1], a[2]*b[0] - a[0]*b[2], a[0]*b[1] - a[1]*b[0]}
}
