package plugin

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/store"
	"github.com/ChristianWSmith/spectra/internal/store/storetest"
)

// zsSquare is an axis-aligned zone of the manifest's zoneSets shape.
func zsSquare(name string, x float64) string {
	return fmt.Sprintf(`{"name": %q, "polygon": [[%g,0],[%g,0],[%g,10],[%g,10]]}`, name, x, x+10, x+10, x)
}

// zsManifest is a bundle carrying the given zoneSets JSON array body.
func zsManifest(id, sets string) string {
	return fmt.Sprintf(`{"id": %q, "name": %q, "version": "1.0.0", "capabilities": {"zone_sets": {}},
  "zoneSets": [%s]}`, id, id, sets)
}

// zsInstall writes the manifest as a single-file source in a fresh dir and installs it.
func zsInstall(t *testing.T, m *Manager, manifestJSON string) error {
	t.Helper()
	_, err := m.Install(writeGoodManifest(t, t.TempDir(), manifestJSON))
	return err
}

// pluginSets lists a plugin's zone sets (summaries) by name.
func pluginSets(t *testing.T, st *store.Store, pluginID string) map[string]models.ZoneSet {
	t.Helper()
	rows, err := st.ListZoneSets("", []string{"plugin"})
	if err != nil {
		t.Fatalf("ListZoneSets: %v", err)
	}
	out := map[string]models.ZoneSet{}
	for _, r := range rows {
		if r.PluginID == pluginID {
			out[r.Name] = r
		}
	}
	return out
}

func TestValidateManifestZoneSets(t *testing.T) {
	good := zsManifest("zs-good", `{"name": " Alpha ", "map": "de_mirage", "zones": [
		{"name": "A", "polygon": [[0,0],[10,0],[10,10]], "zMin": 0, "zMax": 64},
		{"name": "B", "label": "Bee", "polygon": [[20,0],[30,0],[30,10]]}]}`)
	man, err := ValidateManifest([]byte(good))
	if err != nil {
		t.Fatalf("good zone set: %v", err)
	}
	if len(man.ZoneSets) != 1 || man.ZoneSets[0].Name != "Alpha" || man.ZoneSets[0].Zones[0].Label != "A" ||
		man.ZoneSets[0].Zones[1].Label != "Bee" {
		t.Fatalf("normalised zone set = %+v", man.ZoneSets)
	}
	if z := man.ZoneSets[0].Zones[0]; z.ZMin == nil || z.ZMax == nil || *z.ZMax != 64 {
		t.Fatalf("zMin/zMax lost: %+v", z)
	}

	cases := map[string]struct{ manifest, want string }{
		"bad polygon": {zsManifest("zs-bad", `{"name": "x", "map": "de_mirage", "zones": [
			{"name": "A", "polygon": [[0,0],[1,1]]}]}`), "at least 3"},
		"zero area": {zsManifest("zs-flat", `{"name": "x", "map": "de_mirage", "zones": [
			{"name": "A", "polygon": [[0,0],[1,1],[2,2]]}]}`), "no area"},
		"duplicate set names": {zsManifest("zs-dup", `{"name": "same", "map": "de_mirage", "zones": []},
			{"name": "same", "map": "de_dust2", "zones": []}`), "listed twice"},
		"unknown map": {zsManifest("zs-map", `{"name": "x", "map": "cs_italy", "zones": []}`), "official maps"},
		"no set name": {zsManifest("zs-noname", `{"name": "  ", "map": "de_mirage", "zones": []}`), "needs a name"},
	}
	for label, tc := range cases {
		_, err := ValidateManifest([]byte(tc.manifest))
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: err = %v, want it to mention %q", label, err, tc.want)
		}
	}
}

func TestInstallRefusesZoneSetNameClashes(t *testing.T) {
	st := openStore(t)
	m := NewManager(st, t.TempDir())
	if _, err := st.SaveUserZoneSet(models.ZoneSet{Name: "mine", Map: "de_mirage"}); err != nil {
		t.Fatalf("user set: %v", err)
	}
	if _, err := storetest.UpsertExtractedZoneSet(t, st, "de_dust2", []models.Zone{{Name: "X", Polygon: [][2]float64{{0, 0}, {1, 0}, {0, 1}}}}); err != nil {
		t.Fatalf("extracted set: %v", err)
	}

	err := zsInstall(t, m, zsManifest("zs-user", `{"name": "mine", "map": "de_dust2", "zones": []}`))
	if err == nil || !strings.Contains(err.Error(), "your zone sets") {
		t.Fatalf("clash with a user set: err = %v", err)
	}
	err = zsInstall(t, m, zsManifest("zs-ext", `{"name": "de_dust2", "map": "de_dust2", "zones": []}`))
	if err == nil || !strings.Contains(err.Error(), "extracted zone set") {
		t.Fatalf("clash with an extracted set: err = %v", err)
	}
	if _, err := m.st.GetPluginRow("zs-user"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("a refused install left a registry row: %v", err)
	}

	if err := zsInstall(t, m, zsManifest("zs-a", `{"name": "shared", "map": "de_mirage", "zones": []}`)); err != nil {
		t.Fatalf("install zs-a: %v", err)
	}
	err = zsInstall(t, m, zsManifest("zs-b", `{"name": "shared", "map": "de_mirage", "zones": []}`))
	if err == nil || !strings.Contains(err.Error(), `"zs-a"`) {
		t.Fatalf("clash with another plugin: err = %v", err)
	}
	// Reinstalling the same plugin is not a clash with itself.
	if err := zsInstall(t, m, zsManifest("zs-a", `{"name": "shared", "map": "de_mirage", "zones": []}`)); err != nil {
		t.Fatalf("reinstall zs-a: %v", err)
	}
}

func TestReinstallKeepsZoneSetIDsAndSelection(t *testing.T) {
	st := openStore(t)
	m := NewManager(st, t.TempDir())
	if err := zsInstall(t, m, zsManifest("zs-keep", `
		{"name": "alpha", "map": "de_mirage", "zones": [`+zsSquare("A", 0)+`]},
		{"name": "beta", "map": "de_dust2", "zones": [`+zsSquare("B", 0)+`]}`)); err != nil {
		t.Fatalf("install: %v", err)
	}
	before := pluginSets(t, st, "zs-keep")
	if len(before) != 2 {
		t.Fatalf("installed sets = %v, want alpha and beta", before)
	}
	if err := st.SetActiveZoneSet("de_mirage", before["alpha"].ID); err != nil {
		t.Fatalf("select alpha: %v", err)
	}

	// Update: alpha keeps its name and map (gains a zone), beta is dropped, gamma is new.
	if err := zsInstall(t, m, zsManifest("zs-keep", `
		{"name": "alpha", "map": "de_mirage", "zones": [`+zsSquare("A", 0)+`, `+zsSquare("A2", 30)+`]},
		{"name": "gamma", "map": "de_dust2", "zones": [`+zsSquare("G", 0)+`]}`)); err != nil {
		t.Fatalf("reinstall: %v", err)
	}
	after := pluginSets(t, st, "zs-keep")
	if len(after) != 2 || after["beta"].ID != 0 {
		t.Fatalf("after reinstall sets = %v, want alpha and gamma only", after)
	}
	if after["alpha"].ID != before["alpha"].ID {
		t.Fatalf("alpha id changed across reinstall: %d -> %d", before["alpha"].ID, after["alpha"].ID)
	}
	active, ok, err := st.ActiveZoneSet("de_mirage")
	if err != nil || !ok || active.ID != before["alpha"].ID || len(active.Zones) != 2 {
		t.Fatalf("selection after reinstall = %+v ok=%v err=%v, want alpha with 2 zones", active, ok, err)
	}
}

func TestZoneSetDisableRemoveFallsBackToExtracted(t *testing.T) {
	st := openStore(t)
	m := NewManager(st, t.TempDir())
	extracted := []models.Zone{{Name: "EXT", Polygon: [][2]float64{{0, 0}, {1, 0}, {0, 1}}}}
	if _, err := storetest.UpsertExtractedZoneSet(t, st, "de_mirage", extracted); err != nil {
		t.Fatalf("extracted: %v", err)
	}
	if err := zsInstall(t, m, zsManifest("zs-off", `{"name": "alpha", "map": "de_mirage", "zones": [`+zsSquare("A", 0)+`]}`)); err != nil {
		t.Fatalf("install: %v", err)
	}
	id := pluginSets(t, st, "zs-off")["alpha"].ID
	if err := st.SetActiveZoneSet("de_mirage", id); err != nil {
		t.Fatalf("select: %v", err)
	}

	if _, err := m.SetEnabled("zs-off", false); err != nil {
		t.Fatalf("disable: %v", err)
	}
	if got := pluginSets(t, st, "zs-off"); len(got) != 0 {
		t.Fatalf("disabled plugin still holds sets: %v", got)
	}
	active, ok, err := st.ActiveZoneSet("de_mirage")
	if err != nil || !ok || active.Origin != "extracted" || len(active.Zones) != 1 || active.Zones[0].Name != "EXT" {
		t.Fatalf("after disable active = %+v ok=%v err=%v, want the extracted set", active, ok, err)
	}

	if _, err := m.SetEnabled("zs-off", true); err != nil {
		t.Fatalf("re-enable: %v", err)
	}
	if got := pluginSets(t, st, "zs-off"); len(got) != 1 {
		t.Fatalf("re-enabled plugin sets = %v, want alpha back", got)
	}

	if err := m.Remove("zs-off"); err != nil {
		t.Fatalf("remove: %v", err)
	}
	if got := pluginSets(t, st, "zs-off"); len(got) != 0 {
		t.Fatalf("removed plugin still holds sets: %v", got)
	}
	active, _, _ = st.ActiveZoneSet("de_mirage")
	if active.Origin != "extracted" {
		t.Fatalf("after remove active origin = %q, want extracted", active.Origin)
	}
	if _, err := os.Stat(filepath.Join(m.dir, "zs-off")); !os.IsNotExist(err) {
		t.Fatalf("bundle folder survived remove: %v", err)
	}
}

// TestValidateManifestZoneHull: a plugin zone's optional hull goes through the same strict check as a
// user set (store.ValidateZoneSet). A well-formed hull is kept; a malformed one is refused and the
// error names the set's zone.
func TestValidateManifestZoneHull(t *testing.T) {
	good := zsManifest("zs-hull", `{"name": "hulled", "map": "de_mirage", "zones": [
		{"name": "P", "polygon": [[0,0],[10,0],[10,10]], "zMin": 0, "zMax": 64,
		 "planes": [[1,0,0,10],[-1,0,0,0],[0,1,0,10],[0,-1,0,0],[0,0,1,64],[0,0,-1,0]],
		 "centroid": [5,5,32]}]}`)
	man, err := ValidateManifest([]byte(good))
	if err != nil {
		t.Fatalf("well-formed hull: %v", err)
	}
	if z := man.ZoneSets[0].Zones[0]; len(z.Planes) != 6 || z.Centroid == nil || z.Centroid[2] != 32 {
		t.Fatalf("hull lost: %+v", z)
	}

	cases := map[string]string{
		"zero normal": zsManifest("zs-zn", `{"name": "x", "map": "de_mirage", "zones": [
			{"name": "P", "polygon": [[0,0],[10,0],[10,10]], "planes": [[0,0,0,1]]}]}`),
		"short plane": zsManifest("zs-sp", `{"name": "x", "map": "de_mirage", "zones": [
			{"name": "P", "polygon": [[0,0],[10,0],[10,10]], "planes": [[1,0,0]]}]}`),
	}
	for label, m := range cases {
		_, err := ValidateManifest([]byte(m))
		if err == nil || !strings.Contains(err.Error(), "zone \"P\"") {
			t.Errorf("%s: err = %v, want a refusal naming zone \"P\"", label, err)
		}
	}
}
