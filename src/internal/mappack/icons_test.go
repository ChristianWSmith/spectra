package mappack

import (
	"bytes"
	"encoding/binary"
	"hash/crc32"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/common"
)

// --- fixtures -------------------------------------------------------------

// buildVSVG constructs a minimal .vsvg_c silhouette resource: 16-byte
// resource header, one DATA block whose payload is the 6-byte prefix
// (u32 CRC32 of the SVG text + u16 0) followed by the raw SVG — the
// layout CS2.md documents and real CS2 files use.
func buildVSVG(t *testing.T, svg string) []byte {
	t.Helper()
	payload := make([]byte, 6+len(svg))
	binary.LittleEndian.PutUint32(payload[0:4], crc32.ChecksumIEEE([]byte(svg)))
	copy(payload[6:], svg)

	buf := make([]byte, 0, 16+12+len(payload))
	hdr := make([]byte, 16)
	binary.LittleEndian.PutUint32(hdr[0:4], uint32(16+12+len(payload))) // fileSize
	binary.LittleEndian.PutUint16(hdr[4:6], 12)                         // header version
	binary.LittleEndian.PutUint16(hdr[6:8], 1)                          // resource version
	binary.LittleEndian.PutUint32(hdr[8:12], 8)                         // blockOffset (table at 8+8=16)
	binary.LittleEndian.PutUint32(hdr[12:16], 1)                        // blockCount
	buf = append(buf, hdr...)

	entry := make([]byte, 12) // DATA; offset is relative to the offset field (pos 20 → payload at 28: rel 8)
	copy(entry[0:4], "DATA")
	binary.LittleEndian.PutUint32(entry[4:8], 8)
	binary.LittleEndian.PutUint32(entry[8:12], uint32(len(payload)))
	buf = append(buf, entry...)
	return append(buf, payload...)
}

// --- tests ----------------------------------------------------------------

// TestIconTableCanonicalNames pins the ONE icon table: every key is
// exactly a string demoinfocs' EquipmentType.String() produces (the
// vocabulary the replay state stream and models.IsUtilityWeapon use),
// every basename is a safe lowercase file stem, and the table is 1:1 so
// the reverse manifest index can't collide.
func TestIconTableCanonicalNames(t *testing.T) {
	valid := map[string]bool{}
	for i := 0; i <= 600; i++ { // enum range: pistols..grenades (501-506)
		if s := common.EquipmentType(i).String(); s != "" {
			valid[s] = true
		}
	}
	seenBases := map[string]string{}
	for name, base := range iconTable {
		if !valid[name] {
			t.Errorf("iconTable key %q is not an EquipmentType.String() output", name)
		}
		if base == "" || !ValidIconFileBase(base+iconExt) {
			t.Errorf("iconTable[%q] = %q is not a safe file stem", name, base)
		}
		if prev, dup := seenBases[base]; dup {
			t.Errorf("iconTable basenames not 1:1: %q and %q share %q", prev, name, base)
		}
		seenBases[base] = name
	}

	// Spot pins: the names other layers key on, mapped to the VPK
	// basenames verified against a real install.
	want := map[string]string{
		"AK-47":              "ak47",
		"USP-S":              "usp_silencer",
		"M4A4":               "m4a1",
		"M4A1":               "m4a1_silencer",
		"Glock-18":           "glock",
		"SSG 08":             "ssg08",
		"SG 553":             "sg556",
		"HE Grenade":         "hegrenade",
		"Flashbang":          "flashbang",
		"Smoke Grenade":      "smokegrenade",
		"Molotov":            "molotov",
		"Incendiary Grenade": "incgrenade",
		"Decoy Grenade":      "decoy",
		"C4":                 "c4",
		"Zeus x27":           "taser",
		"Kevlar Vest":        "kevlar",
		"Kevlar + Helmet":    "armor_helmet",
		"Defuse Kit":         "defuser",
	}
	for name, base := range want {
		if got := iconTable[name]; got != base {
			t.Errorf("iconTable[%q] = %q, want %q", name, got, base)
		}
	}
	// The utility set is exactly what models.IsUtilityWeapon keys on —
	// thrown-utility animation in the render area depends on all six.
	for _, name := range []string{
		"HE Grenade", "Flashbang", "Smoke Grenade",
		"Molotov", "Incendiary Grenade", "Decoy Grenade",
	} {
		if _, ok := iconTable[name]; !ok {
			t.Errorf("utility name %q has no icon mapping", name)
		}
	}
	// Pseudo-items the UI never renders stay unmapped on purpose.
	for _, name := range []string{"UNKNOWN", "World"} {
		if _, ok := iconTable[name]; ok {
			t.Errorf("pseudo-item %q must not be in iconTable", name)
		}
	}
}

// TestNoticeIconTable pins the SECOND extraction family: the death-notice
// glyphs renderer.js drawKillFeed consumes (iconFor('blind_kill') before
// the killer's name, iconFor('headshot') after the weapon — plus the
// round-4 indicators 'noscope'/'throughsmoke'/'wallbang' after the
// weapon, 'airborne' after the killer, and the icon-only 'suicide' row
// — plus 'explosion', the hud blast pip the feed's C4 row stopped
// drawing on 2026-11-12 but which stays extracted, and 'disconnect', the
// equipment-dir glyph the feed's player_disconnect line draws beside the
// leaver's name). Every entry must
// decode-ready through the shared
// pipeline (its exact VPK path → <base>.svg written and re-manifested by
// TestExtractIconsSynthetic), keep safe file stems for the /api/icons
// whitelist, and never collide with the equipment table — iconFileToName
// is ONE map over both families, so a collision would silently drop a
// manifest key.
func TestNoticeIconTable(t *testing.T) {
	// Exact VPK paths (verified against a real install 2026-11-07: every
	// file decodes with decodeVSVG). 'explosion' is the one key outside
	// the deathnotice dir (hud kill-context blast pip — noticePrefixes);
	// 'disconnect' is the other (the equipment dir — the game ships no
	// deathnotice disconnect glyph, verified 2026-11-14).
	wantPaths := map[string]string{
		"headshot":     noticePrefix + "icon_headshot" + iconSuffix,
		"blind_kill":   noticePrefix + "blind_kill" + iconSuffix,
		"noscope":      noticePrefix + "noscope" + iconSuffix,
		"throughsmoke": noticePrefix + "smoke_kill" + iconSuffix,
		"wallbang":     noticePrefix + "penetrate" + iconSuffix,
		"airborne":     noticePrefix + "inairkill" + iconSuffix,
		"suicide":      noticePrefix + "icon_suicide" + iconSuffix,
		"explosion":    hudPrefix + "kill_pip_blast" + iconSuffix,
		"disconnect":   iconPrefix + "disconnect" + iconSuffix,
		// the raster skull: a .vtex_c under the teamcounter dir
		"teamcounter_skull": teamcounterPrefix + "teamcounter_skull_png" + iconRasterSuffix,
	}
	if len(noticeIconTable) != len(wantPaths) {
		t.Errorf("noticeIconTable has %d entries, want %d", len(noticeIconTable), len(wantPaths))
	}
	for key, path := range wantPaths {
		base, ok := noticeIconTable[key]
		if !ok {
			t.Errorf("noticeIconTable has no %q entry (the feed asks iconFor(%q))", key, key)
			continue
		}
		// iconVPKPath is the resolver extraction walks — pinning the FULL
		// path through it catches a wrong family prefix (the explosion
		// override) as well as a wrong basename.
		if got := iconVPKPath(key); got != path {
			t.Errorf("iconVPKPath(%q) = %q, want %q", key, got, path)
		}
		// Lowercase + underscore only — the same whitelist rule the
		// equipment stems pass (icon_headshot.svg, kill_pip_blast.svg).
		if !ValidIconFileBase(base + iconExt) {
			t.Errorf("noticeIconTable[%q] = %q is not a safe file stem", key, base)
		}
	}

	// One merged extraction set: no key or basename overlap with the
	// equipment table (a basename clash would overwrite a manifest entry).
	equipBases := map[string]string{}
	for n, b := range iconTable {
		equipBases[b] = n
	}
	for key, base := range noticeIconTable {
		if _, dup := iconTable[key]; dup {
			t.Errorf("key %q collides between the icon tables", key)
		}
		if prev, dup := equipBases[base]; dup {
			t.Errorf("basename %q shared by noticeIconTable[%q] and iconTable[%q]", base, key, prev)
		}
	}
	if got, want := len(iconFileToName), len(extractTable); got != want {
		t.Errorf("iconFileToName has %d entries, want %d (a collision dropped one)", got, want)
	}

	// The reverse index the manifest builds from must resolve both
	// families — this is the contract iconservice.buildIconManifest rides.
	if got := iconFileToName["icon_headshot.svg"]; got != "headshot" {
		t.Errorf(`iconFileToName["icon_headshot.svg"] = %q, want "headshot"`, got)
	}
	if got := iconFileToName["blind_kill.svg"]; got != "blind_kill" {
		t.Errorf(`iconFileToName["blind_kill.svg"] = %q, want "blind_kill"`, got)
	}
	// the glyphs OUTSIDE the deathnotice dir resolve through the same
	// single reverse map (noticePrefixes overrides): the hud blast pip…
	if got := iconFileToName["kill_pip_blast.svg"]; got != "explosion" {
		t.Errorf(`iconFileToName["kill_pip_blast.svg"] = %q, want "explosion"`, got)
	}
	// …and the equipment-dir disconnect symbol (the feed's glyph+name line).
	if got := iconFileToName["disconnect.svg"]; got != "disconnect" {
		t.Errorf(`iconFileToName["disconnect.svg"] = %q, want "disconnect"`, got)
	}
}

// TestRasterIconKey pins the teamcounter_skull raster key end to end at
// the resolver level: the exact VPK path is the .vtex_c under the
// teamcounter dir, the extracted file is the basename plus .png (the
// SVG convention with the raster extension), the reverse index resolves
// that file back to the key, and the key is marked raster. An SVG key
// keeps the .vsvg_c / .svg defaults.
func TestRasterIconKey(t *testing.T) {
	const key = "teamcounter_skull"
	const wantPath = "panorama/images/hud/teamcounter/teamcounter_skull_png.vtex_c"
	if got := iconVPKPath(key); got != wantPath {
		t.Errorf("iconVPKPath(%q) = %q, want %q", key, got, wantPath)
	}
	if !rasterIconKeys[key] {
		t.Errorf("rasterIconKeys[%q] = false, want true", key)
	}
	if got := iconSourceSuffix(key); got != ".vtex_c" {
		t.Errorf("iconSourceSuffix(%q) = %q, want .vtex_c", key, got)
	}
	if got := iconFileExt(key); got != ".png" {
		t.Errorf("iconFileExt(%q) = %q, want .png", key, got)
	}
	if got := extractTable[key] + iconFileExt(key); got != "teamcounter_skull_png.png" {
		t.Errorf("extracted file for %q = %q, want teamcounter_skull_png.png", key, got)
	}
	if got := iconFileToName["teamcounter_skull_png.png"]; got != key {
		t.Errorf(`iconFileToName["teamcounter_skull_png.png"] = %q, want %q`, got, key)
	}
	// The SVG keys are untouched by the raster branch.
	if got := iconSourceSuffix("AK-47"); got != ".vsvg_c" {
		t.Errorf(`iconSourceSuffix("AK-47") = %q, want .vsvg_c`, got)
	}
	if got := iconFileExt("AK-47"); got != ".svg" {
		t.Errorf(`iconFileExt("AK-47") = %q, want .svg`, got)
	}
}

// TestNoElevIconTable pins the DELIBERATE ABSENCE of a third icon
// family: the radar elevation marks (T / ⊥) are drawn from canvas paths
// in renderer.js (drawElevationIndicator), and the extracted Valve
// glyphs (map_bomb_above/below.vsvg_c) rendered poorly anyway — so the
// extractor must never ship them and iconVPKPath must not resolve them.
// Re-adding them is a regression, not a feature.
func TestNoElevIconTable(t *testing.T) {
	if _, ok := iconTable["elev_above"]; ok {
		t.Error(`iconTable grew "elev_above" — elevation marks are canvas-drawn, not extracted`)
	}
	if _, ok := noticeIconTable["elev_above"]; ok {
		t.Error(`noticeIconTable grew "elev_above" — elevation marks are canvas-drawn, not extracted`)
	}
	if _, ok := iconFileToName["map_bomb_above.svg"]; ok {
		t.Error(`iconFileToName resolves "map_bomb_above.svg" — stale extracted glyph in the manifest index`)
	}
	if _, ok := iconFileToName["map_bomb_below.svg"]; ok {
		t.Error(`iconFileToName resolves "map_bomb_below.svg" — stale extracted glyph in the manifest index`)
	}
	for k := range extractTable {
		if strings.HasPrefix(k, "elev_") {
			t.Errorf("extractTable grew %q — elevation marks are canvas-drawn, not extracted", k)
		}
	}
	if got, want := len(iconFileToName), len(extractTable); got != want {
		t.Errorf("iconFileToName has %d entries, want %d (a collision dropped one)", got, want)
	}
}

func TestDecodeVSVG(t *testing.T) {
	const svg = `<?xml version="1.0" encoding="utf-8"?>` + "\n" +
		`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 26 32"><path d="M0 0"/></svg>` + "\n"
	got, err := decodeVSVG(buildVSVG(t, svg))
	if err != nil {
		t.Fatalf("decodeVSVG: %v", err)
	}
	if string(got) != svg {
		t.Errorf("round trip = %q, want %q", got, svg)
	}

	// A minimal <svg>-headed payload (the second shape real files use).
	short := []byte(`<svg xmlns="http://www.w3.org/2000/svg"><path d="M0 0"/></svg>`)
	if _, err := decodeVSVG(buildVSVG(t, string(short))); err != nil {
		t.Errorf("short svg: %v", err)
	}

	// Corrupt CRC → rejected (never write a broken icon to disk).
	bad := buildVSVG(t, svg)
	bad[len(bad)-1] ^= 0xff
	if _, err := decodeVSVG(bad); err == nil {
		t.Error("corrupt payload: want CRC error")
	}

	// Truncated container → rejected.
	if _, err := decodeVSVG(buildVSVG(t, svg)[:20]); err == nil {
		t.Error("truncated: want error")
	}

	// Non-SVG payload with a valid CRC → rejected (CRC proves integrity,
	// the prefix/suffix checks prove it's actually renderable SVG).
	junk := []byte("not an svg at all")
	junkPayload := make([]byte, 6+len(junk))
	binary.LittleEndian.PutUint32(junkPayload[0:4], crc32.ChecksumIEEE(junk))
	copy(junkPayload[6:], junk)
	// Rebuild the container around the junk payload.
	hdr := buildVSVG(t, svg)[:28]
	binary.LittleEndian.PutUint32(hdr[0:4], uint32(16+12+len(junkPayload)))
	binary.LittleEndian.PutUint32(hdr[24:28], uint32(len(junkPayload)))
	if _, err := decodeVSVG(append(hdr, junkPayload...)); err == nil {
		t.Error("non-SVG payload: want error")
	}
}

// TestExtractIconsSynthetic runs the pipeline against a synthetic CS2
// install: two equipment + both death-notice icons present (extracted +
// manifested), the rest absent (reported in errs, omitted from the
// manifest — the frontend's text-label fallback path).
func TestExtractIconsSynthetic(t *testing.T) {
	install := t.TempDir()
	csgo := filepath.Join(install, "game", "csgo")
	if err := os.MkdirAll(csgo, 0o755); err != nil {
		t.Fatal(err)
	}
	const akSVG = `<?xml version="1.0"?><svg xmlns="http://www.w3.org/2000/svg"><path d="M1 1"/></svg>` + "\n"
	const hsSVG = `<?xml version="1.0"?><svg xmlns="http://www.w3.org/2000/svg"><path d="M2 2"/></svg>` + "\n"
	const blindSVG = `<?xml version="1.0"?><svg xmlns="http://www.w3.org/2000/svg"><path d="M3 3"/></svg>` + "\n"
	const blastSVG = `<?xml version="1.0"?><svg xmlns="http://www.w3.org/2000/svg"><path d="M4 4"/></svg>` + "\n"
	buildVPK(t, csgo, map[string][]byte{
		iconPrefix + "ak47" + iconSuffix: buildVSVG(t, akSVG),
		// the second family: the death-notice glyphs ride the same
		// extraction pass (noticePrefix), decode-ready through decodeVSVG
		noticePrefix + "icon_headshot" + iconSuffix: buildVSVG(t, hsSVG),
		noticePrefix + "blind_kill" + iconSuffix:    buildVSVG(t, blindSVG),
		// …and the ONE glyph outside it (noticePrefixes → hudPrefix):
		// the C4 row's explosion pip.
		hudPrefix + "kill_pip_blast" + iconSuffix: buildVSVG(t, blastSVG),
	})

	out := t.TempDir()
	names, errs, err := ExtractIcons(install, out)
	if err != nil {
		t.Fatalf("ExtractIcons: %v", err)
	}
	// Sorted: "AK-47" < "blind_kill" < "explosion" < "headshot" — both
	// families in ONE extraction pass.
	want := []string{"AK-47", "blind_kill", "explosion", "headshot"}
	if len(names) != len(want) {
		t.Fatalf("names = %v, want %v", names, want)
	}
	for i, n := range want {
		if names[i] != n {
			t.Errorf("names[%d] = %q, want %q", i, names[i], n)
		}
	}
	// Every other mapped icon is absent from this fixture VPK: each must
	// surface as a per-name error, not a fatal one.
	if len(errs) != len(extractTable)-len(want) {
		t.Errorf("errs = %d entries, want %d", len(errs), len(extractTable)-len(want))
	}
	if !strings.Contains(strings.Join(errs, "\n"), "Smoke Grenade") {
		t.Errorf("errs should name missing icons: %v", errs)
	}

	// The written files round-trip their exact payload.
	for file, wantSVG := range map[string]string{
		"ak47.svg":           akSVG,
		"icon_headshot.svg":  hsSVG,
		"blind_kill.svg":     blindSVG,
		"kill_pip_blast.svg": blastSVG,
	} {
		data, err := os.ReadFile(filepath.Join(out, file))
		if err != nil {
			t.Fatal(err)
		}
		if string(data) != wantSVG {
			t.Errorf("%s = %q, want %q", file, data, wantSVG)
		}
	}

	// Manifest from the dir listing: only extracted, table-known files —
	// BOTH families resolve to their manifest keys (iconFileToName).
	files := IconFiles(out)
	if len(files) != len(want) {
		t.Fatalf("IconFiles = %v", files)
	}
	if files["AK-47"] != "ak47.svg" {
		t.Errorf(`IconFiles["AK-47"] = %q, want "ak47.svg"`, files["AK-47"])
	}
	if files["headshot"] != "icon_headshot.svg" {
		t.Errorf(`IconFiles["headshot"] = %q, want "icon_headshot.svg"`, files["headshot"])
	}
	if files["blind_kill"] != "blind_kill.svg" {
		t.Errorf(`IconFiles["blind_kill"] = %q, want "blind_kill.svg"`, files["blind_kill"])
	}
	if files["explosion"] != "kill_pip_blast.svg" {
		t.Errorf(`IconFiles["explosion"] = %q, want "kill_pip_blast.svg"`, files["explosion"])
	}
	// Strays (older game versions, hand-dropped files) are never listed.
	if err := os.WriteFile(filepath.Join(out, "flair0.svg"), []byte("<svg/>"), 0o644); err != nil {
		t.Fatal(err)
	}
	if files := IconFiles(out); len(files) != len(want) {
		t.Errorf("IconFiles with stray = %v", files)
	}
	// A missing dir reads as an empty manifest, not an error.
	if files := IconFiles(filepath.Join(out, "nope")); len(files) != 0 {
		t.Errorf("IconFiles(missing dir) = %v", files)
	}
}

func TestExtractIconsNoInstall(t *testing.T) {
	_, _, err := ExtractIcons(filepath.Join(t.TempDir(), "no-cs2"), t.TempDir())
	if err == nil {
		t.Fatal("want error for an install without pak01_dir.vpk")
	}
}

// TestExtractMapIconsSynthetic runs the THIRD family's half of the
// pipeline against a synthetic install whose VPK carries one map icon:
// the map name becomes a manifest key, the file keeps the VPK basename
// (map_icon_<map>.svg, byte-identical payload), IconFiles lists it — and
// it adds NO error (errs stays the static table's missing-file count, so
// a map icon can never make a run look broken).
func TestExtractMapIconsSynthetic(t *testing.T) {
	install := t.TempDir()
	csgo := filepath.Join(install, "game", "csgo")
	if err := os.MkdirAll(csgo, 0o755); err != nil {
		t.Fatal(err)
	}
	const akSVG = `<?xml version="1.0"?><svg xmlns="http://www.w3.org/2000/svg"><path d="M1 1"/></svg>` + "\n"
	const mapSVG = `<?xml version="1.0"?><svg xmlns="http://www.w3.org/2000/svg" width="32" height="32" viewBox="0 0 32 32"><path d="M0 0h32v32H0z"/></svg>` + "\n"
	buildVPK(t, csgo, map[string][]byte{
		iconPrefix + "ak47" + iconSuffix: buildVSVG(t, akSVG),
		// The map-icon family: enumerated from the VPK under
		// mapIconPrefix, keyed by map name.
		mapIconPrefix + mapIconFilePrefix + "de_mirage" + iconSuffix: buildVSVG(t, mapSVG),
	})

	out := t.TempDir()
	names, errs, err := ExtractIcons(install, out)
	if err != nil {
		t.Fatalf("ExtractIcons: %v", err)
	}
	// Sorted: "AK-47" < "de_mirage" — the map key rides the same pass.
	want := []string{"AK-47", "de_mirage"}
	if len(names) != len(want) {
		t.Fatalf("names = %v, want %v", names, want)
	}
	for i, n := range want {
		if names[i] != n {
			t.Errorf("names[%d] = %q, want %q", i, names[i], n)
		}
	}
	// The map icon is NOT an error and does not inflate the static
	// missing-file count: exactly the table's absent entries report.
	if len(errs) != len(extractTable)-1 {
		t.Errorf("errs = %d entries, want %d (the absent static icons only)", len(errs), len(extractTable)-1)
	}

	// The written file keeps its exact payload under the VPK basename.
	data, err := os.ReadFile(filepath.Join(out, "map_icon_de_mirage.svg"))
	if err != nil {
		t.Fatalf("map icon not written: %v", err)
	}
	if string(data) != mapSVG {
		t.Errorf("map_icon_de_mirage.svg = %q, want %q", data, mapSVG)
	}
	// …and the manifest routes it by MAP NAME through the pattern branch
	// (the static reverse index has no entry for it).
	files := IconFiles(out)
	if files["de_mirage"] != "map_icon_de_mirage.svg" {
		t.Errorf(`IconFiles["de_mirage"] = %q, want "map_icon_de_mirage.svg"`, files["de_mirage"])
	}
	if files["AK-47"] != "ak47.svg" {
		t.Errorf(`IconFiles["AK-47"] = %q, want "ak47.svg"`, files["AK-47"])
	}
	if !IsMapIconFile("map_icon_de_mirage.svg") {
		t.Error("IsMapIconFile(map_icon_de_mirage.svg) = false, want true")
	}
	if IsMapIconFile("ak47.svg") || IsMapIconFile("map_icon_.svg") || IsMapIconFile("flair0.svg") {
		t.Error("IsMapIconFile must only claim servable map_icon_*.svg names")
	}
}

// TestExtractMapIconGuards pins the "never write an unservable file"
// rule (mapIconKeyProblem — THE shared guard): a subdirectory entry, an
// over-long stem and a key the static extractTable already owns are all
// reported in errs and skipped, while a well-formed sibling still
// extracts. The listing side rejects the same collision, so a hand-
// dropped colliding file can never shadow a canonical manifest key.
func TestExtractMapIconGuards(t *testing.T) {
	install := t.TempDir()
	csgo := filepath.Join(install, "game", "csgo")
	if err := os.MkdirAll(csgo, 0o755); err != nil {
		t.Fatal(err)
	}
	const okSVG = `<?xml version="1.0"?><svg xmlns="http://www.w3.org/2000/svg"><path d="M1 1"/></svg>` + "\n"
	longKey := strings.Repeat("x", 60) // map_icon_ + 60 + .svg > the 64-byte cap
	buildVPK(t, csgo, map[string][]byte{
		mapIconPrefix + mapIconFilePrefix + "de_mirage" + iconSuffix: buildVSVG(t, okSVG),
		// A nested entry under the same dir (defensive — like radarBase).
		mapIconPrefix + "sub/" + mapIconFilePrefix + "de_sub" + iconSuffix: buildVSVG(t, okSVG),
		// Over-long stem: ValidIconFileBase rejects the file it names.
		mapIconPrefix + mapIconFilePrefix + longKey + iconSuffix: buildVSVG(t, okSVG),
		// Key collision with the static table ('headshot' is a notice
		// glyph's manifest key — one flat manifest, no shadowing).
		mapIconPrefix + mapIconFilePrefix + "headshot" + iconSuffix: buildVSVG(t, okSVG),
	})

	out := t.TempDir()
	names, errs, err := ExtractIcons(install, out)
	if err != nil {
		t.Fatalf("ExtractIcons: %v", err)
	}
	// The well-formed sibling still extracts; the three bad entries do
	// not become names.
	if len(names) != 1 || names[0] != "de_mirage" {
		t.Errorf("names = %v, want [de_mirage] (guards skip, never fail the run)", names)
	}
	// Each guard problem is REPORTED (they reach the manifest note) with
	// its entry named.
	joined := strings.Join(errs, "\n")
	for _, want := range []string{
		"sub/" + mapIconFilePrefix + "de_sub" + iconSuffix + ":",
		mapIconFilePrefix + longKey + iconSuffix + ":",
		mapIconFilePrefix + "headshot" + iconSuffix + ":",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("errs should report %q:\n%s", want, joined)
		}
	}
	// …and none of the three is ever written (no unservable file).
	for _, file := range []string{
		mapIconFilePrefix + longKey + ".svg",
		mapIconFilePrefix + "headshot.svg",
	} {
		if _, err := os.Stat(filepath.Join(out, file)); err == nil {
			t.Errorf("%s must never be written", file)
		} else if !os.IsNotExist(err) {
			t.Errorf("stat %s: %v", file, err)
		}
	}
	// The listing side applies the SAME collision guard: a hand-dropped
	// colliding file is a stray, never a manifest key.
	if err := os.WriteFile(filepath.Join(out, mapIconFilePrefix+"headshot.svg"), []byte(okSVG), 0o644); err != nil {
		t.Fatal(err)
	}
	files := IconFiles(out)
	if files["headshot"] != "" {
		t.Errorf(`IconFiles["headshot"] = %q — a colliding map icon must not shadow a canonical key`, files["headshot"])
	}
	if files["de_mirage"] != mapIconFilePrefix+"de_mirage.svg" {
		t.Errorf(`IconFiles["de_mirage"] = %q, want the well-formed map icon`, files["de_mirage"])
	}
}

// TestExtractRasterIconPNG drives the RASTER job path of extractIcon on a
// synthetic .vtex_c: the texture decodes through decodeVTex and lands as a
// PNG at native size whose pixels equal the decoded texture. A corrupt
// texture and a missing one are reported (never written), so the caller
// skips that icon without failing the run.
func TestExtractRasterIconPNG(t *testing.T) {
	const w, h = 4, 3
	good := buildVTex(t, w, h, vtexFormatBGRA8888, bgraPix(w, h), false)
	want, err := decodeVTex(good)
	if err != nil {
		t.Fatalf("decodeVTex fixture: %v", err)
	}
	const goodPath = "panorama/images/hud/teamcounter/synthetic_png.vtex_c"
	const badPath = "panorama/images/hud/teamcounter/broken_png.vtex_c"
	pak := buildVPK(t, t.TempDir(), map[string][]byte{
		goodPath: good,
		badPath:  []byte("not a texture"),
	})
	v, err := openVPK(pak)
	if err != nil {
		t.Fatal(err)
	}
	defer v.close()

	out := t.TempDir()
	ok := iconJob{name: "synthetic", file: "synthetic_png.png", vpkPath: goodPath, raster: true}
	if msg := extractIcon(v, out, ok); msg != "" {
		t.Fatalf("extractIcon(raster) = %q, want success", msg)
	}
	data, err := os.ReadFile(filepath.Join(out, "synthetic_png.png"))
	if err != nil {
		t.Fatal(err)
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("written file is not a PNG: %v", err)
	}
	if img.Bounds() != want.Bounds() {
		t.Fatalf("bounds = %v, want %v (native size, no upscale)", img.Bounds(), want.Bounds())
	}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			r1, g1, b1, a1 := img.At(x, y).RGBA()
			r2, g2, b2, a2 := want.At(x, y).RGBA()
			if r1 != r2 || g1 != g2 || b1 != b2 || a1 != a2 {
				t.Fatalf("pixel (%d,%d) = %v, want %v", x, y, img.At(x, y), want.At(x, y))
			}
		}
	}

	bad := iconJob{name: "broken", file: "broken_png.png", vpkPath: badPath, raster: true}
	if msg := extractIcon(v, out, bad); msg == "" {
		t.Error("corrupt raster: extractIcon succeeded, want a reported error")
	}
	if _, err := os.Stat(filepath.Join(out, "broken_png.png")); err == nil {
		t.Error("corrupt raster was written to disk")
	}

	missing := iconJob{name: "absent", file: "absent_png.png", vpkPath: "panorama/images/hud/nope.vtex_c", raster: true}
	if msg := extractIcon(v, out, missing); !strings.Contains(msg, "not in VPK") {
		t.Errorf("missing raster: msg = %q, want a not-in-VPK report", msg)
	}
}

// TestIconContentType pins the route's Content-Type by extension: the raster
// skull's PNG is image/png, the silhouettes and map logos stay image/svg+xml.
func TestIconContentType(t *testing.T) {
	for file, want := range map[string]string{
		"teamcounter_skull_png.png": "image/png",
		"ak47.svg":                  "image/svg+xml",
		"map_icon_de_mirage.svg":    "image/svg+xml",
	} {
		if got := IconContentType(file); got != want {
			t.Errorf("IconContentType(%q) = %q, want %q", file, got, want)
		}
	}
	if !ValidIconFileBase("teamcounter_skull_png.png") {
		t.Error(`ValidIconFileBase("teamcounter_skull_png.png") = false, want true`)
	}
}

func TestValidIconFileBase(t *testing.T) {
	good := []string{
		"ak47.svg", "armor_helmet.svg", "c4.svg", "usp_silencer.svg", "a.svg",
		// the death-notice glyphs: lowercase + underscore only
		"icon_headshot.svg", "blind_kill.svg",
		// the map logos keep the VPK basename verbatim (map_icon_ + map)
		"map_icon_de_mirage.svg", "map_icon_lobby_mapveto.svg", "map_icon_rush_001.svg",
	}
	for _, s := range good {
		if !ValidIconFileBase(s) {
			t.Errorf("ValidIconFileBase(%q) = false, want true", s)
		}
	}
	bad := []string{
		"", ".svg", ".png", "AK47.svg", "ak-47.svg", "AK47.png", "ak47.PNG",
		"ak47.pngx", "ak47.png.svg", "ak47.svg.tmp", "ak47.png.tmp",
		"../ak47.svg", "sub/ak47.svg", "/etc/passwd", "ak47", "..",
		strings.Repeat("a", 61) + ".svg", // over the 64-byte cap with suffix
	}
	for _, s := range bad {
		if ValidIconFileBase(s) {
			t.Errorf("ValidIconFileBase(%q) = true, want false", s)
		}
	}
}
