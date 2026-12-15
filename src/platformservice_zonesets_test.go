package main

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/plugin"
	"github.com/ChristianWSmith/spectra/internal/store"
	"github.com/ChristianWSmith/spectra/internal/store/storetest"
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

	if _, err := storetest.UpsertExtractedZoneSet(t, st, "de_dust2", []models.Zone{{Name: "X", Polygon: [][2]float64{{0, 0}, {1, 0}, {0, 1}}}}); err != nil {
		t.Fatalf("extracted: %v", err)
	}
	if _, err := svc.BuildPluginBundle("RT Plugin", "", nil, nil, nil, []string{"de_dust2 (extracted)"}); err == nil || !strings.Contains(err.Error(), "de_dust2 (extracted)") {
		t.Fatalf("extracted set in a bundle: err = %v, want refusal naming it", err)
	}
	if _, err := svc.BuildPluginBundle("RT Plugin", "", nil, nil, nil, []string{"no such set"}); err == nil {
		t.Fatalf("unknown zone set name accepted")
	}
}

// TestPluginOpsAnnounceZoneSetsChanged pins the three plugin announcements
// (InstallPlugin, SetPluginEnabled, RemovePlugin): exactly one per successful op —
// each read back AFTER its write (the emit runs post-commit, so a listener re-read
// never observes the pre-op state) — none for a refused op, and none for a
// handle-less service.
func TestPluginOpsAnnounceZoneSetsChanged(t *testing.T) {
	useTempXDG(t)
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer func() { _ = st.Close() }()
	svc := &PlatformService{st: st}

	// Each announcement records what the plugin list already shows: the post-commit proof.
	var names []string
	var listedAt [][]string
	svc.zoneEmit = func(name string, payload any) {
		names = append(names, name)
		if _, ok := payload.(ZoneSetsChangedEvent); !ok {
			t.Errorf("payload = %T, want ZoneSetsChangedEvent", payload)
		}
		list, err := svc.ListPlugins()
		if err != nil {
			t.Errorf("read back inside the announcement: %v", err)
			return
		}
		ids := make([]string, 0, len(list))
		for _, p := range list {
			ids = append(ids, p.Manifest.ID)
		}
		listedAt = append(listedAt, ids)
	}

	// A successful install announces once, with the plugin already registered.
	if _, err := svc.InstallPlugin(writeRootPluginFile(t)); err != nil {
		t.Fatalf("InstallPlugin: %v", err)
	}
	if len(names) != 1 || names[0] != eventZoneSetsChanged {
		t.Fatalf("after install: announcements = %v, want one %q", names, eventZoneSetsChanged)
	}
	if !slices.Contains(listedAt[0], "root-plug") {
		t.Errorf("the install's announcement reads %v, want the plugin already committed", listedAt[0])
	}

	// A refused install (folder source) commits nothing and announces nothing.
	folder := t.TempDir()
	if err := os.WriteFile(filepath.Join(folder, plugin.ManifestName), []byte(rootTestPlugin), 0o644); err != nil {
		t.Fatalf("write manifest: %v", err)
	}
	if _, err := svc.InstallPlugin(folder); err == nil {
		t.Fatal("InstallPlugin(folder) = nil, want a refusal")
	}
	if len(names) != 1 {
		t.Fatalf("a refused install announced: %v", names)
	}

	// Disable and enable each announce once (both write the plugin's zone sets).
	if _, err := svc.SetPluginEnabled("root-plug", false); err != nil {
		t.Fatalf("disable: %v", err)
	}
	if _, err := svc.SetPluginEnabled("root-plug", true); err != nil {
		t.Fatalf("enable: %v", err)
	}
	if len(names) != 3 {
		t.Fatalf("after disable/enable: announcements = %d (%v), want 3", len(names), names)
	}

	// Refused ops announce nothing.
	if _, err := svc.SetPluginEnabled("no-such-plugin", true); err == nil {
		t.Fatal("SetPluginEnabled(missing) = nil, want an error")
	}
	if err := svc.RemovePlugin("no-such-plugin"); err == nil {
		t.Fatal("RemovePlugin(missing) = nil, want an error")
	}
	if len(names) != 3 {
		t.Fatalf("a refused op announced: %v", names)
	}

	// A successful remove announces once, with the plugin already gone.
	if err := svc.RemovePlugin("root-plug"); err != nil {
		t.Fatalf("remove: %v", err)
	}
	if len(names) != 4 {
		t.Fatalf("after remove: announcements = %d (%v), want 4", len(names), names)
	}
	if slices.Contains(listedAt[3], "root-plug") {
		t.Errorf("the remove's announcement reads %v, want the plugin already gone", listedAt[3])
	}

	// A handle-less service (no emit seam — how the package tests build it) never
	// emits and never panics; appEmit(nil) returning nil is pinned in zoneservice_test.
	plain := &PlatformService{st: st}
	if _, err := plain.InstallPlugin(folder); err == nil {
		t.Fatal("InstallPlugin(folder) on a handle-less service = nil, want a refusal")
	}
	if len(names) != 4 {
		t.Errorf("a handle-less service announced: %v", names)
	}
}
