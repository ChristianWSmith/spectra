package mappack

// The ladder-span derivation shared by the meshlab lab and the island
// cull (`cs2find marchzones`): the render geometry's ladder-material
// triangles clustered into climbable spans. Extracted from meshlab's
// loadLadderSpans (one canonical way) so the zone march can be
// ladder-aware without a second decoder — see CS2.md "Ladder
// identification via RENDER materials" for the signal itself.
//
// Best-effort by contract: a missing install, sidecar or render cache
// degrades to a non-empty error string and zero spans, never a failure.

import (
	"math"
	"os"
	"path/filepath"
	"sort"

	"github.com/ChristianWSmith/spectra/internal/data"
	"github.com/ChristianWSmith/spectra/internal/elevzone"
	"github.com/ChristianWSmith/spectra/internal/source2"
)

// deriveLadderSpans returns the map's ladder candidates (empty + a
// reportable reason when the data is unavailable): the .render/.render.mats
// sidecar pair says which material each render triangle carries, and the
// material's own compiled declaration (PhysicsSurfaceProperties=ladder) —
// never a name guess — says it is climbable. Triangles cluster into spans
// (shared 128-unit XY buckets, transitively unioned) whose footprint + z
// range feed the ladder-touch test.
func deriveLadderSpans(dt *devTool, mapName string) ([]elevzone.LadderSpan, string) {
	renderDir := data.RenderGeometryDir()
	renderPath := filepath.Join(renderDir, mapName+".render")
	table, mats, _, err := readMaterials(renderPath + ".mats")
	if err != nil {
		return nil, "material sidecar: " + err.Error()
	}
	f, err := os.Open(renderPath)
	if err != nil {
		return nil, "render geometry: " + err.Error()
	}
	// The render cache is MESH-ONLY (WriteMeshes, no hull section) — the
	// mesh-only reader is its reader (source2 worldcol.go contract).
	meshes, err := source2.ReadMeshes(f)
	_ = f.Close()
	if err != nil {
		return nil, "render geometry: " + err.Error()
	}
	// Which materials declare PhysicsSurfaceProperties=ladder. The
	// declaration may live in EITHER archive — a map-shipped ladder
	// material sits in the map's own VPK, shared props in pak01 — so the
	// reader is the chain readMaterialDecl documents: the map's archive
	// first, then the shared one. Resolving against pak01 alone (what this
	// derivation did before 2026-12-06) silently missed every map-local
	// ladder material: 9/10 maps name ladder materials in their
	// .render.mats sidecar, yet spans derived on only 3.
	cs2, cerr := devToolCS2Dir(dt.manual)
	if cerr != nil {
		return nil, "no CS2 install (material declarations unreadable)"
	}
	shared, err := openVPK(filepath.Join(cs2, "pak01_dir.vpk"))
	if err != nil {
		return nil, "shared archive: " + err.Error()
	}
	defer shared.close()
	var chain resourceReader = shared
	if mv, merr := openVPK(filepath.Join(cs2, "maps", mapName+".vpk")); merr == nil {
		defer mv.close()
		chain = chainedVPK{mv, shared}
	}
	ladderMat := make(map[uint16]bool)
	for i, name := range table {
		d := readMaterialDecl(chain, name)
		if d != nil && d.surfaceProp == "ladder" {
			ladderMat[uint16(i)] = true
		}
	}
	if len(ladderMat) == 0 {
		return nil, "no material in the sidecar declares PhysicsSurfaceProperties=ladder"
	}
	// Collect ladder triangles, then cluster them into spans: triangles
	// sharing a 128-unit XY bucket union (transitively) — one climbable
	// structure per cluster (the two Nuke clusters the CS2.md census
	// records fall out exactly).
	type tri struct{ x0, y0, x1, y1, z float64 }
	var tris []tri
	for mi := range meshes {
		if mi >= len(mats) {
			break
		}
		ids := mats[mi]
		m := &meshes[mi]
		for ti, t := range m.Triangles {
			if ti >= len(ids) || !ladderMat[ids[ti]] {
				continue
			}
			v0, v1, v2 := m.Vertices[t[0]], m.Vertices[t[1]], m.Vertices[t[2]]
			x0 := math.Min(float64(v0[0]), math.Min(float64(v1[0]), float64(v2[0])))
			x1 := math.Max(float64(v0[0]), math.Max(float64(v1[0]), float64(v2[0])))
			y0 := math.Min(float64(v0[1]), math.Min(float64(v1[1]), float64(v2[1])))
			y1 := math.Max(float64(v0[1]), math.Max(float64(v1[1]), float64(v2[1])))
			z := (float64(v0[2]) + float64(v1[2]) + float64(v2[2])) / 3
			tris = append(tris, tri{x0, y0, x1, y1, z})
		}
	}
	if len(tris) == 0 {
		return nil, "ladder materials declared but no triangles carry them"
	}
	const bucket = 128.0
	type cellKey struct{ cx, cy int32 }
	parent := make([]int32, len(tris))
	for i := range parent {
		parent[i] = int32(i)
	}
	find := func(x int32) int32 {
		for parent[x] != x {
			parent[x] = parent[parent[x]]
			x = parent[x]
		}
		return x
	}
	union := func(a, b int32) {
		ra, rb := find(a), find(b)
		if ra != rb {
			if ra < rb {
				parent[rb] = ra
			} else {
				parent[ra] = rb
			}
		}
	}
	owner := map[cellKey]int32{}
	for i, t := range tris {
		cx0 := int32(math.Floor(t.x0 / bucket))
		cx1 := int32(math.Floor(t.x1 / bucket))
		cy0 := int32(math.Floor(t.y0 / bucket))
		cy1 := int32(math.Floor(t.y1 / bucket))
		for cx := cx0; cx <= cx1; cx++ {
			for cy := cy0; cy <= cy1; cy++ {
				k := cellKey{cx, cy}
				if prev, ok := owner[k]; ok {
					union(prev, int32(i))
				} else {
					owner[k] = int32(i)
				}
			}
		}
	}
	type acc struct {
		x0, y0, x1, y1, zlo, zhi float64
		n                        int
	}
	groups := map[int32]*acc{}
	var order []int32
	for i, t := range tris {
		r := find(int32(i))
		a, ok := groups[r]
		if !ok {
			a = &acc{x0: t.x0, y0: t.y0, x1: t.x1, y1: t.y1,
				zlo: t.z, zhi: t.z}
			groups[r] = a
			order = append(order, r)
		}
		a.x0 = math.Min(a.x0, t.x0)
		a.y0 = math.Min(a.y0, t.y0)
		a.x1 = math.Max(a.x1, t.x1)
		a.y1 = math.Max(a.y1, t.y1)
		a.zlo = math.Min(a.zlo, t.z)
		a.zhi = math.Max(a.zhi, t.z)
		a.n++
	}
	sort.Slice(order, func(i, j int) bool {
		a, b := groups[order[i]], groups[order[j]]
		if a.x0 != b.x0 {
			return a.x0 < b.x0
		}
		return a.y0 < b.y0
	})
	var spans []elevzone.LadderSpan
	for _, r := range order {
		a := groups[r]
		spans = append(spans, elevzone.LadderSpan{
			MinX: a.x0, MinY: a.y0, MaxX: a.x1, MaxY: a.y1,
			ZBottom: a.zlo, ZTop: a.zhi,
		})
	}
	return spans, ""
}
