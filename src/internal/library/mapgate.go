package library

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/ChristianWSmith/spectra/internal/data"
	"github.com/ChristianWSmith/spectra/internal/mappack"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// MapComplete is THE predicate "this map is complete" for the start-up gate
// (assetgate.go) and the import gate (mapgate.go earlyMapRefusal, library.go): the map is
// a supported name, its pack row (map_packs) is stored, its render geometry is
// on disk and its pack files are (MapFilesOnDisk). A pack written by an older
// extractor still counts: staleness is not part of this gate.
func MapComplete(st *store.Store, name string) bool {
	if st == nil || !mappack.IsMapName(name) {
		return false
	}
	p, ok, err := st.MapPack(name)
	if err != nil || !ok {
		return false
	}
	if _, err := os.Stat(filepath.Join(data.RenderGeometryDir(), name+".render")); err != nil {
		return false
	}
	return mapFilesOn(name, p.Layers)
}

// MapFilesOnDisk is the file part of MapComplete alone: the map's tiles are on
// disk for every section of its pack row (mappack.TilesComplete), or the map is
// marked as having none. A pack from an install before the tiles has no tile
// index and is not complete. A failed or missing row is not on disk.
func MapFilesOnDisk(st *store.Store, name string) bool {
	if st == nil || !mappack.IsMapName(name) {
		return false
	}
	p, ok, err := st.MapPack(name)
	if err != nil || !ok {
		return false
	}
	return mapFilesOn(name, p.Layers)
}

// mapFilesOn is the one check of a map's pack files (the tiles of the sections
// its layers name, or the marker) against the maps folder.
func mapFilesOn(name, layers string) bool {
	return mappack.TilesComplete(filepath.Join(data.MapsDir(), name), mappack.TileSections(layers))
}

// earlyMapRefusal is the admission-time map gate: the not-extracted job error
// when the demo's file header names a map whose data is not extracted, or ""
// (admit) otherwise. An unreadable header or an empty name yields "" so the
// late gate in process decides. Reads only the header (mapheader.go), never
// the whole file.
func (im *Importer) earlyMapRefusal(path string) string {
	name, err := readDemoMapName(path)
	if err != nil {
		return ""
	}
	// The same scrub the late gate applies (store.ExtractedMapName).
	name = strings.ReplaceAll(name, "\x00", "")
	if name == "" || MapComplete(im.st, name) {
		return ""
	}
	return mapNotExtractedMessage(name)
}

// mapNotExtractedMessage is the job error for a demo on a map whose CS2 data
// has not been extracted. It is player language already (no stage frame).
func mapNotExtractedMessage(name string) string {
	return fmt.Sprintf("%s: its CS2 data hasn't been extracted. Read the CS2 data under Maps (Settings > Maps), then import again.", name)
}
