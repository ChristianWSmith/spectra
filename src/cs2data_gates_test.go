package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/cs2data"
	"github.com/ChristianWSmith/spectra/internal/data"
	"github.com/ChristianWSmith/spectra/internal/mappack"
	"github.com/ChristianWSmith/spectra/internal/models"
)

// archiveFiles writes the files of one complete map (pack tiles, loading, render, floors) into a source
// folder and returns them as archive items, leaving out the names in skip.
func archiveFiles(t *testing.T, skip ...string) []cs2data.Item {
	t.Helper()
	src := t.TempDir()
	files := map[string]string{
		"maps/de_dust2/tiles/default/index.json": "{}",
		"maps/de_dust2/tiles/default/0_0.webp":   "tile",
		"maps/de_dust2/loading.png":              "loading",
		"render/de_dust2.render":                 "render",
		"render/de_dust2.floors":                 "floors",
		"icons/ak47.svg":                         "<svg/>",
		"sounds/nova-1.wav":                      "wav",
	}
	var items []cs2data.Item
	for name, body := range files {
		skipped := false
		for _, s := range skip {
			if s == name {
				skipped = true
			}
		}
		if skipped {
			continue
		}
		local := filepath.Join(src, filepath.FromSlash(name))
		writeFile(t, local, body)
		items = append(items, cs2data.Item{Name: name, Local: local})
	}
	return items
}

// writeArchiveWith writes an archive from items and a database payload with one pack row for de_dust2 (or
// none when noPack), and returns its path.
func writeArchiveWith(t *testing.T, items []cs2data.Item, noPack bool) string {
	t.Helper()
	db := cs2data.Database{
		Weapons: []cs2data.WeaponRow{{Key: "ak47", MaxRunSpeed: 215, MoveInaccuracy: 0.5}},
		Prices:  map[string]int{"ak47": 2700},
	}
	if !noPack {
		db.Packs = []cs2data.PackRow{{Pack: models.MapPack{Map: "de_dust2", ExtractorVersion: mappack.ExtractorVersion}}}
	}
	raw, err := cs2data.EncodeDatabase(db)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "a.zip")
	if err := cs2data.Write(path, cs2data.Contents{Maps: []string{"de_dust2"}, Items: items, Database: raw, AppVersion: "test"}); err != nil {
		t.Fatal(err)
	}
	return path
}

// TestCS2DataImportRefusesAnIncompleteMap: an archive whose map lacks a piece every read writes is refused
// before anything is promoted; the live data and rows stay as they were.
func TestCS2DataImportRefusesAnIncompleteMap(t *testing.T) {
	relaxedGates(t)
	cases := map[string]struct {
		items  []cs2data.Item
		noPack bool
	}{
		"no floor map":   {items: archiveFiles(t, "render/de_dust2.floors")},
		"no geometry":    {items: archiveFiles(t, "render/de_dust2.render")},
		"no pack row":    {items: archiveFiles(t), noPack: true},
		"no radar tiles": {items: archiveFiles(t, "maps/de_dust2/tiles/default/index.json")},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			zip := writeArchiveWith(t, c.items, c.noPack)
			useTempXDG(t)
			if err := data.EnsureDirs(); err != nil {
				t.Fatal(err)
			}
			st := openMemStore(t)
			seedDataMap(t, "de_nuke", "mine")
			seedDataRows(t, st, []string{"de_nuke"}, 100)
			before := dataFiles(t)
			if _, err := importCS2Data(st, zip, nil, transferProgress{}); err == nil {
				t.Fatal("an incomplete map must be refused")
			}
			if !equalDigests(dataFiles(t), before) {
				t.Error("a refused import changed the live data")
			}
			if _, ok, _ := st.MapPack("de_nuke"); !ok {
				t.Error("a refused import changed the pack rows")
			}
		})
	}
}

// TestCS2DataImportAcceptsTilesUnavailable: a map whose tiles could not be made is complete when its
// tiles.unavailable marker is there (TilesComplete), so the import takes it.
func TestCS2DataImportAcceptsTilesUnavailable(t *testing.T) {
	relaxedGates(t)
	items := archiveFiles(t, "maps/de_dust2/tiles/default/index.json", "maps/de_dust2/tiles/default/0_0.webp")
	src := t.TempDir()
	marker := filepath.Join(src, "tiles.unavailable")
	writeFile(t, marker, "no tiles")
	items = append(items, cs2data.Item{Name: "maps/de_dust2/tiles.unavailable", Local: marker})
	zip := writeArchiveWith(t, items, false)
	useTempXDG(t)
	if err := data.EnsureDirs(); err != nil {
		t.Fatal(err)
	}
	st := openMemStore(t)
	if _, err := importCS2Data(st, zip, nil, transferProgress{}); err != nil {
		t.Fatalf("a map with the tiles marker must import: %v", err)
	}
}

// TestCS2DataExportNamesAFileItCannotCarry: a stray file the archive does not allow fails the export and is
// named; nothing is written.
func TestCS2DataExportNamesAFileItCannotCarry(t *testing.T) {
	relaxedGates(t)
	useTempXDG(t)
	if err := data.EnsureDirs(); err != nil {
		t.Fatal(err)
	}
	st := openMemStore(t)
	seedDataMap(t, "de_dust2", "a")
	seedDataRows(t, st, []string{"de_dust2"}, 2700)
	stray := filepath.Join(data.MapsDir(), "de_dust2", "Stray File.txt")
	writeFile(t, stray, "x")
	zip := filepath.Join(t.TempDir(), "a.zip")
	_, err := exportCS2Data(st, zip, transferProgress{})
	if err == nil || !strings.Contains(err.Error(), "Stray File.txt") {
		t.Fatalf("export error = %v, want it to name the stray file", err)
	}
	if _, statErr := os.Stat(zip); statErr == nil {
		t.Error("a failed export wrote a file")
	}
	if err := os.Remove(stray); err != nil {
		t.Fatal(err)
	}
	// A leftover is skipped, not an error.
	writeFile(t, filepath.Join(data.MapsDir(), "de_dust2", "leftover.tmp"), "x")
	if _, err := exportCS2Data(st, zip, transferProgress{}); err != nil {
		t.Fatalf("a leftover must not fail the export: %v", err)
	}
}

// TestCS2DataExportRefusesAMapWithoutFloors: a complete map without its floor map is not exported.
func TestCS2DataExportRefusesAMapWithoutFloors(t *testing.T) {
	relaxedGates(t)
	useTempXDG(t)
	if err := data.EnsureDirs(); err != nil {
		t.Fatal(err)
	}
	st := openMemStore(t)
	seedDataMap(t, "de_dust2", "a")
	seedDataRows(t, st, []string{"de_dust2"}, 2700)
	if err := os.Remove(filepath.Join(data.RenderGeometryDir(), "de_dust2.floors")); err != nil {
		t.Fatal(err)
	}
	if _, err := exportCS2Data(st, filepath.Join(t.TempDir(), "a.zip"), transferProgress{}); err == nil {
		t.Fatal("a map without its floor map must not export")
	}
}

// TestCS2DataFloorsRoundTrip: the floor map is carried and comes back byte-identical.
func TestCS2DataFloorsRoundTrip(t *testing.T) {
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
	want := readFileString(t, filepath.Join(data.RenderGeometryDir(), "de_dust2.floors"))
	useTempXDG(t)
	if err := data.EnsureDirs(); err != nil {
		t.Fatal(err)
	}
	st2 := openMemStore(t)
	if _, err := importCS2Data(st2, zip, nil, transferProgress{}); err != nil {
		t.Fatal(err)
	}
	if got := readFileString(t, filepath.Join(data.RenderGeometryDir(), "de_dust2.floors")); got != want {
		t.Errorf("floors after import = %q, want %q", got, want)
	}
}
