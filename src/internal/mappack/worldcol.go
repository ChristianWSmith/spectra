package mappack

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/ChristianWSmith/spectra/internal/source2"
)

// WorldColExt is the per-map collision cache's extension — the file
// beside <map>.render that the asset gate counts as part of the shapes
// family and that the elevation derivation reads (exported for the gate;
// the derivation is in-package).
const WorldColExt = ".worldcol"

// ExtractWorldCollision reads a map's world collision meshes from the local
// CS2 install and writes them to outDir/<map>.worldcol (atomic write). cs2Dir
// is the folder holding pak01_dir.vpk (see FindCS2); the map VPK is
// <cs2Dir>/maps/<map>.vpk. The world model is found through the map's
// manifest (the RED2 block of maps/<map>.vmap_c), not a hard-coded name.
// Returns the output path and the number of meshes written.
//
// Nothing in the product's extract path calls this: render geometry
// superseded collision for sightlines (render_policy.go). It is the
// geometry source behind the read-only `cs2find phys` probe, which is the
// only caller that writes a cache file (into its own tmp dir); the
// elevation derivation reads the meshes in memory through
// loadWorldCollision.
func ExtractWorldCollision(cs2Dir, mapName, outDir string) (string, int, error) {
	meshes, err := loadWorldCollision(cs2Dir, mapName)
	if err != nil {
		return "", 0, err
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return "", 0, err
	}
	out := filepath.Join(outDir, mapName+WorldColExt)
	tmp, err := os.CreateTemp(outDir, mapName+".worldcol.*.tmp")
	if err != nil {
		return "", 0, err
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	if err := source2.WriteMeshes(tmp, meshes); err != nil {
		_ = tmp.Close()
		return "", 0, err
	}
	if err := tmp.Close(); err != nil {
		return "", 0, err
	}
	if err := os.Rename(tmp.Name(), out); err != nil {
		return "", 0, err
	}
	return out, len(meshes), nil
}

// loadWorldCollision decodes the map's world collision meshes from the
// install, in memory (no file is written). See ExtractWorldCollision for
// the source layout.
func loadWorldCollision(cs2Dir, mapName string) ([]source2.Mesh, error) {
	if !supportedMaps[mapName] {
		return nil, fmt.Errorf("worldcol: %s is not a supported map", mapName)
	}
	vpkPath := filepath.Join(cs2Dir, "maps", mapName+".vpk")
	v, err := openVPK(vpkPath)
	if err != nil {
		return nil, fmt.Errorf("worldcol: %w", err)
	}
	defer v.close()

	mapData, found, err := v.read("maps/" + mapName + ".vmap_c")
	if err != nil || !found {
		return nil, fmt.Errorf("worldcol: map resource maps/%s.vmap_c: found=%v err=%v", mapName, found, err)
	}
	blocks, err := source2.ParseResource(mapData)
	if err != nil {
		return nil, fmt.Errorf("worldcol: %w", err)
	}
	red2, ok := source2.FindBlock(blocks, "RED2")
	if !ok {
		return nil, fmt.Errorf("worldcol: %s has no manifest block", mapName)
	}
	manifest, err := source2.Decode(red2)
	if err != nil {
		return nil, fmt.Errorf("worldcol: manifest: %w", err)
	}
	root, _ := manifest.Root.(map[string]any)
	children, _ := root["m_ChildResourceList"].([]any)
	worldModel := ""
	for _, c := range children {
		name, _ := c.(string)
		if strings.HasSuffix(name, "/world_physics.vmdl") {
			worldModel = name
			break
		}
	}
	if worldModel == "" {
		// Some maps (de_anubis, de_inferno, de_vertigo) ship the model in the
		// VPK but do not list it in the top manifest. The conventional path
		// is then the only source.
		if fileExistsInVPK(v, "maps/"+mapName+"/world_physics.vmdl_c") {
			worldModel = "maps/" + mapName + "/world_physics.vmdl"
		} else {
			return nil, fmt.Errorf("worldcol: %s has no world_physics.vmdl", mapName)
		}
	}

	modelData, found, err := v.read(worldModel + "_c")
	if err != nil || !found {
		return nil, fmt.Errorf("worldcol: %s_c: found=%v err=%v", worldModel, found, err)
	}
	modelBlocks, err := source2.ParseResource(modelData)
	if err != nil {
		return nil, fmt.Errorf("worldcol: %w", err)
	}
	phys, ok := source2.FindBlock(modelBlocks, "PHYS")
	if !ok {
		return nil, fmt.Errorf("worldcol: %s has no PHYS block", worldModel)
	}
	kv, err := source2.Decode(phys)
	if err != nil {
		return nil, fmt.Errorf("worldcol: PHYS: %w", err)
	}
	meshes, err := source2.PhysicsMeshes(kv)
	if err != nil {
		return nil, fmt.Errorf("worldcol: %w", err)
	}

	// Refuse output whose triangles point outside their mesh: that means a
	// decode error, not a map.
	for i, m := range meshes {
		if at := m.Validate(); at >= 0 {
			return nil, fmt.Errorf("worldcol: %s mesh %d triangle %d indexes outside its vertices", mapName, i, at)
		}
	}
	return meshes, nil
}

// fileExistsInVPK reports whether the VPK holds the named file (case-insensitive).
func fileExistsInVPK(v *vpk, name string) bool {
	_, ok := v.entries[strings.ToLower(name)]
	return ok
}
