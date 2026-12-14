package mappack

import (
	"image"
	"math"

	"github.com/ChristianWSmith/spectra/internal/source2"
	"github.com/ChristianWSmith/spectra/internal/thresholds"
)

// The composed-coverage label (owner ruling: per-draw composed-coverage
// label, option A). An alpha-tested material that Option A KEEPS is not
// ruled see-through as a whole: at extraction time its draws are composed
// against the actual texture through their own UV0 — the footprint of texels
// the draw really maps — and alpha-tested at the material's own reference
// (g_flAlphaTestReference, else the conventional 0.5). The fraction of that
// MAPPED footprint that is opaque decides the label: >= 0.5 solid (the draw
// occludes), < 0.5 clear (the draw is mostly holes, it drops out of the
// sightline geometry). A whole-texture measure would count regions no draw
// maps (a window-bars texture's solid sheet-metal panel), which is exactly
// the error this replaces.
//
// Three buckets, per material (stored in the .render.mats sidecar):
//
//	solid   — renders opaque (no alpha structure) or its mapped footprint is
//	          mostly opaque at the material's reference: kept
//	clear   — its mapped footprint is mostly holes: dropped, like a
//	          declaration drop
//	unknown — undecodable material declaration, undecodable/absent color
//	          texture, or no UVs to compose with: behaves exactly as before
//	          (Option A's declaration rule and its name-list fallback)
//
// Option A's declaration drops (seeThroughShaders, F_TRANSLUCENT on the
// non-neutral shaders, the undecodable name list) take precedence and are
// decided before the label is consulted; a material they drop is labelled
// unknown because its alpha label never governs anything.
//
// The label is deterministic (fixed sampling order, fixed threshold),
// generic (no per-material or per-map parameters) and computed once per
// extraction.
//
// Why 0.5 (owner-ratified 2026-12-04 after a perception review): mean
// coverage is the right STATISTIC — below visual resolution the eye
// itself integrates to the space average (Talbot's law, spatial domain),
// and engines model opacity the same way (alpha-to-coverage;
// alphaCutoff defaults to 0.5 in glTF MASK mode, specified for leaves and
// wire fences). Alpha is linear by specification (W3C PNG-3), so there is
// no transfer function to apply. No background-independent perceptual
// threshold exists in the literature — perceived transparency is a
// contrast ratio against the background, which is not an input here — so
// 0.5 is the symmetric majority point and a cross-engine convention, not
// a perceptual prediction: perceived see-through-ness is view- and
// background-dependent (spatial-frequency regime + Metelli contrast
// conditions), while this label is a distance-free geometric rule.

// Composed-coverage labels stored in the material sidecar.
const (
	labelSolid   uint8 = 0 // occluding (kept)
	labelClear   uint8 = 1 // mostly holes (dropped from the sightline geometry)
	labelUnknown uint8 = 2 // not decidable — behaves as today
)

// labelNames names each label (diagnostics and tests).
var labelNames = map[uint8]string{
	labelSolid: "solid", labelClear: "clear", labelUnknown: "unknown",
}

// alphaNeeded reports whether a material's texture alpha belongs in the
// composed-coverage test: the cut-outs (F_ALPHA_TEST) and the translucent
// materials the policy keeps (F_TRANSLUCENT on the neutral shaders — see
// skipByDecl). Every other material renders opaque regardless of its
// texture's alpha channel, so its label is solid from its declarations
// alone. A nil decl (undecodable material) answers false: its fate is the
// existing binary fallback, never a guess from its texture.
func alphaNeeded(d *materialDecl) bool {
	if d == nil {
		return false
	}
	return d.flags["F_ALPHA_TEST"] || d.flags["F_TRANSLUCENT"]
}

// decodeBaseTexture resolves a material's g_tColor texture through v (the
// map's archive chained with the shared one) and decodes it once. It returns
// nil when the material declares no color texture or the file cannot be
// read/decoded — a refused format (anything beyond BGRA8888/DXT5/PNG/BC7/
// DXT1) falls to the unknown bucket rather than having its alpha silently
// dropped.
func decodeBaseTexture(d *materialDecl, v resourceReader) *image.NRGBA {
	if d == nil || d.colorTex == "" {
		return nil
	}
	base := trimExt(d.colorTex, ".vtex") + ".vtex_c"
	for _, p := range textureFileCandidates(base) {
		data, found, err := v.read(p)
		if err != nil || !found {
			continue
		}
		img, derr := decodeVTex(data)
		if derr != nil {
			return nil
		}
		return img
	}
	return nil
}

func trimExt(s, ext string) string {
	if len(s) >= len(ext) && s[len(s)-len(ext):] == ext {
		return s[:len(s)-len(ext)]
	}
	return s
}

// textureFileCandidates lists .vtex_c paths a g_tColor value might resolve
// to: as written, and — for values not rooted at materials/, which are
// common — the same under materials/, the namespace every compiled texture
// lives in (the mirror of materialFileCandidates).
func textureFileCandidates(base string) []string {
	out := []string{base}
	if len(base) < 10 || base[:10] != "materials/" {
		out = append(out, "materials/"+base)
	}
	return out
}

// uvPart is one mesh's contribution to a material's draw: its UV0 set and
// its triangles.
type uvPart struct {
	uvs []source2.Vec2
	tri []source2.Triangle
}

// Adaptive composed-coverage sampling (owner-ratified 2026-12-06 by the
// scanline-gate decision rule: the exact scanline raster came back 8×
// slower than this candidate, so the faster one ships). Instead of
// rasterizing every texel of every draw, composeMaterial samples the
// footprint on a fixed coarse-to-fine lattice (adaptiveStrides: 8, then
// 4, then 2), keeps the running proportion of sampled mapped texels whose
// alpha passes the material's reference, and stops at the first level
// whose confidence interval on that proportion excludes
// coverageThreshold. Materials far from the threshold exit at the
// coarsest level; the ambiguous few refine — and anything still undecided
// after the finest level falls back to the full raster
// (composeMaterialExact), so the verdict is production's own wherever
// sampling cannot decide it.
//
// The interval is the Wilson score interval (Wilson, E.B., "Probable
// inference, the law of succession, and statistical inference", JASA 22
// (1927) 209–212): the conventional confidence interval for a binomial
// proportion — unlike the Wald interval it stays inside [0, 1] at extreme
// proportions. z = wilsonZ (3, a ~99.73% two-sided normal band) is
// deliberately conservative, and minAdaptiveSamples floors the sample
// count the interval may decide on.
//
// Ratified basis (10-map bench, 354 composed materials, verdicts against
// full-resolution ground truth): 50.8s label time vs production's
// 1252.7s (24.6×), 3 flips — ALL clear→solid (conservative: geometry
// kept that the exact raster would drop; never a false sightline opened),
// 0 sightline-relevant, and identical verdict vectors across repeated
// runs. The 3 flips are fixed-phase aliasing on periodic structure (the
// metal grating on de_nuke/de_overpass and the 26-triangle
// metalrail011a on de_mirage): samples on a texture whose period divides
// the sample lattice are not i.i.d., so the interval can exclude the
// threshold with false confidence. That is the accepted accuracy cost of
// this method — see the bench notes and the fidelity pin in
// render_alpha_adaptive_test.go.
//
// The verdict rule itself is unchanged: solid iff coverage >= 0.5.
//
// composeMaterial answers the composed-coverage question — the fraction
// of MAPPED texels whose alpha is at or above ref — by adaptive sampling
// (the block above): sample the footprint on adaptiveStrides' lattice,
// stop at the first level whose Wilson interval on the sampled proportion
// excludes coverageThreshold, and answer with that level's proportion.
// When no level decides (the material sits within the interval's width of
// the threshold, or its footprint samples too thinly), the full raster
// below decides — threshold inclusive, as always.
//
// ok is false when nothing measurable exists (no triangles, empty or
// non-finite UVs): the caller falls to the unknown bucket.
func composeMaterial(img *image.NRGBA, ref uint8, parts []uvPart, mapped []byte) (float64, bool) {
	w, h := img.Bounds().Dx(), img.Bounds().Dy()
	if len(mapped) != w*h {
		return 0, false
	}
	if cov, ok, decided := sampledCoverage(img, ref, parts, mapped, w, h); decided {
		return cov, ok
	}
	return composeMaterialExact(img, ref, parts, mapped)
}

// adaptiveStrides is the fixed coarse-to-fine sampling order of the
// adaptive compose — the lattice step at each level (8, then 4, then 2).
// Each level visits only the lattice points the coarser levels did not
// own (a point belongs to the coarsest level whose lattice contains it in
// both coordinates), so by the last level the sample set is the whole
// even lattice and the running (n, kPass) counts every point exactly
// once. The order, the phase (multiples of the step in unwrapped texel
// space) and the level set are fixed — never per-material or per-map —
// which makes the computation a pure function of (geometry, texture,
// reference): the same input always yields the same verdict.
var adaptiveStrides = [...]int{8, 4, 2}

// wilsonZ is the z of the Wilson score interval: 3 standard deviations,
// a ~99.73% two-sided normal band. Deliberately conservative — a material
// exits early only when the sampled proportion is far enough from
// coverageThreshold that even this wide band cannot straddle it (on the
// bench, 87.3% of composed materials sit at least 0.05 from the
// threshold and most exit at the coarsest level).
const wilsonZ = thresholds.RenderWilsonZ

// minAdaptiveSamples is the smallest sample the interval may decide on.
// Below it — a footprint so small it never reaches this many sampled
// texels even at the finest level — the Wilson band carries no
// information, so the material falls through to the full raster, which
// prices small footprints anyway.
const minAdaptiveSamples = thresholds.RenderMinAdaptiveSamples

// coverageThreshold is the solid/clear majority point of the composed
// footprint (the ratified 0.5 rule — see the block comment above): solid
// iff coverage >= coverageThreshold, for the sampled estimate and the
// full raster alike.
const coverageThreshold = thresholds.RenderCoverageThreshold

// sampledCoverage runs the adaptive sampling levels over the material's
// draws. decided is false when every level left the interval straddling
// coverageThreshold — the caller must fall back to the full raster.
// decided with ok=false reports a non-finite UV: nothing measurable, the
// same answer the full raster gives.
func sampledCoverage(img *image.NRGBA, ref uint8, parts []uvPart, mapped []byte, w, h int) (float64, bool, bool) {
	for i := range mapped {
		mapped[i] = 0
	}
	n, kPass := 0, 0
	for _, s := range adaptiveStrides {
		for _, p := range parts {
			for _, t := range p.tri {
				pts, fin := trianglePts(t, p.uvs, w, h)
				if !fin {
					return 0, false, true
				}
				markSampled(pts, w, h, mapped, s)
			}
		}
		// Count only this level's new lattice points (the same predicate
		// markSampled marked with).
		for y := 0; y < h; y += s {
			row := y * w
			for x := 0; x < w; x += s {
				if s < adaptiveStrides[0] && x%(2*s) == 0 && y%(2*s) == 0 {
					continue // owned by the coarser level
				}
				if mapped[row+x] == 0 {
					continue
				}
				n++
				if img.Pix[img.PixOffset(img.Bounds().Min.X+x, img.Bounds().Min.Y+y)+3] >= ref {
					kPass++
				}
			}
		}
		if n < minAdaptiveSamples {
			continue // Wilson cannot decide on this few samples
		}
		lo, hi := wilsonInterval(kPass, n, wilsonZ)
		if lo > coverageThreshold || hi < coverageThreshold {
			return float64(kPass) / float64(n), true, true
		}
	}
	return 0, false, false
}

// wilsonInterval is the Wilson score interval for a binomial proportion:
// the interval on the true pass proportion given k passes in n samples at
// z standard deviations. n == 0 answers the vacuous [0, 1].
func wilsonInterval(k, n int, z float64) (lo, hi float64) {
	if n == 0 {
		return 0, 1
	}
	p := float64(k) / float64(n)
	z2 := z * z
	nn := float64(n)
	den := 1 + z2/nn
	center := p + z2/(2*nn)
	rad := z * math.Sqrt(p*(1-p)/nn+z2/(4*nn*nn))
	return (center - rad) / den, (center + rad) / den
}

// trianglePts converts one triangle's UVs to texel space, reporting false
// on non-finite input (nothing measurable: the caller falls to unknown).
func trianglePts(t source2.Triangle, uvs []source2.Vec2, w, h int) ([3][2]float64, bool) {
	var pts [3][2]float64
	for k := 0; k < 3; k++ {
		uv := uvs[t[k]]
		x, y := float64(uv[0]), float64(uv[1])
		if math.IsNaN(x) || math.IsNaN(y) || math.IsInf(x, 0) || math.IsInf(y, 0) {
			return pts, false
		}
		pts[k] = [2]float64{x * float64(w), y * float64(h)}
	}
	return pts, true
}

// composeMaterialExact is the full-resolution raster: it walks every
// triangle's footprint and returns the opaque ratio over the mapped
// texels. "Full" has one qualification — maxRasterSamples: a triangle
// whose UVs tile the texture many times runs past the budget and strides
// (rasterStride) on one fixed grid, counted for mapped and opaque alike,
// so the ratio still stands; every draw the label rule exists for (the
// window-bars and fence cards) is far inside the budget and is visited
// texel for texel. It is the adaptive compose's fallback (the verdict
// wherever sampling cannot decide) and the reference the fidelity pins
// compare against.
func composeMaterialExact(img *image.NRGBA, ref uint8, parts []uvPart, mapped []byte) (float64, bool) {
	w, h := img.Bounds().Dx(), img.Bounds().Dy()
	if len(mapped) != w*h {
		return 0, false
	}
	for i := range mapped {
		mapped[i] = 0
	}
	for _, p := range parts {
		for _, t := range p.tri {
			pts, ok := trianglePts(t, p.uvs, w, h)
			if !ok {
				return 0, false
			}
			markTriangle(pts, w, h, mapped)
		}
	}
	mappedCount, opaque := 0, 0
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			if mapped[y*w+x] == 0 {
				continue
			}
			mappedCount++
			if img.Pix[img.PixOffset(img.Bounds().Min.X+x, img.Bounds().Min.Y+y)+3] >= ref {
				opaque++
			}
		}
	}
	if mappedCount == 0 {
		return 0, false
	}
	return float64(opaque) / float64(mappedCount), true
}

// maxRasterSamples bounds one triangle's raster work. A triangle whose UVs
// tile the texture many times spans many copies of it; beyond this budget
// the raster strides (the same fixed grid for mapped and opaque, so the
// ratio stands) instead of visiting every texel. Small draws — the
// window-bars and fence cards this rule exists for — always raster
// exactly.
const maxRasterSamples = 1 << 21

// rasterStride is the maxRasterSamples stride for one triangle's integer
// bbox: 1 while the span fits the budget, ceil(sqrt(span/budget)) once it
// does not. The full raster strides with it (see composeMaterialExact);
// the sampler inherits the same bound so a pathological UV span never
// visits more texels than the full raster does.
func rasterStride(minX, maxX, minY, maxY float64) int {
	span := (maxX - minX + 1) * (maxY - minY + 1)
	if span <= maxRasterSamples {
		return 1
	}
	return int(math.Ceil(math.Sqrt(span / maxRasterSamples)))
}

// markTriangle marks the texels the triangle covers: texel centers in the
// triangle's (possibly tiled, unwrapped) UV footprint, recorded under their
// wrapped position. Degenerate triangles cover nothing; a single sample
// marks its texel once however many copies of the texture the triangle spans.
func markTriangle(p [3][2]float64, w, h int, mapped []byte) {
	area := (p[1][0]-p[0][0])*(p[2][1]-p[0][1]) - (p[2][0]-p[0][0])*(p[1][1]-p[0][1])
	if area == 0 {
		return
	}
	minX := math.Floor(min3(p[0][0], p[1][0], p[2][0]))
	maxX := math.Ceil(max3(p[0][0], p[1][0], p[2][0]))
	minY := math.Floor(min3(p[0][1], p[1][1], p[2][1]))
	maxY := math.Ceil(max3(p[0][1], p[1][1], p[2][1]))
	stride := rasterStride(minX, maxX, minY, maxY)
	for iy := minY; iy <= maxY; iy += float64(stride) {
		for ix := minX; ix <= maxX; ix += float64(stride) {
			cx, cy := ix+0.5, iy+0.5
			if !inTriangle(cx, cy, p) {
				continue
			}
			mx := modInt(int(math.Floor(cx)), w)
			my := modInt(int(math.Floor(cy)), h)
			mapped[my*w+mx] = 1
		}
	}
}

// markSampled marks a triangle's texels at sampling level s: only the
// level's lattice points (multiples of s) are visited, and only the ones
// this level owns — a point on the coarser (2s) lattice in both
// coordinates was already counted there. Production's maxRasterSamples
// stride is folded in and rounded UP to a multiple of s, which keeps
// every visit on the level's lattice while never visiting more texels
// than the full raster does.
func markSampled(p [3][2]float64, w, h int, mapped []byte, s int) {
	area := (p[1][0]-p[0][0])*(p[2][1]-p[0][1]) - (p[2][0]-p[0][0])*(p[1][1]-p[0][1])
	if area == 0 {
		return
	}
	minX := math.Floor(min3(p[0][0], p[1][0], p[2][0]))
	maxX := math.Ceil(max3(p[0][0], p[1][0], p[2][0]))
	minY := math.Floor(min3(p[0][1], p[1][1], p[2][1]))
	maxY := math.Ceil(max3(p[0][1], p[1][1], p[2][1]))
	step := s
	if sp := rasterStride(minX, maxX, minY, maxY); sp > step {
		step = s * ((sp + s - 1) / s)
	}
	ix0, iy0 := latticeStart(int(minX), step), latticeStart(int(minY), step)
	for iy := iy0; iy <= int(maxY); iy += step {
		for ix := ix0; ix <= int(maxX); ix += step {
			if s < adaptiveStrides[0] && ix%(2*s) == 0 && iy%(2*s) == 0 {
				continue // owned by the coarser level
			}
			cx, cy := float64(ix)+0.5, float64(iy)+0.5
			if !inTriangle(cx, cy, p) {
				continue
			}
			mapped[modInt(iy, h)*w+modInt(ix, w)] = 1
		}
	}
}

// latticeStart is the step-aligned position the bbox walk starts from:
// the first multiple of step at or above min for min >= 0, and the first
// at or below it for min < 0 (integer division truncates toward zero).
// The negative case starts one lattice step outside the bbox — harmless,
// the edge test rejects it — and both cases visit every multiple of step
// inside the bbox, which is the level's sample set.
func latticeStart(min, step int) int {
	rem := min % step
	if rem == 0 {
		return min
	}
	if min < 0 {
		return min - step - rem
	}
	return min + step - rem
}

// inTriangle reports whether (px, py) lies in the triangle (edge functions,
// consistent with the winding — the sample point is never on an edge in a
// way that matters for a coverage ratio).
func inTriangle(px, py float64, p [3][2]float64) bool {
	d0 := (p[1][0]-p[0][0])*(py-p[0][1]) - (p[1][1]-p[0][1])*(px-p[0][0])
	d1 := (p[2][0]-p[1][0])*(py-p[1][1]) - (p[2][1]-p[1][1])*(px-p[1][0])
	d2 := (p[0][0]-p[2][0])*(py-p[2][1]) - (p[0][1]-p[2][1])*(px-p[2][0])
	return (d0 >= 0 && d1 >= 0 && d2 >= 0) || (d0 <= 0 && d1 <= 0 && d2 <= 0)
}

func modInt(a, n int) int {
	a %= n
	if a < 0 {
		a += n
	}
	return a
}

func min3(a, b, c float64) float64 {
	if b < a {
		a = b
	}
	if c < a {
		a = c
	}
	return a
}

func max3(a, b, c float64) float64 {
	if b > a {
		a = b
	}
	if c > a {
		a = c
	}
	return a
}

// materialLabels computes each material's composed-coverage label from the
// assembled (pre-drop) render geometry: the geometry still carries every
// draw, so every decidable material composes its true footprint. Materials
// Option A drops by declaration are labelled unknown — their triangles leave
// the geometry by the declaration rule, which takes precedence, and the
// alpha label never governs them.
func materialLabels(table []string, decls []*materialDecl, meshes []source2.Mesh, mats [][]uint16, v resourceReader) []uint8 {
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
			labels[id] = labelUnknown // undecodable declaration (Option A's name fallback)
		case skipByDecl(d, name):
			labels[id] = labelUnknown // declaration takes precedence
		case !alphaNeeded(d):
			labels[id] = labelSolid // renders opaque; its texture's alpha is never sampled
		case noUV[id] || !seen[id]:
			labels[id] = labelUnknown // nothing to compose with
		default:
			labels[id] = composedLabel(d, id, meshes, mats, v)
		}
	}
	return labels
}

// composedLabel decodes the material's color texture once and composes all
// of its triangles' footprints: >= 0.5 solid, < 0.5 clear, unknown when
// the texture will not decode.
func composedLabel(d *materialDecl, id int, meshes []source2.Mesh, mats [][]uint16, v resourceReader) uint8 {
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
	cov, ok := composeMaterial(img, d.alphaReference(), parts, mapped)
	if !ok {
		return labelUnknown
	}
	if cov >= coverageThreshold {
		return labelSolid
	}
	return labelClear
}
