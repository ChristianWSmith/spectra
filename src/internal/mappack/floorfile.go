package mappack

import (
	"fmt"
	"path/filepath"

	"github.com/ChristianWSmith/spectra/internal/floors"
)

// writeFloorArtifact builds a map's floor map from its collision geometry and
// writes outDir/<map>.floors (beside .render and .doors). The decoded shapes
// are dropped as soon as the build returns, so the map job holds them for one
// build only.
func writeFloorArtifact(cs2Dir, mapName, outDir string) error {
	meshes, hulls, err := DecodeWorldShapes(cs2Dir, mapName)
	if err != nil {
		return fmt.Errorf("floors: %w", err)
	}
	f, _, err := floors.Build(floors.Input{Meshes: meshes, Hulls: hulls})
	if err != nil {
		return fmt.Errorf("floors: build: %w", err)
	}
	if err := floors.WriteFile(filepath.Join(outDir, mapName+".floors"), f); err != nil {
		return fmt.Errorf("floors: write: %w", err)
	}
	return nil
}
