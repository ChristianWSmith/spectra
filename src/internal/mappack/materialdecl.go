package mappack

import (
	"strings"

	"github.com/ChristianWSmith/spectra/internal/source2"
)

// materialDecl is a compiled material's own declarations: the shader it
// renders with and the F_* render flags it carries. A material states
// whether it occludes; the render-geometry filter reads that instead of
// guessing physics from the name (FINDINGS.md §4, "the finding — the
// material already declares itself").
type materialDecl struct {
	shader string          // m_shaderName with the ".vfx" suffix stripped
	flags  map[string]bool // m_intParams entries named F_*, by presence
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
// resource or KV3 form the readers refuse (KV3 v3), or no DATA block. Those
// are the census's 213 undecodable materials (70 KV3 v3 + 143 missing
// files, FINDINGS.md §1); the caller falls back to the name list for exactly
// those and for nothing else (FINDINGS.md §5, Option A).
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
		return decl
	}
	return nil
}
