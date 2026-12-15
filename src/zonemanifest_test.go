package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/ChristianWSmith/spectra/internal/mappack"
	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/store/storetest"
)

// TestMapPackRouteServesEditedExtractedOverride pins that the served manifest carries an extracted
// set's override (the user's edit replaces the shipped zones), not the shipped zones.
func TestMapPackRouteServesEditedExtractedOverride(t *testing.T) {
	st := openZoneStore(t)
	pack := models.MapPack{Map: "de_mirage", Radar: `{"file":"radar.png","width":2048,"height":2048}`,
		Transform: `{"pos_x":-3230,"pos_y":1713,"scale":5}`, Sites: `{}`, Spawns: `{}`,
		Source: `{"note":"test"}`, ExtractedAt: time.Now()}
	seedMapPack(t, st, pack)
	id, err := storetest.UpsertExtractedZoneSet(t, st, "de_mirage", []models.Zone{{Name: "Shipped", Label: "Shipped", Polygon: [][2]float64{{0, 0}, {1, 0}, {0, 1}}}})
	if err != nil {
		t.Fatal(err)
	}
	cur, err := st.GetZoneSet(id)
	if err != nil {
		t.Fatal(err)
	}
	edited := []models.Zone{{Name: "Edited", Label: "Edited", Polygon: [][2]float64{{0, 0}, {2, 0}, {0, 2}}}}
	if _, err := st.SaveUserZoneSet(models.ZoneSet{ID: id, Name: cur.Name, Map: "de_mirage", Origin: "extracted", Zones: edited}); err != nil {
		t.Fatalf("save override: %v", err)
	}
	set, err := st.GetZoneSet(id)
	if err != nil {
		t.Fatal(err)
	}
	if !set.Edited || len(set.Zones) != 1 || set.Zones[0].Name != "Edited" {
		t.Fatalf("extracted set after override = edited %v, zones %+v", set.Edited, set.Zones)
	}
	want, err := mappack.ManifestJSON(pack, set.Zones)
	if err != nil {
		t.Fatal(err)
	}

	rec := httptest.NewRecorder()
	handleMapPack(&LibraryService{st: st}, rec, httptest.NewRequest(http.MethodGet, "/api/mappack/de_mirage/meta.json", nil), "de_mirage/meta.json")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	got := rec.Body.String()
	if got != string(want) {
		t.Errorf("served manifest:\n%s\nwant:\n%s", got, want)
	}
	if !strings.Contains(got, "Edited") || strings.Contains(got, "Shipped") {
		t.Errorf("served manifest should carry the override only, got:\n%s", got)
	}
}
