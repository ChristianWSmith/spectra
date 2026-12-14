package mappack

import (
	"bytes"
	"encoding/json"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestExtractRealCS2Install runs the full extraction pipeline against a
// real local Counter-Strike 2 install (FindCS2 auto-detects). Skipped
// when CS2 isn't installed — CI never has it, so the synthetic fixtures
// above carry the portable coverage; this proves the shipped code
// against real VPK/vtex bytes (BGRA + DXT5 + LZ4 mips, all official
// maps). Output goes to a temp dir; nothing Valve-derived is kept.
func TestExtractRealCS2Install(t *testing.T) {
	cs2Dir := FindCS2("")
	if cs2Dir == "" {
		t.Skip("no local CS2 install found")
	}
	out := t.TempDir()

	offered := OfferedMapNames(cs2Dir)
	if len(offered) == 0 {
		t.Fatal("the install offers no maps")
	}
	maps, _, errs, err := ExtractMapPacksAndGeometry(cs2Dir, out, WithMapSet(offered))
	if err != nil {
		t.Fatalf("extract: %v", err)
	}
	// Every map the install offers must extract; a per-map error means the decoder
	// regressed on a real format variant.
	if len(errs) > 0 {
		t.Errorf("per-map errors: %v", errs)
	}
	if len(maps) != len(offered) {
		t.Errorf("%d maps extracted, want all %d the install offers", len(maps), len(offered))
	}

	// Spot-check one pack end-to-end: PNG decodes at the upscaled size,
	// meta.json still declares the LOGICAL 1024×1024 (world mapping) and
	// carries the transform.
	probe := filepath.Join(out, "de_mirage")
	metaRaw := manifestOf(t, maps, "de_mirage")
	var meta packMeta
	if err := json.Unmarshal(metaRaw, &meta); err != nil {
		t.Fatalf("de_mirage meta.json: %v", err)
	}
	if meta.Radar == nil || meta.Radar.Width != 1024 || meta.Radar.Height != 1024 {
		t.Errorf("meta.radar = %+v, want logical 1024×1024", meta.Radar)
	}
	f, err := os.Open(filepath.Join(probe, "radar.png"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	img, err := png.Decode(f)
	if err != nil {
		t.Fatalf("radar.png decode: %v", err)
	}
	// The radar file is upscaled by radarUpscale (2× → 2048 with the
	// default factor) while meta.radar stays at the logical 1024×1024 —
	// asserted above against meta.json.
	if img.Bounds().Dx() != 1024*radarUpscale || img.Bounds().Dy() != 1024*radarUpscale {
		t.Errorf("radar bounds = %v, want %d×%d (%d× the 1024 source)",
			img.Bounds(), 1024*radarUpscale, 1024*radarUpscale, radarUpscale)
	}

	// The map's square logo rides the pack: logo.svg beside radar.png
	// (maplogo.go) — present for every official map the install offers
	// (probe-verified entries, CS2.md "Map icon logos in a CS2 install").
	logo, err := os.ReadFile(filepath.Join(probe, packLogoSVG))
	if err != nil {
		t.Fatalf("map logo: %v", err)
	}
	body := strings.TrimSpace(string(logo))
	if !strings.HasPrefix(body, "<?xml") && !strings.HasPrefix(body, "<svg") {
		t.Errorf("%s: payload is not an SVG (head %.16q)", packLogoSVG, body)
	}
	if logos := MapLogos(out); logos["de_mirage"] != packLogoSVG {
		t.Errorf("MapLogos[de_mirage] = %q, want %q", logos["de_mirage"], packLogoSVG)
	}
	// A logo the install carries must never surface as a run note.
	for _, m := range maps {
		for _, n := range m.Notes {
			if strings.Contains(n, "map logo") {
				t.Errorf("%s: unexpected map-logo note %q", m.Map, n)
			}
		}
	}

	// No active-duty map uses the DXT5 radar format (every pool radar is
	// BGRA), so the block-compression path is covered by TestDecodeVTexDXT5,
	// not here.
}

// TestExtractRealCS2Icons extracts the icon set from a real local CS2
// install (FindCS2 auto-detects) into a temp dir and checks the
// contract the frontend keys on: the canonical names the replay stream
// emits are present, no map logo rides this pass (they belong to the
// pack — TestExtractRealCS2Install), and every written
// file is a CRC-verified, well-formed SVG. Skipped when CS2 isn't
// installed (CI never has it — the synthetic fixtures carry the portable
// coverage). Nothing Valve-derived is kept: output is a temp dir.
func TestExtractRealCS2Icons(t *testing.T) {
	cs2Dir := FindCS2("")
	if cs2Dir == "" {
		t.Skip("no local CS2 install found")
	}
	out := t.TempDir()

	names, errs, err := ExtractIcons(cs2Dir, out)
	if err != nil {
		t.Fatalf("extract: %v", err)
	}
	// A per-name error means the table points at a file the game update
	// moved/renamed (or the decoder regressed) — surface it.
	if len(errs) > 0 {
		t.Errorf("per-icon errors: %v", errs)
	}
	// Both static families extract (extractTable = the merged set
	// ExtractIcons walks). Map logos are not this pass's work — they ride
	// the pack (see TestExtractRealCS2Install) — so the run's names are
	// the table, a FLOOR only because a name can be missing.
	if len(names) < len(extractTable) {
		t.Errorf("extracted %d icons, want at least %d (the whole static table)", len(names), len(extractTable))
	}

	// Manifest keys other agents are coding against (incl. the renderer's
	// kill-feed indicators — every file verified present + decodable on a
	// real install 2026-11-07).
	files := IconFiles(out)
	for _, key := range []string{
		"AK-47", "Smoke Grenade", "C4", "Kevlar + Helmet",
		"headshot", "blind_kill", "noscope", "throughsmoke", "wallbang",
		"airborne", "suicide", "explosion", "disconnect",
	} {
		if files[key] == "" {
			t.Errorf("manifest key %q missing (have %d keys)", key, len(files))
		}
	}
	// No map ever keys this manifest: the `maps` half is built from the
	// packs (mappack.MapLogos), never from the icons dir.
	for name := range files {
		if strings.HasPrefix(name, "de_") || strings.HasPrefix(name, "cs_") {
			t.Errorf("map %q listed as an icon key — logos belong to the pack pass", name)
		}
	}
	// Every file: non-empty, re-verifiable through the decoder (CRC +
	// SVG shape), and named as the route's whitelist expects.
	for name, file := range files {
		raw, err := os.ReadFile(filepath.Join(out, file))
		if err != nil {
			t.Errorf("%s: %v", file, err)
			continue
		}
		if len(raw) == 0 {
			t.Errorf("%s: empty file", file)
			continue
		}
		if !ValidIconFileBase(file) {
			t.Errorf("%s: fails the route whitelist", file)
		}
		// Raster icons (rasterIconKeys, e.g. the teamcounter skull) are
		// decoded PNGs written straight to disk: check the PNG signature
		// and that the header decodes, not the SVG shape or the vsvg
		// container.
		if rasterIconKeys[name] {
			if !bytes.HasPrefix(raw, []byte("\x89PNG\r\n\x1a\n")) {
				t.Errorf("%s: missing PNG signature (%.8q)", file, raw)
			}
			if _, err := png.DecodeConfig(bytes.NewReader(raw)); err != nil {
				t.Errorf("%s: not a decodable PNG: %v", file, err)
			}
			continue
		}
		body := string(raw)
		if !strings.HasPrefix(body, "<?xml") && !strings.HasPrefix(body, "<svg") {
			t.Errorf("%s: does not start like an SVG (%.20q)", file, body)
		}
		if !strings.Contains(body, "</svg>") {
			t.Errorf("%s: no </svg> terminator", file)
		}
		// The extraction-time decode already verified each on-disk CRC
		// (errs==0 above); this round trip re-checks the SVG text itself
		// survives the container encode/decode.
		if _, err := decodeVSVG(buildVSVG(t, body)); err != nil {
			t.Errorf("%s: round trip: %v", name, err)
		}
	}
}

// TestExtractRealCS2Places extracts de_mirage from the local install and
// checks the zones written to meta.json: the 23 env_cs_place entities, each
// with a display label (the localised name, or the raw name as fallback),
// and the verified localisation for BombsiteA. Skipped without a CS2 install.
func TestExtractRealCS2Places(t *testing.T) {
	cs2Dir := FindCS2("")
	if cs2Dir == "" {
		t.Skip("no local CS2 install found")
	}
	out := t.TempDir()
	maps, _, _, err := ExtractMapPacksAndGeometry(cs2Dir, out)
	if err != nil {
		t.Fatalf("extract: %v", err)
	}
	raw := manifestOf(t, maps, "de_mirage")
	var meta packMeta
	if err := json.Unmarshal(raw, &meta); err != nil {
		t.Fatalf("de_mirage meta.json: %v", err)
	}
	if len(meta.Places) != 23 {
		t.Fatalf("de_mirage places = %d, want 23", len(meta.Places))
	}
	byName := map[string]packPlace{}
	for _, p := range meta.Places {
		if p.Name == "" || p.Label == "" {
			t.Fatalf("place with empty name or label: %+v", p)
		}
		byName[p.Name] = p
	}
	if got := byName["BombsiteA"].Label; got != "Bombsite A" {
		t.Errorf("BombsiteA label = %q, want %q", got, "Bombsite A")
	}
}

// TestExtractRealCS2PlacesOtherMaps runs one ExtractMapPacks over the local
// install and checks the zone counts and verified display labels of
// de_mirage, de_dust2 and de_inferno from their meta.json. Every zone in
// every checked map must carry a non-empty Name and Label. Skipped without
// a CS2 install.
func TestExtractRealCS2PlacesOtherMaps(t *testing.T) {
	cs2Dir := FindCS2("")
	if cs2Dir == "" {
		t.Skip("no local CS2 install found")
	}
	out := t.TempDir()
	maps, _, _, err := ExtractMapPacksAndGeometry(cs2Dir, out)
	if err != nil {
		t.Fatalf("extract: %v", err)
	}
	wantCount := map[string]int{"de_mirage": 23, "de_dust2": 43, "de_inferno": 46}
	wantLabel := map[string]map[string]string{
		"de_mirage":  {"TopofMid": "Top of Mid"},
		"de_dust2":   {"LongDoors": "Long Doors"},
		"de_inferno": {"BombsiteB": "Bombsite B"},
	}
	for _, mapName := range []string{"de_mirage", "de_dust2", "de_inferno"} {
		raw := manifestOf(t, maps, mapName)
		var meta packMeta
		if err := json.Unmarshal(raw, &meta); err != nil {
			t.Fatalf("%s meta.json: %v", mapName, err)
		}
		if len(meta.Places) != wantCount[mapName] {
			t.Errorf("%s places = %d, want %d", mapName, len(meta.Places), wantCount[mapName])
		}
		byName := map[string]packPlace{}
		for _, p := range meta.Places {
			if p.Name == "" || p.Label == "" {
				t.Errorf("%s: place with empty name or label: %+v", mapName, p)
				continue
			}
			byName[p.Name] = p
		}
		for name, want := range wantLabel[mapName] {
			if got := byName[name].Label; got != want {
				t.Errorf("%s %s label = %q, want %q", mapName, name, got, want)
			}
		}
	}
}

// TestExtractRealInfernoDuplicateNamesKeptDistinct pins the duplicate-name
// rule against real extraction: de_inferno ships two "Banana" places, and
// the extracted set must carry exactly one plain "Banana" (the member
// nearest the map center keeps the name) and one direction-prefixed
// "NE Banana" (the other, 56.9° bearing, level). Skipped without a CS2
// install; nothing Valve-derived is kept (temp dir only).
func TestExtractRealInfernoDuplicateNamesKeptDistinct(t *testing.T) {
	cs2Dir := FindCS2("")
	if cs2Dir == "" {
		t.Skip("no local CS2 install found")
	}
	out := t.TempDir()
	maps, _, _, err := ExtractMapPacksAndGeometry(cs2Dir, out)
	if err != nil {
		t.Fatalf("extract: %v", err)
	}
	raw := manifestOf(t, maps, "de_inferno")
	var meta packMeta
	if err := json.Unmarshal(raw, &meta); err != nil {
		t.Fatalf("de_inferno meta.json: %v", err)
	}
	plain, prefixed := 0, 0
	for _, p := range meta.Places {
		switch p.Name {
		case "Banana":
			plain++
			if p.Label != "Banana" {
				t.Errorf("central Banana label = %q, want Banana", p.Label)
			}
		case "NE Banana":
			prefixed++
			if p.Label != "NE Banana" {
				t.Errorf("NE Banana label = %q, want NE Banana", p.Label)
			}
		}
	}
	if plain != 1 || prefixed != 1 {
		t.Errorf("de_inferno Banana names: %d plain, %d NE — want exactly 1 and 1", plain, prefixed)
	}
}

// TestRealInstallWindowBarsCoverageLabel extracts de_dust2's render
// geometry from the local install, reads its material sidecar back through
// readMaterials, and pins the composed-coverage label of the window-bars
// material dust_window_bars_metal_01_alpha: the alpha-tested texture the
// whole composition rule exists for (a whole-texture measure would call it
// clear, since most of that texture no draw maps) must come out DECIDED
// against real bytes — never unknown — and it composes to solid at the
// 0.5 threshold (its mapped footprint is majority opaque). Skipped without
// a local CS2 install — CI never has one, so the synthetic fixtures carry
// the portable coverage; nothing Valve-derived is kept (temp dir only).
func TestRealInstallWindowBarsCoverageLabel(t *testing.T) {
	cs2Dir := FindCS2("")
	if cs2Dir == "" {
		t.Skip("no local CS2 install found")
	}
	out := t.TempDir()
	if _, _, err := ExtractRenderGeometry(cs2Dir, "de_dust2", out); err != nil {
		t.Fatalf("extract de_dust2 render geometry: %v", err)
	}
	table, _, labels, err := readMaterials(filepath.Join(out, "de_dust2.render.mats"))
	if err != nil {
		t.Fatalf("readMaterials: %v", err)
	}
	idx := -1
	for i, name := range table {
		if strings.Contains(name, "dust_window_bars_metal_01_alpha") {
			idx = i
			break
		}
	}
	if idx < 0 {
		t.Fatalf("dust_window_bars_metal_01_alpha not in the de_dust2 sidecar (%d materials)", len(table))
	}
	t.Logf("dust_window_bars_metal_01_alpha label = %s", labelNames[labels[idx]])
	if labels[idx] == labelUnknown {
		t.Errorf("window-bars label = unknown, want a decided label (composes to solid at 0.5)")
	}
}

// TestDecodeRealCS2LoadingScreen decodes one real 1080p loading-screen
// slide from the local install — the map tile's background source — and
// pins its dimensions: the slides are PNG_DXT5 (format 18) 1920×1080,
// the format this decoder used to refuse outright. Skipped when CS2
// isn't installed (CI never has it; the synthetic fixtures carry the
// portable coverage). The decode is in memory — nothing Valve-derived
// is kept.
func TestDecodeRealCS2LoadingScreen(t *testing.T) {
	cs2Dir := FindCS2("")
	if cs2Dir == "" {
		t.Skip("no local CS2 install found")
	}
	pak := resolvePak(cs2Dir)
	if pak == "" {
		t.Fatalf("no pak01_dir.vpk under %s", cs2Dir)
	}
	v, err := openVPK(pak)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer v.close()
	raw, found, err := v.read("panorama/images/map_icons/screenshots/1080p/de_dust2_png.vtex_c")
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if !found {
		t.Fatal("the 1080p de_dust2 loading-screen slide is not in the VPK")
	}
	img, err := decodeVTex(raw)
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	if b := img.Bounds(); b.Dx() != 1920 || b.Dy() != 1080 {
		t.Errorf("slide bounds = %v, want 1920×1080", b)
	}
}
