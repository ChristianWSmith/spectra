package main

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/ChristianWSmith/spectra/internal/data"
	"github.com/ChristianWSmith/spectra/internal/mappack"
	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/store"
	"github.com/ChristianWSmith/spectra/internal/store/storetest"
)

// seedMapPack writes a pack row through the extraction's pack write
// (ApplyExtraction, the store's only pack-row writer).
func seedMapPack(t *testing.T, st *store.Store, pack models.MapPack) {
	t.Helper()
	if _, err := st.ApplyExtraction(store.ExtractionWrite{Packs: []store.MapPackWrite{{Pack: pack}}}); err != nil {
		t.Fatalf("write pack %s: %v", pack.Map, err)
	}
}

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

// TestMapPackRouteServesManifestFromStore: /api/mappack/<map>/meta.json is assembled from the map's
// pack row and its extracted zone set, and a map with no pack row is 404 (the frontend then falls
// back to the bundled pack).
func TestMapPackRouteServesManifestFromStore(t *testing.T) {
	st := openZoneStore(t)
	pack := models.MapPack{Map: "de_mirage", Radar: `{"file":"radar.png","width":2048,"height":2048}`,
		Transform: `{"pos_x":-3230,"pos_y":1713,"scale":5}`, Sites: `{"a":{"x":0.2,"y":0.3}}`, Spawns: `{}`,
		Source: `{"note":"test"}`, ExtractedAt: time.Now()}
	seedMapPack(t, st, pack)
	if _, err := storetest.UpsertExtractedZoneSet(t, st, "de_mirage", []models.Zone{{Name: "A", Label: "A", Polygon: [][2]float64{{0, 0}, {1, 0}, {0, 1}}}}); err != nil {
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
