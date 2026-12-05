package mappack

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/source2"
)

// TestExtractWorldCollisionRoundTrip extracts de_cache's world collision from
// the local install, reads the SWC1 cache back, and checks the reloaded
// meshes are byte-for-byte what a fresh decode produced (nothing lost in
// WriteMeshes/ReadMeshes). Skipped without a local CS2 install — CI never
// has one, so the synthetic fixtures carry the portable coverage.
func TestExtractWorldCollisionRoundTrip(t *testing.T) {
	cs2 := FindCS2("")
	if cs2 == "" {
		t.Skip("no local CS2 install found")
	}
	out := t.TempDir()
	path, stats, err := ExtractWorldCollision(cs2, "de_cache", out)
	if err != nil {
		t.Fatalf("ExtractWorldCollision: %v", err)
	}
	n := stats.Meshes
	// The mesh count is a property of the shipped map file, not of this
	// code — assert it is non-empty rather than pinning today's count
	// (a CS2 map update would otherwise fail an unrelated test).
	if n <= 0 {
		t.Fatalf("meshes = %d, want at least 1", n)
	}
	if st, err := os.Stat(path); err == nil {
		t.Logf("cache size %d bytes", st.Size())
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	loaded, err := source2.ReadMeshes(f)
	if err != nil {
		t.Fatalf("ReadMeshes: %v", err)
	}
	if len(loaded) != n {
		t.Fatalf("reloaded %d meshes, want %d", len(loaded), n)
	}
	fresh := freshWorldPhysicsMeshes(t, cs2)
	if len(fresh) != len(loaded) {
		t.Fatalf("fresh decode has %d meshes, cache has %d", len(fresh), len(loaded))
	}
	for i := range fresh {
		if at := fresh[i].Validate(); at >= 0 {
			t.Errorf("fresh mesh %d triangle %d indexes outside its vertices", i, at)
		}
		if !reflect.DeepEqual(fresh[i], loaded[i]) {
			t.Errorf("mesh %d changed across the SWC1 round trip: fresh %d verts/%d tris/%d nodes, cached %d/%d/%d",
				i, len(fresh[i].Vertices), len(fresh[i].Triangles), len(fresh[i].Nodes),
				len(loaded[i].Vertices), len(loaded[i].Triangles), len(loaded[i].Nodes))
		}
	}
}

// freshWorldPhysicsMeshes decodes de_cache's world_physics PHYS block
// straight from maps/de_cache.vpk — the reference the cache is compared
// against.
func freshWorldPhysicsMeshes(t *testing.T, cs2 string) []source2.Mesh {
	t.Helper()
	v, err := openVPK(filepath.Join(cs2, "maps", "de_cache.vpk"))
	if err != nil {
		t.Fatal(err)
	}
	defer v.close()
	data, found, err := v.read("maps/de_cache/world_physics.vmdl_c")
	if err != nil || !found {
		t.Fatalf("read world_physics.vmdl_c: found=%v err=%v", found, err)
	}
	blocks, err := source2.ParseResource(data)
	if err != nil {
		t.Fatal(err)
	}
	phys, ok := source2.FindBlock(blocks, "PHYS")
	if !ok {
		t.Fatal("no PHYS block")
	}
	kv, err := source2.Decode(phys)
	if err != nil {
		t.Fatal(err)
	}
	meshes, err := source2.PhysicsMeshes(kv)
	if err != nil {
		t.Fatal(err)
	}
	return meshes
}

// meshBounds is one cache's world-space bounding box (union of the meshes'
// own min/max).
func meshBounds(meshes []source2.Mesh) (lo, hi source2.Vec3) {
	first := true
	for _, m := range meshes {
		for k := 0; k < 3; k++ {
			if first || m.Min[k] < lo[k] {
				lo[k] = m.Min[k]
			}
			if first || m.Max[k] > hi[k] {
				hi[k] = m.Max[k]
			}
		}
		first = false
	}
	return lo, hi
}

// TestWorldCollisionMatchesRenderGeometry checks that the collision cache and
// the render cache of the same map describe ONE world space: both extractors
// write world-space positions, so their bounding boxes must agree map by map.
// This is the check the overview transform cannot do — an overview carries no
// world Z — and it pins the coordinate space the geometry waves read Z from.
// Skipped without a local CS2 install (CI never has one).
func TestWorldCollisionMatchesRenderGeometry(t *testing.T) {
	cs2 := FindCS2("")
	if cs2 == "" {
		t.Skip("no local CS2 install found")
	}
	out := t.TempDir()
	for _, name := range SupportedWorldCollisionMaps() {
		pPath, _, err := ExtractWorldCollision(cs2, name, out)
		if err != nil {
			t.Errorf("%s: worldcol: %v", name, err)
			continue
		}
		rPath, _, err := ExtractRenderGeometry(cs2, name, out)
		if err != nil {
			t.Errorf("%s: render: %v", name, err)
			continue
		}
		pMeshes := readMeshesFile(t, name, pPath)
		rMeshes := readMeshesFile(t, name, rPath)
		pLo, pHi := meshBounds(pMeshes)
		rLo, rHi := meshBounds(rMeshes)
		// Per axis: how much of the COLLISION extent the render extent
		// covers (1 = the rendered world contains the collision world on
		// that axis). This direction is the one that holds for content both
		// sides do not carry equally: the render cache includes the 3D
		// skybox (de_vertigo's render footprint is ~3× the collision one)
		// while collision can reach where nothing is drawn (de_overpass
		// reaches 448 units west of any rendered geometry; measured minimum
		// over the supported set is 0.83, de_overpass X). A wrong space —
		// offset, units, flipped axes — drops the coverage toward 0.
		cover := func(p0, p1, r0, r1 float32) float64 {
			span := float64(p1 - p0)
			if span <= 0 {
				return 0
			}
			lo, hi := max(p0, r0), min(p1, r1)
			if hi <= lo {
				return 0
			}
			return float64(hi-lo) / span
		}
		cx := cover(pLo[0], pHi[0], rLo[0], rHi[0])
		cy := cover(pLo[1], pHi[1], rLo[1], rHi[1])
		cz := cover(pLo[2], pHi[2], rLo[2], rHi[2])
		t.Logf("%s: physics [%.0f..%.0f, %.0f..%.0f, %.0f..%.0f] render [%.0f..%.0f, %.0f..%.0f, %.0f..%.0f] — render covers collision X %.2f, Y %.2f, Z %.2f",
			name,
			pLo[0], pHi[0], pLo[1], pHi[1], pLo[2], pHi[2],
			rLo[0], rHi[0], rLo[1], rHi[1], rLo[2], rHi[2],
			cx, cy, cz)
		if cx < 0.8 || cy < 0.8 {
			t.Errorf("%s: collision footprint is not in the render world space (coverage X %.2f, Y %.2f)", name, cx, cy)
		}
		if cz < 0.8 {
			t.Errorf("%s: collision Z range is not in the render world space (coverage %.2f)", name, cz)
		}
	}
}

// readMeshesFile loads one SWC1 cache from disk (both extractors write it).
func readMeshesFile(t *testing.T, mapName, path string) []source2.Mesh {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatalf("%s: %v", mapName, err)
	}
	defer func() { _ = f.Close() }()
	meshes, err := source2.ReadMeshes(f)
	if err != nil {
		t.Fatalf("%s: ReadMeshes(%s): %v", mapName, path, err)
	}
	return meshes
}
