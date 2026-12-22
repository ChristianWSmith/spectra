package library

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/ChristianWSmith/spectra/internal/data"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// mapDataExtracted reports whether one map's CS2 data is extracted: its pack
// row (map_packs), its radar image on disk and its render geometry. The same
// three facts that make a map complete for the asset gate (assetgate.go
// completeMaps). A pack written by an older extractor still counts: staleness
// is not part of this gate.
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
	_, err := os.Stat(filepath.Join(data.RenderGeometryDir(), name+".render"))
	return err == nil
}

// mapNotExtractedMessage is the job error for a demo on a map whose CS2 data
// has not been extracted. It is player language already (no stage frame).
func mapNotExtractedMessage(name string) string {
	return fmt.Sprintf("%s: its CS2 data hasn't been extracted. Read the CS2 data under Maps (Settings > Maps), then import again.", name)
}
