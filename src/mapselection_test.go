package main

import (
	"database/sql"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/wailsapp/wails/v3/pkg/services/kvstore"

	"github.com/ChristianWSmith/spectra/internal/data"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// testPrefs opens a fresh prefs store in a temp file.
func testPrefs(t *testing.T) *kvstore.KVStoreService {
	t.Helper()
	kvs := kvstore.NewWithConfig(&kvstore.Config{Filename: filepath.Join(t.TempDir(), "prefs.json"), AutoSave: true})
	if err := kvs.Load(); err != nil {
		t.Fatal(err)
	}
	return kvs
}

// seedExtracted writes a map's data (pack and render) into the live data dir,
// as a previous extraction left it.
func seedExtracted(t *testing.T, names ...string) {
	t.Helper()
	live := dirsUnder(data.RootDir())
	for _, m := range names {
		writeStagingTestFile(t, filepath.Join(live.Maps, m, "meta.json"), "{}")
		writeStagingTestFile(t, filepath.Join(live.Render, m+".render"), "x")
	}
}

// TestExistingInstallKeepsItsMapsSelected pins the upgrade rule: an install
// that already has maps on disk and no saved deltas keeps every one of them
// selected, so the next read refreshes them all with no prompt.
func TestExistingInstallKeepsItsMapsSelected(t *testing.T) {
	useTempXDG(t)
	if err := data.EnsureDirs(); err != nil {
		t.Fatal(err)
	}
	seedExtracted(t, "de_ancient", "de_anubis", "de_cache", "de_dust2", "de_inferno",
		"de_mirage", "de_nuke", "de_overpass", "de_train", "de_vertigo")
	on, off := savedMapDeltas(testPrefs(t))
	sel := mapSelectionFor("", on, off)
	if len(sel.Selected) != 10 {
		t.Fatalf("upgrade selection = %v, want the ten on disk", sel.Selected)
	}
}

// TestFreshInstallSelectsNothingWithoutAProbe pins a fresh install with no
// data: nothing is selected until the pool is read or a map is turned on.
func TestFreshInstallSelectsNothingWithoutAProbe(t *testing.T) {
	useTempXDG(t)
	if err := data.EnsureDirs(); err != nil {
		t.Fatal(err)
	}
	sel := mapSelectionFor("", nil, nil)
	if len(sel.Selected) != 0 || sel.Pool != nil {
		t.Fatalf("fresh selection = %+v, want none", sel)
	}
}

// TestTurningOffKeepsExtractedData pins the rule that turning an extracted map
// off changes the selection only: its data stays on disk and it is not
// refreshed.
func TestTurningOffKeepsExtractedData(t *testing.T) {
	useTempXDG(t)
	if err := data.EnsureDirs(); err != nil {
		t.Fatal(err)
	}
	seedExtracted(t, "de_dust2", "de_nuke")
	kvs := testPrefs(t)
	// No install here, so the default is the maps on disk: turning dust2 off
	// records an off delta.
	if err := setMapsSelected("", []string{"de_dust2"}, false, kvs); err != nil {
		t.Fatal(err)
	}
	on, off := savedMapDeltas(kvs)
	if len(on) != 0 || !reflect.DeepEqual(off, []string{"de_dust2"}) {
		t.Fatalf("deltas on=%v off=%v, want off = de_dust2", on, off)
	}
	sel := mapSelectionFor("", on, off)
	if !reflect.DeepEqual(sel.Selected, []string{"de_nuke"}) {
		t.Errorf("selection = %v, want de_nuke alone", sel.Selected)
	}
	if got := rememberedMaps(data.MapsDir(), data.RenderGeometryDir()); !reflect.DeepEqual(got, []string{"de_dust2", "de_nuke"}) {
		t.Errorf("data on disk = %v, want both kept", got)
	}
	// Turning it back on at the default clears the off delta.
	if err := setMapsSelected("", []string{"de_dust2"}, true, kvs); err != nil {
		t.Fatal(err)
	}
	if on, off := savedMapDeltas(kvs); len(on) != 0 || len(off) != 0 {
		t.Errorf("back to default: on=%v off=%v, want none", on, off)
	}
}

// TestTurnedOnMapWithoutPoolIsSelected pins the no-pool case: a map the user
// turned on is selected even when the install's pool cannot be read.
func TestTurnedOnMapWithoutPoolIsSelected(t *testing.T) {
	useTempXDG(t)
	if err := data.EnsureDirs(); err != nil {
		t.Fatal(err)
	}
	kvs := testPrefs(t)
	if err := setMapsSelected("", []string{"de_nuke"}, true, kvs); err != nil {
		t.Fatal(err)
	}
	on, off := savedMapDeltas(kvs)
	if sel := mapSelectionFor("", on, off); !reflect.DeepEqual(sel.Selected, []string{"de_nuke"}) {
		t.Errorf("selection = %v, want de_nuke", sel.Selected)
	}
}

// TestParseMapList pins the -maps flag: comma-separated, blanks dropped.
func TestParseMapList(t *testing.T) {
	if got := parseMapList(" de_dust2, de_nuke ,,"); !reflect.DeepEqual(got, []string{"de_dust2", "de_nuke"}) {
		t.Errorf("parseMapList = %v", got)
	}
	if got := parseMapList(""); got != nil {
		t.Errorf("empty list = %v, want nil (the saved selection)", got)
	}
}

// TestLibraryMapNamesReadsTheLibrary checks the names the probe treats as known
// come from the matches already in the library: the workshop prefix is dropped
// and each name appears once, sorted.
func TestLibraryMapNamesReadsTheLibrary(t *testing.T) {
	path := filepath.Join(t.TempDir(), "library.db")
	st, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = st.Close() }()
	// synchronous(NORMAL): skips the per-commit fsync but still writes the
	// WAL, so SIGKILL stays recoverable (the next open replays it); only
	// power loss loses the last commits, and no test survives that.
	db, err := sql.Open("sqlite", path+"?_pragma=synchronous(NORMAL)")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	rows := []struct {
		id int
		mp string
	}{{1, "de_dust2"}, {2, "workshop/3070/de_overpass"}, {3, "de_dust2"}, {4, "de_nuke"}}
	for _, r := range rows {
		_, err := db.Exec(`INSERT INTO matches (id, path, sha256, size, map, status, side_switches) VALUES (?, ?, ?, 1024, ?, 'ready', 0)`,
			r.id, "m"+string(rune('a'+r.id))+".dem", "sha-"+string(rune('a'+r.id)), r.mp)
		if err != nil {
			t.Fatal(err)
		}
	}
	got := libraryMapNames(st)()
	want := []string{"de_dust2", "de_nuke", "de_overpass"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("libraryMapNames = %v, want %v", got, want)
	}
	if libraryMapNames(nil)() != nil {
		t.Errorf("a nil store should report no maps")
	}
}

// TestStringListPrefDropsNonDefuseNames: a stale cs_ name saved in prefs is
// dropped on read; defuse names are kept.
func TestStringListPrefDropsNonDefuseNames(t *testing.T) {
	kvs := testPrefs(t)
	if err := kvs.Set(prefsMapsOnKey, []string{"de_nuke", "cs_office", "workshop/1/cs_italy"}); err != nil {
		t.Fatal(err)
	}
	if got := stringListPref(kvs, prefsMapsOnKey); !reflect.DeepEqual(got, []string{"de_nuke"}) {
		t.Errorf("stringListPref = %v, want [de_nuke]", got)
	}
}
