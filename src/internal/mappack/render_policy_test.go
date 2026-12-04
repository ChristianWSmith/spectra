package mappack

import (
	"testing"

	"github.com/ChristianWSmith/spectra/internal/source2"
)

// The occlusion rule of FINDINGS.md §5 (Option A), pinned on synthetic
// material records: the shader and F_* flags decide, the name never does for
// a material that decoded, and the name list is the undecodable fallback.
func TestSkipByDeclMaterialDeclarations(t *testing.T) {
	cases := []struct {
		name string
		decl *materialDecl
		mat  string
		want bool
	}{
		{
			name: "glass shader drops",
			decl: &materialDecl{shader: "csgo_glass", flags: map[string]bool{}},
			mat:  "materials/glass/hr_glass_001.vmat",
			want: true,
		},
		{
			name: "opaque twin of a glass material keeps",
			decl: &materialDecl{shader: "csgo_environment", flags: map[string]bool{}},
			mat:  "materials/de_overpass/glass/safety_glass_1_opaque.vmat",
			want: false,
		},
		{
			name: "translucent generic shader drops",
			decl: &materialDecl{shader: "csgo_vertexlitgeneric", flags: map[string]bool{"F_TRANSLUCENT": true}},
			mat:  "materials/models/props/cs_assault/warehouseskylightglass_a.vmat",
			want: true,
		},
		{
			name: "translucent static overlay keeps",
			decl: &materialDecl{shader: "csgo_static_overlay", flags: map[string]bool{"F_TRANSLUCENT": true}},
			mat:  "materials/de_nuke/hr_nuke/puddle_sheet_001.vmat",
			want: false,
		},
		{
			name: "translucent lightmappedgeneric keeps",
			decl: &materialDecl{shader: "csgo_lightmappedgeneric", flags: map[string]bool{"F_TRANSLUCENT": true}},
			mat:  "materials/de_dust2/overlay_test.vmat",
			want: false,
		},
		{
			name: "effects shader drops without a flag",
			decl: &materialDecl{shader: "csgo_effects", flags: map[string]bool{}},
			mat:  "materials/effects/glows/sun_disc_glow_001b.vmat",
			want: true,
		},
		{
			name: "water shader drops",
			decl: &materialDecl{shader: "csgo_water_fancy", flags: map[string]bool{}},
			mat:  "materials/liquids/nuke_water.vmat",
			want: true,
		},
		{
			name: "solid shader without translucency keeps",
			decl: &materialDecl{shader: "csgo_complex", flags: map[string]bool{}},
			mat:  "materials/de_train/bricks.vmat",
			want: false,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := skipByDecl(c.decl, c.mat); got != c.want {
				t.Errorf("skipByDecl(%+v, %q) = %v, want %v", c.decl, c.mat, got, c.want)
			}
		})
	}
}

// The fallback half of FINDINGS.md §5: the name list decides ONLY for
// undecodable materials, and never reaches a material that decoded — the
// precision fix the recommendation pins (the substring rule's solid false
// drops are gone for every decodable material).
func TestSkipByNameListOnlyWhenUndecodable(t *testing.T) {
	cases := []struct {
		name string
		decl *materialDecl
		mat  string
		want bool
	}{
		{
			name: "undecodable glass name falls back to the list",
			decl: nil,
			mat:  "materials/models/props/de_nuke/hr_nuke/metal_door_001/metal_door_001_glass.vmat",
			want: true,
		},
		{
			name: "undecodable smoke card falls back to the list",
			decl: nil,
			mat:  "materials/effects/smoke/dust_001.vmat",
			want: true,
		},
		{
			name: "undecodable non-matching name keeps",
			decl: nil,
			mat:  "materials/de_cache/concrete_wall_01.vmat",
			want: false,
		},
		{
			name: "decodable material with glass in the name keeps",
			decl: &materialDecl{shader: "csgo_environment", flags: map[string]bool{}},
			mat:  "materials/de_train/hr_train_s2/train_windows/train_window_old_factory_glass_01_broken_opaque.vmat",
			want: false,
		},
		{
			name: "decodable window frame keeps",
			decl: &materialDecl{shader: "csgo_complex", flags: map[string]bool{}},
			mat:  "materials/glass/hr_g/hr_glass_window_frame_001.vmat",
			want: false,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := skipByDecl(c.decl, c.mat); got != c.want {
				t.Errorf("skipByDecl(%+v, %q) = %v, want %v", c.decl, c.mat, got, c.want)
			}
		})
	}
}

// Draw calls name materials without the materials/ root and with the .vmat
// suffix; both candidate spellings must be offered to the reader.
func TestMaterialFileCandidates(t *testing.T) {
	cases := []struct {
		mat  string
		want []string
	}{
		{
			mat:  "materials/glass/hr_glass_001.vmat",
			want: []string{"materials/glass/hr_glass_001.vmat_c"},
		},
		{
			mat: "models/de_cache_s2/windows_plastic_01/ch2_window_plastic_01.vmat",
			want: []string{
				"models/de_cache_s2/windows_plastic_01/ch2_window_plastic_01.vmat_c",
				"materials/models/de_cache_s2/windows_plastic_01/ch2_window_plastic_01.vmat_c",
			},
		},
	}
	for _, c := range cases {
		got := materialFileCandidates(c.mat)
		if len(got) != len(c.want) {
			t.Errorf("materialFileCandidates(%q) = %v, want %v", c.mat, got, c.want)
			continue
		}
		for i := range got {
			if got[i] != c.want[i] {
				t.Errorf("materialFileCandidates(%q)[%d] = %q, want %q", c.mat, i, got[i], c.want[i])
			}
		}
	}
}

// The drop itself works off the per-material skip mask, triangle by triangle,
// and takes the material ids with them.
func TestDropSkippedMaterialsById(t *testing.T) {
	mesh := source2.Mesh{Triangles: []source2.Triangle{
		{0, 1, 2}, {3, 4, 5}, {6, 7, 8},
	}}
	mats := [][]uint16{{0, 1, 2}}
	skip := []bool{false, true, false}
	out, outMats := dropSkippedMaterials([]source2.Mesh{mesh}, mats, skip)
	if got := len(out[0].Triangles); got != 2 {
		t.Errorf("kept %d triangles, want 2", got)
	}
	if got := outMats[0]; len(got) != 2 || got[0] != 0 || got[1] != 2 {
		t.Errorf("kept material ids %v, want [0 2]", got)
	}
}
