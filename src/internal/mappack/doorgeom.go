package mappack

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"

	"github.com/ChristianWSmith/spectra/internal/source2"
)

// Door geometry, served to the replay: the <map>.doors artifact (the
// asset extraction writes it beside the render cache — see
// mappack/render.go writeDoorArtifact; format contract
// source2.ReadDoors) projected to what the radar needs — each door's
// identity, its CLOSED lump pose, and its leaf's 2D footprint relative
// to the hinge. The meshes themselves are never served: the replay draws
// an outline, and the hull is a few points instead of a whole mesh blob.
//
// Wire format (GET /api/doorgeom/<map>):
//
//		{"doors":[{"c":<class>,"o":[x,y,z],"y":<closed yaw>,
//		           "p":[[dx,dy],…]},…]}
//
//	  - `o` is the hinge origin — the leaf's rotation centre, the same
//	    point encounter/doors.go rotates a query about — quantized to
//	    0.01 u.
//	  - `y` is the closed (lump) yaw the mesh was written at, degrees.
//	    A consumer places the leaf by rotating `p` about `o` by the delta
//	    between a DEMO-OBSERVED yaw and this value (the occluder's exact
//	    rule, encounter/doors.go matchTracks) — delta 0 = the closed pose,
//	    which is THE pose for every unknown: a demo with no timeline, a
//	    PVS gap, a destroyed door (render_policy.go's PVS-gap default).
//	  - `p` is the convex hull of the door's mesh vertices projected to
//	    XY, RELATIVE to `o` (so a yaw rotation is a pure spin about the
//	    origin), quantized to 0.01 u, counterclockwise in world XY. A
//	    door whose meshes carried no vertices is omitted — there is no
//	    honest leaf to draw.
//
// A map with no doors writes no artifact: the reader answers
// fs.ErrNotExist, which the route turns into 404 (the replay draws
// nothing — never a guessed leaf).
//
// NOTE: this is a READER of the artifact, deliberately separate from
// render.go (the writer): reading is the replay's path and must not
// grow a dependency on extraction.
const doorGeomRouteFileSuffix = ".doors"

// DoorGeometryJSON reads renderDir/<map>.doors and returns the wire
// document above. mapName must already be validated by the caller (the
// route's [a-z0-9_]+ rule — the same shape the artifact writer uses).
func DoorGeometryJSON(renderDir, mapName string) (json.RawMessage, error) {
	path := filepath.Join(renderDir, mapName+doorGeomRouteFileSuffix)
	f, err := os.Open(path) //nolint:gosec // mapName is the route's validated shape
	if err != nil {
		return nil, err // fs.ErrNotExist (no artifact) passes straight through
	}
	defer f.Close()
	geoms, err := source2.ReadDoors(f)
	if err != nil {
		return nil, fmt.Errorf("door geometry %s: %w", path, err)
	}
	type wireDoor struct {
		Class  string      `json:"c"`
		Origin [3]float64  `json:"o"`
		Yaw    float64     `json:"y"`
		Hull   [][]float64 `json:"p"`
	}
	doc := struct {
		Doors []wireDoor `json:"doors"`
	}{Doors: make([]wireDoor, 0, len(geoms))}
	for i := range geoms {
		g := &geoms[i]
		hull := doorHull(g.Meshes, g.Origin)
		if len(hull) < 3 {
			continue // no drawable footprint (see the file header)
		}
		doc.Doors = append(doc.Doors, wireDoor{
			Class: g.Class,
			Origin: [3]float64{
				round2(g.Origin[0]), round2(g.Origin[1]), round2(g.Origin[2]),
			},
			Yaw:  round2(g.Angles[1]), // the closed/lump yaw (Angles is pitch/yaw/roll)
			Hull: hull,
		})
	}
	raw, err := json.Marshal(doc)
	if err != nil {
		return nil, fmt.Errorf("door geometry %s: %w", path, err)
	}
	return raw, nil
}

// doorHull is the 2D convex hull (Andrew monotone chain) of the meshes'
// vertices projected to XY, expressed RELATIVE to the hinge origin,
// collinear vertices removed, quantized onto the 0.01 u grid the wire
// format stores. Fewer than three distinct points → nil (nothing to
// outline).
func doorHull(meshes []source2.Mesh, origin [3]float64) [][]float64 {
	type pt struct{ x, y float64 }
	pts := make([]pt, 0, 64)
	for i := range meshes {
		for _, v := range meshes[i].Vertices {
			pts = append(pts, pt{x: float64(v[0]) - origin[0], y: float64(v[1]) - origin[1]})
		}
	}
	if len(pts) < 3 {
		return nil
	}
	sort.Slice(pts, func(a, b int) bool {
		if pts[a].x != pts[b].x {
			return pts[a].x < pts[b].x
		}
		return pts[a].y < pts[b].y
	})
	cross := func(o, a, b pt) float64 {
		return (a.x-o.x)*(b.y-o.y) - (a.y-o.y)*(b.x-o.x)
	}
	hull := make([]pt, 0, len(pts))
	for _, p := range pts { // lower hull
		for len(hull) >= 2 && cross(hull[len(hull)-2], hull[len(hull)-1], p) <= 0 {
			hull = hull[:len(hull)-1]
		}
		hull = append(hull, p)
	}
	lower := len(hull) + 1
	for i := len(pts) - 1; i >= 0; i-- { // upper hull
		p := pts[i]
		for len(hull) >= lower && cross(hull[len(hull)-2], hull[len(hull)-1], p) <= 0 {
			hull = hull[:len(hull)-1]
		}
		hull = append(hull, p)
	}
	hull = hull[:len(hull)-1] // last point closes onto the first
	if len(hull) < 3 {
		return nil
	}
	out := make([][]float64, len(hull))
	for i, p := range hull {
		out[i] = []float64{round2(p.x), round2(p.y)}
	}
	return out
}

// round2 rounds onto the 0.01 grid the wire format stores (the same
// quantize-for-display reasoning as the sidecar streams: sub-pixel at
// any radar zoom, and no float64 decimal tail in the document).
func round2(v float64) float64 { return math.Round(v*100) / 100 }
