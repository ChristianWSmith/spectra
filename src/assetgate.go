package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/ChristianWSmith/spectra/internal/data"
	"github.com/ChristianWSmith/spectra/internal/mappack"
)

// assetCompleteness is the one answer to "is every CS2-derived asset in the
// data dir complete?". It is computed by checkAssets, and every gate reads it:
// assetsReady (the import and CLI gate) and MapPackService.GetMapPackStatus
// (the frontend's launch prompt and Settings). Existence of a file is not
// enough: each family is checked against its full table.
type assetCompleteness struct {
	// Packs: every supported map has meta.json and radar.png.
	Packs bool
	// Shapes: every supported map has its render geometry (<map>.render).
	Shapes bool
	// Icons: the full icon table is on disk (mappack.MissingIcons).
	Icons bool
	// Sounds: the full sound table is on disk (mappack.MissingSounds).
	Sounds bool
	// Weapons: weapons.json is present and parses.
	Weapons bool
	// missing names what is incomplete, in the same wording assetsReady has
	// always reported.
	missing []string
}

// complete reports whether every family is complete.
func (c assetCompleteness) complete() bool { return len(c.missing) == 0 }

// checkAssets checks every CS2-derived family against its complete table. A
// family with any gap is incomplete as a whole; the gaps are listed in missing.
func checkAssets() assetCompleteness {
	c := assetCompleteness{Packs: true, Shapes: true, Icons: true, Sounds: true, Weapons: true}
	for _, m := range requiredMaps() {
		if !mapPackComplete(m) {
			c.Packs = false
			c.missing = append(c.missing, fmt.Sprintf("map data (%s)", m))
		}
		if _, err := os.Stat(filepath.Join(data.RenderGeometryDir(), m+".render")); err != nil {
			c.Shapes = false
			c.missing = append(c.missing, fmt.Sprintf("map shapes (%s)", m))
		}
	}
	if len(mappack.MissingIcons(data.IconsDir())) > 0 {
		c.Icons = false
		c.missing = append(c.missing, "icons")
	}
	if len(mappack.MissingSounds(data.SoundsDir())) > 0 {
		c.Sounds = false
		c.missing = append(c.missing, "sounds")
	}
	if !weaponDataReady() {
		c.Weapons = false
		c.missing = append(c.missing, "weapon data")
	}
	return c
}

// assetsReady reports whether every CS2-derived asset is complete (see
// checkAssets). missing lists what is incomplete. The import and CLI gates
// call it.
func assetsReady() (ok bool, missing []string) {
	c := checkAssets()
	return c.complete(), c.missing
}

// requiredMaps is the set the import gate requires: the built-in ten minus the
// maps the last extraction recorded as absent from the install (absent.txt in
// the maps directory). Pool-only and remembered maps are never required, so a
// map Valve adds does not block anyone; a map Valve removes stops being
// required once a run records it. With no record, every built-in map is
// required.
func requiredMaps() []string {
	absent := map[string]bool{}
	if raw, err := os.ReadFile(filepath.Join(data.MapsDir(), absentRecordName)); err == nil {
		for _, line := range strings.Split(string(raw), "\n") {
			absent[strings.TrimSpace(line)] = true
		}
	}
	var out []string
	for _, m := range mappack.BuiltinMaps() {
		if !absent[m] {
			out = append(out, m)
		}
	}
	return out
}

// mapPackComplete reports whether mapName's pack is fully on disk: its
// meta.json and radar.png (the two files extraction writes per map).
func mapPackComplete(mapName string) bool {
	dir := filepath.Join(data.MapsDir(), mapName)
	for _, f := range []string{"meta.json", "radar.png"} {
		if _, err := os.Stat(filepath.Join(dir, f)); err != nil {
			return false
		}
	}
	return true
}

// weaponDataReady reports whether weapons.json exists in the data dir and
// parses with the analytics' own loader. A truncated or corrupt file is not
// ready.
func weaponDataReady() bool {
	_, err := data.LoadWeaponData(data.WeaponDataPath())
	return err == nil
}
