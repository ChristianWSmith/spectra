package mappack

import "strings"

// The render-geometry policy. The world used for sight lines is the map's
// render geometry (the textured world the player sees), sorted into
// three buckets: known-solid (kept — it occludes), known-clear (dropped) and
// unknown (kept — only evidence of transparency takes geometry out; an
// undecodable material behaves exactly as it did before the labels, see
// render_alpha.go).
//
// Known-clear comes in two kinds. MATERIALS are decided from their own
// compiled declarations (their shader and F_* flags, read in
// readMaterialDecl), not from their name: the name is a human label, and the
// substring rule dropped solid window frames and opaque twins while keeping
// water and glow cards (FINDINGS.md §3, "the name is a human label"). A
// material that cannot be decoded falls back to the name list (skipByDecl).
// Parallax glass and legacy water stay (ratified owner calls, FINDINGS.md
// §6); foliage stays (CS2.md). An alpha-tested material that the declaration
// rule keeps is then labelled by its composed coverage over the map's
// geometry — mostly holes ⇒ clear, mostly opaque ⇒ solid (see render_alpha.go).
//
// ENTITIES are the other kind. Breakables, moving brushes and physics props
// are placed in one state, but a kill can happen with them in another (crates
// broken, brushes moved); with them in, lines the server recorded as kills
// were blocked, so they stay out — the conservative, more-permissive side
// (the random-pair control shows the cost). DOORS are the ratified exception:
// they are excluded from the static world (their leaf moves) and re-admitted
// pose-gated through the per-map door artifact (<map>.doors), placed at the
// leaf pose the demo actually transmitted at each tick. The gate probe
// established why a single fixed state cannot serve: at their closed lump
// pose doors blocked 3 of the 946 acceptance kills, and doors are open at
// kills routinely (80 open observations at nuke kills) — with the swing
// direction varying per opening, only pose-at-tick is truth. Doors with no
// observed pose (PVS-absent, brush doors, unknown) fall back to the closed
// lump pose — the conservative default for every unknown (CS2.md, "Door
// entities in demos and in the entity lump").
var renderExcludedClasses = map[string]bool{
	// Doors: excluded from the static .render (the leaf moves) and routed
	// into the door artifact instead — see renderDoorClasses.
	"prop_door_rotating":       true,
	"func_door":                true,
	"func_door_rotating":       true,
	"func_movelinear":          true,
	"func_rotating":            true,
	"func_brush":               true,
	"func_breakable":           true,
	"func_breakable_surf":      true,
	"prop_dynamic":             true,
	"prop_dynamic_override":    true,
	"prop_physics":             true,
	"prop_physics_multiplayer": true,
	"prop_physics_override":    true,
}

// renderDoorClasses are the excluded classes whose geometry moves as one
// leaf around a hinge: they are routed OUT of the static .render mesh and
// INTO the per-map door artifact (<map>.doors), where each door keeps its
// closed pose so the sight-line occluder can place it at the pose the demo
// transmitted (pose-gated occlusion — the comment block above). Every other
// excluded class stays out of both artifacts. The set is a subset of
// renderExcludedClasses (TestRenderDoorRouting pins it): the static path
// never carries door geometry.
var renderDoorClasses = map[string]bool{
	"prop_door_rotating": true,
	"func_door":          true,
	"func_door_rotating": true,
}

// doorClass reports whether an entity class is a door: excluded from the
// static render geometry and re-admitted, pose-gated, through the door
// artifact.
func doorClass(class string) bool { return renderDoorClasses[class] }

// renderSkipMaterials are name fragments of materials left out of the render
// geometry. They are the FALLBACK ONLY, for materials whose compiled file
// could not be read (FINDINGS.md §5, Option A: "the existing name list,
// applied only to the 213 undecodable materials"). A material that decoded is
// decided by its own declarations and never by its name — that is the
// precision fix: the substring rule dropped 71 materials the records call
// solid (opaque twins, window frames, blinds) while keeping 35 see-through
// ones (FINDINGS.md §3a, §3b).
var renderSkipMaterials = []string{"effects/smoke", "effects/steam", "lightshaft", "puddle", "glass"}

// seeThroughShaders are the shaders whose materials never occlude: true
// glass, fancy water surfaces, and additive effect cards. The opaque twin of
// a transparent material renders with a different shader, so it is kept
// without a name-based exception (FINDINGS.md §5, Option A — the shader half
// of the rule).
var seeThroughShaders = map[string]bool{
	"csgo_glass":       true, // FINDINGS.md §4: csgo_glass.vfx catches true glass
	"csgo_water_fancy": true, // FINDINGS.md §4: water surfaces, which no name rule covered
	"csgo_effects":     true, // FINDINGS.md §4: additive particle/glow cards
}

// translucentNeutralShaders are the shaders where F_TRANSLUCENT does NOT make
// a material see-through: decals and overlays, where the wall behind the
// material still occludes, so dropping the geometry would open sight lines
// the server considered blocked (FINDINGS.md §4, §5 — the flag half of the
// rule).
var translucentNeutralShaders = map[string]bool{
	"csgo_static_overlay":     true, // FINDINGS.md §4: decal/overlay shader
	"csgo_lightmappedgeneric": true, // FINDINGS.md §4: the world's own surface shader
}

// skipByDecl reports whether a material's triangles leave the render
// geometry, applying the rule of FINDINGS.md §5 (Option A) exactly:
//
//	drop   if shader ∈ seeThroughShaders
//	   or (F_TRANSLUCENT and shader ∉ translucentNeutralShaders)
//	keep   otherwise
//	fallback: the name list, only when decl is nil (undecodable)
//
// decl is the material's own declarations, nil when its compiled file could
// not be read; name is the geometry material name the fallback matches
// against. PhysicsSurfaceProperties is deliberately NOT an input: the opaque
// twin of a transparent material declares the same surface class, so only
// the shader separates the two (FINDINGS.md §4, "what each field buys").
func skipByDecl(decl *materialDecl, name string) bool {
	if decl == nil {
		return skipMaterial(name) // the undecodable fallback (FINDINGS.md §5)
	}
	if seeThroughShaders[decl.shader] {
		return true
	}
	if decl.flags["F_TRANSLUCENT"] && !translucentNeutralShaders[decl.shader] {
		return true
	}
	return false
}

// skipMaterial reports whether a material name matches the fallback list.
// Case-folded substring match, as the census audited it (FINDINGS.md §3) —
// it is only ever reached for materials that could not be decoded.
func skipMaterial(name string) bool {
	low := strings.ToLower(name)
	for _, s := range renderSkipMaterials {
		if strings.Contains(low, s) {
			return true
		}
	}
	return false
}
