package store

import (
	"encoding/json"
	"errors"
	"math"
	"reflect"
	"strings"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/zones"
)

// squareZone is an axis-aligned square zone with the given name.
func squareZone(name string) models.Zone {
	return models.Zone{Name: name, Polygon: [][2]float64{{0, 0}, {10, 0}, {10, 10}, {0, 10}}}
}

// TestZoneSetUserCRUD: a user set is created, listed (map and origin filters), read back with its
// zones in position order, renamed, and deleted; a name held by any other set is refused.
func TestZoneSetUserCRUD(t *testing.T) {
	s := openMem(t)
	made, err := s.SaveUserZoneSet(models.ZoneSet{Name: "mine", Map: "de_mirage",
		Zones: []models.Zone{squareZone("A"), squareZone("B")}})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if made.ID == 0 || made.Origin != "user" || len(made.Zones) != 2 || made.Zones[0].Label != "A" {
		t.Fatalf("created set = %+v", made)
	}
	if _, err := s.SaveUserZoneSet(models.ZoneSet{Name: "other", Map: "de_dust2"}); err != nil {
		t.Fatalf("second map: %v", err)
	}
	all, err := s.ListZoneSets("de_mirage", nil)
	if err != nil || len(all) != 1 || len(all[0].Zones) != 0 {
		t.Fatalf("list de_mirage = %+v, %v (want one summary without zones)", all, err)
	}
	none, _ := s.ListZoneSets("de_mirage", []string{"extracted"})
	if len(none) != 0 {
		t.Fatalf("origin filter extracted = %+v, want none", none)
	}
	renamed, err := s.SaveUserZoneSet(models.ZoneSet{ID: made.ID, Name: "renamed", Map: "de_mirage",
		Zones: []models.Zone{squareZone("C")}})
	if err != nil || renamed.Name != "renamed" || len(renamed.Zones) != 1 || renamed.Zones[0].Name != "C" {
		t.Fatalf("rename+replace = %+v, %v", renamed, err)
	}
	if _, err := s.SaveUserZoneSet(models.ZoneSet{Name: "renamed", Map: "de_mirage"}); !errors.Is(err, ErrZoneSetNameTaken) {
		t.Fatalf("create with a taken name: err = %v, want ErrZoneSetNameTaken", err)
	}
	if _, err := s.SaveUserZoneSet(models.ZoneSet{ID: made.ID, Name: "other", Map: "de_mirage"}); !errors.Is(err, ErrZoneSetNameTaken) {
		t.Fatalf("rename onto a taken name: err = %v, want ErrZoneSetNameTaken", err)
	}
	if err := s.DeleteZoneSet(made.ID); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if _, err := s.GetZoneSet(made.ID); !errors.Is(err, ErrZoneSetNotFound) {
		t.Fatalf("get after delete: err = %v, want ErrZoneSetNotFound", err)
	}
}

// TestZoneSetNameClashWithExtracted: a user set cannot take an extracted set's name.
func TestZoneSetNameClashWithExtracted(t *testing.T) {
	s := openMem(t)
	if _, err := seedExtractedZoneSet(t, s, "de_mirage", []models.Zone{squareZone("A")}); err != nil {
		t.Fatalf("seedExtractedZoneSet: %v", err)
	}
	if _, err := s.SaveUserZoneSet(models.ZoneSet{Name: "de_mirage", Map: "de_mirage"}); !errors.Is(err, ErrZoneSetNameTaken) {
		t.Fatalf("user set on the extracted name: err = %v, want ErrZoneSetNameTaken", err)
	}
}

// TestZoneSetReadOnlyOrigins: extracted sets refuse edit and delete; copying one makes an editable user set.
func TestZoneSetReadOnlyOrigins(t *testing.T) {
	s := openMem(t)
	id, err := seedExtractedZoneSet(t, s, "de_mirage", []models.Zone{squareZone("A")})
	if err != nil {
		t.Fatalf("seedExtractedZoneSet: %v", err)
	}
	if _, err := s.SaveUserZoneSet(models.ZoneSet{ID: id, Name: "x", Map: "de_mirage"}); !errors.Is(err, ErrZoneSetRenamed) {
		t.Fatalf("rename extracted: err = %v, want ErrZoneSetRenamed", err)
	}
	if err := s.DeleteZoneSet(id); !errors.Is(err, ErrZoneSetReadOnly) {
		t.Fatalf("delete extracted: err = %v, want ErrZoneSetReadOnly", err)
	}
	cp, err := s.CopyZoneSet(id, "my copy")
	if err != nil {
		t.Fatalf("copy: %v", err)
	}
	if cp.Origin != "user" || cp.ID == id || len(cp.Zones) != 1 {
		t.Fatalf("copy = %+v", cp)
	}
}

// TestZoneSetValidation: the structural rules refuse what they name.
func TestZoneSetValidation(t *testing.T) {
	ok := squareZone("A")
	lo, hi := 5.0, 1.0
	cases := map[string]models.ZoneSet{
		"non-map":      {Name: "n", Map: "cs_office", Zones: []models.Zone{ok}},
		"no name":      {Name: "  ", Map: "de_mirage"},
		"long name":    {Name: strings.Repeat("x", 61), Map: "de_mirage"},
		"zone no name": {Name: "n", Map: "de_mirage", Zones: []models.Zone{{Polygon: ok.Polygon}}},
		"two points":   {Name: "n", Map: "de_mirage", Zones: []models.Zone{{Name: "z", Polygon: [][2]float64{{0, 0}, {1, 1}}}}},
		"NaN point":    {Name: "n", Map: "de_mirage", Zones: []models.Zone{{Name: "z", Polygon: [][2]float64{{0, 0}, {1, 0}, {0, math.NaN()}}}}},
		"no area":      {Name: "n", Map: "de_mirage", Zones: []models.Zone{{Name: "z", Polygon: [][2]float64{{0, 0}, {1, 1}, {2, 2}}}}},
		"z inverted":   {Name: "n", Map: "de_mirage", Zones: []models.Zone{{Name: "z", Polygon: ok.Polygon, ZMin: &lo, ZMax: &hi}}},
	}
	s := openMem(t)
	for name, set := range cases {
		if _, err := s.SaveUserZoneSet(set); err == nil {
			t.Errorf("%s: saved, want refused", name)
		}
	}
}

// TestZoneSetCascadeAndSelection: the selection chain is selection, else extracted, else none; a
// selection on another map is refused; deleting the selected set drops the selection (cascade).
func TestZoneSetCascadeAndSelection(t *testing.T) {
	s := openMem(t)
	if _, ok, err := s.ActiveZoneSet("de_mirage"); err != nil || ok {
		t.Fatalf("no sets: active = %v, %v; want none", ok, err)
	}
	extID, err := seedExtractedZoneSet(t, s, "de_mirage", []models.Zone{squareZone("E")})
	if err != nil {
		t.Fatalf("seedExtractedZoneSet: %v", err)
	}
	act, ok, err := s.ActiveZoneSet("de_mirage")
	if err != nil || !ok || act.ID != extID {
		t.Fatalf("extracted fallback: active = %+v (%v, %v), want id %d", act, ok, err, extID)
	}
	user, err := s.SaveUserZoneSet(models.ZoneSet{Name: "u", Map: "de_mirage", Zones: []models.Zone{squareZone("U")}})
	if err != nil {
		t.Fatalf("user set: %v", err)
	}
	if err := s.SetActiveZoneSet("de_dust2", user.ID); err == nil {
		t.Fatalf("select a de_mirage set on de_dust2: want refused")
	}
	if err := s.SetActiveZoneSet("de_mirage", user.ID); err != nil {
		t.Fatalf("select: %v", err)
	}
	act, _, _ = s.ActiveZoneSet("de_mirage")
	if act.ID != user.ID {
		t.Fatalf("selection ignored: active = %d, want %d", act.ID, user.ID)
	}
	if err := s.DeleteZoneSet(user.ID); err != nil {
		t.Fatalf("delete selected: %v", err)
	}
	act, ok, _ = s.ActiveZoneSet("de_mirage")
	if !ok || act.ID != extID {
		t.Fatalf("after deleting the selection: active = %d (%v), want extracted %d", act.ID, ok, extID)
	}
	if err := s.SetActiveZoneSet("de_mirage", extID); err != nil {
		t.Fatalf("select extracted: %v", err)
	}
	if err := s.ClearActiveZoneSet("de_mirage"); err != nil {
		t.Fatalf("clear: %v", err)
	}
	act, _, _ = s.ActiveZoneSet("de_mirage")
	if act.ID != extID {
		t.Fatalf("after clear: active = %d, want extracted %d", act.ID, extID)
	}
}

// TestUpsertExtractedKeepsID: re-extraction replaces the extracted zones in place (same id, same
// row count rules), and a taken map-id name falls to the next free "<map> N" name.
func TestUpsertExtractedKeepsID(t *testing.T) {
	s := openMem(t)
	if _, err := s.SaveUserZoneSet(models.ZoneSet{Name: "de_mirage", Map: "de_mirage"}); err != nil {
		t.Fatalf("squat the name: %v", err)
	}
	id1, err := seedExtractedZoneSet(t, s, "de_mirage", []models.Zone{squareZone("A"), squareZone("B")})
	if err != nil {
		t.Fatalf("first extract: %v", err)
	}
	set, err := s.GetZoneSet(id1)
	if err != nil || set.Name != "de_mirage 2" || len(set.Zones) != 2 {
		t.Fatalf("first extract set = %+v, %v; want name %q with 2 zones", set, err, "de_mirage 2")
	}
	id2, err := seedExtractedZoneSet(t, s, "de_mirage", []models.Zone{squareZone("C")})
	if err != nil {
		t.Fatalf("re-extract: %v", err)
	}
	set, _ = s.GetZoneSet(id2)
	if id2 != id1 || len(set.Zones) != 1 || set.Zones[0].Name != "C" {
		t.Fatalf("re-extract: id %d (want %d), zones %+v", id2, id1, set.Zones)
	}
	if _, err := seedExtractedZoneSet(t, s, "cs_office", nil); err == nil {
		t.Fatalf("extract a non-defuse map: want refused")
	}
}

// TestZoneSetPlanesRoundTrip: an extracted zone's planes, centroid and height bounds survive the
// database.
func TestZoneSetPlanesRoundTrip(t *testing.T) {
	s := openMem(t)
	zmin, zmax := 0.0, 64.0
	cen := [3]float64{5, 5, 32}
	zn := models.Zone{Name: "P", Label: "Pit", Polygon: squareZone("P").Polygon, ZMin: &zmin, ZMax: &zmax,
		Planes: [][4]float64{{1, 0, 0, 10}, {-1, 0, 0, 0}}, Centroid: &cen}
	id, err := seedExtractedZoneSet(t, s, "de_mirage", []models.Zone{zn})
	if err != nil {
		t.Fatalf("seedExtractedZoneSet: %v", err)
	}
	set, err := s.GetZoneSet(id)
	if err != nil || len(set.Zones) != 1 {
		t.Fatalf("get: %+v, %v", set, err)
	}
	got := set.Zones[0]
	if got.Label != "Pit" || len(got.Planes) != 2 || got.Planes[0] != zn.Planes[0] || got.Centroid == nil || *got.Centroid != cen {
		t.Fatalf("round trip = %+v", got)
	}
	if got.ZMin == nil || got.ZMax == nil || *got.ZMin != 0 || *got.ZMax != 64 {
		t.Fatalf("z bounds lost: %+v", got)
	}
}

// TestZoneSetHullValidation: a user set's planes and centroid are checked before the save. A
// malformed hull (non-finite, zero normal, too many planes, non-finite centroid or height) is
// refused, so none of it reaches zones.ZoneAt.
func TestZoneSetHullValidation(t *testing.T) {
	inf := math.Inf(1)
	many := make([][4]float64, maxZonePlanes+1)
	for i := range many {
		many[i] = [4]float64{1, 0, 0, 1}
	}
	cen := [3]float64{5, 5, 5}
	badCen := [3]float64{5, math.NaN(), 5}
	cases := map[string]models.Zone{
		"plane NaN":        {Name: "z", Polygon: squareZone("z").Polygon, Planes: [][4]float64{{1, 0, 0, math.NaN()}}},
		"plane Inf normal": {Name: "z", Polygon: squareZone("z").Polygon, Planes: [][4]float64{{inf, 0, 0, 1}}},
		"zero normal":      {Name: "z", Polygon: squareZone("z").Polygon, Planes: [][4]float64{{0, 0, 0, 1}}},
		"too many planes":  {Name: "z", Polygon: squareZone("z").Polygon, Planes: many},
		"centroid NaN":     {Name: "z", Polygon: squareZone("z").Polygon, Centroid: &badCen},
		"zMin Inf":         {Name: "z", Polygon: squareZone("z").Polygon, ZMin: &inf},
	}
	s := openMem(t)
	for name, zn := range cases {
		if _, err := s.SaveUserZoneSet(models.ZoneSet{Name: "n", Map: "de_mirage", Zones: []models.Zone{zn}}); err == nil {
			t.Errorf("%s: saved, want refused", name)
		}
	}
	ok := squareZone("ok")
	ok.Planes = [][4]float64{{1, 0, 0, 10}, {-1, 0, 0, 0}, {0, 1, 0, 10}, {0, -1, 0, 0}, {0, 0, 1, 64}, {0, 0, -1, 0}}
	ok.Centroid = &cen
	if _, err := s.SaveUserZoneSet(models.ZoneSet{Name: "good", Map: "de_mirage", Zones: []models.Zone{ok}}); err != nil {
		t.Fatalf("well-formed hull refused: %v", err)
	}
}

// TestCopyExtractedKeepsHull: copying an extracted set keeps its planes and centroid, so the copy
// resolves a point exactly as the extracted set does.
func TestCopyExtractedKeepsHull(t *testing.T) {
	s := openMem(t)
	cen := [3]float64{5, 5, 32}
	zmin, zmax := 0.0, 64.0
	zn := models.Zone{Name: "P", Polygon: squareZone("P").Polygon, ZMin: &zmin, ZMax: &zmax,
		Planes:   [][4]float64{{1, 0, 0, 10}, {-1, 0, 0, 0}, {0, 1, 0, 10}, {0, -1, 0, 0}, {0, 0, 1, 64}, {0, 0, -1, 0}},
		Centroid: &cen}
	id, err := seedExtractedZoneSet(t, s, "de_mirage", []models.Zone{zn})
	if err != nil {
		t.Fatalf("seedExtractedZoneSet: %v", err)
	}
	cp, err := s.CopyZoneSet(id, "my copy")
	if err != nil {
		t.Fatalf("copy: %v", err)
	}
	got := cp.Zones[0]
	if len(got.Planes) != 6 || got.Centroid == nil || *got.Centroid != cen {
		t.Fatalf("copy lost its hull: %+v", got)
	}
	z := 32.0
	for _, pt := range [][2]float64{{5, 5}, {50, 50}} {
		a, okA := zones.ZoneAt(mustZones(t, s, id), pt[0], pt[1], &z)
		b, okB := zones.ZoneAt(cp.Zones, pt[0], pt[1], &z)
		if a != b || okA != okB {
			t.Errorf("point %v: extracted (%d,%v) vs copy (%d,%v)", pt, a, okA, b, okB)
		}
	}
}

func mustZones(t *testing.T, s *Store, id int64) []models.Zone {
	t.Helper()
	set, err := s.GetZoneSet(id)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	return set.Zones
}

// TestZoneSetJSONShapeRefused: a zone decoded from JSON whose plane or centroid is the wrong length
// is refused on save, not zero-padded into a plane that passes.
func TestZoneSetJSONShapeRefused(t *testing.T) {
	var zn models.Zone
	raw := `{"name":"z","polygon":[[0,0],[10,0],[10,10],[0,10]],"planes":[[1,0,0]]}`
	if err := json.Unmarshal([]byte(raw), &zn); err != nil {
		t.Fatalf("decode: %v", err)
	}
	s := openMem(t)
	if _, err := s.SaveUserZoneSet(models.ZoneSet{Name: "short", Map: "de_mirage", Zones: []models.Zone{zn}}); err == nil {
		t.Fatal("short plane saved, want refused")
	}
	var ok models.Zone
	raw = `{"name":"z","polygon":[[0,0],[10,0],[10,10],[0,10]],"planes":[[1,0,0,10],[-1,0,0,0],[0,1,0,10],[0,-1,0,0],[0,0,1,64],[0,0,-1,0]],"centroid":[5,5,32]}`
	if err := json.Unmarshal([]byte(raw), &ok); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if _, err := s.SaveUserZoneSet(models.ZoneSet{Name: "whole", Map: "de_mirage", Zones: []models.Zone{ok}}); err != nil {
		t.Fatalf("well-formed JSON zone refused: %v", err)
	}
}

// TestExtractedOverrideSaveResolveRestore: saving an extracted set writes an override; the set keeps
// its id, name and origin, reads the override's zones everywhere (get, list flag, active set), and
// restore returns the shipped zones.
func TestExtractedOverrideSaveResolveRestore(t *testing.T) {
	s := openMem(t)
	id, err := seedExtractedZoneSet(t, s, "de_mirage", []models.Zone{squareZone("A")})
	if err != nil {
		t.Fatalf("seedExtractedZoneSet: %v", err)
	}
	saved, err := s.SaveUserZoneSet(models.ZoneSet{ID: id, Name: "de_mirage", Map: "de_mirage",
		Zones: []models.Zone{squareZone("C"), squareZone("D")}})
	if err != nil {
		t.Fatalf("override: %v", err)
	}
	if saved.ID != id || saved.Origin != "extracted" || !saved.Edited || len(saved.Zones) != 2 || saved.Zones[0].Name != "C" {
		t.Fatalf("overridden set = %+v", saved)
	}
	list, err := s.ListZoneSets("de_mirage", []string{"extracted"})
	if err != nil || len(list) != 1 || !list[0].Edited {
		t.Fatalf("list = %+v, %v; want one edited extracted set", list, err)
	}
	active, ok, err := s.ActiveZoneSet("de_mirage")
	if err != nil || !ok || active.ID != id || len(active.Zones) != 2 || active.Zones[1].Name != "D" {
		t.Fatalf("active = %+v ok=%v err=%v; want the override zones", active, ok, err)
	}
	if err := s.RestoreExtractedZoneSet(id); err != nil {
		t.Fatalf("restore: %v", err)
	}
	back, err := s.GetZoneSet(id)
	if err != nil || back.Edited || len(back.Zones) != 1 || back.Zones[0].Name != "A" {
		t.Fatalf("restored = %+v, %v; want the shipped zone A", back, err)
	}
	if err := s.RestoreExtractedZoneSet(id); !errors.Is(err, ErrZoneSetNotEdited) {
		t.Fatalf("restore twice: err = %v, want ErrZoneSetNotEdited", err)
	}
}

// TestExtractedOverrideSurvivesReextraction: re-extraction replaces the shipped zones, keeps the
// override (the edit wins and is not flagged as changed), and restore then shows the new shipped set.
func TestExtractedOverrideSurvivesReextraction(t *testing.T) {
	s := openMem(t)
	id, err := seedExtractedZoneSet(t, s, "de_mirage", []models.Zone{squareZone("A")})
	if err != nil {
		t.Fatalf("seedExtractedZoneSet: %v", err)
	}
	if _, err := s.SaveUserZoneSet(models.ZoneSet{ID: id, Name: "de_mirage", Map: "de_mirage",
		Zones: []models.Zone{squareZone("C")}}); err != nil {
		t.Fatalf("override: %v", err)
	}
	id2, err := seedExtractedZoneSet(t, s, "de_mirage", []models.Zone{squareZone("Z1"), squareZone("Z2")})
	if err != nil || id2 != id {
		t.Fatalf("re-extract: id %d (want %d), err %v", id2, id, err)
	}
	set, err := s.GetZoneSet(id)
	if err != nil || !set.Edited || len(set.Zones) != 1 || set.Zones[0].Name != "C" {
		t.Fatalf("after re-extraction = %+v, %v; want the override C, edited", set, err)
	}
	if err := s.RestoreExtractedZoneSet(id); err != nil {
		t.Fatalf("restore: %v", err)
	}
	set, _ = s.GetZoneSet(id)
	if set.Edited || len(set.Zones) != 2 || set.Zones[0].Name != "Z1" {
		t.Fatalf("restored after re-extraction = %+v; want the new shipped zones", set)
	}
}

// TestExtractedOverrideCopyAndRefusals: a copy of an edited extracted set carries the override's
// zones; restore refuses a set that is not extracted.
func TestExtractedOverrideCopyAndRefusals(t *testing.T) {
	s := openMem(t)
	id, err := seedExtractedZoneSet(t, s, "de_mirage", []models.Zone{squareZone("A")})
	if err != nil {
		t.Fatalf("seedExtractedZoneSet: %v", err)
	}
	if _, err := s.SaveUserZoneSet(models.ZoneSet{ID: id, Name: "de_mirage", Map: "de_mirage",
		Zones: []models.Zone{squareZone("C"), squareZone("D")}}); err != nil {
		t.Fatalf("override: %v", err)
	}
	cp, err := s.CopyZoneSet(id, "edited copy")
	if err != nil || cp.Origin != "user" || len(cp.Zones) != 2 || cp.Zones[0].Name != "C" {
		t.Fatalf("copy of edited = %+v, %v; want the two override zones", cp, err)
	}
	if err := s.RestoreExtractedZoneSet(cp.ID); !errors.Is(err, ErrZoneSetNotExtracted) {
		t.Fatalf("restore a user set: err = %v, want ErrZoneSetNotExtracted", err)
	}
}

// TestSaveUserZoneSetMovesOnlyEmptySet: a user set with no zones may move to another map; one with
// zones stays on its map (its zones are drawn for that map).
func TestSaveUserZoneSetMovesOnlyEmptySet(t *testing.T) {
	s := openMem(t)
	empty, err := s.SaveUserZoneSet(models.ZoneSet{Name: "empty", Map: "de_mirage"})
	if err != nil {
		t.Fatalf("new set: %v", err)
	}
	moved, err := s.SaveUserZoneSet(models.ZoneSet{ID: empty.ID, Name: "empty", Map: "de_dust2"})
	if err != nil || moved.Map != "de_dust2" {
		t.Fatalf("move an empty set: %+v, %v", moved, err)
	}
	full, err := s.SaveUserZoneSet(models.ZoneSet{Name: "full", Map: "de_mirage", Zones: []models.Zone{squareZone("A")}})
	if err != nil {
		t.Fatalf("new full set: %v", err)
	}
	if _, err := s.SaveUserZoneSet(models.ZoneSet{ID: full.ID, Name: "full", Map: "de_dust2", Zones: full.Zones}); err == nil {
		t.Fatalf("move a set with zones: want refused")
	}
}

// TestZoneSetHashAgreesWithTheLoadedSet pins the two entry points of the zone
// content hash: effectiveZoneSetHash (what the write hook compares) and
// ZoneSetZonesHash over the loaded set (what analytics stores as a match's
// fingerprint) return the same value for the same map state — if they ever
// disagree, a stored fingerprint never matches again and every read re-links
// forever. The states walk the set lifecycle (none → extracted → edited
// override → restored → selected user set → cleared) and each real content
// change must MOVE the hash, so the agreement is not vacuous.
func TestZoneSetHashAgreesWithTheLoadedSet(t *testing.T) {
	s := openMem(t)
	agree := func(t *testing.T, mapName, wantMovedFrom string) string {
		t.Helper()
		eff, err := effectiveZoneSetHash(fencedQuerier{s}, mapName)
		if err != nil {
			t.Fatalf("effectiveZoneSetHash: %v", err)
		}
		id, ok, err := activeZoneSetID(fencedQuerier{s}, mapName)
		if err != nil {
			t.Fatalf("activeZoneSetID: %v", err)
		}
		var zones []models.Zone
		if ok {
			set, err := s.GetZoneSet(id)
			if err != nil {
				t.Fatalf("GetZoneSet: %v", err)
			}
			zones = set.Zones
		}
		loaded, err := ZoneSetZonesHash(zones)
		if err != nil {
			t.Fatalf("ZoneSetZonesHash: %v", err)
		}
		if loaded != eff {
			t.Fatalf("ZoneSetZonesHash(loaded set) = %q, effectiveZoneSetHash = %q — the two entry points disagree for %s", loaded, eff, mapName)
		}
		if wantMovedFrom != "" && eff == wantMovedFrom {
			t.Fatalf("the hash did not move after a real content change on %s (both spellings read %q)", mapName, eff)
		}
		return eff
	}

	// No set at all: the empty content.
	none := agree(t, "de_mirage", "")
	// The first extraction.
	ext, err := seedExtractedZoneSet(t, s, "de_mirage", []models.Zone{squareZone("E")})
	if err != nil {
		t.Fatalf("seedExtractedZoneSet: %v", err)
	}
	extracted := agree(t, "de_mirage", none)
	// An edit of the extracted set: the override replaces the shipped zones.
	set, err := s.GetZoneSet(ext)
	if err != nil {
		t.Fatalf("GetZoneSet: %v", err)
	}
	if _, err := s.SaveUserZoneSet(models.ZoneSet{
		ID: set.ID, Name: set.Name, Map: set.Map, Zones: []models.Zone{squareZone("O")},
	}); err != nil {
		t.Fatalf("edit the extracted set: %v", err)
	}
	agree(t, "de_mirage", extracted)
	// The restore returns to the shipped content — same hash as before the edit.
	if err := s.RestoreExtractedZoneSet(ext); err != nil {
		t.Fatalf("RestoreExtractedZoneSet: %v", err)
	}
	restored := agree(t, "de_mirage", "")
	if restored != extracted {
		t.Fatalf("restore hash = %q, want the shipped %q", restored, extracted)
	}
	// Selecting a user set moves the effective content.
	mine, err := s.SaveUserZoneSet(models.ZoneSet{
		Name: "mine", Map: "de_mirage", Zones: []models.Zone{squareZone("M")},
	})
	if err != nil {
		t.Fatalf("SaveUserZoneSet: %v", err)
	}
	if err := s.SetActiveZoneSet("de_mirage", mine.ID); err != nil {
		t.Fatalf("SetActiveZoneSet: %v", err)
	}
	agree(t, "de_mirage", restored)
	// Clearing the selection falls back to the extracted content.
	if err := s.ClearActiveZoneSet("de_mirage"); err != nil {
		t.Fatalf("ClearActiveZoneSet: %v", err)
	}
	back := agree(t, "de_mirage", "")
	if back != extracted {
		t.Fatalf("hash after clearing = %q, want the shipped %q", back, extracted)
	}
}

// zoneWriteCase is ONE write path into zoneSetChanged: build creates its world
// (the map, its match, the sets and selections) and returns the write under
// test. changed says whether that write changes the map's effective zone set.
type zoneWriteCase struct {
	name    string
	changed bool
	build   func(t *testing.T, s *Store) (mapName string, matchID int64, write func())
}

// TestZoneSetWriteHookAcrossWritePaths pins every write path that reaches
// zoneSetChanged with a captured `before` snapshot — restore, delete, clear-active,
// copy, a map move, a plugin's bundle replace and a plugin's removal (save,
// select and re-extraction have their own tests; the first extraction and a
// re-extraction with changed content are pinned here too). For each: a write that
// changes the map's effective zone set drops that map's fingerprint and bumps
// the metrics that read zones, and a write that leaves the effective content
// equal does neither TO THAT METRIC (a definition-only write still bumps the
// definition readers — the split pinned by
// TestZoneSetDefinitionWriteMarksDefinitionReadersBehind). A path whose
// `before` were captured after its write would show up here as a spurious bump
// (or a surviving fingerprint).
func TestZoneSetWriteHookAcrossWritePaths(t *testing.T) {
	// The standard world: a ready match on mapName and that map's extracted
	// set (the fallback every case falls back to).
	seed := func(t *testing.T, s *Store, mapName string) int64 {
		t.Helper()
		id := saveZoneMapMatch(t, s, mapName, "sha-zone-write-path")
		if _, err := seedExtractedZoneSet(t, s, mapName, []models.Zone{squareZone("E")}); err != nil {
			t.Fatalf("seedExtractedZoneSet: %v", err)
		}
		return id
	}
	extractedID := func(t *testing.T, s *Store, mapName string) int64 {
		t.Helper()
		sets, err := s.ListZoneSets(mapName, []string{"extracted"})
		if err != nil || len(sets) != 1 {
			t.Fatalf("extracted set of %s = %v, %v", mapName, sets, err)
		}
		return sets[0].ID
	}
	pluginSetID := func(t *testing.T, s *Store, mapName string) int64 {
		t.Helper()
		sets, err := s.ListZoneSets(mapName, []string{"plugin"})
		if err != nil || len(sets) != 1 {
			t.Fatalf("plugin set of %s = %v, %v", mapName, sets, err)
		}
		return sets[0].ID
	}
	// The two plugin worlds: a bundle set, selected or not.
	pluginWorld := func(t *testing.T, s *Store, selected bool) int64 {
		t.Helper()
		id := seed(t, s, "de_mirage")
		if err := s.ReplacePluginZoneSets("plug", []models.ZoneSet{
			{Name: "pset", Map: "de_mirage", Zones: []models.Zone{squareZone("P")}},
		}); err != nil {
			t.Fatalf("ReplacePluginZoneSets: %v", err)
		}
		if selected {
			if err := s.SetActiveZoneSet("de_mirage", pluginSetID(t, s, "de_mirage")); err != nil {
				t.Fatalf("SetActiveZoneSet: %v", err)
			}
		}
		return id
	}
	replacePlugin := func(zones ...models.Zone) func(*testing.T, *Store) {
		return func(t *testing.T, s *Store) {
			t.Helper()
			if err := s.ReplacePluginZoneSets("plug", []models.ZoneSet{
				{Name: "pset", Map: "de_mirage", Zones: zones},
			}); err != nil {
				t.Fatalf("ReplacePluginZoneSets: %v", err)
			}
		}
	}
	// A user set on de_mirage, selected or not (zone-less when empty is true).
	userWorld := func(t *testing.T, s *Store, selected, empty bool) (int64, int64) {
		t.Helper()
		id := seed(t, s, "de_mirage")
		set := models.ZoneSet{Name: "sel", Map: "de_mirage"}
		if !empty {
			set.Zones = []models.Zone{squareZone("S")}
		}
		made, err := s.SaveUserZoneSet(set)
		if err != nil {
			t.Fatalf("SaveUserZoneSet: %v", err)
		}
		if selected {
			if err := s.SetActiveZoneSet("de_mirage", made.ID); err != nil {
				t.Fatalf("SetActiveZoneSet: %v", err)
			}
		}
		return id, made.ID
	}

	cases := []zoneWriteCase{
		{
			name:    "restore of an edited extracted set",
			changed: true,
			build: func(t *testing.T, s *Store) (string, int64, func()) {
				id := seed(t, s, "de_mirage")
				ext := extractedID(t, s, "de_mirage")
				set, err := s.GetZoneSet(ext)
				if err != nil {
					t.Fatalf("GetZoneSet: %v", err)
				}
				// The edit: an override whose zones differ from the shipped ones.
				if _, err := s.SaveUserZoneSet(models.ZoneSet{
					ID: set.ID, Name: set.Name, Map: set.Map, Zones: []models.Zone{squareZone("O")},
				}); err != nil {
					t.Fatalf("edit the extracted set: %v", err)
				}
				return "de_mirage", id, func() {
					if err := s.RestoreExtractedZoneSet(ext); err != nil {
						t.Fatalf("RestoreExtractedZoneSet: %v", err)
					}
				}
			},
		},
		{
			name:    "restore of an override equal to the shipped zones",
			changed: false,
			build: func(t *testing.T, s *Store) (string, int64, func()) {
				id := seed(t, s, "de_mirage")
				ext := extractedID(t, s, "de_mirage")
				set, err := s.GetZoneSet(ext)
				if err != nil {
					t.Fatalf("GetZoneSet: %v", err)
				}
				// The same content the map already resolves against.
				if _, err := s.SaveUserZoneSet(models.ZoneSet{
					ID: set.ID, Name: set.Name, Map: set.Map, Zones: []models.Zone{squareZone("E")},
				}); err != nil {
					t.Fatalf("edit the extracted set: %v", err)
				}
				return "de_mirage", id, func() {
					if err := s.RestoreExtractedZoneSet(ext); err != nil {
						t.Fatalf("RestoreExtractedZoneSet: %v", err)
					}
				}
			},
		},
		{
			name:    "delete of the selected set",
			changed: true,
			build: func(t *testing.T, s *Store) (string, int64, func()) {
				id, setID := userWorld(t, s, true, false)
				return "de_mirage", id, func() {
					if err := s.DeleteZoneSet(setID); err != nil {
						t.Fatalf("DeleteZoneSet: %v", err)
					}
				}
			},
		},
		{
			name:    "delete of an unselected set",
			changed: false,
			build: func(t *testing.T, s *Store) (string, int64, func()) {
				id, setID := userWorld(t, s, false, false)
				return "de_mirage", id, func() {
					if err := s.DeleteZoneSet(setID); err != nil {
						t.Fatalf("DeleteZoneSet: %v", err)
					}
				}
			},
		},
		{
			name:    "clear of a selection that differs from the fallback",
			changed: true,
			build: func(t *testing.T, s *Store) (string, int64, func()) {
				id, _ := userWorld(t, s, true, false)
				return "de_mirage", id, func() {
					if err := s.ClearActiveZoneSet("de_mirage"); err != nil {
						t.Fatalf("ClearActiveZoneSet: %v", err)
					}
				}
			},
		},
		{
			name:    "clear of a selection that names the extracted set",
			changed: false,
			build: func(t *testing.T, s *Store) (string, int64, func()) {
				id := seed(t, s, "de_mirage")
				ext := extractedID(t, s, "de_mirage")
				if err := s.SetActiveZoneSet("de_mirage", ext); err != nil {
					t.Fatalf("SetActiveZoneSet: %v", err)
				}
				return "de_mirage", id, func() {
					if err := s.ClearActiveZoneSet("de_mirage"); err != nil {
						t.Fatalf("ClearActiveZoneSet: %v", err)
					}
				}
			},
		},
		{
			// A copy adds a set nobody selects, so it cannot change any map's
			// effective content — there is no content-changing variant. What
			// the pin buys is that it marks NOTHING HERE: a `before` captured
			// after the insert would surface as a spurious fingerprint drop or
			// bump of the linkage readers (the definition readers do move —
			// pinned in TestZoneSetDefinitionWriteMarksDefinitionReadersBehind).
			name:    "copy of a set",
			changed: false,
			build: func(t *testing.T, s *Store) (string, int64, func()) {
				id, setID := userWorld(t, s, false, false)
				return "de_mirage", id, func() {
					if _, err := s.CopyZoneSet(setID, "the copy"); err != nil {
						t.Fatalf("CopyZoneSet: %v", err)
					}
				}
			},
		},
		{
			// A re-extraction whose content actually differs: the map's
			// effective set moves (the fallback's zones change), so the
			// fingerprint goes and the linkage readers bump. Pins the `before`
			// capture against a SECOND write to the same set in one session.
			name:    "re-extraction with changed zones",
			changed: true,
			build: func(t *testing.T, s *Store) (string, int64, func()) {
				id := seed(t, s, "de_mirage")
				return "de_mirage", id, func() {
					if _, err := seedExtractedZoneSet(t, s, "de_mirage", []models.Zone{squareZone("X")}); err != nil {
						t.Fatalf("re-extract: %v", err)
					}
				}
			},
		},
		{
			// The FIRST extraction of a map: the fingerprint goes from the
			// empty content (no set at all — every match's linkages stored
			// against it, all NULL) to the new set's hash, so the drop is what
			// re-links those all-NULL rows.
			name:    "first extraction",
			changed: true,
			build: func(t *testing.T, s *Store) (string, int64, func()) {
				id := saveZoneMapMatch(t, s, "de_mirage", "sha-zone-first-extraction")
				return "de_mirage", id, func() {
					if _, err := seedExtractedZoneSet(t, s, "de_mirage", []models.Zone{squareZone("E")}); err != nil {
						t.Fatalf("seedExtractedZoneSet: %v", err)
					}
				}
			},
		},
		{
			// No move can change a map's effective content today: the
			// selection row follows the set (it is keyed by map, and
			// activeZoneSetID reads it whatever map the set now sits on), and
			// a set with zones may not move at all. Both move variants are
			// therefore pins of the `before` capture: a hash captured after
			// the write — or the empty hash instead of the map's own — would
			// surface here as a spurious fingerprint drop and metric bump.
			name:    "move of the selected zone-less set",
			changed: false,
			build: func(t *testing.T, s *Store) (string, int64, func()) {
				id, setID := userWorld(t, s, true, true)
				return "de_mirage", id, func() {
					if _, err := s.SaveUserZoneSet(models.ZoneSet{
						ID: setID, Name: "sel", Map: "de_dust2",
					}); err != nil {
						t.Fatalf("move the set: %v", err)
					}
				}
			},
		},
		{
			name:    "move of an unselected zone-less set",
			changed: false,
			build: func(t *testing.T, s *Store) (string, int64, func()) {
				id, setID := userWorld(t, s, false, true)
				return "de_mirage", id, func() {
					if _, err := s.SaveUserZoneSet(models.ZoneSet{
						ID: setID, Name: "sel", Map: "de_dust2",
					}); err != nil {
						t.Fatalf("move the set: %v", err)
					}
				}
			},
		},
		{
			name:    "plugin bundle replacing its selected set's zones",
			changed: true,
			build: func(t *testing.T, s *Store) (string, int64, func()) {
				id := pluginWorld(t, s, true)
				return "de_mirage", id, func() {
					replacePlugin(squareZone("Q"))(t, s)
				}
			},
		},
		{
			name:    "plugin bundle re-applied with the same zones",
			changed: false,
			build: func(t *testing.T, s *Store) (string, int64, func()) {
				id := pluginWorld(t, s, true)
				return "de_mirage", id, func() {
					replacePlugin(squareZone("P"))(t, s)
				}
			},
		},
		{
			name:    "plugin removal of its selected set",
			changed: true,
			build: func(t *testing.T, s *Store) (string, int64, func()) {
				id := pluginWorld(t, s, true)
				return "de_mirage", id, func() {
					if err := s.DeletePluginZoneSets("plug"); err != nil {
						t.Fatalf("DeletePluginZoneSets: %v", err)
					}
				}
			},
		},
		{
			name:    "plugin removal of an unselected set",
			changed: false,
			build: func(t *testing.T, s *Store) (string, int64, func()) {
				id := pluginWorld(t, s, false)
				return "de_mirage", id, func() {
					if err := s.DeletePluginZoneSets("plug"); err != nil {
						t.Fatalf("DeletePluginZoneSets: %v", err)
					}
				}
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := openMem(t)
			mapName, matchID, write := tc.build(t, s)
			// The world's current fingerprint and a zone metric at its
			// current version — both are what the hook must (or must not) move.
			hash, err := effectiveZoneSetHash(fencedQuerier{s}, mapName)
			if err != nil {
				t.Fatalf("effectiveZoneSetHash: %v", err)
			}
			linkage := []models.EventZone{{
				Src: models.EventZoneSrcEvent, Seq: 0, Role: models.EventZoneRoleAttacker,
				Zone: "seed", ZoneKey: 0,
			}}
			if err := s.WriteDerivation(matchID, "ZoneLinks", hash, linkage, Stamped(ReplaceEventZonesTx)); err != nil {
				t.Fatalf("ReplaceEventZones: %v", err)
			}
			metric := saveZoneReadMetric(t, s, "zone_write_path_metric", "event_zones")
			before := metricVersion(t, s, metric.ID)

			write()

			got, ok, err := s.DerivationStamp(matchID, "ZoneLinks")
			if tc.changed {
				// The changing write deletes the map's ZoneLinks stamp: the match reads behind.
				if err != nil || ok {
					t.Fatalf("fingerprint after a changing write = (%q, %v, %v); want deleted", got, ok, err)
				}
				if now, err := effectiveZoneSetHash(fencedQuerier{s}, mapName); err != nil || now == hash {
					t.Fatalf("effective hash after a changing write = (%q, %v); want it moved off the stamp", now, err)
				}
				if v := metricVersion(t, s, metric.ID); v <= before {
					t.Fatalf("zone metric version = %d, want a bump past %d", v, before)
				}
				return
			}
			if err != nil || !ok || got != hash {
				t.Fatalf("fingerprint after an unchanged write = (%q, %v, %v), want the seeded %q", got, ok, err, hash)
			}
			if v := metricVersion(t, s, metric.ID); v != before {
				t.Fatalf("zone metric version = %d, want %d (the write changed nothing)", v, before)
			}
		})
	}
}

// TestZoneSetDefinitionWriteMarksDefinitionReadersBehind pins the metric half of
// zoneSetChanged when NO map's effective set moves: a
// definition-only write — here, saving an unselected user set with new zones —
// marks the metrics reading the five definition tables behind, while a metric
// reading only the linkages (event_zones) is untouched (its linkages still
// resolve against the same effective set) and the map's fingerprint survives
// (nothing re-links). A content-identical re-extraction marks nothing at all,
// definition readers included: both hashes are content hashes, timestamps
// outside them.
func TestZoneSetDefinitionWriteMarksDefinitionReadersBehind(t *testing.T) {
	s := openMem(t)
	matchID := saveZoneMapMatch(t, s, "de_mirage", "sha-zone-definition-write")
	if _, err := seedExtractedZoneSet(t, s, "de_mirage", []models.Zone{squareZone("E")}); err != nil {
		t.Fatalf("seedExtractedZoneSet: %v", err)
	}
	extID := func() int64 {
		sets, err := s.ListZoneSets("de_mirage", []string{"extracted"})
		if err != nil || len(sets) != 1 {
			t.Fatalf("extracted set = %v, %v", sets, err)
		}
		return sets[0].ID
	}()
	// Seed the map's fingerprint beside a linkage, the write-path table's shape.
	hash, err := effectiveZoneSetHash(fencedQuerier{s}, "de_mirage")
	if err != nil {
		t.Fatalf("effectiveZoneSetHash: %v", err)
	}
	linkage := []models.EventZone{{
		Src: models.EventZoneSrcEvent, Seq: 0, Role: models.EventZoneRoleAttacker,
		Zone: "seed", ZoneKey: 0,
	}}
	if err := s.WriteDerivation(matchID, "ZoneLinks", hash, linkage, Stamped(ReplaceEventZonesTx)); err != nil {
		t.Fatalf("ReplaceEventZones: %v", err)
	}
	defZones := saveZoneReadMetric(t, s, "definition_zone_set_zones", "zone_set_zones")
	defSelection := saveZoneReadMetric(t, s, "definition_map_zone_selection", "map_zone_selection")
	linkages := saveZoneReadMetric(t, s, "definition_event_zones", "event_zones")
	all := []models.MetricRow{defZones, defSelection, linkages}
	versions := func() []int {
		out := make([]int, len(all))
		for i, m := range all {
			out[i] = metricVersion(t, s, m.ID)
		}
		return out
	}
	before := versions()

	// The definition-only write: a NEW set on the map, never selected. The
	// effective set is untouched (the map still resolves against its extracted
	// fallback); the definition rows are not.
	if _, err := s.SaveUserZoneSet(models.ZoneSet{
		Name: "unselected", Map: "de_mirage", Zones: []models.Zone{squareZone("U")},
	}); err != nil {
		t.Fatalf("SaveUserZoneSet: %v", err)
	}
	after := versions()
	for i := range all[:2] {
		if after[i] <= before[i] {
			t.Errorf("%s version = %d, want a bump past %d (a definition write must mark its readers behind)",
				all[i].Name, after[i], before[i])
		}
	}
	if after[2] != before[2] {
		t.Errorf("event_zones metric version = %d, want %d (a definition-only write must not touch the linkage readers)",
			after[2], before[2])
	}
	if got, ok, err := s.DerivationStamp(matchID, "ZoneLinks"); err != nil || !ok || got != hash {
		t.Errorf("fingerprint after a definition-only write = (%q, %v, %v), want the seeded %q (nothing re-links)",
			got, ok, err, hash)
	}

	// A content-identical re-extraction: same zones, same name — no definition
	// content moves, so nothing moves.
	before = versions()
	ext, err := s.GetZoneSet(extID)
	if err != nil {
		t.Fatalf("GetZoneSet: %v", err)
	}
	if _, err := seedExtractedZoneSet(t, s, "de_mirage", ext.Zones); err != nil {
		t.Fatalf("re-extract: %v", err)
	}
	after = versions()
	for i := range after {
		if after[i] != before[i] {
			t.Errorf("%s version = %d, want %d (a content-identical re-extraction marks nothing behind)",
				all[i].Name, after[i], before[i])
		}
	}
	if got, ok, err := s.DerivationStamp(matchID, "ZoneLinks"); err != nil || !ok || got != hash {
		t.Errorf("fingerprint after a content-identical re-extraction = (%q, %v, %v), want the seeded %q",
			got, ok, err, hash)
	}
}

// editorWithLabel mirrors zoneedit.js withLabel — the form ZoneSetEditor.svelte's save()
// sends to SaveZoneSet: the name trimmed, the label trimmed, an absent label defaulted to
// the name. The pane mirrors the payload it sent back into itself once the write lands (so
// the save's own announcement compares equal and never re-opens the pane), which rests on
// ValidateZoneSet storing this form exactly as it arrives — a divergence would show up as a
// pane that re-opens on its own write, wiping the Saved notice and the selection.
func editorWithLabel(z models.Zone) models.Zone {
	z.Name = strings.TrimSpace(z.Name)
	if l := strings.TrimSpace(z.Label); l != "" {
		z.Label = l
	} else {
		z.Label = z.Name
	}
	return z
}

// TestValidateZoneSetStoresTheEditorPayloadFormVerbatim: the editor's stored form and the
// store's are one and the same. The frontend harness's save stub stores the payload
// verbatim (it never runs ValidateZoneSet), so only this side pins the equivalence: over
// the three payload shapes a save produces — a zone saved under its renamed label, a label
// typed with spaces (the editor trims it), and a copied zone whose name is still the
// game's place key while its label differs — the store must return the zone unchanged.
func TestValidateZoneSetStoresTheEditorPayloadFormVerbatim(t *testing.T) {
	poly := [][2]float64{{0, 0}, {10, 0}, {10, 10}, {0, 10}}
	cases := map[string]models.Zone{
		"a zone saved under its renamed label":   {Name: "Renamed zone", Label: "Renamed zone", Polygon: poly},
		"a label typed with spaces, trimmed":     {Name: "Padded", Label: "Padded", Polygon: poly},
		"a copied zone that keeps its place key": {Name: "place_key", Label: "Hull", Polygon: poly},
	}
	for name, zone := range cases {
		sent := editorWithLabel(zone)
		got, err := ValidateZoneSet(models.ZoneSet{Name: "set", Map: "de_dust2", Zones: []models.Zone{sent}})
		if err != nil {
			t.Errorf("%s: refused: %v", name, err)
			continue
		}
		if !reflect.DeepEqual(got.Zones[0], sent) {
			t.Errorf("%s: the stored form differs from the form the pane sent and mirrors back:\n sent %+v\n got  %+v",
				name, sent, got.Zones[0])
		}
	}
}
