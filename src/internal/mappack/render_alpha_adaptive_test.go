package mappack

import (
	"fmt"
	"image"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/source2"
)

// The adaptive composed-coverage sampler's pins: the Wilson math, the
// fixed-lattice early exits, the threshold-exact fallback, determinism,
// and — against a real install — the verdict-vector fidelity the owner
// ratified (the bench's exactly-3 conservative flips, named below).

// columnTexture builds a 64×64 alpha plane whose alpha depends only on
// the column: 255 iff pass(x), else 0 (ref 128 samples exactly pass(x)).
func columnTexture(pass func(x int) bool) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, 64, 64))
	for y := 0; y < 64; y++ {
		for x := 0; x < 64; x++ {
			a := byte(0)
			if pass(x) {
				a = 255
			}
			img.Pix[img.PixOffset(x, y)+3] = a
		}
	}
	return img
}

// adaptiveComposeTraces are synthetic coverage traces pinned against both
// compose paths (full-geometry quad over a 64×64 column texture, so the
// sample counts at strides 8/4/2 are exactly 64/256/1024):
//
//   - far-solid: the coarsest lattice (x ≡ 0 mod 8) sees 48/64 = 0.75,
//     Wilson(48, 64, 3) has lo > 0.5 → decided at stride 8; the estimate
//     (0.75 ≠ full-res 0.6875) proves it never rastered exactly.
//   - far-clear: the lattice sees 16/64 = 0.25, Wilson(16, 64, 3) has
//     hi < 0.5 → decided at stride 8 (again ≠ full-res: early exit).
//   - exactly-0.5: every level samples exactly 0.5, so the interval
//     straddles at all three levels and the compose falls through to the
//     exact raster — cov is exactly 0.5 (a DECIDED estimate is never
//     exactly 0.5, since excluding the threshold forces the proportion to
//     one side of it) and the threshold-inclusive verdict is solid. This
//     is the documented edge: an exactly-threshold material with balanced
//     samples is always answered exactly.
//   - straddle-clear: full-res 0.4375; levels sample 0.5 / 0.5 / 0.4375,
//     and Wilson(448, 1024, 3) has hi < 0.5 → decided at stride 2 with
//     exactly the full-res ratio — same side, same number.
//   - straddle-solid: full-res 0.5625; the coarse lattice sees 0.75,
//     lo > 0.5 → decided at stride 8 on the full-res side (estimate
//     0.75 ≠ full-res, again proving the early exit).
var adaptiveComposeTraces = []struct {
	name      string
	pass      func(x int) bool
	wantExact float64 // the full-resolution coverage
	wantAdapt float64 // the answer the adaptive compose must give
	wantSolid bool    // the verdict both paths must reach
}{
	{"far-solid exits on the coarsest lattice",
		func(x int) bool { return x%64 < 44 }, 44.0 / 64, 0.75, true},
	{"far-clear exits on the coarsest lattice",
		func(x int) bool { return x%64 < 12 }, 12.0 / 64, 0.25, false},
	{"exactly at the threshold falls through to the exact raster",
		func(x int) bool { return x%64 < 32 }, 0.5, 0.5, true},
	{"straddling clear resolves clear at the finest lattice",
		func(x int) bool { return x%32 < 14 }, 14.0 / 32, 14.0 / 32, false},
	{"straddling solid resolves solid on the coarse lattice",
		func(x int) bool { return x%32 < 18 }, 18.0 / 32, 0.75, true},
}

// TestWilsonInterval pins the interval the early exit is decided on —
// hand-computed Wilson score values at z = wilsonZ (the extreme cases are
// the ones the coarse levels actually decide with).
func TestWilsonInterval(t *testing.T) {
	cases := []struct {
		k, n   int
		lo, hi float64
	}{
		{0, 0, 0, 1}, // no samples: the vacuous interval
		{0, 16, 0, 0.36},
		{16, 16, 0.64, 1},
		{8, 16, 0.2, 0.8}, // a balanced sample straddles the threshold
	}
	for _, c := range cases {
		lo, hi := wilsonInterval(c.k, c.n, wilsonZ)
		if lo != c.lo || hi != c.hi {
			t.Errorf("wilsonInterval(%d, %d, %v) = (%v, %v), want (%v, %v)",
				c.k, c.n, wilsonZ, lo, hi, c.lo, c.hi)
		}
	}
}

// TestAdaptiveComposeSyntheticTraces pins the sampler on controlled
// coverage traces: the early exits land on the exact lattice proportions,
// the exactly-threshold trace falls through to the exact raster, and
// every trace's verdict matches the full-resolution raster's side of
// coverageThreshold.
func TestAdaptiveComposeSyntheticTraces(t *testing.T) {
	uvs, tris := quadUVs(0, 0, 1, 1)
	mapped := make([]byte, 64*64)
	for _, tc := range adaptiveComposeTraces {
		t.Run(tc.name, func(t *testing.T) {
			img := columnTexture(tc.pass)
			exact, ok := composeMaterialExact(img, 128, []uvPart{{uvs, tris}}, mapped)
			if !ok || exact != tc.wantExact {
				t.Errorf("exact coverage = %.4f ok=%v, want %.4f", exact, ok, tc.wantExact)
			}
			adapt, ok := composeMaterial(img, 128, []uvPart{{uvs, tris}}, mapped)
			if !ok || adapt != tc.wantAdapt {
				t.Errorf("adaptive coverage = %.4f ok=%v, want %.4f", adapt, ok, tc.wantAdapt)
			}
			if got := exact >= coverageThreshold; got != tc.wantSolid {
				t.Errorf("exact verdict solid=%v, want %v (coverage %.4f)", got, tc.wantSolid, exact)
			}
			if got := adapt >= coverageThreshold; got != tc.wantSolid {
				t.Errorf("adaptive verdict solid=%v, want %v (coverage %.4f)", got, tc.wantSolid, adapt)
			}
		})
	}
}

// TestAdaptiveComposeDeterministic pins run-to-run determinism: the
// sampling order, the lattice phase and the interval math are fixed, so
// the same input answers bit-identically every time (the bench ran every
// candidate twice per map with identical verdict vectors).
func TestAdaptiveComposeDeterministic(t *testing.T) {
	uvs, tris := quadUVs(0, 0, 1, 1)
	mapped := make([]byte, 64*64)
	for _, tc := range adaptiveComposeTraces {
		img := columnTexture(tc.pass)
		first, ok1 := composeMaterial(img, 128, []uvPart{{uvs, tris}}, mapped)
		second, ok2 := composeMaterial(img, 128, []uvPart{{uvs, tris}}, mapped)
		if !ok1 || !ok2 || first != second {
			t.Errorf("%s: two runs answered (%.4f, %v) and (%.4f, %v), want identical",
				tc.name, first, ok1, second, ok2)
		}
	}
}

// adaptBenchFlips is the RATIFIED verdict vector: the only materials the
// adaptive compose labels differently from the full-resolution raster
// across the 10-map bench (354 composed materials; ground truth = the
// full-resolution label dumps, which the bench verified are production's
// own labels byte for byte). Exactly these three, all clear→solid —
// conservative (geometry kept that the exact raster drops; never a false
// sightline opened) — and all three are tiny periodic materials: the
// known fixed-phase aliasing cost of the ratified method (a periodic
// texture whose period divides the sample lattice can be mis-sampled
// with false confidence). NOT 2, NOT 4: any other diff, any other
// direction, is a fidelity regression.
var adaptBenchFlips = []struct {
	mapName  string
	material string
	from, to uint8
}{
	{"de_mirage", "materials/effects/metalrail011a.vmat", labelClear, labelSolid},
	{"de_nuke", "materials/metal/hr_metal/hr_metal_grating_001.vmat", labelClear, labelSolid},
	{"de_overpass", "materials/metal/hr_metal/hr_metal_grating_001.vmat", labelClear, labelSolid},
}

// preDropRender is a map's label-pass inputs — loaded exactly as
// ExtractRenderGeometry builds them up to its label phase (no files are
// written). Test seam for the label-path pins.
type preDropRender struct {
	table  []string
	decls  []*materialDecl
	meshes []source2.Mesh
	mats   [][]uint16
	v      resourceReader

	closers []func()
}

// close releases the archives the label pass reads through.
func (r *preDropRender) close() {
	for i := len(r.closers) - 1; i >= 0; i-- {
		r.closers[i]()
	}
}

// loadPreDropRender mirrors ExtractRenderGeometry's pre-label phase (see
// render.go): open the map + shared archives, parse the manifest, build
// the world and placed geometry with the material table, read the
// declarations. The archives stay open — materialLabels decodes textures
// through them — until the caller closes the result.
func loadPreDropRender(cs2Dir, mapName string) (*preDropRender, error) {
	mv, err := openVPK(filepath.Join(cs2Dir, "maps", mapName+".vpk"))
	if err != nil {
		return nil, fmt.Errorf("render: %w", err)
	}
	shared, err := openVPK(filepath.Join(cs2Dir, "pak01_dir.vpk"))
	if err != nil {
		mv.close()
		return nil, fmt.Errorf("render: shared content: %w", err)
	}
	r := &preDropRender{}
	r.closers = append(r.closers, mv.close, shared.close)
	v := chainedVPK{mv, shared}
	mapData, found, err := mv.read("maps/" + mapName + ".vmap_c")
	if err != nil || !found {
		return nil, fmt.Errorf("render: map resource: found=%v err=%v", found, err)
	}
	blocks, err := source2.ParseResource(mapData)
	if err != nil {
		return nil, fmt.Errorf("render: %w", err)
	}
	red2, ok := source2.FindBlock(blocks, "RED2")
	if !ok {
		return nil, fmt.Errorf("render: %s has no manifest block", mapName)
	}
	manifest, err := source2.Decode(red2)
	if err != nil {
		return nil, fmt.Errorf("render: manifest: %w", err)
	}
	root, _ := manifest.Root.(map[string]any)
	children, _ := root["m_ChildResourceList"].([]any)
	rm := &renderMaterials{index: map[string]uint16{}}
	nodes, err := worldNodePaths(mv, mapName)
	if err != nil {
		return nil, fmt.Errorf("render: %w", err)
	}
	all, allMats, _, err := worldNodeGeometry(v, mapName, nodes, rm)
	if err != nil {
		return nil, fmt.Errorf("render: %w", err)
	}
	pm, pmats, _, err := placedMeshes(v, mapName, children, rm)
	if err != nil {
		return nil, fmt.Errorf("render: %w", err)
	}
	all = append(all, pm...)
	allMats = append(allMats, pmats...)
	r.table = rm.table
	r.decls = materialDecls(rm.table, v)
	r.meshes = all
	r.mats = allMats
	r.v = v
	return r, nil
}

// composedLabelExact mirrors composedLabel with the full-resolution
// compose — the ground truth the adaptive production path is diffed
// against.
func composedLabelExact(d *materialDecl, id int, meshes []source2.Mesh, mats [][]uint16, v resourceReader) uint8 {
	img := decodeBaseTexture(d, v)
	if img == nil {
		return labelUnknown
	}
	var parts []uvPart
	for i := range meshes {
		var tris []source2.Triangle
		for t := range meshes[i].Triangles {
			if mats[i][t] == uint16(id) {
				tris = append(tris, meshes[i].Triangles[t])
			}
		}
		if len(tris) > 0 {
			parts = append(parts, uvPart{uvs: meshes[i].UVs, tri: tris})
		}
	}
	mapped := make([]byte, img.Bounds().Dx()*img.Bounds().Dy())
	cov, ok := composeMaterialExact(img, d.alphaReference(), parts, mapped)
	if !ok {
		return labelUnknown
	}
	if cov >= coverageThreshold {
		return labelSolid
	}
	return labelClear
}

// exactMaterialLabels mirrors materialLabels' bucket switch with
// composedLabelExact — the full-resolution labels of the same geometry,
// the fidelity pin's ground truth.
func exactMaterialLabels(table []string, decls []*materialDecl, meshes []source2.Mesh, mats [][]uint16, v resourceReader) []uint8 {
	labels := make([]uint8, len(table))
	seen := make([]bool, len(table))
	noUV := make([]bool, len(table))
	for i := range meshes {
		for t := range meshes[i].Triangles {
			id := mats[i][t]
			seen[id] = true
			if meshes[i].UVs == nil {
				noUV[id] = true
			}
		}
	}
	for id, name := range table {
		d := decls[id]
		switch {
		case d == nil:
			labels[id] = labelUnknown
		case skipByDecl(d, name):
			labels[id] = labelUnknown
		case !alphaNeeded(d):
			labels[id] = labelSolid
		case noUV[id] || !seen[id]:
			labels[id] = labelUnknown
		default:
			labels[id] = composedLabelExact(d, id, meshes, mats, v)
		}
	}
	return labels
}

// TestComposeAdaptiveVerdictVector is the fidelity pin: run the PRODUCTION
// label path (materialLabels → composeMaterial, adaptive) over real maps
// and diff it against the full-resolution raster on the same geometry.
// The diff must be exactly the bench's ratified vector — the three named
// clear→solid flips in adaptBenchFlips, nothing else, no second direction.
// It also runs the production path twice per map and requires identical
// verdicts (determinism on real materials).
//
// Skipped without a local CS2 install (like the other real-install
// tests; CI never has one). The default run covers the two cheap
// flip-bearing maps (de_mirage, de_nuke — the full-resolution raster on
// de_overpass alone costs ~9 minutes, too close to go test's default
// timeout); SPECTRA_COMPOSE_FIDELITY=all extends the run to all ten bench
// maps — the complete ratified vector, all three flips and seven
// zero-flip maps — which needs `go test -timeout 40m` (the full-res
// raster's bench cost is 1252.7s).
func TestComposeAdaptiveVerdictVector(t *testing.T) {
	cs2Dir := FindCS2("")
	if cs2Dir == "" {
		t.Skip("no local CS2 install found")
	}
	maps := []string{"de_mirage", "de_nuke"}
	if os.Getenv("SPECTRA_COMPOSE_FIDELITY") == "all" {
		maps = []string{"de_ancient", "de_anubis", "de_cache", "de_dust2", "de_inferno",
			"de_mirage", "de_nuke", "de_overpass", "de_train", "de_vertigo"}
	}
	for _, mapName := range maps {
		mapName := mapName
		t.Run(mapName, func(t *testing.T) {
			got, err := loadPreDropRender(cs2Dir, mapName)
			if err != nil {
				t.Fatalf("load %s: %v", mapName, err)
			}
			defer got.close()

			adapt := materialLabels(got.table, got.decls, got.meshes, got.mats, got.v)
			adapt2 := materialLabels(got.table, got.decls, got.meshes, got.mats, got.v)
			for id := range adapt {
				if adapt[id] != adapt2[id] {
					t.Fatalf("%s: production labels not deterministic: %s = %s then %s",
						mapName, got.table[id], labelNames[adapt[id]], labelNames[adapt2[id]])
				}
			}

			exact := exactMaterialLabels(got.table, got.decls, got.meshes, got.mats, got.v)
			var flips []string
			for id := range adapt {
				if adapt[id] == exact[id] {
					continue
				}
				flips = append(flips, fmt.Sprintf("%s: %s->%s",
					got.table[id], labelNames[exact[id]], labelNames[adapt[id]]))
			}
			sort.Strings(flips)

			var want []string
			for _, e := range adaptBenchFlips {
				if e.mapName == mapName {
					want = append(want, fmt.Sprintf("%s: %s->%s",
						e.material, labelNames[e.from], labelNames[e.to]))
				}
			}
			sort.Strings(want)
			if strings.Join(flips, "\n") != strings.Join(want, "\n") {
				t.Errorf("%s: verdict vector vs full-resolution raster =\n%s\nwant (the ratified bench vector):\n%s",
					mapName, strings.Join(flips, "\n"), strings.Join(want, "\n"))
			}
		})
	}
}
