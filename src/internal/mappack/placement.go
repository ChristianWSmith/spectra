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
	leaves := map[string]physLeaf{}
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
		leaf, ok := leaves[model]
		if !ok {
			leaf = physLeafOf(v, model)
			leaves[model] = leaf
		}
		ms, mt, _ = doorLeafGeometry(ms, mt, leaf, drm)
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

// physLeafMaterial names the material of a door's collision-hull leaf. It is
// not a real material: the name has no declaration and no texture, so the
// material policy leaves its triangles in (see materialLabels).
const physLeafMaterial = "<physics-hull>"

// physLeaf is a door model's leaf as its PHYS collision hull: the box of the
// hull's vertices in model space, or not ok when the model has no hull
// vertices to box.
type physLeaf struct {
	mesh source2.Mesh
	ok   bool
}

// physLeafOf reads a door model's PHYS hull(s) and returns their bounding box
// as a 12-triangle mesh in model space.
//
// Why the physics hull and not the render mesh: the door's render vertices
// and its collision hull disagree in the model's own frame. On de_nuke's
// metal_door_001_br the render leaf runs 60 u along model +X (its bounds
// X 0..60, Y ±5.6, Z 0.5..110) while the PHYS hull runs 60 u along +Y (X ±1,
// Y 0..60, Z 0..110). The four nuke doors share that model; the static world
// walls at the two nuke doors whose wall axis is unambiguous (305,-1350) and
// (257,-1310) run along Y, which is the hull's axis, not the render's. The
// bind-pose transforms do not explain the gap (the bone's rest rotation
// cancels against its inverse bind pose), so the cause is not yet established;
// the hull is the choice the evidence supports (cs2find doorwall; the probe
// is CS2.md "Door leaf orientation: render mesh vs collision hull (prop
// doors)"). doorLeafGeometry spells out why this hull anchors the leaf.
func physLeafOf(v resourceReader, model string) physLeaf {
	data, found, err := v.read(model + "_c")
	if err != nil || !found {
		return physLeaf{}
	}
	blocks, err := source2.ParseResource(data)
	if err != nil {
		return physLeaf{}
	}
	d, ok := source2.FindBlock(blocks, "PHYS")
	if !ok {
		return physLeaf{}
	}
	kv, err := source2.Decode(d)
	if err != nil {
		return physLeaf{}
	}
	hulls, _, err := source2.PhysicsShapes(kv)
	if err != nil {
		return physLeaf{}
	}
	var lo, hi source2.Vec3
	n := 0
	for _, h := range hulls {
		for _, p := range h.Vertices {
			if n == 0 {
				lo, hi = p, p
			}
			for k := 0; k < 3; k++ {
				lo[k] = float32(math.Min(float64(lo[k]), float64(p[k])))
				hi[k] = float32(math.Max(float64(hi[k]), float64(p[k])))
			}
			n++
		}
	}
	if n == 0 {
		return physLeaf{}
	}
	return physLeaf{mesh: boxMesh(lo, hi), ok: true}
}

// boxMesh is the axis-aligned box [lo, hi] as a 12-triangle mesh. Corner i
// takes x from bit 0, y from bit 1 and z from bit 2 of i.
func boxMesh(lo, hi source2.Vec3) source2.Mesh {
	var vs []source2.Vec3
	for i := 0; i < 8; i++ {
		vs = append(vs, source2.Vec3{
			pick(i&1 != 0, hi[0], lo[0]), pick(i&2 != 0, hi[1], lo[1]), pick(i&4 != 0, hi[2], lo[2]),
		})
	}
	tris := []source2.Triangle{
		{0, 2, 6}, {0, 6, 4}, {1, 5, 7}, {1, 7, 3}, // x faces
		{0, 4, 5}, {0, 5, 1}, {2, 3, 7}, {2, 7, 6}, // y faces
		{0, 1, 3}, {0, 3, 2}, {4, 6, 7}, {4, 7, 5}, // z faces
	}
	return source2.Mesh{Min: lo, Max: hi, Vertices: vs, Triangles: tris}
}

func pick(hi bool, a, b float32) float32 {
	if hi {
		return a
	}
	return b
}

// physLeafMats is the material id of each of a leaf's n triangles.
func physLeafMats(rm *renderMaterials, n int) []uint16 {
	id := rm.id(physLeafMaterial)
	out := make([]uint16, n)
	for i := range out {
		out[i] = id
	}
	return out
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

// doorTolerance is how far (u, per min/max component) the render box and the
// collision hull may differ and still count as the same leaf. The nuke and
// inferno models agree to 4.2 u on their thin axis, so 8 u separates them
// from the 60 u axis swap with room on both sides.
const doorTolerance = 8.0

// doorLeafGeometry picks a door model's leaf geometry in model space:
//   - "agree": render box within doorTolerance of the hull box -> the render
//     meshes unchanged (windows, mesh and see-through parts survive);
//   - "rotate": some 90-degree rotation of the render meshes about the model
//     origin (the hinge) brings the render box within doorTolerance of the
//     hull box -> the render meshes rotated by it;
//   - "fallback": neither -> the hull box alone (opaque).
//
// WHY the hull is the anchor of all three branches (verified, not assumed):
// a door model's render meshes and its PHYS collision hull can disagree
// about which horizontal axis the leaf spans — on de_nuke's
// metal_door_001_br the render leaf runs 60 u along model +X while the hull
// runs 60 u along +Y, and the static world's doorways at the two unambiguous
// nuke doors run along the HULL's axis (cs2find doorwall; the full probe,
// including the overpass model and the cancelling bind poses, is CS2.md
// "Door leaf orientation: render mesh vs collision hull (prop doors)").
// The bone data does not explain the gap (a rest rotation cancels against
// its inverse bind pose), so the cause of the render-side difference is NOT
// established — what is known is which frame agrees with the map's own
// doorways. Hence: the hull anchors the leaf, and the render meshes survive
// only where they agree with it.
func doorLeafGeometry(ms []source2.Mesh, mt [][]uint16, leaf physLeaf, drm *renderMaterials) ([]source2.Mesh, [][]uint16, string) {
	if !leaf.ok {
		return ms, mt, "render"
	}
	rb, ok := meshesBox(ms)
	if !ok {
		return []source2.Mesh{leaf.mesh}, [][]uint16{physLeafMats(drm, len(leaf.mesh.Triangles))}, "fallback"
	}
	if boxesAgree(rb, leaf.mesh, doorTolerance) {
		return ms, mt, "agree"
	}
	for _, r := range cubeRotations() {
		rot := rotateMeshes(ms, r)
		rotb, _ := meshesBox(rot)
		if boxesAgree(rotb, leaf.mesh, doorTolerance) {
			return rot, mt, "rotate"
		}
	}
	return []source2.Mesh{leaf.mesh}, [][]uint16{physLeafMats(drm, len(leaf.mesh.Triangles))}, "fallback"
}

// meshesBox is the bounding box of the meshes' vertices.
func meshesBox(ms []source2.Mesh) (frameBox, bool) {
	var pts []source2.Vec3
	for _, m := range ms {
		pts = append(pts, m.Vertices...)
	}
	if len(pts) == 0 {
		return frameBox{}, false
	}
	lo, hi := bounds(pts)
	return frameBox{Min: lo, Max: hi}, true
}

// boxesAgree reports whether every min/max component of a and b is within tol.
func boxesAgree(a frameBox, b source2.Mesh, tol float64) bool {
	for k := 0; k < 3; k++ {
		if math.Abs(float64(a.Min[k])-float64(b.Min[k])) > tol ||
			math.Abs(float64(a.Max[k])-float64(b.Max[k])) > tol {
			return false
		}
	}
	return true
}

// cubeRotations returns the 24 axis-aligned rotations (signed permutation
// matrices with determinant +1). The identity comes first.
func cubeRotations() [][3][3]float64 {
	perms := [][3]int{{0, 1, 2}, {0, 2, 1}, {1, 0, 2}, {1, 2, 0}, {2, 0, 1}, {2, 1, 0}}
	var out [][3][3]float64
	for _, p := range perms {
		for sg := 0; sg < 8; sg++ {
			var m [3][3]float64
			det := 1.0
			for i := 0; i < 3; i++ {
				sign := 1.0
				if sg&(1<<i) != 0 {
					sign = -1
				}
				det *= sign
				m[i][p[i]] = sign
			}
			// The permutation's own sign: (-1) to the number of inversions.
			inv := 0
			for i := 0; i < 3; i++ {
				for j := i + 1; j < 3; j++ {
					if p[i] > p[j] {
						inv++
					}
				}
			}
			if inv%2 == 1 {
				det = -det
			}
			if det > 0 {
				out = append(out, m)
			}
		}
	}
	// Put the identity first.
	for i, r := range out {
		if r == [3][3]float64{{1, 0, 0}, {0, 1, 0}, {0, 0, 1}} {
			out[0], out[i] = out[i], out[0]
			break
		}
	}
	return out
}

// rotateMeshes returns copies of the meshes with every vertex multiplied by r
// (about the model origin). Triangles, UVs and materials are shared.
func rotateMeshes(ms []source2.Mesh, r [3][3]float64) []source2.Mesh {
	out := make([]source2.Mesh, len(ms))
	for i, m := range ms {
		nv := make([]source2.Vec3, len(m.Vertices))
		for j, v := range m.Vertices {
			var w source2.Vec3
			for a := 0; a < 3; a++ {
				w[a] = float32(r[a][0])*v[0] + float32(r[a][1])*v[1] + float32(r[a][2])*v[2]
			}
			nv[j] = w
		}
		out[i] = source2.Mesh{Triangles: m.Triangles, UVs: m.UVs, Vertices: nv}
		out[i].Min, out[i].Max = bounds(nv)
	}
	return out
}
