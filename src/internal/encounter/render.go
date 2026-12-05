package encounter

import (
	"fmt"
	"os"

	"github.com/ChristianWSmith/spectra/internal/source2"
)

// LoadRenderOccluder reads a map's render-geometry cache (written by the asset
// extraction, materials already filtered) and returns the segment-blocked query
// over it. Each mesh gets a bounding-volume hierarchy, so a ray visits only the
// boxes it crosses. The tick argument is ignored: the static world does not
// move (doors live in their own artifact — LoadDoorGeometry).
func LoadRenderOccluder(path string) (Occluder, error) {
	trees, err := loadMeshBVHs(path, "render geometry")
	if err != nil {
		return nil, err
	}
	return func(tick int, a, b [3]float64) bool {
		return anyBlocked(trees, a, b)
	}, nil
}

// WithDoors composes the static occluder with the door occluder (nil when the
// map has no door artifact): a segment is blocked when either blocks it.
func WithDoors(static, doors Occluder) Occluder {
	if doors == nil {
		return static
	}
	if static == nil {
		return doors
	}
	return func(tick int, a, b [3]float64) bool {
		return static(tick, a, b) || doors(tick, a, b)
	}
}

// loadMeshBVHs reads one mesh-cache file and builds a BVH per mesh.
func loadMeshBVHs(path, what string) ([]*source2.BVH, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("%s %s: %w (extract the CS2 assets)", what, path, err)
	}
	defer f.Close()
	meshes, err := source2.ReadMeshes(f)
	if err != nil {
		return nil, fmt.Errorf("%s %s: %w", what, path, err)
	}
	trees := make([]*source2.BVH, len(meshes))
	for i := range meshes {
		trees[i] = source2.BuildBVH(&meshes[i])
	}
	return trees, nil
}

// anyBlocked reports whether any of the trees' meshes is hit by the segment.
func anyBlocked(trees []*source2.BVH, a, b [3]float64) bool {
	seg := segmentBetween(a, b)
	for _, t := range trees {
		if t.Blocked(seg) {
			return true
		}
	}
	return false
}

// segmentBetween is the shared world-space segment of two points.
func segmentBetween(a, b [3]float64) source2.Segment {
	return source2.Segment{
		A: source2.Vec3{float32(a[0]), float32(a[1]), float32(a[2])},
		B: source2.Vec3{float32(b[0]), float32(b[1]), float32(b[2])},
	}
}
