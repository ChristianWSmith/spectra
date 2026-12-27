package mappack

// The materials of a map's render geometry, as the drawing needs them: the
// parameters of each compiled vmat_c, the texture roles, and the logic of
// radar/materials.py table() that turns them into drawing parameters
// (radar/cut.py Mat, radar/native/ortho.cpp). Textures are decoded from the
// install, halved until their longest side is at most a given size, and
// kept in memory.

import (
	"fmt"
	"image"
	"sort"
	"strings"

	"github.com/ChristianWSmith/spectra/internal/source2"
)

// vmatParams is one material's parameters as its compiled vmat_c holds them,
// and the texture roles named from its texture parameters.
type vmatParams struct {
	Name     string
	Shader   string               // m_shaderName without the .vfx suffix
	Flags    []string             // the F_* parameters that are set, sorted
	Ints     map[string]int64     // every int parameter
	Floats   map[string]float64   // every float parameter
	Vectors  map[string][]float64 // every vector parameter
	Textures map[string]string    // texture parameter name -> texture path
	Tex      map[string]string    // role -> texture path ("color", "color2", "blendmask", "tintmask", "height1", ...)
}

// readVmat reads every parameter of a material's compiled vmat_c. A material
// that cannot be read has no parameters (and no roles).
func readVmat(v resourceReader, name string) vmatParams {
	m := vmatParams{Name: name, Ints: map[string]int64{}, Floats: map[string]float64{},
		Vectors: map[string][]float64{}, Textures: map[string]string{}, Tex: map[string]string{}}
	for _, path := range materialFileCandidates(name) {
		data, found, err := v.read(path)
		if err != nil || !found {
			continue
		}
		blocks, err := source2.ParseResource(data)
		if err != nil {
			return m
		}
		db, ok := source2.FindBlock(blocks, "DATA")
		if !ok {
			return m
		}
		kv, err := source2.Decode(db)
		if err != nil {
			return m
		}
		root, _ := kv.Root.(map[string]any)
		m.Shader = strings.TrimSuffix(fmt.Sprint(root["m_shaderName"]), ".vfx")
		for _, p := range listOf(root["m_intParams"]) {
			n, val := paramName(p), kvInt(p["m_nValue"])
			m.Ints[n] = int64(val)
			if strings.HasPrefix(n, "F_") && val != 0 {
				m.Flags = append(m.Flags, n)
			}
		}
		for _, p := range listOf(root["m_floatParams"]) {
			f, _ := p["m_flValue"].(float64)
			m.Floats[paramName(p)] = f
		}
		for _, p := range listOf(root["m_vectorParams"]) {
			var vec []float64
			for _, x := range listOf2(p["m_value"]) {
				f, _ := x.(float64)
				vec = append(vec, f)
			}
			m.Vectors[paramName(p)] = vec
		}
		for _, p := range listOf(root["m_textureParams"]) {
			s, _ := p["m_pValue"].(string)
			m.Textures[paramName(p)] = s
		}
		sort.Strings(m.Flags)
		assignRoles(&m)
		return m
	}
	return m
}

func listOf(v any) []map[string]any {
	l, _ := v.([]any)
	var out []map[string]any
	for _, x := range l {
		if mm, ok := x.(map[string]any); ok {
			out = append(out, mm)
		}
	}
	return out
}

func listOf2(v any) []any {
	l, _ := v.([]any)
	return l
}

func paramName(p map[string]any) string {
	s, _ := p["m_name"].(string)
	return s
}

// colorRank orders colour textures: the base first, then layer 2, layer 3
// (or the numbered g_tColorN form). -1 when the parameter is no colour.
func colorRank(name string) int {
	switch {
	case name == "g_tColor":
		return 0
	case strings.HasPrefix(name, "g_tColor"):
		return 10 + atoiSafe(strings.TrimPrefix(name, "g_tColor"))
	case strings.HasPrefix(name, "g_tLayer") && strings.HasSuffix(name, "Color"):
		return 10 + atoiSafe(strings.TrimSuffix(strings.TrimPrefix(name, "g_tLayer"), "Color"))
	}
	return -1
}

func atoiSafe(s string) int {
	n := 0
	for _, c := range s {
		if c < '0' || c > '9' {
			return 0
		}
		n = n*10 + int(c-'0')
	}
	return n
}

// assignRoles names the textures of a material by role. The colour roles
// follow colorRank (color, color2, color3); the others are blendmask,
// tintmask, height<N> (environment shaders: green is the layer's tint mask),
// and mask/other entries that are kept but not drawn. Parameters are read in
// name order, so a material with two blend textures always gets the same one.
func assignRoles(m *vmatParams) {
	names := make([]string, 0, len(m.Textures))
	for n := range m.Textures {
		names = append(names, n)
	}
	sort.Strings(names)
	var colors []string
	for _, n := range names {
		if colorRank(n) >= 0 {
			colors = append(colors, n)
		}
	}
	sort.SliceStable(colors, func(i, j int) bool { return colorRank(colors[i]) < colorRank(colors[j]) })
	roles := []string{"color", "color2", "color3"}
	for i, c := range colors {
		if i < len(roles) {
			m.Tex[roles[i]] = m.Textures[c]
		}
	}
	for _, n := range names {
		p := m.Textures[n]
		l := strings.ToLower(n)
		switch {
		case colorRank(n) >= 0:
		case strings.Contains(l, "blend"):
			m.Tex["blendmask"] = p
		case strings.Contains(l, "tintmask"):
			m.Tex["tintmask"] = p
		case strings.HasPrefix(n, "g_tHeight"):
			m.Tex["height"+strings.TrimPrefix(n, "g_tHeight")] = p
		}
	}
}

// Kinds of drawn material (radar/cut.py Mat.kind).
const (
	tileKindSolid      = 0 // opaque
	tileKindHoles      = 1 // alpha tested: texels under the cutoff are holes
	tileKindSeeThrough = 2 // laid over what is below
	tileKindNotDrawn   = 3 // never drawn
)

// tileMaterial is one material's drawing parameters (radar/cut.py Mat).
type tileMaterial struct {
	Color, Color2, Mask int32      // texture indices into tileTable.Tex, -1 when none
	Kind                int32      // tileKind*
	Scale, Offset       [2]float32 // UV scale and offset (colour2 uses the same)
	RGB                 [3]float32 // colour tint of the material (the lost-texture colour when it has no texture)
	Cutoff              float32    // alpha cutoff of tileKindHoles
	Paint               int32      // where the object's own paint goes: -1 everywhere, -2 the colour's alpha, else a texture index
	Amount              float32    // g_flModelTintAmount
}

// tileTable is the material table with the textures it refers to.
type tileTable struct {
	Mats []tileMaterial
	Tex  []*image.NRGBA
}

// tileLayer is an environment shader's tint layer: the height texture
// (mask) whose green channel says where the layer's tint goes, with its tint
// colour, brightness, contrast, and whether the model tint counts.
type tileLayer struct {
	layered          bool
	mask             string
	tint             [3]float32
	bright, contrast float32
	model            float32
}

// tileLayerOf reads layer a (1 or 2) of an environment material.
func tileLayerOf(j vmatParams, a int) tileLayer {
	l := tileLayer{layered: true, mask: j.Tex[fmt.Sprintf("height%d", a)], tint: [3]float32{1, 1, 1}, bright: 1, contrast: 1, model: 1}
	if t, ok := vec3(j.Vectors[fmt.Sprintf("g_vTextureColorTint%d", a)]); ok {
		l.tint = t
	}
	if f, ok := j.Floats[fmt.Sprintf("g_fTintMaskBrightness%d", a)]; ok {
		l.bright = float32(f)
	}
	if f, ok := j.Floats[fmt.Sprintf("g_fTintMaskContrast%d", a)]; ok {
		l.contrast = float32(f)
	}
	if i, ok := j.Ints[fmt.Sprintf("g_bModelTint%d", a)]; ok {
		l.model = float32(i)
	}
	return l
}

// tileTexKey identifies one texture as drawn: the same file with the same
// layer is decoded and layered once.
type tileTexKey struct {
	path  string
	layer tileLayer
}

type tileTexCache struct {
	v    resourceReader
	most int
	ims  []*image.NRGBA
	at   map[tileTexKey]int32
}

// tex returns the index of a texture in ims, -1 when it is missing or cannot
// be decoded. An environment layer is applied to the decoded picture.
func (c *tileTexCache) tex(p string, layer tileLayer) int32 {
	if p == "" {
		return -1
	}
	key := tileTexKey{p, layer}
	if i, ok := c.at[key]; ok {
		return i
	}
	idx := int32(-1)
	if im, err := tileTexture(c.v, p, c.most); err == nil {
		if layer.layered {
			var mask *image.NRGBA
			if layer.mask != "" {
				mask, _ = tileTexture(c.v, layer.mask, c.most)
			}
			tileLayerTint(im, mask, layer)
		}
		idx = int32(len(c.ims))
		c.ims = append(c.ims, im)
	}
	c.at[key] = idx
	return idx
}

// tileLayerTint applies an environment layer to its colour picture: the
// mask's green channel (0..1) is shaped by brightness and contrast, and the
// colour is multiplied by 1 + (tint - 1) x shape. The alpha channel takes the
// mask (times the model-tint flag), which the drawing reads as the paint
// mask (paint -2). A mask of another size than the picture is sampled
// nearest: no material of the install has one (cv2 would sample bilinearly).
// Float32 arithmetic and truncation to bytes follow the numpy code this
// replaces.
func tileLayerTint(im *image.NRGBA, mask *image.NRGBA, L tileLayer) {
	w, h := im.Rect.Dx(), im.Rect.Dy()
	minTint := min(L.tint[0], min(L.tint[1], L.tint[2]))
	mw, mh := 0, 0
	if mask != nil {
		mw, mh = mask.Rect.Dx(), mask.Rect.Dy()
	}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			o := (y*w + x) * 4
			g := float32(1)
			if mask != nil {
				mx, my := x, y
				if mw != w || mh != h {
					mx, my = x*mw/w, y*mh/h
				}
				g = float32(mask.Pix[(my*mw+mx)*4+1]) / 255
			}
			if minTint < 1 {
				wv := min(1, max(0, ((g-.5)*L.contrast+.5)*L.bright))
				for c := 0; c < 3; c++ {
					f := 1 + (L.tint[c]-1)*wv
					im.Pix[o+c] = clampByte(float32(im.Pix[o+c]) * f)
				}
			}
			im.Pix[o+3] = clampByte(g * 255 * L.model)
		}
	}
}

// clampByte truncates a value to a byte, as numpy's assignment does, clamped
// to the byte range.
func clampByte(v float32) uint8 {
	return uint8(min(255, max(0, v)))
}

// vec3 is the first three components of a vector parameter.
func vec3(v []float64) ([3]float32, bool) {
	if len(v) < 3 {
		return [3]float32{}, false
	}
	return [3]float32{float32(v[0]), float32(v[1]), float32(v[2])}, true
}

// vec2 is the first two components of a vector parameter, or def.
func vec2(v []float64, def [2]float32) [2]float32 {
	if len(v) < 2 {
		return def
	}
	return [2]float32{float32(v[0]), float32(v[1])}
}

func hasStr(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// tileDecode decodes a texture of the install (its vtex_c) to RGBA at full size.
func tileDecode(v resourceReader, path string) (*image.NRGBA, error) {
	base := trimExt(path, ".vtex") + ".vtex_c"
	for _, p := range textureFileCandidates(base) {
		data, found, err := v.read(p)
		if err != nil || !found {
			continue
		}
		return decodeVTex(data)
	}
	return nil, fmt.Errorf("texture %s not found in the install", path)
}

// tileTexture decodes a texture to RGBA and halves it until its longest side
// is at most most (radar/materials.py image()). The full-size picture is
// dropped at once; only the halved one is kept.
func tileTexture(v resourceReader, path string, most int) (*image.NRGBA, error) {
	im, err := tileDecode(v, path)
	if err != nil {
		return nil, err
	}
	for max(im.Rect.Dx(), im.Rect.Dy()) > most {
		im = tileHalve(im)
	}
	return im, nil
}

// tileHalve halves a picture: each pixel is the mean of the 2×2 block it
// covers, rounded half up. That is cv2 INTER_AREA at exactly half size, which
// is (sum + 2) / 4 per channel on bytes. An odd side repeats its last row or
// column, which differs from cv2 there; no texture of the install has one.
func tileHalve(im *image.NRGBA) *image.NRGBA {
	w, h := im.Rect.Dx(), im.Rect.Dy()
	W, H := max(w/2, 1), max(h/2, 1)
	out := image.NewNRGBA(image.Rect(0, 0, W, H))
	for y := 0; y < H; y++ {
		y0, y1 := min(2*y, h-1), min(2*y+1, h-1)
		for x := 0; x < W; x++ {
			x0, x1 := min(2*x, w-1), min(2*x+1, w-1)
			p := [4]int{(y0*w + x0) * 4, (y0*w + x1) * 4, (y1*w + x0) * 4, (y1*w + x1) * 4}
			for c := 0; c < 4; c++ {
				s := int(im.Pix[p[0]+c]) + int(im.Pix[p[1]+c]) + int(im.Pix[p[2]+c]) + int(im.Pix[p[3]+c])
				out.Pix[(y*W+x)*4+c] = uint8((s + 2) / 4)
			}
		}
	}
	return out
}

// tileNotDrawn is the parameter set of a material that is not drawn.
func tileNotDrawn() tileMaterial {
	return tileMaterial{Color: -1, Color2: -1, Mask: -1, Kind: tileKindNotDrawn, Scale: [2]float32{1, 1}, RGB: [3]float32{1, 1, 1}, Cutoff: .5, Paint: -1, Amount: 1}
}

// tileMaterialTable turns the materials into drawing parameters (radar/materials.py
// table()). used says which materials are drawn at all; the others are not
// drawn and their textures are not read. most is the longest side a texture keeps.
//
// Paint: the object's own colour goes where the paint texture says (color x
// (1 + (paint - 1) x mask)). Most materials name the mask of their second
// colour by a blend texture, and a tint mask by a tint texture. The
// environment shaders keep their mask in the green channel of the height
// textures, one per layer, each with a paint of its own on top (paint -2:
// the colour's alpha).
//
// The exporter names the alpha role after the colour texture, so the separate
// alpha picture of the drawing never applies and is not ported.
func tileMaterialTable(v resourceReader, mats []vmatParams, holes, clear, used []bool, most int) tileTable {
	c := &tileTexCache{v: v, most: most, at: map[tileTexKey]int32{}}
	out := make([]tileMaterial, len(mats))
	for i, j := range mats {
		t := j.Tex
		n := strings.ToLower(j.Name)
		if !used[i] || j.Shader == "csgo_effects" || strings.Contains(n, "effects/") || strings.Contains(n, "tools/") {
			out[i] = tileNotDrawn()
			continue
		}
		kind := int32(tileKindSolid)
		switch {
		case clear[i] || hasStr(j.Flags, "F_OVERLAY") || j.Shader == "csgo_static_overlay":
			kind = tileKindSeeThrough
		case holes[i]:
			kind = tileKindHoles
		}
		paint := int32(-1)
		var col, col2 int32
		if strings.HasPrefix(j.Shader, "csgo_environment") && kind == tileKindSolid {
			col = c.tex(t["color"], tileLayerOf(j, 1))
			col2 = c.tex(t["color2"], tileLayerOf(j, 2))
			paint = -2
		} else {
			col = c.tex(t["color"], tileLayer{})
			col2 = c.tex(t["color2"], tileLayer{})
			if hasStr(j.Flags, "F_TINT_MASK") {
				paint = c.tex(t["tintmask"], tileLayer{})
			}
		}
		rgb, ok := vec3(j.Vectors["g_vColorTint"])
		if !ok {
			rgb = [3]float32{1, 1, 1}
		}
		if col < 0 {
			rgb = [3]float32{.4, .4, .4}
			if strings.Contains(j.Shader, "water") {
				rgb = tileWaterColour(j.Vectors)
			}
		}
		mask := int32(-1)
		if _, ok := t["color2"]; ok {
			mask = c.tex(t["blendmask"], tileLayer{})
		}
		amount := float32(1)
		if a, ok := j.Floats["g_flModelTintAmount"]; ok {
			amount = float32(a)
		}
		out[i] = tileMaterial{
			Color: col, Color2: col2, Mask: mask, Kind: kind,
			Scale:  vec2(j.Vectors["g_vTexCoordScale"], [2]float32{1, 1}),
			Offset: vec2(j.Vectors["g_vTexCoordOffset"], [2]float32{0, 0}),
			RGB:    rgb, Cutoff: .5, Paint: paint, Amount: amount,
		}
	}
	return tileTable{Mats: out, Tex: c.ims}
}

// tileWaterColour is the colour of water without a picture: the mean of its
// fog and decay colours, darkened to 80%. The default is a dark teal.
func tileWaterColour(v map[string][]float64) [3]float32 {
	var sum [3]float64
	n := 0
	for _, k := range []string{"g_vWaterFogColor", "g_vWaterDecayColor"} {
		if c := v[k]; len(c) >= 3 {
			for i := range sum {
				sum[i] += c[i]
			}
			n++
		}
	}
	base := [3]float64{.3, .4, .4}
	if n > 0 {
		for i := range base {
			base[i] = sum[i] / float64(n)
		}
	}
	return [3]float32{float32(base[0] * .8), float32(base[1] * .8), float32(base[2] * .8)}
}

// table is the material table of the base: the drawing parameters of every
// material and the textures they use (see tileMaterialTable).
func (b *tileBase) table(used []bool, most int) tileTable {
	return tileMaterialTable(b.v, b.Mats, b.Holes, b.Clear, used, most)
}
