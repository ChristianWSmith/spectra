package main

import (
	"os"
	"path/filepath"
	"testing"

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

// TestBackfillExtractedZoneSets: a pack on disk with no extracted set is imported; a second start
// keeps the same set id; a map that already has an extracted set is left as it is; a non-defuse
// directory is ignored.
func TestBackfillExtractedZoneSets(t *testing.T) {
	st := openZoneStore(t)
	mapsDir := t.TempDir()
	writeMeta(t, mapsDir, "de_mirage", packMetaWithZones)
	writeMeta(t, mapsDir, "de_dust2", packMetaWithZones)
	writeMeta(t, mapsDir, "cs_office", packMetaWithZones)
	// de_dust2 already has an extracted set: backfill must not replace it.
	keep, err := st.UpsertExtractedZoneSet("de_dust2", []models.Zone{{Name: "kept", Label: "kept", Polygon: [][2]float64{{0, 0}, {1, 0}, {0, 1}}}})
	if err != nil {
		t.Fatalf("seed de_dust2: %v", err)
	}

	backfillExtractedZoneSets(st, mapsDir)
	act, ok, err := st.ActiveZoneSet("de_mirage")
	if err != nil || !ok || len(act.Zones) != 1 || act.Zones[0].Label != "x" {
		t.Fatalf("de_mirage after backfill = %+v (%v, %v)", act, ok, err)
	}
	firstID := act.ID

	backfillExtractedZoneSets(st, mapsDir)
	again, _, _ := st.ActiveZoneSet("de_mirage")
	if again.ID != firstID {
		t.Fatalf("second start changed the extracted id: %d -> %d", firstID, again.ID)
	}
	dust, _, _ := st.ActiveZoneSet("de_dust2")
	if dust.ID != keep || len(dust.Zones) != 1 || dust.Zones[0].Name != "kept" {
		t.Fatalf("existing extracted set replaced: %+v", dust)
	}
	if _, ok, _ := st.ActiveZoneSet("cs_office"); ok {
		t.Fatalf("non-defuse directory was imported")
	}
}
