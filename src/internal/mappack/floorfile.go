package mappack

import (
	"fmt"
	"path/filepath"

	"github.com/ChristianWSmith/spectra/internal/floors"
)

// buildFloorMap decodes a map's collision geometry from its install and builds
// its floor map, bounded to the overview square (loadFloorBound). Every floor
// map is built through here, so the extraction and cs2find floors agree.
func buildFloorMap(cs2Dir, mapName string) (*floors.File, floors.Stats, error) {
	meshes, hulls, err := DecodeWorldShapes(cs2Dir, mapName)
	if err != nil {
		return nil, floors.Stats{}, err
	}
	return floors.Build(floors.Input{Meshes: meshes, Hulls: hulls, Keep: loadFloorBound(cs2Dir, mapName)})
}

// writeFloorArtifact builds a map's floor map from its collision geometry and
// writes outDir/<map>.floors (beside .render and .doors). The decoded shapes
// are dropped as soon as the build returns, so the map job holds them for one
// build only. It returns a note for the run when the build dropped a
// walkable face it could not rasterize (floors.Stats.Skipped — the map's
// floor map is still written, and the finding is reported, never silent).
func writeFloorArtifact(cs2Dir, mapName, outDir string) (string, error) {
	f, st, err := buildFloorMap(cs2Dir, mapName)
	if err != nil {
		return "", fmt.Errorf("floors: %w", err)
	}
	if err := floors.WriteFile(filepath.Join(outDir, mapName+".floors"), f); err != nil {
		return "", fmt.Errorf("floors: write: %w", err)
	}
	if st.Skipped > 0 {
		return fmt.Sprintf("%s: %d walkable face(s) skipped while building the floor map", mapName, st.Skipped), nil
	}
	return "", nil
}
