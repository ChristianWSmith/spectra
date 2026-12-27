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

// mapDataExtracted reports whether one map's CS2 data is extracted: its pack
// row (map_packs), its radar image on disk, its render geometry and its radar
// tiles (mappack.TilesComplete). The same facts that make a map complete for
// the asset gate (assetgate.go completeMaps). A pack written by an older
// extractor still counts: staleness is not part of this gate.
func mapDataExtracted(st *store.Store, name string) bool {
	if st == nil {
		return false
	}
	if _, ok, err := st.MapPack(name); err != nil || !ok {
		return false
	}
	if _, err := os.Stat(filepath.Join(data.MapsDir(), name, "radar.png")); err != nil {
		return false
	}
	if _, err := os.Stat(filepath.Join(data.RenderGeometryDir(), name+".render")); err != nil {
		return false
	}
	p, ok, err := st.MapPack(name)
	if err != nil || !ok {
		return false
	}
	return mappack.TilesComplete(filepath.Join(data.MapsDir(), name), mappack.TileSections(p.Layers))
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
	if name == "" || mapDataExtracted(im.st, name) {
		return ""
	}
	return mapNotExtractedMessage(name)
}

// mapNotExtractedMessage is the job error for a demo on a map whose CS2 data
// has not been extracted. It is player language already (no stage frame).
func mapNotExtractedMessage(name string) string {
	return fmt.Sprintf("%s: its CS2 data hasn't been extracted. Read the CS2 data under Maps (Settings > Maps), then import again.", name)
}
