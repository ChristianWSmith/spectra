package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/ChristianWSmith/spectra/internal/data"
	"github.com/ChristianWSmith/spectra/internal/mappack"
	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// packMetaWithZones is a meta.json whose places are one hull zone (z 5..30) and one zone with no outline.
const packMetaWithZones = `{"places":[
 {"name":"x","label":"","origin":[0,0,0],
  "planes":[[1,0,0,10],[-1,0,0,0],[0,1,0,10],[0,-1,0,0],[0,0,1,30],[0,0,-1,-5]],
  "centroid":[5,5,17],"footprint":[[0,0],[10,0],[10,10],[0,10]]},
 {"name":"nofoot","label":"No outline","centroid":[0,0,0]}]}`

func openZoneStore(t *testing.T) *store.Store {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "zones.db"))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st
}

// openGateStore opens the store at the data root's database (the one the completeness gates read).
// The caller has pointed the data root at a temp dir (useTempXDG).
func openGateStore(t *testing.T) *store.Store {
	t.Helper()
	if err := data.EnsureDirs(); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(data.DBPath())
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st
}

// writeMeta writes one map's pack directory with the given meta.json.
func writeMeta(t *testing.T, mapsDir, mapName, meta string) {
	t.Helper()
	dir := filepath.Join(mapsDir, mapName)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "meta.json"), []byte(meta), 0o644); err != nil {
		t.Fatal(err)
	}
}

// TestZonesFromPlacesConversion: the footprint is the polygon, the hull gives the z range and planes,
// a place with no outline is skipped and counted, and the label defaults to the name.
func TestZonesFromPlacesConversion(t *testing.T) {
	places := []mappack.PackPlace{
		{Name: "x", Origin: [3]float64{}, Planes: [][4]float64{{1, 0, 0, 10}, {-1, 0, 0, 0}, {0, 1, 0, 10}, {0, -1, 0, 0}, {0, 0, 1, 30}, {0, 0, -1, -5}},
			Centroid: [3]float64{5, 5, 17}, Footprint: [][2]float64{{0, 0}, {10, 0}, {10, 10}, {0, 10}}},
		{Name: "nofoot", Label: "No outline", Centroid: [3]float64{0, 0, 0}},
	}
	zones, skipped := mappack.ZonesFromPlaces(places)
	if skipped != 1 || len(zones) != 1 {
		t.Fatalf("zones = %d, skipped = %d; want 1 zone and 1 skipped", len(zones), skipped)
	}
	z := zones[0]
	if z.Label != "x" || len(z.Polygon) != 4 || len(z.Planes) != 6 {
		t.Fatalf("zone = %+v", z)
	}
	if z.ZMin == nil || z.ZMax == nil || *z.ZMin != 5 || *z.ZMax != 30 {
		t.Fatalf("z range = %v..%v, want 5..30", z.ZMin, z.ZMax)
	}
	if z.Centroid == nil || *z.Centroid != [3]float64{5, 5, 17} {
		t.Fatalf("centroid = %v", z.Centroid)
	}
}

// TestBackfillLegacyFiles: a legacy pack on disk with no pack row or extracted set is imported (the
// pack row and the zones from the one read); a map that already has its extracted set keeps it; a
// non-defuse directory is ignored; each imported meta.json is removed.
func TestBackfillLegacyFiles(t *testing.T) {
	st := openZoneStore(t)
	mapsDir := t.TempDir()
	writeMeta(t, mapsDir, "de_mirage", packMetaWithZones)
	writeMeta(t, mapsDir, "de_dust2", packMetaWithZones)
	writeMeta(t, mapsDir, "cs_office", packMetaWithZones)
	// de_dust2 already has an extracted set: the import must not replace it.
	keep, err := st.UpsertExtractedZoneSet("de_dust2", []models.Zone{{Name: "kept", Label: "kept", Polygon: [][2]float64{{0, 0}, {1, 0}, {0, 1}}}})
	if err != nil {
		t.Fatalf("seed de_dust2: %v", err)
	}

	backfillLegacyFiles(st, mapsDir)

	for _, m := range []string{"de_mirage", "de_dust2"} {
		ok, err := st.HasMapPack(m)
		if err != nil || !ok {
			t.Fatalf("%s: pack row missing after import (%v)", m, err)
		}
		if _, err := os.Stat(filepath.Join(mapsDir, m, "meta.json")); !os.IsNotExist(err) {
			t.Errorf("%s: meta.json kept after a successful import (%v)", m, err)
		}
	}
	if ok, _ := st.HasMapPack("cs_office"); ok {
		t.Error("cs_office (not an official map) was imported")
	}
	if _, err := os.Stat(filepath.Join(mapsDir, "cs_office", "meta.json")); err != nil {
		t.Errorf("cs_office meta.json touched: %v", err)
	}
	mirage, err := st.ListZoneSets("de_mirage", []string{"extracted"})
	if err != nil || len(mirage) != 1 {
		t.Fatalf("de_mirage extracted sets = %+v (%v), want one", mirage, err)
	}
	if set, err := st.GetZoneSet(mirage[0].ID); err != nil || len(set.Zones) != 1 || set.Zones[0].Name != "x" {
		t.Errorf("de_mirage extracted set zones = %+v (%v), want the imported zone x", set.Zones, err)
	}
	after, err := st.ListZoneSets("de_dust2", []string{"extracted"})
	if err != nil || len(after) != 1 || after[0].ID != keep {
		t.Fatalf("de_dust2 extracted sets = %+v (%v), want the seeded set", after, err)
	}
	if set, err := st.GetZoneSet(keep); err != nil || len(set.Zones) != 1 || set.Zones[0].Name != "kept" {
		t.Errorf("de_dust2 extracted set replaced by the import: %+v (%v)", set.Zones, err)
	}

	// A second start finds nothing to import and changes nothing.
	backfillLegacyFiles(st, mapsDir)
	if ok, _ := st.HasMapPack("de_mirage"); !ok {
		t.Error("second start lost the imported pack row")
	}
}

// TestBackfillKeepsFileWhenDatabaseFails pins the delete rule: a legacy meta.json is removed only
// after its rows are saved. With the store closed the write fails, and the file stays for the next start.
func TestBackfillKeepsFileWhenDatabaseFails(t *testing.T) {
	st := openZoneStore(t)
	mapsDir := t.TempDir()
	writeMeta(t, mapsDir, "de_mirage", packMetaWithZones)
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	backfillLegacyFiles(st, mapsDir)
	if _, err := os.Stat(filepath.Join(mapsDir, "de_mirage", "meta.json")); err != nil {
		t.Fatalf("meta.json removed although the database write failed: %v", err)
	}
}

// TestServedManifestMatchesLegacyPack: the manifest served from the store has the pack contract's
// shape and values; the only differences from the meta.json it replaces are the places' origin
// (the zone set keeps no entity origin) and the places with no outline, which the zone set omits.
func TestServedManifestMatchesLegacyPack(t *testing.T) {
	const legacy = `{"radar":{"file":"radar.png","width":2048,"height":2048},
 "transform":{"pos_x":-2476,"pos_y":3239,"scale":4.4},
 "sites":{"a":{"x":0.3,"y":0.4}},"spawns":{"ct":{"x":0.1,"y":0.2}},
 "source":{"note":"extracted from local CS2 install (pak01_dir.vpk)"},
 "places":[
 {"name":"x","label":"X","origin":[0,0,0],
  "planes":[[1,0,0,10],[-1,0,0,0],[0,1,0,10],[0,-1,0,0],[0,0,1,30],[0,0,-1,-5]],
  "centroid":[5,5,17],"footprint":[[0,0],[10,0],[10,10],[0,10]]},
 {"name":"nofoot","label":"No outline","centroid":[0,0,0]}]}`
	mapsDir := t.TempDir()
	writeMeta(t, mapsDir, "de_mirage", legacy)
	rec, err := mappack.ReadLegacyPack(filepath.Join(mapsDir, "de_mirage"))
	if err != nil {
		t.Fatal(err)
	}
	got, err := mappack.ManifestJSON(rec.Pack, rec.Zones)
	if err != nil {
		t.Fatal(err)
	}
	var want, have map[string]any
	if err := json.Unmarshal([]byte(legacy), &want); err != nil {
		t.Fatal(err)
	}
	places := want["places"].([]any)
	for _, p := range places {
		delete(p.(map[string]any), "origin")
	}
	// The zone without an outline is not in the extracted set, so it is not served.
	want["places"] = places[:1]
	if err := json.Unmarshal(got, &have); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(want, have) {
		t.Errorf("served manifest differs from the legacy pack:\nwant %v\ngot  %v", want, have)
	}
}

// TestMapPackRouteServesManifestFromStore: /api/mappack/<map>/meta.json is assembled from the map's
// pack row and its extracted zone set, and a map with no pack row is 404 (the frontend then falls
// back to the bundled pack).
func TestMapPackRouteServesManifestFromStore(t *testing.T) {
	st := openZoneStore(t)
	pack := models.MapPack{Map: "de_mirage", Radar: `{"file":"radar.png","width":2048,"height":2048}`,
		Transform: `{"pos_x":-3230,"pos_y":1713,"scale":5}`, Sites: `{"a":{"x":0.2,"y":0.3}}`, Spawns: `{}`,
		Source: `{"note":"test"}`, ExtractedAt: time.Now()}
	if err := st.UpsertMapPack(pack); err != nil {
		t.Fatal(err)
	}
	if _, err := st.UpsertExtractedZoneSet("de_mirage", []models.Zone{{Name: "A", Label: "A", Polygon: [][2]float64{{0, 0}, {1, 0}, {0, 1}}}}); err != nil {
		t.Fatal(err)
	}
	sets, err := st.ListZoneSets("de_mirage", []string{"extracted"})
	if err != nil || len(sets) != 1 {
		t.Fatalf("extracted set = %v, %v", sets, err)
	}
	// The list rows are summaries without zones; the served manifest carries the set's zones.
	full, err := st.GetZoneSet(sets[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	want, err := mappack.ManifestJSON(pack, full.Zones)
	if err != nil {
		t.Fatal(err)
	}

	rec := httptest.NewRecorder()
	handleMapPack(&LibraryService{st: st}, rec, httptest.NewRequest(http.MethodGet, "/api/mappack/de_mirage/meta.json", nil), "de_mirage/meta.json")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if got := rec.Body.String(); got != string(want) {
		t.Errorf("served manifest:\n%s\nwant:\n%s", got, want)
	}

	miss := httptest.NewRecorder()
	handleMapPack(&LibraryService{st: st}, miss, httptest.NewRequest(http.MethodGet, "/api/mappack/de_nuke/meta.json", nil), "de_nuke/meta.json")
	if miss.Code != http.StatusNotFound {
		t.Errorf("map with no pack row: status = %d, want 404", miss.Code)
	}
}

// TestDeliveredPackWritesRowAndZonesWithoutFiles pins the extraction side: a map's record delivered
// through the registered sink writes its pack row and its extracted zone set, and no meta.json.
// A second delivery replaces both in place.
func TestDeliveredPackWritesRowAndZonesWithoutFiles(t *testing.T) {
	st := openZoneStore(t)
	mapsDir := t.TempDir()
	writeMeta(t, mapsDir, "de_mirage", packMetaWithZones)
	rec, err := mappack.ReadLegacyPack(filepath.Join(mapsDir, "de_mirage"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := applyExtraction(st, &extractBatch{packs: []mappack.PackRecord{rec}}); err != nil {
		t.Fatalf("deliver: %v", err)
	}
	if err := os.Remove(filepath.Join(mapsDir, "de_mirage", "meta.json")); err != nil {
		t.Fatal(err)
	}
	pack, ok, err := st.MapPack("de_mirage")
	if err != nil || !ok || pack.Radar == "" {
		t.Fatalf("pack row after delivery = %+v, %v, %v", pack, ok, err)
	}
	sets, err := st.ListZoneSets("de_mirage", []string{"extracted"})
	if err != nil || len(sets) != 1 {
		t.Fatalf("extracted sets = %v, %v", sets, err)
	}
	// Re-delivery replaces in place: still one set, still one row.
	if _, err := applyExtraction(st, &extractBatch{packs: []mappack.PackRecord{rec}}); err != nil {
		t.Fatalf("re-deliver: %v", err)
	}
	again, err := st.ListZoneSets("de_mirage", []string{"extracted"})
	if err != nil || len(again) != 1 || again[0].ID != sets[0].ID {
		t.Errorf("re-delivery changed the extracted set: %+v (%v), want id %d", again, err, sets[0].ID)
	}
	if names, _ := st.MapPackNames(); len(names) != 1 {
		t.Errorf("map pack rows = %v, want one", names)
	}
}

// TestWeaponStatsApplyReplacesTable: the applied weapon stats replace the weapons table.
func TestWeaponStatsApplyReplacesTable(t *testing.T) {
	st := openZoneStore(t)
	if _, err := applyExtraction(st, &extractBatch{weapons: &mappack.WeaponData{Stats: map[string]data.WeaponStats{"weapon_ak47": {MaxRunSpeed: 215, MoveInaccuracy: 0.175}}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := applyExtraction(st, &extractBatch{weapons: &mappack.WeaponData{Stats: map[string]data.WeaponStats{"weapon_awp": {MaxRunSpeed: 200}}}}); err != nil {
		t.Fatal(err)
	}
	got, err := st.WeaponFacts()
	if err != nil || len(got) != 1 || got[0].Key != "weapon_awp" {
		t.Errorf("weapons table = %+v (%v), want only the latest delivery", got, err)
	}
}
