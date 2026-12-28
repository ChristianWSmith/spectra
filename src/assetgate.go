package main

import (
	"os"
	"path/filepath"

	"github.com/ChristianWSmith/spectra/internal/data"
	"github.com/ChristianWSmith/spectra/internal/mappack"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// assetCompleteness is the one answer to "is every CS2-derived asset in the
// data dir complete?". It is computed by checkAssets, and every gate reads it:
// assetsReady (the import and CLI gate) and MapPackService.GetMapPackStatus
// (the frontend's launch prompt and Settings). Existence of a file is not
// enough: each family is checked against its full table.
type assetCompleteness struct {
	// Packs: every supported map has its pack row (map_packs) and radar.png.
	Packs bool
	// Shapes: every supported map has its render geometry (<map>.render).
	Shapes bool
	// Icons: the full icon table is on disk (mappack.MissingIcons).
	Icons bool
	// Sounds: the full sound table is on disk (mappack.MissingSounds).
	Sounds bool
	// Weapons: the weapons table holds the CS2 weapon data.
	Weapons bool
	// Applied: the last promoted extraction run's database payload is in the store
	// (no pending run, see store.MarkExtractionPending). False means the files and the
	// database may disagree; the user re-runs the extraction.
	Applied bool
	// missing names what is incomplete, in the same wording assetsReady has
	// always reported.
	missing []string
}

// complete reports whether every family is complete.
func (c assetCompleteness) complete() bool { return len(c.missing) == 0 }

// checkAssets checks every CS2-derived family against its complete table. st is
// the store the pack rows and weapon data are read from (nil reads as nothing
// extracted). A
// family with any gap is incomplete as a whole; the gaps are listed in missing.
// Map data is ready when at least one map is complete (its pack and its render
// geometry), or when the last run was a valid zero-map run (see
// zeroMapRunApplied): the maps are chosen by the user (Settings > Maps), so no
// map is required. A match on a map without data gets a content notice instead.
func checkAssets(st *store.Store) assetCompleteness {
	repairTileSwaps(data.MapsDir(), data.RenderGeometryDir()) // a crashed swap is repaired before the maps are judged
	c := assetCompleteness{Packs: true, Shapes: true, Icons: true, Sounds: true, Weapons: true, Applied: true}
	if reason, pending, err := pendingExtraction(st); err != nil {
		c.Applied = false
		c.missing = append(c.missing, "extraction state (could not be read: "+err.Error()+")")
	} else if pending {
		c.Applied = false
		c.missing = append(c.missing, "extracted data (the last run's database update failed: read the CS2 data again"+detailSuffix(reason)+")")
	}
	if len(completeMaps(st)) == 0 && !zeroMapRunApplied(st) {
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
	if !weaponDataReady(st) {
		c.Weapons = false
		c.missing = append(c.missing, "weapon data")
	}
	return c
}

// pendingExtraction reports whether a promoted run's database payload was never applied (see
// store.MarkExtractionPending). A nil store has nothing pending.
func pendingExtraction(st *store.Store) (string, bool, error) {
	if st == nil {
		return "", false, nil
	}
	return st.ExtractionPending()
}

// detailSuffix is ": reason" for a non-empty reason, else "".
func detailSuffix(reason string) string {
	if reason == "" {
		return ""
	}
	return ": " + reason
}

// assetsReadyAtStart is assetsReady for the headless paths that run before the
// store is opened for the app: it opens the store for the one check.
func assetsReadyAtStart() (bool, []string) {
	st, err := store.Open(data.DBPath())
	if err != nil {
		return false, []string{err.Error()}
	}
	defer func() { _ = st.Close() }()
	return assetsReady(st)
}

// assetsReady reports whether every CS2-derived asset is complete (see
// checkAssets). missing lists what is incomplete. The import and CLI gates
// call it.
func assetsReady(st *store.Store) (ok bool, missing []string) {
	c := checkAssets(st)
	return c.complete(), c.missing
}

// completeMaps lists the maps whose data is complete: the map's pack row
// (map_packs), its radar image on disk, and its render geometry (<map>.render).
// Sorted by name.
func completeMaps(st *store.Store) []string {
	if st == nil {
		return nil
	}
	names, err := st.MapPackNames()
	if err != nil {
		return nil
	}
	var out []string
	for _, name := range names {
		if !mappack.IsMapName(name) || !mapPackComplete(name) {
			continue
		}
		if _, err := os.Stat(filepath.Join(data.RenderGeometryDir(), name+".render")); err == nil && mapTilesComplete(st, name) {
			out = append(out, name)
		}
	}
	return out
}

// zeroMapRunApplied reports whether the last extraction was a valid zero-map
// run: its database update applied (nothing pending), it left no map pack rows
// (an empty selection extracts no maps), and it wrote the weapon data every run
// writes. A failed run never applies, so a successful run with no packs can only
// be one that selected no maps.
func zeroMapRunApplied(st *store.Store) bool {
	if st == nil || !weaponDataReady(st) {
		return false
	}
	if _, pending, err := pendingExtraction(st); err != nil || pending {
		return false
	}
	names, err := st.MapPackNames()
	return err == nil && len(names) == 0
}

// mapPackComplete reports whether mapName's pack is usable on disk: its radar image
// (the pack row is checked by the caller). The radar image is the one file a pack
// keeps beside the database row.
func mapPackComplete(mapName string) bool {
	_, err := os.Stat(filepath.Join(data.MapsDir(), mapName, "radar.png"))
	return err == nil
}

// mapTilesComplete reports whether mapName's radar tiles are on disk for every section
// of its pack (mappack.TilesComplete), or the map is marked as having none. A pack
// without tiles, as every install from before the tiles, is incomplete.
func mapTilesComplete(st *store.Store, mapName string) bool {
	if st == nil {
		return false
	}
	p, ok, err := st.MapPack(mapName)
	if err != nil || !ok {
		return false
	}
	return mappack.TilesComplete(filepath.Join(data.MapsDir(), mapName), mappack.TileSections(p.Layers))
}

// weaponDataReady reports whether the weapons table holds the CS2 weapon data.
// An empty table (no extraction yet, or a failed read) is not ready.
func weaponDataReady(st *store.Store) bool {
	if st == nil {
		return false
	}
	facts, err := st.WeaponFacts()
	return err == nil && len(facts) > 0
}
