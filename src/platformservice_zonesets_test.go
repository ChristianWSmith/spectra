package main

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/plugin"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// TestBuildPluginBundleZoneSetRoundTrip: the bundle carries the user's zone set by name with its zones
// inlined; installing it on a fresh database yields the identical zones. An extracted set is refused.
func TestBuildPluginBundleZoneSetRoundTrip(t *testing.T) {
	useTempXDG(t)
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer func() { _ = st.Close() }()
	svc := &PlatformService{st: st}

	zMin, zMax := 0.0, 96.0
	if _, err := st.SaveUserZoneSet(models.ZoneSet{Name: "rt set", Map: "de_mirage", Zones: []models.Zone{
		{Name: "A", Label: "Alpha", Polygon: [][2]float64{{0, 0}, {10, 0}, {10, 10}, {0, 10}}, ZMin: &zMin, ZMax: &zMax},
		{Name: "A", Polygon: [][2]float64{{20.5, 1.25}, {31, 1}, {30, 12.75}}},
	}}); err != nil {
		t.Fatalf("SaveUserZoneSet: %v", err)
	}
	userSets, err := st.ListZoneSets("de_mirage", []string{"user"})
	if err != nil || len(userSets) != 1 {
		t.Fatalf("user sets = %+v, %v", userSets, err)
	}
	orig, err := st.GetZoneSet(userSets[0].ID)
	if err != nil {
		t.Fatalf("GetZoneSet: %v", err)
	}

	out, err := svc.BuildPluginBundle("RT Plugin", "", nil, nil, nil, []string{"rt set"})
	if err != nil {
		t.Fatalf("BuildPluginBundle: %v", err)
	}
	dir := t.TempDir()
	src := filepath.Join(dir, plugin.ManifestName)
	if err := os.WriteFile(src, []byte(out), 0o644); err != nil {
		t.Fatalf("write bundle: %v", err)
	}

	fresh, err := store.Open(":memory:")
	if err != nil {
		t.Fatalf("store.Open fresh: %v", err)
	}
	defer func() { _ = fresh.Close() }()
	if _, err := plugin.NewManager(fresh, t.TempDir()).Install(src); err != nil {
		t.Fatalf("Install elsewhere: %v", err)
	}
	installed, err := fresh.ListZoneSets("de_mirage", []string{"plugin"})
	if err != nil || len(installed) != 1 || installed[0].Name != "rt set" || installed[0].PluginID != "rt-plugin" {
		t.Fatalf("installed sets = %+v, %v", installed, err)
	}
	got, err := fresh.GetZoneSet(installed[0].ID)
	if err != nil {
		t.Fatalf("GetZoneSet installed: %v", err)
	}
	// A bundled zone is named by its label (the place key is not part of a plugin's zone), so the
	// expected zones carry their label as their name.
	want := append([]models.Zone(nil), orig.Zones...)
	for i := range want {
		want[i].Name = want[i].Label
	}
	if !reflect.DeepEqual(got.Zones, want) {
		t.Fatalf("zones differ after round trip:\n got  %+v\n want %+v", got.Zones, want)
	}

	if _, err := st.UpsertExtractedZoneSet("de_dust2", []models.Zone{{Name: "X", Polygon: [][2]float64{{0, 0}, {1, 0}, {0, 1}}}}); err != nil {
		t.Fatalf("extracted: %v", err)
	}
	if _, err := svc.BuildPluginBundle("RT Plugin", "", nil, nil, nil, []string{"de_dust2 (extracted)"}); err == nil || !strings.Contains(err.Error(), "de_dust2 (extracted)") {
		t.Fatalf("extracted set in a bundle: err = %v, want refusal naming it", err)
	}
	if _, err := svc.BuildPluginBundle("RT Plugin", "", nil, nil, nil, []string{"no such set"}); err == nil {
		t.Fatalf("unknown zone set name accepted")
	}
}
