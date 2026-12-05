package mappack

import (
	"image"
	"math"

	"github.com/ChristianWSmith/spectra/internal/source2"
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
// The label is deterministic (fixed raster, fixed threshold), generic
// (no per-material or per-map parameters) and computed once per extraction.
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
// read/decoded — BC7 (format 20) and DXT1 (format 1) are not implemented in
// decodeVTex, and materials whose texture is one of those fall to the
// unknown bucket rather than having their alpha silently dropped.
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

// composeMaterial rasterizes a material's draws — its triangles through
// their own UV0 — into the texture's texel grid, marks every MAPPED texel
// in mapped (len = W*H, reused per material), and returns the fraction of
// mapped texels whose alpha is at or above ref (0 for texels outside the
// draws' footprint are never consulted — the composition step is what
// separates this from a whole-texture measure).
//
// ok is false when nothing measurable exists (no triangles, empty or
// non-finite UVs): the caller falls to the unknown bucket.
func composeMaterial(img *image.NRGBA, ref uint8, parts []uvPart, mapped []byte) (float64, bool) {
	w, h := img.Bounds().Dx(), img.Bounds().Dy()
	if len(mapped) != w*h {
		return 0, false
	}
	for i := range mapped {
		mapped[i] = 0
	}
	for _, p := range parts {
		for _, t := range p.tri {
			pts := [3][2]float64{}
			for k := 0; k < 3; k++ {
				uv := p.uvs[t[k]]
				x, y := float64(uv[0]), float64(uv[1])
				if math.IsNaN(x) || math.IsNaN(y) || math.IsInf(x, 0) || math.IsInf(y, 0) {
					return 0, false
				}
				pts[k] = [2]float64{x * float64(w), y * float64(h)}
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
	stride := 1
	if span := (maxX - minX + 1) * (maxY - minY + 1); span > maxRasterSamples {
		stride = int(math.Ceil(math.Sqrt(span / maxRasterSamples)))
	}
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
	if cov >= 0.5 {
		return labelSolid
	}
	return labelClear
}
