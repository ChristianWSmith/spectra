package main

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

// TestBuildIconManifest pins the served manifest contract: fresh dir
// listings, canonical-name keys → /api/icons URLs, the SPLIT map half
// (map name → its logo at the pack route, built from the map-pack root,
// never folded into count/icons), strays ignored, and the empty-dir
// fallback shape the frontend normalizes.
func TestBuildIconManifest(t *testing.T) {
	icons := t.TempDir()
	write := func(name, content string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(icons, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("ak47.svg", `<svg xmlns="http://www.w3.org/2000/svg"/>`)
	write("smokegrenade.svg", `<svg xmlns="http://www.w3.org/2000/svg"/>`)
	write("flair0.svg", `<svg/>`) // real VPK file, but not in the canonical table
	write("notes.txt", "stray")
	// A leftover logo an older extractor wrote into the icons dir: a
	// stray here — logos list from the packs (mappack.MapLogos).
	write("map_icon_de_mirage.svg", `<svg xmlns="http://www.w3.org/2000/svg" width="32" height="32"/>`)

	maps := t.TempDir()
	pack := func(mapName, file string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Join(maps, mapName), 0o755); err != nil {
			t.Fatal(err)
		}
		if file != "" {
			if err := os.WriteFile(filepath.Join(maps, mapName, file), []byte(`<svg/>`), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	pack("de_mirage", "logo.svg") // extracted with this build's pack pass
	pack("de_dust2", "")          // a pack an older extractor wrote: no logo

	m := buildIconManifest(icons, maps)
	// Count stays the EQUIPMENT + notice size (Settings' "Equipment
	// icons" row reads it): the map logo rides its own half.
	if !m.Extracted || m.Count != 2 || len(m.Icons) != 2 {
		t.Fatalf("manifest = %+v", m)
	}
	if m.Icons["AK-47"] != "/api/icons/ak47.svg" {
		t.Errorf(`manifest["AK-47"] = %q`, m.Icons["AK-47"])
	}
	if m.Icons["Smoke Grenade"] != "/api/icons/smokegrenade.svg" {
		t.Errorf(`manifest["Smoke Grenade"] = %q`, m.Icons["Smoke Grenade"])
	}
	if _, dup := m.Icons["de_mirage"]; dup {
		t.Error("a map logo must never land in icons (it would ride every Replay preload)")
	}
	// The logo resolves through the PACK route: the file lives in the
	// map's own pack dir now, and only an extracted map lists.
	if m.Maps["de_mirage"] != "/api/mappack/de_mirage/logo.svg" {
		t.Errorf(`manifest.Maps["de_mirage"] = %q, want the pack-route logo URL`, m.Maps["de_mirage"])
	}
	if _, older := m.Maps["de_dust2"]; older {
		t.Error("a pack without a logo must not list (its map shows the bare name)")
	}
	if m.MapCount != 1 {
		t.Errorf("MapCount = %d, want 1", m.MapCount)
	}

	// JSON field names are the wire contract other agents code against.
	raw, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	var wire map[string]any
	if err := json.Unmarshal(raw, &wire); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"extracted", "count", "icons", "maps", "mapCount"} {
		if _, ok := wire[key]; !ok {
			t.Errorf("manifest JSON missing %q: %s", key, raw)
		}
	}
	if _, ok := wire["note"]; ok {
		t.Errorf("note must be omitempty (absent when empty): %s", raw)
	}

	// A map-free pack root omits BOTH map keys (omitempty) — a flat
	// manifest with count === icons size and no maps half to normalize.
	emptyMaps := filepath.Join(maps, "nope")
	staticRaw, err := json.Marshal(buildIconManifest(icons, emptyMaps))
	if err != nil {
		t.Fatal(err)
	}
	var staticWire map[string]any
	if err := json.Unmarshal(staticRaw, &staticWire); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"maps", "mapCount"} {
		if _, ok := staticWire[key]; ok {
			t.Errorf("%q must be omitempty (absent with no map logos): %s", key, staticRaw)
		}
	}

	// Packs extracted but the icons pass never run: `extracted` says so
	// (the field gates the ICONS note), while the logos still list —
	// they come from the pack dir, not from `extracted`.
	packsOnly := buildIconManifest(filepath.Join(icons, "nope"), maps)
	if packsOnly.Extracted || packsOnly.Count != 0 {
		t.Errorf("packs-only manifest extracted = %v count = %d, want false/0", packsOnly.Extracted, packsOnly.Count)
	}
	if packsOnly.Maps["de_mirage"] != "/api/mappack/de_mirage/logo.svg" {
		t.Errorf("packs-only Maps[de_mirage] = %q, want the pack-route logo URL", packsOnly.Maps["de_mirage"])
	}

	// Empty everything → the fail-soft shape: extracted=false, empty maps.
	empty := buildIconManifest(filepath.Join(icons, "nope"), emptyMaps)
	if empty.Extracted || empty.Count != 0 || empty.Icons == nil || len(empty.Icons) != 0 ||
		empty.Maps != nil || empty.MapCount != 0 {
		t.Errorf("empty manifest = %+v", empty)
	}
}

// TestServeIconFile exercises the /api/icons/<file> whitelist: valid
// names serve with their extension's content type (SVG silhouettes,
// the PNG raster skull), every traversal/case/extension variant 404s
// (mirror of the map-pack route's rejection style). The whitelist is a
// NAME rule, so a namespaced stem (the retired map-logo spelling) passes
// too — the manifest, not the route, decides what is listed.
func TestServeIconFile(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "c4.svg"), []byte(`<svg/>`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "map_icon_de_mirage.svg"), []byte(`<svg/>`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "teamcounter_skull_png.png"), []byte("\x89PNG\r\n\x1a\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	get := func(name string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		serveIconFile(rec, httptest.NewRequest("GET", "/api/icons/"+name, nil), dir, name)
		return rec
	}

	for name, wantCT := range map[string]string{
		"c4.svg":                    "image/svg+xml",
		"map_icon_de_mirage.svg":    "image/svg+xml",
		"teamcounter_skull_png.png": "image/png",
	} {
		rec := get(name)
		if rec.Code != 200 {
			t.Errorf("valid icon %q status = %d, want 200", name, rec.Code)
		}
		if ct := rec.Header().Get("Content-Type"); ct != wantCT {
			t.Errorf("%q Content-Type = %q, want %q", name, ct, wantCT)
		}
	}

	for _, name := range []string{
		"missing.svg", "missing.png", "../c4.svg", "sub/c4.svg", "/etc/passwd",
		"C4.svg", "c4.png", "c4", "", "manifest.json", "..",
		"map_icon_de_mirage.png", "map_icon_../de_mirage.svg", "Map_Icon_De_Mirage.svg",
		"teamcounter_skull_png.PNG", "teamcounter_skull_png.png.svg",
	} {
		if code := get(name).Code; code != 404 {
			t.Errorf("%q served with %d, want 404", name, code)
		}
	}
}

// TestHandleIconsMethodRejection: the route only answers GET (the
// manifest branch is reached only after the method check).
func TestHandleIconsMethodRejection(t *testing.T) {
	rec := httptest.NewRecorder()
	handleIcons(rec, httptest.NewRequest("POST", "/api/icons/manifest.json", nil), "manifest.json")
	if rec.Code != 404 {
		t.Errorf("POST status = %d, want 404", rec.Code)
	}
}

// TestHandleIconsManifestRoute: GET /api/icons/manifest.json answers
// 200 with JSON carrying the three contract keys (content comes from the
// real icons dir, so assertions are shape-only).
func TestHandleIconsManifestRoute(t *testing.T) {
	rec := httptest.NewRecorder()
	handleIcons(rec, httptest.NewRequest("GET", "/api/icons/manifest.json", nil), "manifest.json")
	if rec.Code != 200 {
		t.Fatalf("manifest status = %d", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
		t.Errorf("Content-Type = %q, want application/json", ct)
	}
	var wire map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &wire); err != nil {
		t.Fatalf("manifest body: %v", err)
	}
	for _, key := range []string{"extracted", "count", "icons"} {
		if _, ok := wire[key]; !ok {
			t.Errorf("served manifest missing %q: %s", key, rec.Body.String())
		}
	}
}
