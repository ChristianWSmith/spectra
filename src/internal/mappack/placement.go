package mappack

import (
	"fmt"
	"math"
	"strings"

	"github.com/ChristianWSmith/spectra/internal/source2"
)

// placedMeshes returns the render meshes of the entities that place a model
// (brush entities and props under maps/<map>/entities), each instance moved to
// map space by its origin, angles and scales. Entity models are local to their
// entity, so each instance is transformed, not shared. Door entities are NOT
// here: they route to the door artifact (doorMeshes) because their leaf moves.
func placedMeshes(v resourceReader, mapName string, manifestChildren []any, rm *renderMaterials) ([]source2.Mesh, [][]uint16, int, error) {
	var out []source2.Mesh
	var outMats [][]uint16
	cache := map[string][]source2.Mesh{}
	cacheMats := map[string][][]uint16{}
	instances := 0
	err := eachPlacedEntity(v, manifestChildren, func(vals map[string]any) error {
		if excluded(fmt.Sprint(vals["classname"])) {
			return nil
		}
		model := strings.TrimSuffix(vals["model"].(string), "_c")
		if !strings.HasSuffix(model, ".vmdl") {
			return nil
		}
		ms, mt := modelAt(v, model, cache, cacheMats, rm)
		tf := placement(vals)
		instances++
		for i := range ms {
			out = append(out, transformMesh(ms[i], tf))
			outMats = append(outMats, mt[i])
		}
		return nil
	})
	if err != nil {
		return nil, nil, 0, err
	}
	return out, outMats, instances, nil
}

// doorInstance is one door entity's geometry at its lump (closed) pose: the
// metadata the artifact stores, plus the meshes with their material ids (the
// ids the material policy needs while it drops see-through triangles).
type doorInstance struct {
	class, model   string
	origin, angles [3]float64
	meshes         []source2.Mesh
	mats           [][]uint16
}

// doorMeshes reads the map's door entities (renderDoorClasses): the SAME
// manifest walk placedMeshes does, filtered to doors instead of excluding
// them. Geometry is placed at the entity's lump pose, which IS the closed
// pose — every shipped door spawns closed (spawnpos=0,
// TestDoorEntitiesSpawnClosedWithModelKeys; CS2.md). None of it reaches the
// static .render: the leaf moves, so it lives in the door artifact and the
// occluder places it per tick.
func doorMeshes(v resourceReader, manifestChildren []any) ([]doorInstance, *renderMaterials, error) {
	drm := &renderMaterials{index: map[string]uint16{}}
	cache := map[string][]source2.Mesh{}
	cacheMats := map[string][][]uint16{}
	var out []doorInstance
	err := eachPlacedEntity(v, manifestChildren, func(vals map[string]any) error {
		class := fmt.Sprint(vals["classname"])
		if !doorClass(class) {
			return nil
		}
		model := strings.TrimSuffix(vals["model"].(string), "_c")
		if !strings.HasSuffix(model, ".vmdl") {
			return nil
		}
		ms, mt := modelAt(v, model, cache, cacheMats, drm)
		tf := placement(vals)
		d := doorInstance{
			class:  class,
			model:  model,
			origin: vec3Of(vals["origin"], [3]float64{}),
			angles: vec3Of(vals["angles"], [3]float64{}),
		}
		for i := range ms {
			d.meshes = append(d.meshes, transformMesh(ms[i], tf))
			d.mats = append(d.mats, mt[i])
		}
		out = append(out, d)
		return nil
	})
	if err != nil {
		return nil, nil, err
	}
	return out, drm, nil
}

// eachPlacedEntity walks the entity lumps a map's manifest names (the .vents
// files under maps/<map>/entities/), calling fn once per entity that carries
// a non-empty model key, with that entity's key values. A lump that cannot be
// read is an error. The walk order — manifest children, then entities within
// a lump — is stable, so callers see a deterministic stream.
func eachPlacedEntity(v resourceReader, manifestChildren []any, fn func(vals map[string]any) error) error {
	for _, c := range manifestChildren {
		vents, _ := c.(string)
		if !strings.HasSuffix(vents, ".vents") || !strings.Contains(vents, "/entities/") {
			continue
		}
		data, found, err := v.read(vents + "_c")
		if err != nil || !found {
			return fmt.Errorf("entities %s: found=%v err=%v", vents, found, err)
		}
		blocks, err := source2.ParseResource(data)
		if err != nil {
			return err
		}
		d, ok := source2.FindBlock(blocks, "DATA")
		if !ok {
			return fmt.Errorf("entities %s: no DATA", vents)
		}
		kv, err := source2.Decode(d)
		if err != nil {
			return err
		}
		root, _ := kv.Root.(map[string]any)
		ents, _ := root["m_entityKeyValues"].([]any)
		for _, e := range ents {
			em, _ := e.(map[string]any)
			kvd, _ := em["keyValues3Data"].(map[string]any)
			vals, _ := kvd["values"].(map[string]any)
			model, ok := vals["model"].(string)
			if !ok || model == "" {
				continue
			}
			if err := fn(vals); err != nil {
				return err
			}
		}
	}
	return nil
}

// modelAt loads one entity model's render meshes and material ids through the
// per-call caches (keyed by model name). A model with no embedded render
// meshes, or one that cannot be read, caches nil — left out of the geometry.
func modelAt(v resourceReader, model string, cache map[string][]source2.Mesh, cacheMats map[string][][]uint16, rm *renderMaterials) ([]source2.Mesh, [][]uint16) {
	ms, ok := cache[model]
	mt := cacheMats[model]
	if !ok {
		kind, kerr := modelKind(v, model)
		if kerr != nil {
			// Unreadable here: left out of the geometry.
			kind = "skip"
		}
		if kind == "render" {
			var merr error
			ms, mt, merr = modelMeshesAt(v, model, rm)
			if merr != nil {
				ms, mt = nil, nil
			}
		}
		cache[model], cacheMats[model] = ms, mt
	}
	return ms, mt
}

// modelMeshesAt reads one entity model's render meshes and their material ids.
func modelMeshesAt(v resourceReader, model string, rm *renderMaterials) ([]source2.Mesh, [][]uint16, error) {
	return renderModelMeshes(v, model, rm)
}

// affine is a placement: map space = origin + x*fwd + y*left + z*up, after scale.
type affine struct {
	origin        [3]float64
	fwd, left, up [3]float64
	scale         [3]float64
}

// placement builds an entity's transform from its origin, angles (pitch, yaw,
// roll in degrees, Source convention) and scales.
func placement(vals map[string]any) affine {
	return placementOf(vec3Of(vals["origin"], [3]float64{}),
		vec3Of(vals["angles"], [3]float64{}),
		vec3Of(vals["scales"], [3]float64{1, 1, 1}))
}

// placementOf is placement for an explicit origin, angles and scales.
func placementOf(origin, angles, scale [3]float64) affine {
	pitch, yaw, roll := angles[0]*math.Pi/180, angles[1]*math.Pi/180, angles[2]*math.Pi/180
	sp, cp := math.Sin(pitch), math.Cos(pitch)
	sy, cy := math.Sin(yaw), math.Cos(yaw)
	sr, cr := math.Sin(roll), math.Cos(roll)
	// Source's AngleMatrix: forward, left (= -right) and up.
	fwd := [3]float64{cp * cy, cp * sy, -sp}
	left := [3]float64{sr*sp*cy - cr*sy, sr*sp*sy + cr*cy, sr * cp}
	up := [3]float64{cr*sp*cy + sr*sy, cr*sp*sy - sr*cy, cr * cp}
	return affine{origin: origin, fwd: fwd, left: left, up: up, scale: scale}
}

func transformMesh(m source2.Mesh, tf affine) source2.Mesh {
	// UVs ride along unchanged: placement moves geometry in world space, and
	// texture coordinates do not depend on where the mesh is placed.
	out := source2.Mesh{Triangles: m.Triangles, UVs: m.UVs,
		Vertices: make([]source2.Vec3, len(m.Vertices))}
	for i, v := range m.Vertices {
		x := float64(v[0]) * tf.scale[0]
		y := float64(v[1]) * tf.scale[1]
		z := float64(v[2]) * tf.scale[2]
		var w [3]float64
		for k := 0; k < 3; k++ {
			w[k] = tf.origin[k] + x*tf.fwd[k] + y*tf.left[k] + z*tf.up[k]
		}
		out.Vertices[i] = source2.Vec3{float32(w[0]), float32(w[1]), float32(w[2])}
	}
	out.Min, out.Max = bounds(out.Vertices)
	return out
}

// vec3Of reads a 3-vector from a KV3 list of numbers, or returns def.
func vec3Of(v any, def [3]float64) [3]float64 {
	l, ok := v.([]any)
	if !ok || len(l) != 3 {
		return def
	}
	var out [3]float64
	for i, e := range l {
		out[i] = entityNumber(e)
	}
	return out
}

func entityNumber(v any) float64 {
	switch x := v.(type) {
	case float64:
		return x
	case float32:
		return float64(x)
	case int64:
		return float64(x)
	case uint64:
		return float64(x)
	case int:
		return float64(x)
	}
	return 0
}

// modelKind classifies a model: "render" when it has render meshes in the
// embedded (MDAT) form, "classic" when it lists classic render meshes instead,
// "physics" when it has no render meshes at all.
func modelKind(v resourceReader, model string) (string, error) {
	data, found, err := v.read(model + "_c")
	if err != nil || !found {
		return "", fmt.Errorf("read: found=%v err=%v", found, err)
	}
	blocks, err := source2.ParseResource(data)
	if err != nil {
		return "", err
	}
	if _, ok := source2.FindBlock(blocks, "MDAT"); ok {
		return "render", nil
	}
	d, ok := source2.FindBlock(blocks, "DATA")
	if !ok {
		return "physics", nil
	}
	kv, err := source2.Decode(d)
	if err != nil {
		return "", err
	}
	root, _ := kv.Root.(map[string]any)
	if refs, _ := root["m_refMeshes"].([]any); len(refs) > 0 {
		return "classic", nil
	}
	return "physics", nil
}

// resourceReader reads a file of a VPK set by its full path.
type resourceReader interface {
	read(name string) (data []byte, found bool, err error)
}

// chainedVPK reads from the map's archive, then from the shared archive.
type chainedVPK struct {
	first, second *vpk
}

func (c chainedVPK) read(name string) ([]byte, bool, error) {
	data, found, err := c.first.read(name)
	if err != nil || found {
		return data, found, err
	}
	return c.second.read(name)
}

// excluded reports whether an entity class is left out of the render geometry.
func excluded(class string) bool {
	return renderExcludedClasses[class]
}
