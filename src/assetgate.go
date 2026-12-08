package main

import (
	"os"
	"path/filepath"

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
// Map data is ready when at least one map is complete (its pack and its render
// geometry): the maps are chosen by the user (Settings > Maps), so no map is
// required. A match on a map without data gets a content notice instead.
func checkAssets() assetCompleteness {
	c := assetCompleteness{Packs: true, Shapes: true, Icons: true, Sounds: true, Weapons: true}
	if len(completeMaps()) == 0 {
		c.Packs = false
		c.Shapes = false
		c.missing = append(c.missing, "map data (no map is complete: turn a map on under Maps and read the CS2 data)")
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

// completeMaps lists the maps whose data is complete on disk (mapPackComplete
// and the render geometry), sorted.
func completeMaps() []string {
	entries, err := os.ReadDir(data.MapsDir())
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range entries {
		name := e.Name()
		if !e.IsDir() || !mappack.IsMapName(name) || !mapPackComplete(name) {
			continue
		}
		if _, err := os.Stat(filepath.Join(data.RenderGeometryDir(), name+".render")); err == nil {
			out = append(out, name)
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
