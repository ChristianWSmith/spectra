package mappack

import (
	"bytes"
	"encoding/binary"
	"encoding/xml"
	"fmt"
	"hash/crc32"
	"image/png"
	"io"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// Icon extraction: the killfeed/HUD SVG silhouettes in
// panorama/images/icons/equipment/<name>.vsvg_c → plain <name>.svg files
// in the app data dir (data.IconsDir()). One icon per canonical
// equipment name, keyed the way the rest of spectra spells equipment:
// demoinfocs' common.EquipmentType.String() — the same strings the
// replay state stream's weapon/inventory fields and
// models.IsUtilityWeapon use. A SECOND family rides the same pipeline:
// the game's own death-notice glyphs under panorama/images/hud/deathnotice/
// (noticeIconTable), keyed the way renderer.js drawKillFeed asks for them
// ('blind_kill'/'headshot' plus the round-4 indicator keys 'noscope',
// 'throughsmoke', 'wallbang', 'airborne', 'suicide', 'explosion', plus
// the kill feed's 'disconnect' line glyph) — non-equipment keys, so they
// live in their own table and never join iconTable
// (TestIconTableCanonicalNames pins that one to the demoinfocs enum).
// The game's per-map square logos are NOT part of this pass: they are
// map content, extracted per selected map into that map's own pack
// (maplogo.go) — this pass walked the whole install and so wrote logos
// for maps Spectra does not support and the user never selected.
// Assets the UI needs but has no
// canonical name for (planted_c4, knife variants) are NOT extracted: the
// frontend tints/chooses per render site — that includes the radar
// elevation marks (T / ⊥), which renderer.js draws from canvas paths
// rather than shipping Valve's glyphs. Valve IP never ships —
// extraction runs locally on demand (frontend/public/maps/README.md
// acquisition posture). Format facts: CS2.md "Weapon/inventory icons in
// a CS2 install".

const (
	iconPrefix   = "panorama/images/icons/equipment/"
	noticePrefix = "panorama/images/hud/deathnotice/"
	// hudPrefix is the death-notice glyphs' PARENT dir — one glyph
	// (kill_pip_blast) lives there instead of inside deathnotice/; see
	// noticePrefixes.
	hudPrefix = "panorama/images/hud/"
	// teamcounterPrefix is the team-counter HUD's dir: the skull glyph
	// (teamcounter_skull) is a raster texture here, see noticePrefixes.
	teamcounterPrefix = "panorama/images/hud/teamcounter/"
	iconSuffix        = ".vsvg_c"
	iconExt           = ".svg"

	// The RASTER family's source and output: a .vtex_c texture (decoded by
	// decodeVTex, the path the map radars take) written as a native-size
	// .png. Only keys in rasterIconKeys use these; the SVG constants above
	// stay the default for every other key.
	iconRasterSuffix = ".vtex_c"
	iconRasterExt    = ".png"
)

// iconTable is the ONE canonical-name → VPK-basename table (keys are
// exact EquipmentType.String() outputs, values are the .vsvg_c basenames
// under iconPrefix). Pinned by TestIconTableCanonicalNames against the
// demoinfocs enum and TestExtractRealCS2Icons against a real install.
//
// Deliberately omitted: "UNKNOWN" and "World" (pseudo-items the UI never
// renders, no icon needed) and every equipment type whose String() is ""
// (Danger-Zone-only items: shield, tablet, fists, …). A canonical name
// whose VPK file vanished in a game update is skipped by extraction —
// the frontend falls back to a text label.
//
// SVG silhouettes rather than the rendered base_weapons PNGs
// (weapon_<name>_png.vtex_c): the SVG set is the only one covering every
// asset we need — armor, defuser and the bomb have no PNG — so one
// format covers the whole contract (CS2.md, verified 2026-11-05).
var iconTable = map[string]string{
	// Pistols
	"P2000":         "hkp2000",
	"Glock-18":      "glock",
	"P250":          "p250",
	"Desert Eagle":  "deagle",
	"Five-SeveN":    "fiveseven",
	"Dual Berettas": "elite",
	"Tec-9":         "tec9",
	"CZ75 Auto":     "cz75a",
	"USP-S":         "usp_silencer",
	"R8 Revolver":   "revolver",
	// SMGs
	"MP7":      "mp7",
	"MP9":      "mp9",
	"PP-Bizon": "bizon",
	"MAC-10":   "mac10",
	"UMP-45":   "ump45",
	"P90":      "p90",
	"MP5-SD":   "mp5sd",
	// Heavy
	"Sawed-Off": "sawedoff",
	"Nova":      "nova",
	"MAG-7":     "mag7",
	"XM1014":    "xm1014",
	"M249":      "m249",
	"Negev":     "negev",
	// Rifles
	"Galil AR": "galilar",
	"FAMAS":    "famas",
	"AK-47":    "ak47",
	"M4A4":     "m4a1", // entity weapon_m4a1 = M4A4; the suppressed variant is m4a1_silencer
	"M4A1":     "m4a1_silencer",
	"SSG 08":   "ssg08",
	"SG 553":   "sg556", // demoinfocs spells it "SG 553", the VPK keeps the sg556 basename
	"AUG":      "aug",
	"AWP":      "awp",
	"SCAR-20":  "scar20",
	"G3SG1":    "g3sg1",
	// Equipment
	"Zeus x27":        "taser",
	"Kevlar Vest":     "kevlar",       // item_kevlar (armor, no helmet)
	"Kevlar + Helmet": "armor_helmet", // the vest+helmet silhouette
	"C4":              "c4",           // dropped/planted bomb art — the renderer tints it (white/red)
	"Knife":           "knife",        // generic; per-model variants exist but demos name only "Knife"
	"Defuse Kit":      "defuser",
	// Grenades (thrown utility in the render area — lib/replay icons)
	"Decoy Grenade":      "decoy",
	"Molotov":            "molotov",
	"Incendiary Grenade": "incgrenade",
	"Flashbang":          "flashbang",
	"Smoke Grenade":      "smokegrenade",
	"HE Grenade":         "hegrenade",
}

// noticeIconTable is the SECOND extraction family: the game's own
// death-notice glyphs, keyed the way renderer.js drawKillFeed asks for
// them (iconFor('blind_kill') before the killer's name, iconFor('headshot')
// after the weapon — the other keys are the feed's round-4 indicators:
// 'noscope'/'throughsmoke'/'wallbang' after the weapon, 'airborne' after
// the killer, 'suicide' on the suicide row). 'explosion' (the hud blast
// pip) is still extracted but NO LONGER drawn: since 2026-11-12 the
// feed's C4 row shows the shared 'C4' weapon image beside the victim
// instead (see renderer.js's C4 branch). 'disconnect' is the kill feed's
// glyph for a player_disconnect row (renderer.js's disconnect branch —
// the glyph + leaver's name line): NOT a deathnotice-dir file — the game
// ships it in the EQUIPMENT dir (iconPrefix), where the feed's weapon
// glyphs live, because hud/deathnotice/ has no disconnect glyph at all
// (verified 2026-11-14, see noticePrefixes). The values are
// the .vsvg_c basenames — same container format as the equipment set,
// verified to decode with decodeVSVG on a real install (2026-11-07).
//
// These keys are NOT EquipmentType.String() outputs, so they must never
// join iconTable — that table is pinned to the demoinfocs enum by
// TestIconTableCanonicalNames; TestNoticeIconTable pins THIS one.
//
// Existing extracted installs gain the new glyphs only by re-extracting
// (Settings → "Extract all CS2 assets"): until then IconFiles omits them
// and the kill feed draws its rows without the indicators (the renderer
// skips a missing glyph without reserving any space).
var noticeIconTable = map[string]string{
	"headshot":     "icon_headshot",  // panorama/images/hud/deathnotice/icon_headshot.vsvg_c
	"blind_kill":   "blind_kill",     // panorama/images/hud/deathnotice/blind_kill.vsvg_c
	"noscope":      "noscope",        // panorama/images/hud/deathnotice/noscope.vsvg_c
	"throughsmoke": "smoke_kill",     // panorama/images/hud/deathnotice/smoke_kill.vsvg_c
	"wallbang":     "penetrate",      // panorama/images/hud/deathnotice/penetrate.vsvg_c
	"airborne":     "inairkill",      // panorama/images/hud/deathnotice/inairkill.vsvg_c
	"suicide":      "icon_suicide",   // panorama/images/hud/deathnotice/icon_suicide.vsvg_c
	"explosion":    "kill_pip_blast", // panorama/images/hud/kill_pip_blast.vsvg_c (see noticePrefixes)
	"disconnect":   "disconnect",     // panorama/images/icons/equipment/disconnect.vsvg_c (see noticePrefixes)
	// The team-counter skull: a RASTER .vtex_c (rasterIconKeys), so the
	// entry is the .vtex_c basename and the extracted file is
	// teamcounter_skull_png.png. Owner decision 2026-11-30: a permanent
	// part of "Extract all CS2 assets".
	"teamcounter_skull": "teamcounter_skull_png", // panorama/images/hud/teamcounter/teamcounter_skull_png.vtex_c
}

// rasterIconKeys marks the noticeIconTable/iconTable keys extracted as PNG
// from a raster .vtex_c instead of SVG from a .vsvg_c (see iconJob.raster).
var rasterIconKeys = map[string]bool{
	"teamcounter_skull": true,
}

// noticePrefixes overrides the VPK directory for noticeIconTable keys that
// do NOT live under noticePrefix. Two keys:
//   - 'explosion': the deathnotice dir has no explosion glyph
//     (huddeathnotice.vxml_c binds bomb deaths to Suicide + the weapon
//     slot — CS2.md "Kill-feed indicator glyphs"), so the hud
//     kill-context "blast" pip — panorama/images/hud/kill_pip_blast.vsvg_c
//     (decodes with decodeVSVG, verified 2026-11-07) — is what got extracted
//     here. It stays in the manifest even though the feed stopped drawing it
//     (2026-11-12: the C4 row shows the shared 'C4' weapon image instead).
//     Swap point: a true deathnotice explosion glyph would replace this entry
//     wholesale.
//   - 'disconnect': the feed's glyph+name line for a player_disconnect row
//     (renderer.js's disconnect branch). hud/deathnotice/ ships NO
//     disconnect glyph (find --prefix, 12 files, verified 2026-11-14); the
//     game's symbol lives in the EQUIPMENT dir beside the kill-feed weapon
//     glyphs — panorama/images/icons/equipment/disconnect.vsvg_c (one of
//     three disconnect assets in the install; CS2.md "Disconnect glyph
//     assets"). The two other candidates are the UI/top-level
//     panoramas/icons/{ui/,}disconnect.vsvg_c, likely a settings glyph —
//     deliberately NOT extracted (one glyph, one key).
var noticePrefixes = map[string]string{
	"explosion":         hudPrefix,
	"disconnect":        iconPrefix,
	"teamcounter_skull": teamcounterPrefix,
}

// extractTable is BOTH families merged — the one map ExtractIcons walks
// and the one reverse index builds from. The tables stay separate
// (canonical-name vocabulary vs. renderer glyph keys) but extract as one
// set so a single extraction pass and a single manifest serve both.
// TestNoticeIconTable proves the two never collide on key or basename.
var extractTable = func() map[string]string {
	m := make(map[string]string, len(iconTable)+len(noticeIconTable))
	for name, base := range iconTable {
		m[name] = base
	}
	for name, base := range noticeIconTable {
		m[name] = base
	}
	return m
}()

// extractTableNames is extractTable's keys in sorted order, so extraction
// (and the error lists it produces) is deterministic.
var extractTableNames = func() []string {
	keys := make([]string, 0, len(extractTable))
	for name := range extractTable {
		keys = append(keys, name)
	}
	sort.Strings(keys)
	return keys
}()

// iconSourceSuffix is the VPK suffix of a manifest key's source file.
func iconSourceSuffix(name string) string {
	if rasterIconKeys[name] {
		return iconRasterSuffix
	}
	return iconSuffix
}

// iconFileExt is the extension of a manifest key's extracted file.
func iconFileExt(name string) string {
	if rasterIconKeys[name] {
		return iconRasterExt
	}
	return iconExt
}

// iconFileToName is the reverse index for manifest building: extracted
// filename ("ak47.svg") → manifest key ("AK-47"; "blind_kill.svg" →
// "blind_kill"). Built once from extractTable so BOTH families resolve
// through IconFiles; the tables are 1:1 by TestIconTableCanonicalNames /
// TestNoticeIconTable.
var iconFileToName = func() map[string]string {
	m := make(map[string]string, len(extractTable))
	for name, base := range extractTable {
		m[base+iconFileExt(name)] = name
	}
	return m
}()

// iconVPKPath — the full VPK path of a manifest key: the FAMILY prefix
// (equipment silhouettes vs death-notice glyphs) + the table's basename.
// extractTable merges every table, so the prefix must follow the family
// the key belongs to instead of assuming iconPrefix.
func iconVPKPath(name string) string {
	if base, ok := noticeIconTable[name]; ok {
		dir := noticePrefix
		if d, ok := noticePrefixes[name]; ok {
			dir = d
		}
		return dir + base + iconSourceSuffix(name)
	}
	return iconPrefix + iconTable[name] + iconSourceSuffix(name)
}

// iconJob is ONE ExtractIcons attempt: the manifest key it writes under
// (a canonical equipment or death-notice name), the file it writes,
// and the VPK path it reads. The whole job list is built before the loop
// so the progress denominator counts exactly what this run attempts —
// the static table, sorted.
type iconJob struct {
	name    string // manifest key
	file    string // extracted file name (<base>.svg, or <base>.png for a raster key)
	vpkPath string // full VPK path to read
	raster  bool   // source is a .vtex_c texture decoded to PNG, not a .vsvg_c
}

// ExtractIcons extracts every icon the manifest serves — the static
// extractTable (equipment silhouettes + death-notice glyphs) — from the
// CS2 install at cs2Dir into outDir (created if needed) as
// <basename>.svg files. Map logos are NOT this pass's work: they are map
// content, extracted per selected map into that map's own pack
// (extractMapLogo). Idempotent — re-running after a game update refreshes
// the icons. A canonical name whose file is missing from the VPK lands in
// errs (the manifest simply omits it); only a failure to open the VPK
// itself is fatal. Returns the canonical names written, sorted for
// determinism. opts.Progress, when set, fires once per job attempted
// (ExtractOption), against the full job count known before the first
// one.
func ExtractIcons(cs2Dir, outDir string, opts ...ExtractOption) (names []string, errs []string, err error) {
	extractMu.Lock()
	defer extractMu.Unlock()
	var cfg extractConfig
	for _, opt := range opts {
		opt(&cfg)
	}
	// Announce the step before the work token is awaited and the VPK
	// opened: the job list is the static table, known upfront, so the
	// denominator is honest from the first call.
	if cfg.progress != nil {
		cfg.progress(0, len(extractTableNames))
	}
	release := cfg.acquireSharedToken("icons")
	defer release()
	pak := resolvePak(cs2Dir)
	if pak == "" {
		return nil, nil, fmt.Errorf("no pak01_dir.vpk under %s", cs2Dir)
	}
	v, err := openVPK(pak)
	if err != nil {
		return nil, nil, err
	}
	defer v.close()

	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return nil, nil, err
	}
	// The skull is written only when this run's suicide icon succeeds; drop
	// any copy from an earlier run so the manifest never lists a stale one.
	_ = os.Remove(filepath.Join(outDir, skullIconFile))

	jobs := make([]iconJob, 0, len(extractTableNames))
	for _, name := range extractTableNames {
		jobs = append(jobs, iconJob{
			name:    name,
			file:    extractTable[name] + iconFileExt(name),
			vpkPath: iconVPKPath(name),
			raster:  rasterIconKeys[name],
		})
	}
	for i, job := range jobs {
		if msg := extractIcon(v, outDir, job); msg != "" {
			errs = append(errs, msg)
		} else {
			names = append(names, job.name)
			if job.name == suicideIconKey {
				if msg := writeSkullIcon(outDir, job.file); msg != "" {
					errs = append(errs, msg)
				}
			}
		}
		if cfg.progress != nil {
			cfg.progress(i+1, len(jobs))
		}
	}
	sort.Strings(names)
	if len(names) == 0 && len(errs) > 0 {
		return nil, errs, fmt.Errorf("couldn't read the icons — your game files may have changed format (%d errors)", len(errs))
	}
	return names, errs, nil
}

// extractIcon does ONE job's read → decode → write — the body of the
// ExtractIcons loop, split out so the loop can report progress after
// EVERY item (the failure paths are returns here, not `continue`s,
// which would skip it). A raster job (job.raster) decodes its .vtex_c to
// PNG; every other job decodes its .vsvg_c to SVG. Returns the message to
// record in errs, or "" when the icon was written. A decode failure is a
// per-icon message like any other: the caller skips that icon and the run
// continues.
func extractIcon(v *vpk, outDir string, job iconJob) string {
	raw, found, rerr := v.read(job.vpkPath)
	if rerr != nil {
		return fmt.Sprintf("%s: %v", job.name, rerr)
	}
	if !found {
		return fmt.Sprintf("%s: %s not in VPK", job.name, filepath.Base(job.vpkPath))
	}
	var out []byte
	var derr error
	if job.raster {
		out, derr = encodeRasterPNG(raw)
	} else {
		out, derr = decodeVSVG(raw)
	}
	if derr != nil {
		return fmt.Sprintf("%s: %v", job.name, derr)
	}
	if werr := writeFileAtomic(filepath.Join(outDir, job.file), out); werr != nil {
		return fmt.Sprintf("%s: %v", job.name, werr)
	}
	return ""
}

// encodeRasterPNG decodes a raster .vtex_c icon with decodeVTex (the same
// texture path the map radars use) and re-encodes it as PNG at its native
// size. Unlike the radar pack it is NOT upscaled: the icon is drawn at its
// own size.
func encodeRasterPNG(data []byte) ([]byte, error) {
	img, err := decodeVTex(data)
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// IconFiles lists the extracted icons in dir: manifest key → filename
// ("ak47.svg", "blind_kill.svg" — both families resolve through the one
// reverse index), rebuilt from a fresh directory listing on every call so
// the served manifest never goes stale. Files that are not table-known
// (strays, older game versions, the retired elevation glyphs — and the
// map logos an older extractor left here; they are pack content now, see
// maplogo.go) are ignored.
func IconFiles(dir string) map[string]string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return map[string]string{}
	}
	out := map[string]string{}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		if name, ok := iconFileToName[e.Name()]; ok {
			out[name] = e.Name()
		}
	}
	// The skull-only icon is derived from icon_suicide, not a VPK table
	// entry, so it is listed by its file alone. ExtractIcons removes a stale
	// copy at the start of each run, so its presence means this run wrote it.
	if skullOnlyWritten(dir) {
		out[skullManifestKey] = skullIconFile
	}
	return out
}

// skullOnlyWritten reports whether dir holds the skull-only icon file.
func skullOnlyWritten(dir string) bool {
	info, err := os.Stat(filepath.Join(dir, skullIconFile))
	return err == nil && info.Mode().IsRegular()
}

// decodeVSVG extracts the raw SVG text from a .vsvg_c silhouette
// resource. The DATA block payload is a 6-byte prefix — u32 CRC32 of the
// raw SVG text + u16 0 (reads 0 in every CS2 file; reserved) — followed
// by the SVG itself, starting at "<?xml"/"<svg" through "</svg>", with no
// external references, so extraction is slice-and-verify-and-write
// (CS2.md: CRC matches on all 101 equipment files).
func decodeVSVG(data []byte) ([]byte, error) {
	off, size, err := resourceDataBlock(data, "vsvg")
	if err != nil {
		return nil, err
	}
	if size < 6 {
		return nil, fmt.Errorf("vsvg: DATA block %d bytes < 6", size)
	}
	body := data[off : off+size]
	want := binary.LittleEndian.Uint32(body[0:4])
	svg := body[6:] // CRC covers the raw payload after the 6-byte prefix
	if crc32.ChecksumIEEE(svg) != want {
		return nil, fmt.Errorf("vsvg: CRC mismatch (want %#08x)", want)
	}
	probe := bytes.TrimLeft(svg, "\xef\xbb\xbf \t\r\n")
	if !bytes.HasPrefix(probe, []byte("<?xml")) && !bytes.HasPrefix(probe, []byte("<svg")) {
		return nil, fmt.Errorf("vsvg: payload is not an SVG (head %.16q)", probe)
	}
	if !bytes.Contains(svg, []byte("</svg>")) {
		return nil, fmt.Errorf("vsvg: payload has no </svg> terminator")
	}
	return svg, nil
}

// suicideIconKey is the manifest key whose extracted SVG also gets a
// skull-only sibling. icon_suicide is a skull and crossbones; the PNG the
// teamcounter uses is only the skull, so the SVG counterpart is cut here.
const (
	suicideIconKey = "suicide"
	skullIconFile  = "icon_skull.svg"
	// skullManifestKey is the manifest key of the skull-only icon.
	skullManifestKey = "skull"
)

// skullDropAncestors are containers whose paths are never drawn on their
// own (a symbol is a reusable template; defs, clipPath, mask, pattern and
// marker hold geometry that is only referenced). A path inside one is not
// a skull candidate.
var skullDropAncestors = map[string]bool{
	"symbol": true, "defs": true, "clipPath": true,
	"mask": true, "pattern": true, "marker": true,
}

// skullOnlySVG returns a skull-only copy of a decoded icon SVG. The root
// <svg> start tag is kept byte-for-byte (width, height, viewBox, xmlns);
// the one filled path with the largest bounding box is kept with its
// attributes (fill-rule, clip-rule, fill, d). Everything else is dropped:
// stroke-only paths (fill="none", the grey seam) and the other filled
// paths (the crossbones). A path's fill is its own fill attribute, else
// the nearest ancestor's, else black (the SVG default), so a path counts
// as filled unless fill resolves to "none".
//
// It returns an error rather than guessing: a malformed document, a path
// command outside M L H V C S Q T Z, no filled path, or two filled paths
// with the same bounding-box area.
func skullOnlySVG(svg []byte) ([]byte, error) {
	type frame struct {
		fill    string // effective fill inherited from the element and its ancestors
		hasFill bool
		drop    bool // inside a skullDropAncestors container
	}
	dec := xml.NewDecoder(bytes.NewReader(svg))
	var stack []frame
	var root []byte
	var best []xml.Attr
	bestArea := -1.0
	tie := false
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("skull: parse svg: %w", err)
		}
		switch t := tok.(type) {
		case xml.StartElement:
			// InputOffset is the byte just past this start tag; the tag
			// begins at the last '<' before it (attribute values cannot
			// hold a raw '<').
			end := dec.InputOffset()
			if root == nil {
				root = svg[bytes.LastIndexByte(svg[:end], '<'):end]
			}
			var f frame
			if n := len(stack); n > 0 {
				f = stack[n-1]
			}
			f.drop = f.drop || skullDropAncestors[t.Name.Local]
			for _, a := range t.Attr {
				if a.Name.Space == "" && a.Name.Local == "fill" {
					f.fill, f.hasFill = a.Value, true
				}
			}
			if t.Name.Local == "path" && !f.drop && (!f.hasFill || f.fill != "none") {
				var d string
				for _, a := range t.Attr {
					if a.Name.Space == "" && a.Name.Local == "d" {
						d = a.Value
					}
				}
				box, err := pathBounds(d)
				if err != nil {
					return nil, fmt.Errorf("skull: filled path %d: %w", len(stack), err)
				}
				area := (box[2] - box[0]) * (box[3] - box[1])
				switch {
				case area > bestArea:
					best, bestArea, tie = t.Attr, area, false
				case area == bestArea:
					tie = true
				}
			}
			stack = append(stack, f)
		case xml.EndElement:
			stack = stack[:len(stack)-1]
		}
	}
	if best == nil {
		return nil, fmt.Errorf("skull: no filled path in the icon")
	}
	if tie {
		return nil, fmt.Errorf("skull: two filled paths share the largest area (%g), cannot pick the skull", bestArea)
	}

	var b bytes.Buffer
	b.WriteString(`<?xml version="1.0" encoding="utf-8"?>` + "\n")
	b.Write(root)
	b.WriteString("\n<path")
	for _, a := range best {
		b.WriteByte(' ')
		b.WriteString(a.Name.Local)
		b.WriteString(`="`)
		if err := xml.EscapeText(&b, []byte(a.Value)); err != nil {
			return nil, fmt.Errorf("skull: escape %s: %w", a.Name.Local, err)
		}
		b.WriteByte('"')
	}
	b.WriteString("/>\n</svg>\n")
	return b.Bytes(), nil
}

// pathArity is the argument count per path command (upper case). Z takes
// none; the implicit repeats of a command are handled by the caller.
var pathArity = map[byte]int{'M': 2, 'L': 2, 'T': 2, 'H': 1, 'V': 1, 'C': 6, 'S': 4, 'Q': 4, 'Z': 0}

// pathBounds returns the bounding box {minX, minY, maxX, maxY} of a path's
// d attribute. It takes in every point the path visits, including the
// control points of curves, so the box is conservative: it contains the
// drawn shape, which is enough to rank paths by size. Only the commands
// M L H V C S Q T Z (absolute and relative) are supported; an arc or any
// other command is an error.
func pathBounds(d string) ([4]float64, error) {
	var box [4]float64
	p := &pathScanner{s: d}
	var cmd byte
	var cx, cy, sx, sy float64 // current point and subpath start
	var kx, ky float64         // last control point, for S and T reflection
	var lastCmd byte
	seen, first := false, true
	extend := func(x, y float64) {
		if !seen {
			box = [4]float64{x, y, x, y}
			seen = true
			return
		}
		box[0], box[1] = math.Min(box[0], x), math.Min(box[1], y)
		box[2], box[3] = math.Max(box[2], x), math.Max(box[3], y)
	}
	for p.more() {
		if c := p.s[p.i]; isASCIILetter(c) {
			cmd = c
			p.i++
		} else if cmd == 0 || cmd == 'Z' || cmd == 'z' {
			return box, fmt.Errorf("path data at %d needs a command", p.i)
		}
		up, rel := cmd&^0x20, cmd >= 'a'
		if first && up != 'M' {
			return box, fmt.Errorf("path must start with a moveto")
		}
		first = false
		n, ok := pathArity[up]
		if !ok {
			return box, fmt.Errorf("unsupported path command %q", cmd)
		}
		if up == 'Z' {
			cx, cy, lastCmd = sx, sy, 'Z'
			continue
		}
		var a [6]float64
		for k := 0; k < n; k++ {
			v, err := p.number()
			if err != nil {
				return box, err
			}
			a[k] = v
		}
		// off is the offset applied to a relative command's coordinates.
		offX, offY := 0.0, 0.0
		if rel {
			offX, offY = cx, cy
		}
		reflectX, reflectY := cx, cy // S/T control point: mirror of the last one, if the last segment was curved
		switch {
		case up == 'S' && (lastCmd == 'C' || lastCmd == 'S'),
			up == 'T' && (lastCmd == 'Q' || lastCmd == 'T'):
			reflectX, reflectY = 2*cx-kx, 2*cy-ky
		}
		var endX, endY float64
		switch up {
		case 'M', 'L', 'T':
			endX, endY = a[0]+offX, a[1]+offY
			if up == 'T' {
				kx, ky = reflectX, reflectY
				extend(kx, ky)
			}
		case 'H':
			endX, endY = a[0]+offX, cy
		case 'V':
			endX, endY = cx, a[0]+offY
		case 'C':
			extend(a[0]+offX, a[1]+offY)
			kx, ky = a[2]+offX, a[3]+offY
			extend(kx, ky)
			endX, endY = a[4]+offX, a[5]+offY
		case 'S':
			extend(reflectX, reflectY)
			kx, ky = a[0]+offX, a[1]+offY
			extend(kx, ky)
			endX, endY = a[2]+offX, a[3]+offY
		case 'Q':
			kx, ky = a[0]+offX, a[1]+offY
			extend(kx, ky)
			endX, endY = a[2]+offX, a[3]+offY
		}
		extend(endX, endY)
		cx, cy, lastCmd = endX, endY, up
		if up == 'M' {
			sx, sy = endX, endY
			// Coordinates after a moveto are implicit linetos.
			if rel {
				cmd = 'l'
			} else {
				cmd = 'L'
			}
		}
	}
	if !seen {
		return box, fmt.Errorf("path has no coordinates")
	}
	return box, nil
}

// pathScanner reads the numbers and command letters of a path d attribute.
// Separators are whitespace and commas; a sign or a second '.' starts a new
// number ("0.5.5" is two numbers), as the SVG grammar allows.
type pathScanner struct {
	s string
	i int
}

func (p *pathScanner) skipSeparators() {
	for p.i < len(p.s) && strings.IndexByte(" \t\r\n,", p.s[p.i]) >= 0 {
		p.i++
	}
}

func (p *pathScanner) more() bool {
	p.skipSeparators()
	return p.i < len(p.s)
}

func (p *pathScanner) number() (float64, error) {
	p.skipSeparators()
	start := p.i
	if p.i < len(p.s) && (p.s[p.i] == '+' || p.s[p.i] == '-') {
		p.i++
	}
	digits := p.digits()
	if p.i < len(p.s) && p.s[p.i] == '.' {
		p.i++
		digits += p.digits()
	}
	if digits == 0 {
		return 0, fmt.Errorf("path data at %d: expected a number", start)
	}
	if p.i < len(p.s) && (p.s[p.i] == 'e' || p.s[p.i] == 'E') {
		j := p.i + 1
		if j < len(p.s) && (p.s[j] == '+' || p.s[j] == '-') {
			j++
		}
		if j < len(p.s) && p.s[j] >= '0' && p.s[j] <= '9' {
			p.i = j
			p.digits()
		}
	}
	return strconv.ParseFloat(p.s[start:p.i], 64)
}

func (p *pathScanner) digits() int {
	n := 0
	for p.i < len(p.s) && p.s[p.i] >= '0' && p.s[p.i] <= '9' {
		p.i++
		n++
	}
	return n
}

func isASCIILetter(c byte) bool {
	return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
}

// writeSkullIcon writes icon_skull.svg into outDir, built from the full
// SVG already written at outDir/file. A failure is returned as a message
// for errs and the full icon is left as it is. A stale skull file from an
// earlier run is removed, so a failed extraction never leaves an old skull
// behind. Returns "" on success.
func writeSkullIcon(outDir, file string) string {
	dst := filepath.Join(outDir, skullIconFile)
	full, err := os.ReadFile(filepath.Join(outDir, file))
	if err != nil {
		return fmt.Sprintf("%s: skull-only: %v", suicideIconKey, err)
	}
	skull, err := skullOnlySVG(full)
	if err == nil {
		err = writeFileAtomic(dst, skull)
	}
	if err != nil {
		_ = os.Remove(dst)
		return fmt.Sprintf("%s: skull-only: %v", suicideIconKey, err)
	}
	return ""
}

// MissingIcons returns the canonical names of the equipment and death-notice
// icon table (the names ExtractIcons writes) that have no extracted file in
// dir. An empty result means the icon table is complete. Map logos are pack
// content (maplogo.go), not table entries, and are not checked here.
func MissingIcons(dir string) []string {
	var missing []string
	for _, name := range extractTableNames {
		if _, err := os.Stat(filepath.Join(dir, extractTable[name]+iconFileExt(name))); err != nil {
			missing = append(missing, name)
		}
	}
	return missing
}

// writeFileAtomic writes data via a temp file + rename so a crash
// mid-write can't leave a truncated SVG for the frontend to render.
// (The image-flavoured twin is writePNGAtomic in extract.go — same
// rename discipline, different payload.)
func writeFileAtomic(path string, data []byte) error {
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

// IconContentType is the Content-Type the /api/icons route serves an
// extracted icon file with, chosen by extension: image/png for a raster
// icon, image/svg+xml for the silhouettes and glyphs. Call it only on a
// name ValidIconFileBase accepts.
func IconContentType(file string) string {
	if strings.HasSuffix(file, iconRasterExt) {
		return "image/png"
	}
	return "image/svg+xml"
}

// ValidIconFileBase reports whether base (a "<name>.svg" or "<name>.png"
// filename) is a safe icon filename: lowercase letters/digits/underscore
// plus a .svg or .png suffix, no path segments — the /api/icons route
// whitelist. Mirrors validPackName in main.go for the map-pack route.
func ValidIconFileBase(base string) bool {
	name, ok := strings.CutSuffix(base, iconExt)
	if !ok {
		name, ok = strings.CutSuffix(base, iconRasterExt)
	}
	if !ok || name == "" || len(base) > 64 {
		return false
	}
	for _, c := range name {
		if (c < 'a' || c > 'z') && (c < '0' || c > '9') && c != '_' {
			return false
		}
	}
	return true
}
