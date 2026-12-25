package mappack

import (
	"bytes"
	"encoding/binary"
	"hash/crc32"
	"image/png"
	"os"
	"path/filepath"
	"slices"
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

// TestExtractIconsSkipsMapLogos pins the split: the map's square logo is
// MAP content (extracted per selected map into that map's own pack —
// extractMapLogo), so the icons pass neither reads it from the VPK nor
// writes it, never names it in the run's output, and never lists a
// leftover logo file an older extractor left in the icons dir. The
// equipment and death-notice families extract exactly as before.
func TestExtractIconsSkipsMapLogos(t *testing.T) {
	install := t.TempDir()
	csgo := filepath.Join(install, "game", "csgo")
	if err := os.MkdirAll(csgo, 0o755); err != nil {
		t.Fatal(err)
	}
	const akSVG = `<?xml version="1.0"?><svg xmlns="http://www.w3.org/2000/svg"><path d="M1 1"/></svg>` + "\n"
	const logoSVG = `<?xml version="1.0"?><svg xmlns="http://www.w3.org/2000/svg" width="32" height="32"><path d="M0 0h32v32H0z"/></svg>` + "\n"
	buildVPK(t, csgo, map[string][]byte{
		iconPrefix + "ak47" + iconSuffix: buildVSVG(t, akSVG),
		// The logo the icons pass must NOT pick up (maplogo.go owns it).
		mapIconPrefix + mapIconFilePrefix + "de_mirage" + iconSuffix: buildVSVG(t, logoSVG),
	})

	out := t.TempDir()
	// A leftover from an older extractor's run over the same dir.
	if err := os.WriteFile(filepath.Join(out, mapIconFilePrefix+"de_mirage.svg"), []byte(logoSVG), 0o644); err != nil {
		t.Fatal(err)
	}
	names, _, err := ExtractIcons(install, out)
	if err != nil {
		t.Fatalf("ExtractIcons: %v", err)
	}
	for _, n := range names {
		if n == "de_mirage" {
			t.Error("the icons pass extracted a map name — logos belong to the pack pass")
		}
	}
	if _, err := os.Stat(filepath.Join(out, "map_icon_de_mirage.svg")); err != nil {
		t.Errorf("the icons pass must not touch a leftover logo file: %v", err)
	}
	// …and the leftover is a STRAY: never a manifest key, so the `maps`
	// half comes from the packs (mappack.MapLogos) and the icons dir
	// carries no map entries at all.
	if files := IconFiles(out); files["de_mirage"] != "" {
		t.Errorf(`IconFiles["de_mirage"] = %q, want "" (map logos are not icon entries)`, files["de_mirage"])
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
// skull's PNG is image/png, the SVG silhouettes stay image/svg+xml (the
// extension decides, whatever name the whitelist accepted).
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
		// a namespaced stem stays legal (the retired map-logo spelling,
		// map_icon_ + map — the route whitelist is a name rule, not a
		// family list)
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

// skullFixture is shaped like the decoded icon_suicide.svg: a root with
// width/height/viewBox, a big filled skull (evenodd, with a hole), a
// stroke-only seam larger than the skull's bounds would suggest, and two
// small filled bones. The skull is the filled path with the largest box.
const skullFixture = `<?xml version="1.0" encoding="utf-8"?>` + "\n" +
	`<svg version="1.1" xmlns="http://www.w3.org/2000/svg" width="33.334px" height="32px" viewBox="0 0 33.334 32">` + "\n" +
	`<g id="Layer_1"><g>` +
	`<path fill-rule="evenodd" clip-rule="evenodd" fill="#FFFFFF" d="M30 1 l2 0 l0 2 z"/>` +
	`<path fill-rule="evenodd" clip-rule="evenodd" fill="#FFFFFF" d="M0 0 H20 V20 H0 Z M5 5 h5 v5 h-5 z"/>` +
	`<path fill-rule="evenodd" clip-rule="evenodd" fill="#FFFFFF" d="M1 30 l1 0 l0 1 z"/>` +
	`</g></g>` + "\n" +
	`<g><g><path fill="none" stroke="#58595B" stroke-width="0.5" d="M0 0 H100 V100 H0 Z"/></g></g>` + "\n" +
	`</svg>` + "\n"

func TestSkullOnlySVGKeepsOnlySkull(t *testing.T) {
	got, err := skullOnlySVG([]byte(skullFixture))
	if err != nil {
		t.Fatalf("skullOnlySVG: %v", err)
	}
	s := string(got)
	for _, want := range []string{
		`<svg version="1.1" xmlns="http://www.w3.org/2000/svg" width="33.334px" height="32px" viewBox="0 0 33.334 32">`,
		`fill-rule="evenodd"`, `clip-rule="evenodd"`, `fill="#FFFFFF"`,
		`d="M0 0 H20 V20 H0 Z M5 5 h5 v5 h-5 z"`,
	} {
		if !strings.Contains(s, want) {
			t.Errorf("skull-only output missing %q\n%s", want, s)
		}
	}
	if n := strings.Count(s, "<path"); n != 1 {
		t.Errorf("skull-only output has %d paths, want 1", n)
	}
	for _, dropped := range []string{"stroke", "M30 1", "M1 30", "<g", "M0 0 H100"} {
		if strings.Contains(s, dropped) {
			t.Errorf("skull-only output still contains %q", dropped)
		}
	}
}

func TestPathBounds(t *testing.T) {
	cases := []struct {
		d    string
		want [4]float64
	}{
		{"M0 0 L10 5 Z", [4]float64{0, 0, 10, 5}},
		{"M0 0 10 0 10 10", [4]float64{0, 0, 10, 10}},                       // implicit lineto after M
		{"M0 0 H5 V7", [4]float64{0, 0, 5, 7}},                              // absolute H/V
		{"M2 2 h3 v-1", [4]float64{2, 1, 5, 2}},                             // relative h/v
		{"m1 1 c0 0 4 -2 4 4", [4]float64{1, -1, 5, 5}},                     // relative cubic, control points count
		{"M0 0 C0 10 10 10 10 0 S 20 -10 20 0", [4]float64{0, -10, 20, 10}}, // S reflects the control point
		{"M0 0 Q5 5 10 0 T20 0", [4]float64{0, -5, 20, 5}},                  // T reflects the quadratic control
		{"M0.5.5-1-1", [4]float64{-1, -1, 0.5, 0.5}},                        // number lexing: "0.5.5" is two numbers
	}
	for _, c := range cases {
		got, err := pathBounds(c.d)
		if err != nil {
			t.Errorf("pathBounds(%q): %v", c.d, err)
			continue
		}
		if got != c.want {
			t.Errorf("pathBounds(%q) = %v, want %v", c.d, got, c.want)
		}
	}
}

func TestSkullOnlySVGErrors(t *testing.T) {
	cases := map[string]string{
		"malformed xml":       `<svg><path d="M0 0 L1 1"`,
		"no filled path":      `<svg viewBox="0 0 4 4"><path fill="none" stroke="#000" d="M0 0 L4 4"/></svg>`,
		"inherited none fill": `<svg viewBox="0 0 4 4"><g fill="none"><path d="M0 0 L4 4"/></g></svg>`,
		"arc command":         `<svg viewBox="0 0 4 4"><path d="M0 0 A2 2 0 0 1 4 4"/></svg>`,
		"empty path":          `<svg viewBox="0 0 4 4"><path d=""/></svg>`,
		"tie on area":         `<svg viewBox="0 0 4 4"><path d="M0 0 H2 V2 H0 Z"/><path d="M5 5 H7 V7 H5 Z"/></svg>`,
	}
	for name, svg := range cases {
		if got, err := skullOnlySVG([]byte(svg)); err == nil {
			t.Errorf("%s: want error, got %q", name, got)
		}
	}
}

// Symbols and defs hold reusable geometry, not the drawn skull, so a large
// path inside one must not win over the drawn one.
func TestSkullOnlySVGIgnoresSymbolGeometry(t *testing.T) {
	const svg = `<svg viewBox="0 0 4 4"><symbol id="s"><path d="M0 0 H100 V100 H0 Z"/></symbol>` +
		`<path d="M0 0 H2 V2 H0 Z"/></svg>`
	got, err := skullOnlySVG([]byte(svg))
	if err != nil {
		t.Fatalf("skullOnlySVG: %v", err)
	}
	if !strings.Contains(string(got), `d="M0 0 H2 V2 H0 Z"`) {
		t.Errorf("skull is not the drawn path:\n%s", got)
	}
}

func TestWriteSkullIcon(t *testing.T) {
	dir := t.TempDir()
	full := filepath.Join(dir, "icon_suicide.svg")
	if err := os.WriteFile(full, []byte(skullFixture), 0o644); err != nil {
		t.Fatal(err)
	}
	writeSkullIcon(dir, "icon_suicide.svg")
	if _, err := os.Stat(filepath.Join(dir, "icon_skull.svg")); err != nil {
		t.Fatalf("icon_skull.svg not written: %v", err)
	}

	// A failed skull is silent and must not leave a stale skull behind.
	if err := os.WriteFile(full, []byte(`<svg viewBox="0 0 4 4"><path fill="none" d="M0 0 L1 1"/></svg>`), 0o644); err != nil {
		t.Fatal(err)
	}
	writeSkullIcon(dir, "icon_suicide.svg")
	if _, err := os.Stat(filepath.Join(dir, "icon_skull.svg")); !os.IsNotExist(err) {
		t.Errorf("stale icon_skull.svg left behind after failure (stat err %v)", err)
	}
	if _, err := os.Stat(full); err != nil {
		t.Errorf("full icon_suicide.svg must be left as it is: %v", err)
	}
}

// A skull-generation failure adds no error to the run: the suicide icon is
// still written, the run succeeds, and no icon_skull.svg is listed.
func TestExtractIconsSkullFailureIsSilent(t *testing.T) {
	install := t.TempDir()
	csgo := filepath.Join(install, "game", "csgo")
	if err := os.MkdirAll(csgo, 0o755); err != nil {
		t.Fatal(err)
	}
	// A suicide icon with no filled path: the skull cannot be picked from it.
	const noSkullSVG = `<?xml version="1.0"?><svg xmlns="http://www.w3.org/2000/svg"><path fill="none" d="M1 1 L2 2"/></svg>` + "\n"
	buildVPK(t, csgo, map[string][]byte{
		iconVPKPath("suicide"): buildVSVG(t, noSkullSVG),
	})

	out := t.TempDir()
	names, errs, err := ExtractIcons(install, out)
	if err != nil {
		t.Fatalf("ExtractIcons: %v", err)
	}
	if !slices.Contains(names, "suicide") {
		t.Errorf("names = %v, want suicide written", names)
	}
	for _, e := range errs {
		if strings.HasPrefix(e, suicideIconKey) {
			t.Errorf("skull failure reported in errs: %q", e)
		}
	}
	if len(errs) != len(extractTable)-1 {
		t.Errorf("errs = %d entries, want %d (every icon but suicide missing from the VPK)", len(errs), len(extractTable)-1)
	}
	if _, err := os.Stat(filepath.Join(out, "icon_suicide.svg")); err != nil {
		t.Errorf("icon_suicide.svg not written: %v", err)
	}
	if _, err := os.Stat(filepath.Join(out, skullIconFile)); !os.IsNotExist(err) {
		t.Errorf("icon_skull.svg written despite the failure (stat err %v)", err)
	}
	if _, ok := IconFiles(out)[skullManifestKey]; ok {
		t.Errorf("manifest lists %q after a skull failure", skullManifestKey)
	}
}

// The manifest lists the skull-only icon under "skull" exactly when
// icon_skull.svg is on disk, and omits it otherwise.
func TestIconFilesSkullManifest(t *testing.T) {
	dir := t.TempDir()
	if files := IconFiles(dir); len(files) != 0 {
		t.Fatalf("empty dir: IconFiles = %v, want none", files)
	}
	if err := os.WriteFile(filepath.Join(dir, skullIconFile), []byte("<svg/>"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := IconFiles(dir)["skull"]; got != "icon_skull.svg" {
		t.Errorf(`with icon_skull.svg: IconFiles["skull"] = %q, want "icon_skull.svg"`, got)
	}
	if err := os.Remove(filepath.Join(dir, skullIconFile)); err != nil {
		t.Fatal(err)
	}
	if _, ok := IconFiles(dir)["skull"]; ok {
		t.Errorf(`without icon_skull.svg: IconFiles lists "skull"`)
	}
}
