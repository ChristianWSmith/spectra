package elevzone

// Real-map geometry forensics: column z-profiles and face normals at the
// documented defect sites (the de_cache staircase floors and the de_nuke
// floor→ledge ramp near CT spawn). Runs only against the local worldcol
// caches (ELEVZONE_WORLDCOL or /tmp/opencode/elevzones); skips elsewhere
// and under -short. Evidence tool for the clearance-band semantics — the
// assertions live in the pinned tests.

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/source2"
)

func worldcolDir() string {
	if d := os.Getenv("ELEVZONE_WORLDCOL"); d != "" {
		return d
	}
	return "/tmp/opencode/elevzones"
}

func loadShapes(t *testing.T, name string) Input {
	t.Helper()
	if testing.Short() {
		t.Skip("short: real-map forensics skipped")
	}
	p := filepath.Join(worldcolDir(), name+".worldcol")
	f, err := os.Open(p)
	if err != nil {
		t.Skipf("no worldcol for %s at %s", name, p)
	}
	defer f.Close()
	meshes, hulls, err := source2.ReadShapes(f)
	if err != nil {
		t.Fatalf("read %s: %v", p, err)
	}
	return Input{Meshes: meshes, Hulls: hulls}
}

// columnProfile reports, per 4u slab from z0 to z1 at (x, y) with the
// probe's XY footprint, which meshes and hulls the slab touches — the
// vertical structure a clearance probe sees at that standing point.
func (a *Analysis) columnProfile(x, y, z0, z1 float64) string {
	out := ""
	for z := z0; z < z1; z += 4 {
		mn := [3]float64{x - PlayerWidth/2, y - PlayerWidth/2, z}
		mx := [3]float64{x + PlayerWidth/2, y + PlayerWidth/2, z + 4}
		var hits []string
		for i := range a.bvhs {
			b := a.bvhs[i]
			if b == nil {
				continue
			}
			if b.BoxHits(source2.Vec3{float32(mn[0]), float32(mn[1]), float32(mn[2])},
				source2.Vec3{float32(mx[0]), float32(mx[1]), float32(mx[2])}) {
				hits = append(hits, fmt.Sprintf("mesh%d", i))
			}
		}
		if a.hullHit(mn, mx) {
			hits = append(hits, "hull")
		}
		if len(hits) > 0 {
			out += fmt.Sprintf("    z %+.0f..%+.0f: %v\n", z-z0, z-z0+4, hits)
		}
	}
	if out == "" {
		out = "    (clear column)\n"
	}
	return out
}

// faceNormals lists walkable-plane faces (|nz| significant) of every mesh
// triangle whose XY projection contains (x, y) within [z0, z1] — what the
// floor/overhead structure at the standing point actually is.
func (a *Analysis) faceNormals(x, y, z0, z1 float64) string {
	out := ""
	for mi := range a.Meshes {
		m := &a.Meshes[mi]
		for ti := range m.Triangles {
			t := m.Triangles[ti]
			v0, v1, v2 := m.Vertices[t[0]], m.Vertices[t[1]], m.Vertices[t[2]]
			x0, y0, z0v := float64(v0[0]), float64(v0[1]), float64(v0[2])
			x1, y1, z1v := float64(v1[0]), float64(v1[1]), float64(v1[2])
			x2, y2, z2v := float64(v2[0]), float64(v2[1]), float64(v2[2])
			// XY bbox reject.
			if math.Min(x0, math.Min(x1, x2)) > x || math.Max(x0, math.Max(x1, x2)) < x ||
				math.Min(y0, math.Min(y1, y2)) > y || math.Max(y0, math.Max(y1, y2)) < y {
				continue
			}
			// Point in triangle (barycentric, closed).
			d := (y1-y2)*(x0-x2) + (x2-x1)*(y0-y2)
			if math.Abs(d) < 1e-9 {
				continue
			}
			a0 := ((y1-y2)*(x-x2) + (x2-x1)*(y-y2)) / d
			a1 := ((y2-y0)*(x-x2) + (x0-x2)*(y-y2)) / d
			a2 := 1 - a0 - a1
			if a0 < -1e-6 || a1 < -1e-6 || a2 < -1e-6 {
				continue
			}
			z := a0*z0v + a1*z1v + a2*z2v
			if z < z0 || z > z1 {
				continue
			}
			// Normal.
			ux, uy, uz := x1-x0, y1-y0, z1v-z0v
			vx, vy, vz := x2-x0, y2-y0, z2v-z0v
			nx, ny, nz := uy*vz-uz*vy, uz*vx-ux*vz, ux*vy-uy*vx
			l := math.Sqrt(nx*nx + ny*ny + nz*nz)
			if l == 0 {
				continue
			}
			out += fmt.Sprintf("    mesh%d tri%d z=%.1f normal=(%.2f,%.2f,%.2f)\n",
				mi, ti, z, nx/l, ny/l, nz/l)
		}
	}
	if out == "" {
		out = "    (no faces)\n"
	}
	return out
}

// TestCacheStairColumnForensics dumps the clearance column at the de_cache
// staircase floors documented from the layers report (cells whose ambiguity
// pair steps up the stair: floor 1613/1612 with treads 1694..1796).
func TestCacheStairColumnForensics(t *testing.T) {
	in := loadShapes(t, "de_cache")
	a := &Analysis{Meshes: in.Meshes, hulls: buildHullIndex(in.Hulls)}
	if err := a.buildWalkable(); err != nil {
		t.Fatal(err)
	}
	a.bvhs = make([]*source2.BVH, len(a.Meshes))
	for i := range a.Meshes {
		a.bvhs[i] = source2.BuildBVH(&a.Meshes[i])
	}
	cells := []struct {
		gx, gy int32
		z      float64
		why    string
	}{
		{-38, -48, 1613, "tread 1796 above, centred probe clear (reason='')"},
		{-39, -48, 1613, "tread 1796 above, centred probe mesh:3 (corner fit)"},
		{-39, -38, 1613, "tread 1746 above, centred probe mesh:3"},
		{-39, -33, 1613, "tread 1694 above, centred probe mesh:3"},
	}
	for _, c := range cells {
		x, y := (float64(c.gx)+0.5)*CellSize, (float64(c.gy)+0.5)*CellSize
		t.Logf("cell (%d,%d) world (%.0f,%.0f) floor z=%.0f — %s", c.gx, c.gy, x, y, c.z, c.why)
		t.Logf("  full column [z, z+54]:\n%s", a.columnProfile(x, y, c.z, c.z+54))
		t.Logf("  band-masked probe [z+18, z+54] hit=%v", a.probeRange(x, y, c.z+StepHeight, c.z+CrouchHeight))
		// Every placement: which pass, and the passing corner's column.
		for pi, off := range placementOffsets {
			px, py := x+off[0], y+off[1]
			r := a.probeReason(px, py, c.z)
			t.Logf("  placement %d (%+.0f,%+.0f): reason=%q", pi, off[0], off[1], r)
			if r == "" && pi > 0 {
				t.Logf("  PASSING corner column [z, z+54]:\n%s", a.columnProfile(px, py, c.z, c.z+54))
				// Does the UPPER cluster's surface plane cover this corner?
				t.Logf("  faces at corner in [z+60, z+200]:\n%s", a.faceNormals(px, py, c.z+60, c.z+200))
			}
		}
		t.Logf("  faces in column [z, z+200]:\n%s", a.faceNormals(x, y, c.z, c.z+200))
	}
}

// TestNukeLedgeRampColumnForensics dumps the de_nuke ramp where the floor
// (−416) climbs to the −352 ledge network (the CT-spawn ambiguity pair's
// upper cluster), and the ledge surface itself.
func TestNukeLedgeRampColumnForensics(t *testing.T) {
	in := loadShapes(t, "de_nuke")
	a := &Analysis{Meshes: in.Meshes, hulls: buildHullIndex(in.Hulls)}
	if err := a.buildWalkable(); err != nil {
		t.Fatal(err)
	}
	a.bvhs = make([]*source2.BVH, len(a.Meshes))
	for i := range a.Meshes {
		a.bvhs[i] = source2.BuildBVH(&a.Meshes[i])
	}
	sites := []struct {
		gx, gy int32
		z0     float64
		why    string
	}{
		{101, -34, -416, "ramp foot: floor −416 climbing to −352 at x1560..1640"},
		{102, -34, -352, "ramp head: the −352 ledge surface"},
		{202, -64, -352, "ledge interior near map east edge (3240,−1016)"},
		{103, -63, -420, "floor under the −352 network (1656,−1000)"},
	}
	for _, c := range sites {
		x, y := (float64(c.gx)+0.5)*CellSize, (float64(c.gy)+0.5)*CellSize
		t.Logf("cell (%d,%d) world (%.0f,%.0f) z0=%.0f — %s", c.gx, c.gy, x, y, c.z0, c.why)
		t.Logf("  full column [z0, z0+90]:\n%s", a.columnProfile(x, y, c.z0, c.z0+90))
		t.Logf("  faces in column [z0−90, z0+90]:\n%s", a.faceNormals(x, y, c.z0-90, c.z0+90))
		// Per placement: faces (any orientation) inside the step band
		// (z0, z0+18] at that point — the exact Fix A decision input.
		for pi, off := range placementOffsets {
			px, py := x+off[0], y+off[1]
			r := a.probeReason(px, py, c.z0)
			band := a.faceNormals(px, py, c.z0+0.02, c.z0+StepHeight)
			t.Logf("  placement %d (%+.0f,%+.0f): reason=%q band faces (z0+0.02..z0+18):\n%s",
				pi, off[0], off[1], r, band)
		}
	}
	// The walk-flood boundary crossing (layers parent chain: cell (137,−36)
	// → (136,−37) at z=−420): is there ANY geometry between the two nodes
	// that a real map-boundary clip would put there?
	cx, cy := 2192.0, -576.0
	t.Logf("boundary crossing midpoint world (%.0f,%.0f) z=−420", cx, cy)
	t.Logf("  tall column [−420, −300]:\n%s", a.columnProfile(cx, cy, -420, -300))
	t.Logf("  faces [−430, −280]:\n%s", a.faceNormals(cx, cy, -430, -280))
	t.Logf("  walk midpoint probe [−402,−366] hit=%v", a.probeHit(cx, cy, -420))
}
