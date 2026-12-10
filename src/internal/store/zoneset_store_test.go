package store

import (
	"errors"
	"math"
	"strings"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/models"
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
	if _, err := s.UpsertExtractedZoneSet("de_mirage", []models.Zone{squareZone("A")}); err != nil {
		t.Fatalf("extract: %v", err)
	}
	if _, err := s.SaveUserZoneSet(models.ZoneSet{Name: "de_mirage (extracted)", Map: "de_mirage"}); !errors.Is(err, ErrZoneSetNameTaken) {
		t.Fatalf("user set on the extracted name: err = %v, want ErrZoneSetNameTaken", err)
	}
}

// TestZoneSetReadOnlyOrigins: extracted sets refuse edit and delete; copying one makes an editable user set.
func TestZoneSetReadOnlyOrigins(t *testing.T) {
	s := openMem(t)
	id, err := s.UpsertExtractedZoneSet("de_mirage", []models.Zone{squareZone("A")})
	if err != nil {
		t.Fatalf("extract: %v", err)
	}
	if _, err := s.SaveUserZoneSet(models.ZoneSet{ID: id, Name: "x", Map: "de_mirage"}); !errors.Is(err, ErrZoneSetReadOnly) {
		t.Fatalf("edit extracted: err = %v, want ErrZoneSetReadOnly", err)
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
	extID, err := s.UpsertExtractedZoneSet("de_mirage", []models.Zone{squareZone("E")})
	if err != nil {
		t.Fatalf("extract: %v", err)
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
// row count rules), and a taken "<map> (extracted)" name falls to the next free numbered name.
func TestUpsertExtractedKeepsID(t *testing.T) {
	s := openMem(t)
	if _, err := s.SaveUserZoneSet(models.ZoneSet{Name: "de_mirage (extracted)", Map: "de_mirage"}); err != nil {
		t.Fatalf("squat the name: %v", err)
	}
	id1, err := s.UpsertExtractedZoneSet("de_mirage", []models.Zone{squareZone("A"), squareZone("B")})
	if err != nil {
		t.Fatalf("first extract: %v", err)
	}
	set, err := s.GetZoneSet(id1)
	if err != nil || set.Name != "de_mirage (extracted 2)" || len(set.Zones) != 2 {
		t.Fatalf("first extract set = %+v, %v; want name %q with 2 zones", set, err, "de_mirage (extracted 2)")
	}
	id2, err := s.UpsertExtractedZoneSet("de_mirage", []models.Zone{squareZone("C")})
	if err != nil {
		t.Fatalf("re-extract: %v", err)
	}
	set, _ = s.GetZoneSet(id2)
	if id2 != id1 || len(set.Zones) != 1 || set.Zones[0].Name != "C" {
		t.Fatalf("re-extract: id %d (want %d), zones %+v", id2, id1, set.Zones)
	}
	if _, err := s.UpsertExtractedZoneSet("cs_office", nil); err == nil {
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
	id, err := s.UpsertExtractedZoneSet("de_mirage", []models.Zone{zn})
	if err != nil {
		t.Fatalf("extract: %v", err)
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
