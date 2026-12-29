package mappack

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/ChristianWSmith/spectra/internal/atomicfile"
	"github.com/ChristianWSmith/spectra/internal/source2"
)

// World-collision extraction: read a map's physics triangle meshes (the
// world_physics model's PHYS block) out of the local install's maps/<map>.vpk
// and write them as <outDir>/<map>.worldcol in the SWC1 mesh cache format
// (source2.WriteMeshes, shared with the render geometry cache).

// worldcolStats is one map's extraction summary — what cs2find's `worldcol`
// command reports per map.
type worldcolStats struct {
	Meshes    int
	Vertices  int
	Triangles int
	Hulls     int
}

// DecodeWorldShapes decodes a map's world collision (physics meshes and
// convex hulls) from the CS2 install's maps/<map>.vpk. It is the decode half
// of ExtractWorldCollision, factored out so callers that need the shapes
// without writing a worldcol cache (the floor extraction) share one path.
func DecodeWorldShapes(cs2Dir, mapName string) ([]source2.Mesh, []source2.Hull, error) {
	kv, err := decodeWorldPHYS(cs2Dir, mapName)
	if err != nil {
		return nil, nil, err
	}
	meshes, err := source2.PhysicsMeshes(kv)
	if err != nil {
		return nil, nil, fmt.Errorf("worldcol: %w", err)
	}
	// The hulls are the convex pieces of the same rnShape (brush clip
	// geometry — both hulls and meshes block player space in the elevation
	// pipeline), written after the mesh section by WriteShapes. Their parse
	// walks the same m_meshes, so the mesh decode above is what gets written
	// for meshes — never this second pass's copy.
	hulls, _, err := source2.PhysicsShapes(kv)
	if err != nil {
		return nil, nil, fmt.Errorf("worldcol: hulls: %w", err)
	}

	return meshes, hulls, nil
}

// DecodeWorldCollision decodes a map's world collision with the attribute
// table and every triangle's shape and attribute (see source2.PhysicsCollision).
// It reads the same PHYS block as DecodeWorldShapes and writes nothing.
func DecodeWorldCollision(cs2Dir, mapName string) (*source2.Collision, error) {
	kv, err := decodeWorldPHYS(cs2Dir, mapName)
	if err != nil {
		return nil, err
	}
	col, err := source2.PhysicsCollision(kv)
	if err != nil {
		return nil, fmt.Errorf("worldcol: collision: %w", err)
	}
	return col, nil
}

// decodeWorldPHYS returns the decoded PHYS block of a map's world_physics model
// (found through the map's manifest, see DecodeWorldShapes).
func decodeWorldPHYS(cs2Dir, mapName string) (*source2.KV3, error) {
	if !MapAllowed(cs2Dir, mapName) {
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
	return kv, nil
}

// ExtractWorldCollision reads a map's world collision geometry (physics
// triangle meshes AND convex hulls) from the local CS2 install and writes it
// to outDir/<map>.worldcol (atomic write). cs2Dir
// is the folder holding pak01_dir.vpk (see FindCS2); the map VPK is
// <cs2Dir>/maps/<map>.vpk. The world model is found through the map's
// manifest (the RED2 block of maps/<map>.vmap_c), not a hard-coded name.
// Returns the output path and the per-map summary (mesh/vertex/triangle/
// hull counts) the dev tool's `worldcol` report prints.
func ExtractWorldCollision(cs2Dir, mapName, outDir string) (string, worldcolStats, error) {
	var zero worldcolStats
	meshes, hulls, err := DecodeWorldShapes(cs2Dir, mapName)
	if err != nil {
		return "", zero, err
	}

	stats := worldcolStats{Meshes: len(meshes), Hulls: len(hulls)}
	for i, m := range meshes {
		stats.Vertices += len(m.Vertices)
		stats.Triangles += len(m.Triangles)
		// Refuse output whose triangles point outside their mesh: that means a
		// decode error, not a map.
		if at := m.Validate(); at >= 0 {
			return "", zero, fmt.Errorf("worldcol: %s mesh %d triangle %d indexes outside its vertices", mapName, i, at)
		}
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return "", zero, err
	}
	out := filepath.Join(outDir, mapName+".worldcol")
	tmp, err := os.CreateTemp(outDir, mapName+".worldcol.*.tmp")
	if err != nil {
		return "", zero, err
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	if err := source2.WriteShapes(tmp, meshes, hulls); err != nil {
		_ = tmp.Close()
		return "", zero, err
	}
	if err := tmp.Close(); err != nil {
		return "", zero, err
	}
	if err := atomicfile.Rename(tmp.Name(), out); err != nil {
		return "", zero, err
	}
	return out, stats, nil
}

// fileExistsInVPK reports whether the VPK holds the named file (case-insensitive).
func fileExistsInVPK(v *vpk, name string) bool {
	_, ok := v.entries[strings.ToLower(name)]
	return ok
}
