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
	"image"
	"math"
	"os"
	"path/filepath"
	"sort"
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

// TestElevationHarnessStats reports the fragmentation profile of the
// derivation over a map (DEV harness): cells, components, rectangles,
// component-size histogram, distinct threshold sets, multi-pair cells.
func TestElevationHarnessStats(t *testing.T) {
	if os.Getenv("SPECTRA_ELEV_HARNESS") == "" {
		t.Skip("dev harness")
	}
	mapName := os.Getenv("SPECTRA_ELEV_MAP")
	if mapName == "" {
		mapName = "de_nuke"
	}
	cs2 := FindCS2("")
	meshes, err := loadWorldCollision(cs2, mapName)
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
	ov, oerr := readOverview(v, mapName)
	if oerr != nil {
		t.Fatal(oerr)
	}
	v.close()
	rw, rh := 1024, 1024
	if f, e := os.Open(filepath.Join(os.Getenv("XDG_DATA_HOME"), "spectra", "maps", mapName, "radar.png")); e == nil {
		if img, _, derr := image.Decode(f); derr == nil {
			rw, rh = img.Bounds().Dx(), img.Bounds().Dy()
		}
		f.Close()
	}
	x0, y0 := float64(merged.Min[0]), float64(merged.Min[1])
	x1, y1 := float64(merged.Max[0]), float64(merged.Max[1])
	if ov != nil && rw > 0 && rh > 0 {
		ox0, oy0 := ov.PosX, ov.PosY-float64(rh)*ov.Scale
		ox1, oy1 := ov.PosX+float64(rw)*ov.Scale, ov.PosY
		x0, y0 = math.Max(x0, ox0), math.Max(y0, oy0)
		x1, y1 = math.Min(x1, ox1), math.Min(y1, oy1)
	}
	gx0, gy0 := int(math.Floor(x0/elevPitch)), int(math.Floor(y0/elevPitch))
	gx1, gy1 := int(math.Ceil(x1/elevPitch))-1, int(math.Ceil(y1/elevPitch))-1

	type cellKey struct{ gx, gy, ref, above, scope int }
	present := map[cellKey]bool{}
	var scopes []elevScope
	cellsXY := map[[2]int]int{} // grid pos -> pair count
	totalPairs := 0
	for gy := gy0; gy <= gy1; gy++ {
		for gx := gx0; gx <= gx1; gx++ {
			cx := (float64(gx) + 0.5) * elevPitch
			cy := (float64(gy) + 0.5) * elevPitch
			levels := elevCellLevels(bvh, &merged, cx, cy, zTop, zBot)
			pairs := elevPickPairs(levels, ov)
			if len(pairs) > 0 {
				cellsXY[[2]int{gx, gy}] = len(pairs)
			}
			for _, pair := range pairs {
				totalPairs++
				hi, lo := pair[0], pair[1]
				ref := quantize8(math.Round((hi + lo) / 2))
				half := math.Round((hi - lo) / 2)
				above := quantize8(half - elevHeadroom)
				if above < 1 {
					continue
				}
				for si := range elevScopesFor(ov, hi, lo, &scopes) {
					present[cellKey{gx, gy, ref, above, si}] = true
				}
			}
		}
	}
	// components
	visited := map[cellKey]bool{}
	var sizes []int
	rectTotal := 0
	for c := range present {
		if visited[c] {
			continue
		}
		var comp []elevCell
		queue := []elevCell{{gx: c.gx, gy: c.gy, ref: c.ref, above: c.above, scope: c.scope}}
		visited[c] = true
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
				queue = append(queue, elevCell{gx: neigh.gx, gy: neigh.gy, ref: neigh.ref, above: neigh.above, scope: neigh.scope})
			}
		}
		sizes = append(sizes, len(comp))
		rectTotal += len(elevRectangles(comp, scopes))
	}
	sort.Ints(sizes)
	// distinct threshold sets
	thr := map[[2]int]bool{}
	for c := range present {
		thr[[2]int{c.ref, c.above}] = true
	}
	// multi-pair cells
	multi := 0
	for _, n := range cellsXY {
		if n > 1 {
			multi++
		}
	}
	hist := map[int]int{}
	for _, s := range sizes {
		b := 1
		for b*2 <= s {
			b *= 2
		}
		hist[b]++
	}
	t.Logf("%s: grid %dx%d, cells-with-pairs=%d (multi=%d), totalPairs=%d, keycells=%d, distinct thresholds=%d", mapName, gx1-gx0+1, gy1-gy0+1, len(cellsXY), multi, totalPairs, len(present), len(thr))
	t.Logf("  components=%d rects=%d, size histogram:", len(sizes), rectTotal)
	for _, b := range []int{1, 2, 4, 8, 16, 32, 64, 128, 256, 512, 1024} {
		if hist[b] > 0 {
			t.Logf("    [%d..%d): %d", b, b*2, hist[b])
		}
	}
	if len(sizes) > 0 {
		t.Logf("  min=%d median=%d p90=%d max=%d", sizes[0], sizes[len(sizes)/2], sizes[len(sizes)*9/10], sizes[len(sizes)-1])
	}
}

// TestElevationHarnessShapes classifies component shapes (DEV harness):
// bbox fill ratio, min side, cells, and the thresholds of the largest.
func TestElevationHarnessShapes(t *testing.T) {
	if os.Getenv("SPECTRA_ELEV_HARNESS") == "" {
		t.Skip("dev harness")
	}
	mapName := os.Getenv("SPECTRA_ELEV_MAP")
	if mapName == "" {
		mapName = "de_nuke"
	}
	cs2 := FindCS2("")
	meshes, err := loadWorldCollision(cs2, mapName)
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
	ov, oerr := readOverview(v, mapName)
	if oerr != nil {
		t.Fatal(oerr)
	}
	v.close()
	x0, y0 := float64(merged.Min[0]), float64(merged.Min[1])
	x1, y1 := float64(merged.Max[0]), float64(merged.Max[1])
	if ov != nil {
		ox0, oy0 := ov.PosX, ov.PosY-float64(1024)*ov.Scale
		ox1, oy1 := ov.PosX+float64(1024)*ov.Scale, ov.PosY
		x0, y0 = math.Max(x0, ox0), math.Max(y0, oy0)
		x1, y1 = math.Min(x1, ox1), math.Min(y1, oy1)
	}
	gx0, gy0 := int(math.Floor(x0/elevPitch)), int(math.Floor(y0/elevPitch))
	gx1, gy1 := int(math.Ceil(x1/elevPitch))-1, int(math.Ceil(y1/elevPitch))-1
	type cellKey struct{ gx, gy, ref, above, scope int }
	present := map[cellKey]bool{}
	var scopes []elevScope
	for gy := gy0; gy <= gy1; gy++ {
		for gx := gx0; gx <= gx1; gx++ {
			cx := (float64(gx) + 0.5) * elevPitch
			cy := (float64(gy) + 0.5) * elevPitch
			for _, pair := range elevPickPairs(elevCellLevels(bvh, &merged, cx, cy, zTop, zBot), ov) {
				hi, lo := pair[0], pair[1]
				ref := quantize8(math.Round((hi + lo) / 2))
				above := quantize8(math.Round((hi-lo)/2) - elevHeadroom)
				if above < 1 {
					continue
				}
				for si := range elevScopesFor(ov, hi, lo, &scopes) {
					present[cellKey{gx, gy, ref, above, si}] = true
				}
			}
		}
	}
	visited := map[cellKey]bool{}
	type comp struct {
		cells, bw, bh int
		ref, above    int
		mnx, mny      int
	}
	var comps []comp
	for c := range present {
		if visited[c] {
			continue
		}
		var list []cellKey
		queue := []cellKey{c}
		visited[c] = true
		for len(queue) > 0 {
			n := queue[0]
			queue = queue[1:]
			list = append(list, n)
			for _, d := range [][2]int{{1, 0}, {-1, 0}, {0, 1}, {0, -1}} {
				neigh := cellKey{n.gx + d[0], n.gy + d[1], n.ref, n.above, n.scope}
				if !present[neigh] || visited[neigh] {
					continue
				}
				visited[neigh] = true
				queue = append(queue, neigh)
			}
		}
		mnx, mxx, mny, mxy := 1<<30, -1<<30, 1<<30, -1<<30
		for _, k := range list {
			mnx = min(mnx, k.gx)
			mxx = max(mxx, k.gx)
			mny = min(mny, k.gy)
			mxy = max(mxy, k.gy)
		}
		comps = append(comps, comp{cells: len(list), bw: mxx - mnx + 1, bh: mxy - mny + 1, ref: c.ref, above: c.above, mnx: mnx, mny: mny})
	}
	// shape classification among comps that PASS current filters
	pass := 0
	var fillLow, diagonal int
	var big []comp
	for _, c := range comps {
		if c.cells < elevMinCells || c.bw*elevPitch < int(elevMinSide) || c.bh*elevPitch < int(elevMinSide) {
			continue
		}
		pass++
		fill := float64(c.cells) / float64(c.bw*c.bh)
		if fill < 0.5 {
			fillLow++
		}
		// diagonal-ish: thin in BOTH rotated senses approx: cells small vs perimeter
		if fill < 0.35 && c.bw > 4 && c.bh > 4 {
			diagonal++
		}
		big = append(big, c)
	}
	sort.Slice(big, func(i, j int) bool { return big[i].cells > big[j].cells })
	t.Logf("%s: comps=%d pass-filters=%d fill<0.5=%d fill<0.35&both>4=%d", mapName, len(comps), pass, fillLow, diagonal)
	for i, c := range big {
		if i >= 15 {
			break
		}
		cxw := (float64(c.mnx) + float64(c.bw)/2) * elevPitch
		cyw := (float64(c.mny) + float64(c.bh)/2) * elevPitch
		lv := elevCellLevels(bvh, &merged, cxw, cyw, zTop, zBot)
		t.Logf("  big#%d cells=%d bbox=%dx%d fill=%.2f ref=%d above=%d origin=(%d,%d) c=(%.0f,%.0f) levels=%v", i, c.cells, c.bw, c.bh, float64(c.cells)/float64(c.bw*c.bh), c.ref, c.above, c.mnx, c.mny, cxw, cyw, lv)
	}
}
