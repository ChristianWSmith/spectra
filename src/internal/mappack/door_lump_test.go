package mappack

import (
	"fmt"
	"strings"
	"testing"
)

// Characterization: what do door entities look like in a map's entity lump?
// Pins the two facts state-aware door occlusion leans on — (1) every door
// carries a `model` key ending .vmdl, so re-adding the excluded render classes
// would load their geometry, and (2) every door spawns closed (`spawnpos=0`
// per FuncDoorSpawnPos_t / PropDoorRotatingSpawnPos_t), so the lump pose is
// the closed pose for the shipped maps.
//
// History: a throwaway probe over all ten supported maps (2026-12-04) first
// recorded these; this test keeps the assertions. Doors are sparse — de_nuke
// 4× prop_door_rotating, de_vertigo 2× func_door_rotating, de_cache /
// de_inferno / de_overpass 1× each, zero on de_ancient, de_anubis, de_dust2,
// de_mirage, de_train.
//
// Skip-if-absent: needs a local CS2 install (same rule as real_install_test).
func TestDoorEntitiesSpawnClosedWithModelKeys(t *testing.T) {
	cs2 := FindCS2("")
	if cs2 == "" {
		t.Skip("no local CS2 install")
	}
	for _, m := range []string{"de_nuke", "de_vertigo", "de_cache", "de_inferno", "de_overpass"} {
		lumps, err := entityValues(cs2, m)
		if err != nil {
			t.Errorf("%s: %v", m, err)
			continue
		}
		for li, ents := range lumps {
			for _, vs := range ents {
				class, _ := vs["classname"].(string)
				if !strings.Contains(class, "door") {
					continue
				}
				model, _ := vs["model"].(string)
				if !strings.HasSuffix(strings.TrimSuffix(model, "_c"), ".vmdl") {
					t.Errorf("%s lump %d: %s model=%q does not end in .vmdl (placedMeshes would skip it)", m, li, class, model)
				}
				spawnRaw, ok := vs["spawnpos"]
				if !ok {
					t.Errorf("%s lump %d: %s has no spawnpos key (cannot pin spawn-closed)", m, li, class)
					continue
				}
				if s := fmt.Sprint(spawnRaw); s != "0" {
					t.Errorf("%s lump %d: %s spawnpos=%s (not spawn-closed; lump pose is not the closed pose)", m, li, class, s)
				}
			}
		}
	}
}
