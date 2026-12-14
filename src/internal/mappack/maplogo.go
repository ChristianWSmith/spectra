package mappack

import (
	"fmt"
	"os"
	"path/filepath"
)

// The map's square logo is part of the map's OWN pack: extracted beside
// radar.png and loading.png, for exactly the selected/supported maps the
// pack pass extracts (CS2.md "Map icon logos in a CS2 install"). It used
// to ride the ICONS pass, which enumerated the whole VPK dir and so wrote
// logos for maps Spectra does not support and the user never selected —
// the pack pass is the per-map extractor, so the logo belongs to it.
//
// Source: panorama/images/map_icons/map_icon_<map>.vsvg_c — the same
// 6-byte CRC32 + SVG container as the equipment silhouettes, decoded by
// decodeVSVG with no new decoder. Output: <map pack dir>/logo.svg, served
// by the /api/mappack route (validPackFile in main.go) and listed for the
// frontend by MapLogos — the icon manifest's `maps` half is built from
// that listing (iconservice.go buildIconManifest), so every reader of a
// logo resolves it through the same manifest it always did.
const (
	// mapIconPrefix is the VPK dir the per-map logos live in (26 files
	// in the 2026-11-16 probe of pak01_dir.vpk, square 32×32 — CS2.md).
	mapIconPrefix = "panorama/images/map_icons/"
	// mapIconFilePrefix is the VPK basename's stem: map_icon_<map>.vsvg_c.
	mapIconFilePrefix = "map_icon_"
	// packLogoSVG is the logo's file name inside the map's pack dir — a
	// fixed name (the map is already the directory), the /api/mappack
	// whitelist in main.go serves it by.
	packLogoSVG = "logo.svg"
)

// extractMapLogo writes dir/logo.svg for one map from the install's
// per-map square logo. BEST-EFFORT, exactly like the tile background
// (extractLoadingScreen): a map the install carries no logo for (a
// community map, an icon-only gap in the install) is skipped silently —
// the frontend renders the bare map name — and only a failure on a logo
// the install DOES carry becomes a NOTE for the run, never an error: one
// decorative file must not fail the all-or-nothing pack pass.
func extractMapLogo(v *vpk, mapName, dir string) string {
	raw, found, err := v.read(mapIconPrefix + mapIconFilePrefix + mapName + iconSuffix)
	if err != nil {
		return fmt.Sprintf("%s: map logo not written (%v)", mapName, err)
	}
	if !found {
		return "" // no logo in the install — the map shows its bare name
	}
	svg, err := decodeVSVG(raw)
	if err != nil {
		return fmt.Sprintf("%s: map logo not written (%v)", mapName, err)
	}
	if err := writeFileAtomic(filepath.Join(dir, packLogoSVG), svg); err != nil {
		return fmt.Sprintf("%s: map logo not written (%v)", mapName, err)
	}
	return ""
}

// MapLogos lists the extracted map logos under a map-pack root (the data
// dir's maps/): map name → the pack file name (logo.svg). Only a
// directory that passes IsMapName AND actually carries the file lists,
// so a pack extracted by an older extractor (no logo yet) and a
// hand-dropped directory simply have no entry — the frontend then renders
// the bare map name (the fallback contract). Rebuilt from a fresh
// directory listing on every call, like IconFiles: the served manifest
// never goes stale.
func MapLogos(mapsDir string) map[string]string {
	entries, err := os.ReadDir(mapsDir)
	if err != nil {
		return map[string]string{}
	}
	out := map[string]string{}
	for _, e := range entries {
		if !e.IsDir() || !IsMapName(e.Name()) {
			continue
		}
		if fi, err := os.Stat(filepath.Join(mapsDir, e.Name(), packLogoSVG)); err == nil && !fi.IsDir() {
			out[e.Name()] = packLogoSVG
		}
	}
	return out
}
