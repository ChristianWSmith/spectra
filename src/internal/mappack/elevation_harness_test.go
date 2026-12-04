package mappack

// DEV HARNESS (temporary — removed before commit): derives de_nuke's
// elevation regions against the real local CS2 install and writes a
// minimal data-dir meta.json so the frontend oracle
// (frontend/src/lib/nuke-elevation.test.js) can evaluate the DERIVED
// regions instead of the retired bundled copy.
//
// Skips unless SPECTRA_ELEV_HARNESS is set to the XDG data root to
// write into.

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/source2"
)

func TestElevationHarness(t *testing.T) {
	root := os.Getenv("SPECTRA_ELEV_HARNESS")
	if root == "" {
		t.Skip("dev harness: set SPECTRA_ELEV_HARNESS=<xdg-data-root>")
	}
	cs2 := FindCS2("")
	if cs2 == "" {
		t.Skip("no local CS2 install")
	}
	for _, mapName := range []string{"de_nuke", "de_inferno", "de_cache", "de_mirage", "de_dust2", "de_anubis", "de_train", "de_vertigo", "de_ancient", "de_overpass"} {
		meshes, err := loadWorldCollision(cs2, mapName)
		if err != nil {
			t.Fatalf("%s: %v", mapName, err)
		}
		pak := resolvePak(cs2)
		v, err := openVPK(pak)
		if err != nil {
			t.Fatalf("%s: %v", mapName, err)
		}
		ov, oerr := readOverview(v, mapName)
		if oerr != nil {
			t.Fatalf("%s: overview: %v", mapName, oerr)
		}
		rw, rh := 1024, 1024
		if raw, found, rerr := v.read(radarPrefix + mapName + radarSuffix); rerr == nil && found {
			if img, derr := decodeVTex(raw); derr == nil {
				rw, rh = img.Bounds().Dx(), img.Bounds().Dy()
			}
		}
		v.close()
		regions := DeriveElevationRegions(meshes, ov, rw, rh)
		t.Logf("%s: %d meshes, radar %dx%d, %d derived regions", mapName, len(meshes), rw, rh, len(regions))
		payload := struct {
			Regions []packRegion `json:"elevation_regions"`
		}{Regions: regions}
		raw, err := json.MarshalIndent(payload, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		dir := filepath.Join(root, "spectra", "maps", mapName)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "meta.json"), append(raw, '\n'), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// TestElevationHarnessProbe prints the vertical ray profile at the
// oracle's sample points (DEV harness).
func TestElevationHarnessProbe(t *testing.T) {
	if os.Getenv("SPECTRA_ELEV_HARNESS") == "" {
		t.Skip("dev harness: set SPECTRA_ELEV_HARNESS")
	}
	cs2 := FindCS2("")
	if cs2 == "" {
		t.Skip("no install")
	}
	meshes, err := loadWorldCollision(cs2, "de_nuke")
	if err != nil {
		t.Fatal(err)
	}
	merged, ok := mergeMeshes(meshes)
	if !ok {
		t.Fatal("no triangles")
	}
	bvh := source2.BuildBVH(&merged)
	pts := [][2]float64{
		{305.03125, -292.03125},   // rafter above north
		{352.033295, -331.067261}, // rafter below north
		{917.312317, -334.028625},
		{943.968689, -1317.96875},  // catwalk above south
		{337.112762, -1359.968628}, // catwalk below south
		{882.169617, -272.03064},   // catwalk below overhang
		{988, -300},
		{335, -947.8},
	}
	zTop, zBot := float64(merged.Max[2])+1, float64(merged.Min[2])-1
	for _, p := range pts {
		hits := bvh.VerticalHits(p[0], p[1], zTop, zBot)
		levels := elevRayLevels(bvh, &merged, p[0], p[1], zTop, zBot)
		var ps []string
		for _, pr := range elevPickPairs(levels, nil) {
			ps = append(ps, fmt.Sprintf("hi=%g lo=%g ref=%g above=%g", pr[0], pr[1],
				math.Round((pr[0]+pr[1])/2), math.Round((pr[0]-pr[1])/2)-elevHeadroom))
		}
		pair := "no pair: " + strings.Join(ps, " | ")
		t.Logf("point (%g, %g): %d hits, levels=%v, pair=%s", p[0], p[1], len(hits), levels, pair)
		for _, h := range hits {
			t.Logf("    hit z=%g nz=%+.3f", h.Z, triNormalZ(&merged, h.Tri))
		}
	}
}

// TestElevationHarnessCells prints, for every oracle sample, the sampled
// cell center, its ray levels, the picked pair and whether a region box
// claims the sample point (DEV harness).
func TestElevationHarnessCells(t *testing.T) {
	if os.Getenv("SPECTRA_ELEV_HARNESS") == "" {
		t.Skip("dev harness")
	}
	raw, err := os.ReadFile("/tmp/opencode/samples.json")
	if err != nil {
		t.Skip(err)
	}
	var samples []struct {
		Label string `json:"0"`
		Data  [5]any `json:"-"`
	}
	_ = samples
	var arr [][]any
	if err := json.Unmarshal(raw, &arr); err != nil {
		t.Fatal(err)
	}
	cs2 := FindCS2("")
	meshes, err := loadWorldCollision(cs2, "de_nuke")
	if err != nil {
		t.Fatal(err)
	}
	merged, _ := mergeMeshes(meshes)
	bvh := source2.BuildBVH(&merged)
	zTop, zBot := float64(merged.Max[2])+1, float64(merged.Min[2])-1
	for _, row := range arr {
		label := row[0].(string)
		x := row[1].(float64)
		y := row[2].(float64)
		gx, gy := int(math.Floor(x/elevPitch)), int(math.Floor(y/elevPitch))
		cx, cy := (float64(gx)+0.5)*elevPitch, (float64(gy)+0.5)*elevPitch
		// neighbourhood: how many cells in a 7x7 block carry each pair
		type pk struct{ ref, above int }
		counts := map[pk]int{}
		for dy := -3; dy <= 3; dy++ {
			for dx := -3; dx <= 3; dx++ {
				px := (float64(gx+dx) + 0.5) * elevPitch
				py := (float64(gy+dy) + 0.5) * elevPitch
				for _, pr := range elevPickPairs(elevCellLevels(bvh, &merged, px, py, zTop, zBot), nil) {
					r := int(math.Round((pr[0] + pr[1]) / 2))
					a := int(math.Round((pr[0]-pr[1])/2)) - elevHeadroom
					counts[pk{r, a}]++
				}
			}
		}
		levels := elevCellLevels(bvh, &merged, cx, cy, zTop, zBot)
		var ps []string
		for _, pr := range elevPickPairs(levels, nil) {
			ps = append(ps, fmt.Sprintf("hi=%g lo=%g ref=%g above=%g", pr[0], pr[1],
				math.Round((pr[0]+pr[1])/2), math.Round((pr[0]-pr[1])/2)-elevHeadroom))
		}
		pair := "no pair"
		if len(ps) > 0 {
			pair = "pairs " + strings.Join(ps, " | ")
		}
		t.Logf("%-28s sample(%.2f,%.2f) cell(%d,%d) c=(%.1f,%.1f) levels=%v %s | nbhd=%v", label, x, y, gx, gy, cx, cy, levels, pair, counts)
	}
}

// TestElevationHarnessComp floods the cell graph from seed keys and
// reports component size, bbox and the rectangles emitted (DEV harness).
func TestElevationHarnessComp(t *testing.T) {
	if os.Getenv("SPECTRA_ELEV_HARNESS") == "" {
		t.Skip("dev harness")
	}
	cs2 := FindCS2("")
	meshes, err := loadWorldCollision(cs2, "de_nuke")
	if err != nil {
		t.Fatal(err)
	}
	merged, _ := mergeMeshes(meshes)
	bvh := source2.BuildBVH(&merged)
	zTop, zBot := float64(merged.Max[2])+1, float64(merged.Min[2])-1
	v, verr := openVPK(filepath.Join(cs2, "pak01_dir.vpk"))
	if verr != nil {
		t.Fatal(verr)
	}
	ov, oerr := readOverview(v, "de_nuke")
	if oerr != nil {
		t.Fatal(oerr)
	}

	// replicate the derivation's cell scan over a window
	type cellKey struct{ gx, gy, ref, above, scope int }
	present := map[cellKey]bool{}
	var scopes []elevScope
	for gy := -60; gy <= -10; gy++ {
		for gx := 10; gx <= 70; gx++ {
			cx := (float64(gx) + 0.5) * elevPitch
			cy := (float64(gy) + 0.5) * elevPitch
			levels := elevCellLevels(bvh, &merged, cx, cy, zTop, zBot)
			for _, pair := range elevPickPairs(levels, ov) {
				hi, lo := pair[0], pair[1]
				ref := int(math.Round((hi + lo) / 2))
				half := int(math.Round((hi - lo) / 2))
				above := half - elevHeadroom
				if above < 1 {
					continue
				}
				for si := range elevScopesFor(ov, hi, lo, &scopes) {
					present[cellKey{gx, gy, ref, above, si}] = true
				}
			}
		}
	}
	seeds := []cellKey{{19, -19, -274, 138, 0}, {21, -52, 138, 62, 0}, {24, -35, 138, 62, 0}, {19, -19, -274, 138, 1}}
	visited := map[cellKey]bool{}
	for _, seed := range seeds {
		if !present[seed] {
			t.Logf("seed %v NOT present (scopes=%v)", seed, scopes)
			continue
		}
		if visited[seed] {
			continue
		}
		var comp []cellKey
		queue := []cellKey{seed}
		visited[seed] = true
		for len(queue) > 0 {
			n := queue[0]
			queue = queue[1:]
			comp = append(comp, n)
			for _, d := range [][2]int{{1, 0}, {-1, 0}, {0, 1}, {0, -1}} {
				neigh := cellKey{n.gx + d[0], n.gy + d[1], n.ref, n.above, n.scope}
				if !present[neigh] || visited[neigh] {
					continue
				}
				visited[neigh] = true
				queue = append(queue, neigh)
			}
		}
		x0, y0, x1, y1 := 1<<30, 1<<30, -1<<30, -1<<30
		for _, c := range comp {
			x0 = min(x0, c.gx)
			x1 = max(x1, c.gx)
			y0 = min(y0, c.gy)
			y1 = max(y1, c.gy)
		}
		ec := make([]elevCell, len(comp))
		for i, c := range comp {
			ec[i] = elevCell{gx: c.gx, gy: c.gy, ref: c.ref, above: c.above, scope: c.scope}
		}
		rects := elevRectangles(ec, scopes)
		t.Logf("seed %v: comp=%d cells bbox x[%d..%d] y[%d..%d] scope=%d -> %d rects", seed, len(comp), x0, x1, y0, y1, seed.scope, len(rects))
		for _, r := range rects {
			t.Logf("    rect x=%g y=%g w=%g h=%g ref=%g above=%g", r.X, r.Y, r.W, r.H, r.ReferenceZ, r.Above)
		}
	}
}
