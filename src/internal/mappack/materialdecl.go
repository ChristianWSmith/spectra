package mappack

import (
	"math"
	"strings"

	"github.com/ChristianWSmith/spectra/internal/source2"
)

// materialDecl is a compiled material's own declarations: the shader it
// renders with and the F_* render flags it carries. A material states
// whether it occludes; the render-geometry filter reads that instead of
// guessing physics from the name (FINDINGS.md §4, "the finding — the
// material already declares itself"). It also carries what the per-ray
// alpha test needs: the alpha-test reference and the base color texture
// (g_tColor), read in the same pass.
type materialDecl struct {
	shader      string          // m_shaderName with the ".vfx" suffix stripped
	flags       map[string]bool // m_intParams entries named F_*, by presence
	alphaRef    float64         // g_flAlphaTestReference (only when declared)
	hasAlphaRef bool            // whether the material declares one
	colorTex    string          // g_tColor texture resource path ("" when none)
	// surfaceProp is the PhysicsSurfaceProperties string attribute — the
	// declaration-based ladder signal (CS2.md "Ladder identification via
	// RENDER materials": "PhysicsSurfaceProperties: ladder" decides, never
	// the material's name). "" when the material declares none.
	surfaceProp string
}

// alphaReference is the material's alpha-test reference as a byte threshold
// (texels with alpha >= this render opaque). The conventional 0.5 applies
// when the material declares none; the value is scaled the way the renderer
// compares it (0.5 → 128).
func (d *materialDecl) alphaReference() uint8 {
	ref := 0.5
	if d != nil && d.hasAlphaRef {
		ref = d.alphaRef
	}
	b := math.Ceil(ref * 255)
	if b < 0 {
		return 0
	}
	if b > 255 {
		return 255
	}
	return uint8(b)
}

// materialFileCandidates lists the .vmat_c paths one render-geometry material
// name might resolve to: as written (the ".vmat" suffix replaced by
// ".vmat_c"), and — for names not rooted at materials/, which draw calls
// commonly are not (models/…, weapons/…) — the same under materials/, the
// namespace every compiled material lives in.
func materialFileCandidates(name string) []string {
	base := strings.TrimSuffix(name, ".vmat") + ".vmat_c"
	out := []string{base}
	if !strings.HasPrefix(base, "materials/") {
		out = append(out, "materials/"+base)
	}
	return out
}

// readMaterialDecl resolves a render-geometry material name to its compiled
// .vmat_c through v (the map's archive chained with the shared one) and
// reads the declarations the occlusion filter keys off (FINDINGS.md §4).
//
// It returns nil when the material is undecodable — no .vmat_c found, a
// resource or KV3 form the readers refuse (a KV3 version outside 3 to 5), or
// no DATA block. The census (FINDINGS.md §1) counted 213 undecodable materials
// then (70 of them KV3 v3, which the readers now decode, and 143 missing
// files); the caller falls back to the name list for the undecodable ones and
// for nothing else (FINDINGS.md §5, Option A).
func readMaterialDecl(v resourceReader, name string) *materialDecl {
	for _, path := range materialFileCandidates(name) {
		data, found, err := v.read(path)
		if err != nil || !found {
			continue
		}
		blocks, err := source2.ParseResource(data)
		if err != nil {
			return nil
		}
		db, ok := source2.FindBlock(blocks, "DATA")
		if !ok {
			return nil
		}
		kv, err := source2.Decode(db)
		if err != nil {
			return nil
		}
		root, _ := kv.Root.(map[string]any)
		decl := &materialDecl{flags: map[string]bool{}}
		if s, ok := root["m_shaderName"].(string); ok {
			decl.shader = strings.TrimSuffix(s, ".vfx")
		}
		// Presence of the param name is the flag, matching the census the
		// recommendation was measured over (material_flags.csv): no param
		// value is consulted.
		if params, ok := root["m_intParams"].([]any); ok {
			for _, p := range params {
				pm, _ := p.(map[string]any)
				if n, ok := pm["m_name"].(string); ok && strings.HasPrefix(n, "F_") {
					decl.flags[n] = true
				}
			}
		}
		// The per-ray alpha test's inputs: the alpha-test reference and the
		// base color texture (g_tColor, else the first g_tColor* variant —
		// the csgo shader convention; fancy water declares no albedo at all).
		if params, ok := root["m_floatParams"].([]any); ok {
			for _, p := range params {
				pm, _ := p.(map[string]any)
				if n, ok := pm["m_name"].(string); ok && n == "g_flAlphaTestReference" {
					if v, ok := pm["m_flValue"].(float64); ok {
						decl.alphaRef, decl.hasAlphaRef = v, true
					}
				}
			}
		}
		if params, ok := root["m_textureParams"].([]any); ok {
			for _, p := range params {
				pm, _ := p.(map[string]any)
				n, _ := pm["m_name"].(string)
				v, _ := pm["m_pValue"].(string)
				if n == "g_tColor" {
					decl.colorTex = v
					break
				}
				if decl.colorTex == "" && strings.HasPrefix(n, "g_tColor") {
					decl.colorTex = v
				}
			}
		}
		// The declaration-based surface property: PhysicsSurfaceProperties
		// (ladder, etc.) lives in m_stringAttributes — read verbatim, no
		// name matching (the ladder census keys off exactly this value).
		if attrs, ok := root["m_stringAttributes"].([]any); ok {
			for _, p := range attrs {
				pm, _ := p.(map[string]any)
				n, _ := pm["m_name"].(string)
				if n == "PhysicsSurfaceProperties" {
					decl.surfaceProp, _ = pm["m_value"].(string)
				}
			}
		}
		return decl
	}
	return nil
}
