package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ChristianWSmith/spectra/internal/cs2data"
	"github.com/ChristianWSmith/spectra/internal/data"
	"github.com/ChristianWSmith/spectra/internal/mappack"
	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// relaxedGates makes the unit fixtures (which cannot carry the full icon and sound tables) pass the
// completeness gates. The real gates run in the extraction proof.
func relaxedGates(t *testing.T) {
	t.Helper()
	prevExport, prevImport := exportReady, importFamiliesComplete
	exportReady = func(st *store.Store) bool { return len(completeMaps(st)) > 0 && weaponDataReady(st) }
	importFamiliesComplete = func(extractDirs) error { return nil }
	t.Cleanup(func() { exportReady, importFamiliesComplete = prevExport, prevImport })
}

// seedDataMap writes one map's extracted files (pack tiles, radar, render geometry) into the live data dirs.
func seedDataMap(t *testing.T, m, tag string) {
	t.Helper()
	files := map[string]string{
		filepath.Join(data.MapsDir(), m, "tiles", "default", "index.json"): "{}",
		filepath.Join(data.MapsDir(), m, "tiles", "default", "0_0.webp"):   "tile " + m + " " + tag,
		filepath.Join(data.MapsDir(), m, "loading.png"):                    "loading " + m,
		filepath.Join(data.RenderGeometryDir(), m+".render"):               "geo " + m + " " + tag,
		filepath.Join(data.RenderGeometryDir(), m+".doors"):                "doors " + m,
		filepath.Join(data.RenderGeometryDir(), m+".floors"):               "floors " + m + " " + tag,
	}
	for p, body := range files {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// seedDataRows writes the rows a read writes: a pack per map (with one extracted zone), weapons, prices, sides.
func seedDataRows(t *testing.T, st *store.Store, maps []string, price int) {
	t.Helper()
	var packs []mappack.PackRecord
	for _, m := range maps {
		packs = append(packs, mappack.PackRecord{
			Pack:  models.MapPack{Map: m, Source: "test", ExtractedAt: time.Unix(1700000000, 0), ExtractorVersion: mappack.ExtractorVersion},
			Zones: []models.Zone{{Name: "zone_" + m, Label: "zone_" + m, Polygon: [][2]float64{{0, 0}, {10, 0}, {0, 10}}}},
		})
	}
	batch := &extractBatch{packs: packs, weapons: &mappack.WeaponData{
		Stats:  map[string]data.WeaponStats{"weapon_ak47": {MaxRunSpeed: 215, MoveInaccuracy: 0.5}},
		Prices: map[string]int{"weapon_ak47": price},
		Sides:  map[string]string{"weapon_ak47": "t"},
	}}
	if _, err := applyExtraction(st, batch); err != nil {
		t.Fatal(err)
	}
}

// fileDigests maps every file under root (relative, forward slashes) to its sha256.
func fileDigests(t *testing.T, root string) map[string]string {
	t.Helper()
	out := map[string]string{}
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		raw, _ := os.ReadFile(p)
		h := sha256.Sum256(raw)
		rel, _ := filepath.Rel(root, p)
		out[filepath.ToSlash(rel)] = hex.EncodeToString(h[:])
		return nil
	})
	return out
}

// dataFiles is the digest of every extracted family under the live data dirs (maps, render, icons, sounds).
func dataFiles(t *testing.T) map[string]string {
	t.Helper()
	out := map[string]string{}
	for prefix, root := range map[string]string{"maps": data.MapsDir(), "render": data.RenderGeometryDir(),
		"icons": data.IconsDir(), "sounds": data.SoundsDir(), "map-renders": data.MapRendersDir()} {
		for k, v := range fileDigests(t, root) {
			out[prefix+"/"+k] = v
		}
	}
	return out
}

func openMemStore(t *testing.T) *store.Store {
	t.Helper()
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st
}

// TestCS2DataRoundTripIntoEmptyFolder: export from one data folder, import into an empty one. Every file is
// byte-identical, the rows match, and the maps are complete afterwards.
func TestCS2DataRoundTripIntoEmptyFolder(t *testing.T) {
	relaxedGates(t)
	useTempXDG(t)
	if err := data.EnsureDirs(); err != nil {
		t.Fatal(err)
	}
	st := openMemStore(t)
	seedDataMap(t, "de_dust2", "a")
	seedDataRows(t, st, []string{"de_dust2"}, 2700)
	want := dataFiles(t)
	zip := filepath.Join(t.TempDir(), "spectra-cs2-data.zip")
	if _, err := exportCS2Data(st, zip, transferProgress{}); err != nil {
		t.Fatalf("export: %v", err)
	}

	useTempXDG(t)
	if err := data.EnsureDirs(); err != nil {
		t.Fatal(err)
	}
	st2 := openMemStore(t)
	sum, err := importCS2Data(st2, zip, nil, transferProgress{})
	if err != nil {
		t.Fatalf("import: %v", err)
	}
	if len(sum.Maps) != 1 || sum.Maps[0] != "de_dust2" {
		t.Fatalf("imported maps = %v", sum.Maps)
	}
	got := dataFiles(t)
	for name, digest := range want {
		if got[name] != digest {
			t.Errorf("%s: digest differs after the round trip", name)
		}
	}
	if len(got) != len(want) {
		t.Errorf("file count %d after import, %d before", len(got), len(want))
	}
	if _, ok, _ := st2.MapPack("de_dust2"); !ok {
		t.Error("map pack row missing after import")
	}
	if zones, ok, _ := st2.ExtractedZones("de_dust2"); !ok || len(zones) != 1 || zones[0].Name != "zone_de_dust2" {
		t.Errorf("extracted zones after import = %v (%v)", zones, ok)
	}
	if facts, _ := st2.WeaponFacts(); len(facts) != 1 {
		t.Errorf("weapon rows after import = %d", len(facts))
	}
	if prices, _ := st2.EquipmentPrices(); prices["weapon_ak47"] != 2700 {
		t.Errorf("prices after import = %v", prices)
	}
	if !sum.RulesChanged || !sum.GeometryChanged {
		t.Errorf("RulesChanged=%v GeometryChanged=%v, want both true on a fresh import", sum.RulesChanged, sum.GeometryChanged)
	}
	for _, family := range store.AssetFamilies() {
		if v, ok, _ := st2.AssetExtractorVersion(family); !ok || v != mappack.ExtractorVersion {
			t.Errorf("%s extractor version after import = %d (recorded %v), want %d", family, v, ok, mappack.ExtractorVersion)
		}
	}
}

// TestCS2DataImportKeepsMapsNotInArchive: a map the archive does not list keeps its files and its rows; the
// archive's map is replaced.
func TestCS2DataImportKeepsMapsNotInArchive(t *testing.T) {
	relaxedGates(t)
	useTempXDG(t)
	if err := data.EnsureDirs(); err != nil {
		t.Fatal(err)
	}
	st := openMemStore(t)
	seedDataMap(t, "de_dust2", "a")
	seedDataRows(t, st, []string{"de_dust2"}, 2700)
	zip := filepath.Join(t.TempDir(), "a.zip")
	if _, err := exportCS2Data(st, zip, transferProgress{}); err != nil {
		t.Fatal(err)
	}

	useTempXDG(t)
	if err := data.EnsureDirs(); err != nil {
		t.Fatal(err)
	}
	st2 := openMemStore(t)
	seedDataMap(t, "de_nuke", "mine")
	seedDataMap(t, "de_dust2", "old")
	seedDataRows(t, st2, []string{"de_nuke", "de_dust2"}, 2700)
	nukeBefore := fileDigests(t, filepath.Join(data.MapsDir(), "de_nuke"))
	if _, err := importCS2Data(st2, zip, nil, transferProgress{}); err != nil {
		t.Fatalf("import: %v", err)
	}
	if got := fileDigests(t, filepath.Join(data.MapsDir(), "de_nuke")); !equalDigests(got, nukeBefore) {
		t.Error("de_nuke files changed by an import that does not list it")
	}
	if got := readFileString(t, filepath.Join(data.MapsDir(), "de_dust2", "tiles", "default", "0_0.webp")); got != "tile de_dust2 a" {
		t.Errorf("de_dust2 tile = %q, want the archive's", got)
	}
	if _, ok, _ := st2.MapPack("de_nuke"); !ok {
		t.Error("de_nuke pack row was removed by an import that does not list it")
	}
	if !completeMapsContain(st2, "de_nuke") {
		t.Error("de_nuke is no longer complete after the import")
	}
}

// TestCS2DataExportLeavesOutUserData: matches, avatars, a user's zone set and settings never reach the archive.
func TestCS2DataExportLeavesOutUserData(t *testing.T) {
	relaxedGates(t)
	useTempXDG(t)
	if err := data.EnsureDirs(); err != nil {
		t.Fatal(err)
	}
	st := openMemStore(t)
	seedDataMap(t, "de_dust2", "a")
	seedDataRows(t, st, []string{"de_dust2"}, 2700)
	writeFile(t, filepath.Join(data.MatchesDir(), "7", "position.bin"), "match")
	writeFile(t, filepath.Join(data.AvatarsDir(), "76561198000000001.jpg"), "avatar")
	writeFile(t, filepath.Join(data.RootDir(), "demos", "x.dem"), "demo")
	if _, err := st.SaveUserZoneSet(models.ZoneSet{Name: "mine", Map: "de_dust2", Origin: "user",
		Zones: []models.Zone{{Label: "user_only_zone", Polygon: [][2]float64{{0, 0}, {5, 0}, {0, 5}}}}}); err != nil {
		t.Fatal(err)
	}
	zip := filepath.Join(t.TempDir(), "a.zip")
	if _, err := exportCS2Data(st, zip, transferProgress{}); err != nil {
		t.Fatal(err)
	}
	a, err := cs2data.Open(zip)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = a.Close() }()
	for _, f := range a.Manifest.Files {
		for _, bad := range []string{"matches", "avatars", "demos", "settings", "library"} {
			if strings.HasPrefix(f.Path, bad) {
				t.Errorf("archive carries %s", f.Path)
			}
		}
	}
	raw, err := a.Database()
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(raw, []byte("user_only_zone")) || bytes.Contains(raw, []byte(`"mine"`)) {
		t.Error("database.json carries the user's own zone set")
	}
	if !bytes.Contains(raw, []byte("zone_de_dust2")) {
		t.Error("database.json lost the extracted zone")
	}
}

// TestCS2DataRefusesDamagedArchiveAndKeepsLiveData: a flipped byte in a data file is refused before anything
// changes; the live files and rows stay as they were.
func TestCS2DataRefusesDamagedArchiveAndKeepsLiveData(t *testing.T) {
	relaxedGates(t)
	useTempXDG(t)
	if err := data.EnsureDirs(); err != nil {
		t.Fatal(err)
	}
	st := openMemStore(t)
	seedDataMap(t, "de_dust2", "a")
	seedDataRows(t, st, []string{"de_dust2"}, 2700)
	zip := filepath.Join(t.TempDir(), "a.zip")
	if _, err := exportCS2Data(st, zip, transferProgress{}); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(zip)
	i := bytes.Index(raw, []byte("tile de_dust2 a"))
	if i < 0 {
		t.Fatal("stored tile not found in the archive bytes")
	}
	raw[i] = 'X'
	if err := os.WriteFile(zip, raw, 0o644); err != nil {
		t.Fatal(err)
	}

	useTempXDG(t)
	if err := data.EnsureDirs(); err != nil {
		t.Fatal(err)
	}
	st2 := openMemStore(t)
	seedDataMap(t, "de_dust2", "old")
	seedDataRows(t, st2, []string{"de_dust2"}, 100)
	before := dataFiles(t)
	if _, err := importCS2Data(st2, zip, nil, transferProgress{}); err == nil {
		t.Fatal("a damaged archive must be refused")
	}
	if !equalDigests(dataFiles(t), before) {
		t.Error("a refused import changed the live data")
	}
	if prices, _ := st2.EquipmentPrices(); prices["weapon_ak47"] != 100 {
		t.Errorf("a refused import changed the prices: %v", prices)
	}
}

// TestCS2DataExportRefusesWithoutCompleteData: nothing complete, nothing written.
func TestCS2DataExportRefusesWithoutCompleteData(t *testing.T) {
	useTempXDG(t)
	if err := data.EnsureDirs(); err != nil {
		t.Fatal(err)
	}
	st := openMemStore(t)
	zip := filepath.Join(t.TempDir(), "a.zip")
	if _, err := exportCS2Data(st, zip, transferProgress{}); err == nil {
		t.Fatal("an export with no complete data must be refused")
	}
	if _, err := os.Stat(zip); err == nil {
		t.Error("a refused export wrote a file")
	}
}

// TestCS2DataChangedPricesCarryFingerprints: an import that moves the equipment prices reports RulesChanged, the
// same answer a read gives (applyExtraction computes the fingerprints the write publishes with it).
func TestCS2DataChangedPricesCarryFingerprints(t *testing.T) {
	relaxedGates(t)
	useTempXDG(t)
	if err := data.EnsureDirs(); err != nil {
		t.Fatal(err)
	}
	st := openMemStore(t)
	seedDataMap(t, "de_dust2", "a")
	seedDataRows(t, st, []string{"de_dust2"}, 2700)
	zip := filepath.Join(t.TempDir(), "a.zip")
	if _, err := exportCS2Data(st, zip, transferProgress{}); err != nil {
		t.Fatal(err)
	}
	useTempXDG(t)
	if err := data.EnsureDirs(); err != nil {
		t.Fatal(err)
	}
	st2 := openMemStore(t)
	seedDataRows(t, st2, []string{"de_dust2"}, 100)
	sum, err := importCS2Data(st2, zip, nil, transferProgress{})
	if err != nil {
		t.Fatal(err)
	}
	if !sum.RulesChanged {
		t.Error("a price change through an import must report RulesChanged")
	}
}

func equalDigests(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if b[k] != v {
			return false
		}
	}
	return true
}

func readFileString(t *testing.T, path string) string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func writeFile(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func completeMapsContain(st *store.Store, name string) bool {
	for _, m := range completeMaps(st) {
		if m == name {
			return true
		}
	}
	return false
}

// TestCS2DataExportLeavesOutAHalfDrawnRender: a render folder whose sections are not all indexed is not
// carried; the map's pack and geometry still are.
func TestCS2DataExportLeavesOutAHalfDrawnRender(t *testing.T) {
	relaxedGates(t)
	useTempXDG(t)
	if err := data.EnsureDirs(); err != nil {
		t.Fatal(err)
	}
	st := openMemStore(t)
	seedDataMap(t, "de_dust2", "a")
	seedDataRows(t, st, []string{"de_dust2"}, 2700)
	writeFile(t, filepath.Join(data.MapRendersDir(), "de_dust2", "default", "0_0.webp"), "half")
	zip := filepath.Join(t.TempDir(), "a.zip")
	if _, err := exportCS2Data(st, zip, transferProgress{}); err != nil {
		t.Fatal(err)
	}
	a, err := cs2data.Open(zip)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = a.Close() }()
	for _, f := range a.Manifest.Files {
		if strings.HasPrefix(f.Path, "map-renders/") {
			t.Errorf("a half-drawn render was exported: %s", f.Path)
		}
	}
}

// TestCS2DataImportChangedOnlyPastTheCommit: the summary says changed only for an import that got past its
// start (the commit ran), which is what decides the reset and the zone announcement after an error too. A
// refused or damaged archive changed nothing, so it reports changed false; an applied one reports true.
func TestCS2DataImportChangedOnlyPastTheCommit(t *testing.T) {
	relaxedGates(t)
	useTempXDG(t)
	if err := data.EnsureDirs(); err != nil {
		t.Fatal(err)
	}
	st := openMemStore(t)
	seedDataMap(t, "de_dust2", "a")
	seedDataRows(t, st, []string{"de_dust2"}, 2700)
	zip := filepath.Join(t.TempDir(), "a.zip")
	if _, err := exportCS2Data(st, zip, transferProgress{}); err != nil {
		t.Fatal(err)
	}
	damaged := filepath.Join(t.TempDir(), "bad.zip")
	writeFile(t, damaged, "not a zip")
	if sum, err := importCS2Data(st, damaged, nil, transferProgress{}); err == nil || sum.Changed {
		t.Fatalf("damaged archive: changed=%v err=%v, want changed false and an error", sum.Changed, err)
	}
	sum, err := importCS2Data(st, zip, nil, transferProgress{})
	if err != nil {
		t.Fatalf("import: %v", err)
	}
	if !sum.Changed {
		t.Error("an applied import reports changed false")
	}
}
