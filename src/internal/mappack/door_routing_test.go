package mappack

import "testing"

// TestRenderDoorRouting pins the split the door artifact exists for: the
// three door classes leave the static .render and land in <map>.doors, and
// every other excluded dynamic class stays out of BOTH artifacts. The
// routing is the single filter site (doorClass, consulted by doorMeshes;
// excluded still gates placedMeshes), so this table is the mechanical proof
// that no door geometry reaches the static world.
func TestRenderDoorRouting(t *testing.T) {
	doors := []string{"prop_door_rotating", "func_door", "func_door_rotating"}
	for _, c := range doors {
		if !doorClass(c) {
			t.Errorf("%s: not routed to the door artifact", c)
		}
		if !excluded(c) {
			t.Errorf("%s: not excluded from the static render geometry", c)
		}
	}
	// The dynamic classes that must NOT be re-admitted anywhere: excluded
	// from the static world, absent from the door artifact.
	staysOut := []string{
		"func_movelinear", "func_rotating", "func_brush", "func_breakable",
		"func_breakable_surf", "prop_dynamic", "prop_dynamic_override",
		"prop_physics", "prop_physics_multiplayer", "prop_physics_override",
	}
	for _, c := range staysOut {
		if doorClass(c) {
			t.Errorf("%s: routed to the door artifact, but it is not a door", c)
		}
		if !excluded(c) {
			t.Errorf("%s: no longer excluded from the static render geometry", c)
		}
	}
	// The door set is a subset of the excluded set: a class routed to the
	// artifact can never also be placed into the static world.
	for c := range renderDoorClasses {
		if !renderExcludedClasses[c] {
			t.Errorf("%s: in renderDoorClasses but not renderExcludedClasses", c)
		}
	}
	// World geometry is never routed anywhere: a door classname is what
	// selects a door, so an ordinary brush entity stays in the static world.
	if doorClass("func_wall") || doorClass("func_detail") {
		t.Error("a world brush class routed to the door artifact")
	}
}
