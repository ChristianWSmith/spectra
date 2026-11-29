package main

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/ChristianWSmith/spectra/internal/data"
	"github.com/ChristianWSmith/spectra/internal/mappack"
)

// assetsReady reports whether the CS2-derived assets the app needs are in the
// data dir: map data (radar map packs), icons, sounds, the map shapes
// (sight-line geometry) for every supported map, and the weapon data
// (weapons.json). The app no longer runs without them, so import is refused
// until they exist. missing lists what is absent.
func assetsReady() (ok bool, missing []string) {
	for _, d := range []struct {
		name, dir string
	}{
		{"map data", data.MapsDir()},
		{"icons", data.IconsDir()},
		{"sounds", data.SoundsDir()},
	} {
		if !nonEmptyDir(d.dir) {
			missing = append(missing, d.name)
		}
	}
	for _, m := range mappack.SupportedRenderMaps() {
		p := filepath.Join(data.RenderGeometryDir(), m+".render")
		if _, err := os.Stat(p); err != nil {
			missing = append(missing, fmt.Sprintf("map shapes (%s)", m))
		}
	}
	if !weaponDataReady() {
		missing = append(missing, "weapon data")
	}
	return len(missing) == 0, missing
}

// weaponDataReady reports whether weapons.json exists in the data dir.
func weaponDataReady() bool {
	_, err := os.Stat(data.WeaponDataPath())
	return err == nil
}

// mapShapesReady reports whether the map shapes (the render geometry the
// sight-line checks read) are in the data dir for every supported map. The
// frontend's "Map data" check needs this on top of the map packs.
func mapShapesReady() bool {
	for _, m := range mappack.SupportedRenderMaps() {
		if _, err := os.Stat(filepath.Join(data.RenderGeometryDir(), m+".render")); err != nil {
			return false
		}
	}
	return true
}

func nonEmptyDir(dir string) bool {
	entries, err := os.ReadDir(dir)
	return err == nil && len(entries) > 0
}
