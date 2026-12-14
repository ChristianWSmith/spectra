package mappack

import (
	"encoding/binary"
	"fmt"
	"math"
	"path/filepath"
	"strings"

	"github.com/ChristianWSmith/spectra/internal/source2"
)

// PlaceHull is one place's convex hull: its world-space planes (see
// worldPlanes) and its world-space centroid. A place with no model has no
// Planes; its Centroid is then the place's origin, the zone's label point.
type PlaceHull struct {
	Planes   [][4]float64
	Centroid [3]float64
}

// PlaceHulls returns each place's hull, in the places' order, or an error.
// A place whose model cannot be read — either archive missing or unreadable,
// or readModelHull failing on the model — is an error, never an empty hull
// shipped as success: the caller fails that map's pack (extractOne), the
// per-map failure the pack pass already reports. A place with no model key
// (no .vmdl suffix) keeps empty Planes and its origin as the Centroid: the
// zone is then placed by its origin alone. Both archives are read: the map's
// own and the shared content archive that holds the zone models.
//
// The world centroid is the place's origin plus the model's local centroid
// (m_vCentroid of the PHYS hull), moved through the SAME transform as the
// planes (worldPoint: origin + R·(s⊙p)). It used to be written as origin +
// centroid alone, which holds where the angles are zero and the scales are 1
// — the identity every zone checked carries (logged by
// TestPlaceHullsRealInstall) — and the full transform returns exactly that
// value there.
func PlaceHulls(cs2, mapName string, places []Place) ([]PlaceHull, error) {
	out := make([]PlaceHull, len(places))
	for i, p := range places {
		out[i].Centroid = p.Origin
	}
	mv, err := openVPK(filepath.Join(cs2, "maps", mapName+".vpk"))
	if err != nil {
		return nil, fmt.Errorf("zone hulls: open %s.vpk: %w", mapName, err)
	}
	defer mv.close()
	shared, err := openVPK(filepath.Join(cs2, "pak01_dir.vpk"))
	if err != nil {
		return nil, fmt.Errorf("zone hulls: open pak01_dir.vpk: %w", err)
	}
	defer shared.close()
	v := chainedVPK{mv, shared}
	cache := map[string]modelHull{}
	for i, p := range places {
		if !strings.HasSuffix(p.Model, ".vmdl") {
			continue
		}
		local, ok := cache[p.Model]
		if !ok {
			local, err = readModelHull(v, p.Model)
			if err != nil {
				return nil, fmt.Errorf("zone %s (%s): %w", p.PlaceName, p.Model, err)
			}
			cache[p.Model] = local
		}
		if len(local.planes) == 0 {
			continue
		}
		out[i].Planes = worldPlanes(local.planes, p)
		if local.hasCentroid {
			out[i].Centroid = worldPoint(local.centroid, p)
		}
	}
	return out, nil
}

// modelHull is a physics model's single convex hull in model-local space.
type modelHull struct {
	planes      [][4]float64
	centroid    [3]float64
	hasCentroid bool
}

// readModelHull reads a physics model's first convex hull: its planes and
// its m_vCentroid (see hullObjectOf for why the first hull is the one).
func readModelHull(v resourceReader, model string) (modelHull, error) {
	data, found, err := v.read(model + "_c")
	if err != nil || !found {
		return modelHull{}, fmt.Errorf("hull: read %s: found=%v err=%v", model, found, err)
	}
	blocks, err := source2.ParseResource(data)
	if err != nil {
		return modelHull{}, err
	}
	d, ok := source2.FindBlock(blocks, "PHYS")
	if !ok {
		return modelHull{}, fmt.Errorf("hull: %s has no PHYS block", model)
	}
	kv, err := source2.Decode(d)
	if err != nil {
		return modelHull{}, err
	}
	root, _ := kv.Root.(map[string]any)
	h, err := hullObjectOf(root)
	if err != nil {
		return modelHull{}, err
	}
	planes, err := hullPlanesOf(root)
	if err != nil {
		return modelHull{}, err
	}
	c, ok := vec3Value(h["m_vCentroid"])
	return modelHull{planes: planes, centroid: c, hasCentroid: ok}, nil
}

// hullObjectOf walks a vmdl PHYS root to m_parts[0].m_rnShape.m_hulls[0].m_Hull.
//
// FIRST PART, FIRST HULL ONLY — deliberate, and pinned against the source
// data: a zone (env_cs_place) model's PHYS block holds exactly one part with
// exactly one hull, verified on every zone model of de_mirage, de_dust2 and
// de_inferno (TestZoneModelPhysicsStructureRealInstall). Hulls are convex
// solids, so a multi-hull model's volume is their UNION: its planes cannot be
// concatenated (that would INTERSECT them and shrink the zone), which is why
// reading "them all" is not a drop-in fix — if the data ever carries a
// multi-hull zone model, that test fails and the union has to be modelled.
func hullObjectOf(root map[string]any) (map[string]any, error) {
	part, _ := firstOf(root["m_parts"])
	shape, _ := part["m_rnShape"].(map[string]any)
	hull, _ := firstOf(shape["m_hulls"])
	h, ok := hull["m_Hull"].(map[string]any)
	if !ok {
		return nil, fmt.Errorf("hull: no m_Hull at m_parts[0].m_rnShape.m_hulls[0]")
	}
	return h, nil
}

// hullPlanesOf walks a vmdl PHYS root to m_parts[0].m_rnShape.m_hulls[0].m_Hull
// and parses its m_Planes blob.
func hullPlanesOf(root map[string]any) ([][4]float64, error) {
	h, err := hullObjectOf(root)
	if err != nil {
		return nil, err
	}
	blob, ok := h["m_Planes"].([]byte)
	if !ok {
		return nil, fmt.Errorf("hull: no m_Planes blob at m_parts[0].m_rnShape.m_hulls[0].m_Hull")
	}
	return parsePlaneBlob(blob)
}

// firstOf returns the first element of a KV3 list as an object.
func firstOf(v any) (map[string]any, bool) {
	list, _ := v.([]any)
	if len(list) == 0 {
		return nil, false
	}
	m, ok := list[0].(map[string]any)
	return m, ok
}

// parsePlaneBlob reads a hull's m_Planes: F records of 16 bytes, each four
// little-endian float32 values [nx, ny, nz, d] with a unit outward normal and
// the plane equation n·p = d. A point is inside the hull iff n·p <= d for
// every plane.
func parsePlaneBlob(b []byte) ([][4]float64, error) {
	if len(b) == 0 || len(b)%16 != 0 {
		return nil, fmt.Errorf("hull: plane blob of %d bytes is not a list of 16-byte planes", len(b))
	}
	out := make([][4]float64, len(b)/16)
	for i := range out {
		for k := 0; k < 4; k++ {
			bits := binary.LittleEndian.Uint32(b[16*i+4*k:])
			out[i][k] = float64(math.Float32frombits(bits))
		}
	}
	return out, nil
}

// worldPlanes moves model-local planes into map space by the place's
// transform (origin, angles, scales). For a local point p and world point
// w = origin + R·(s⊙p), the plane n·p <= d becomes (R·(n⊘s))·(w - origin) <= d,
// so the world normal is R·(n⊘s) renormalised, with d shifted by its dot
// product with the origin. A degenerate normal or a zero scale yields nil.
func worldPlanes(local [][4]float64, p Place) [][4]float64 {
	scale := p.Scales
	if scale[0] == 0 || scale[1] == 0 || scale[2] == 0 {
		return nil
	}
	tf := placementOf(p.Origin, p.Angles, scale)
	out := make([][4]float64, 0, len(local))
	for _, pl := range local {
		var w [3]float64
		for k := 0; k < 3; k++ {
			s := pl[k] / scale[k]
			for j := 0; j < 3; j++ {
				w[j] += s * axisOf(tf, k)[j]
			}
		}
		n := math.Sqrt(w[0]*w[0] + w[1]*w[1] + w[2]*w[2])
		if n == 0 {
			return nil
		}
		dw := pl[3] + w[0]*p.Origin[0] + w[1]*p.Origin[1] + w[2]*p.Origin[2]
		out = append(out, [4]float64{w[0] / n, w[1] / n, w[2] / n, dw / n})
	}
	return out
}

// worldPoint moves a model-local point into map space by the place's
// transform: w = origin + R·(s⊙p) — the same transform worldPlanes applies
// to the hull's planes (and transformMesh applies to its vertices), so the
// centroid lands where the hull does. With zero angles and unit scale it is
// origin + p, the value this wrote before the transform was applied.
func worldPoint(p [3]float64, place Place) [3]float64 {
	tf := placementOf(place.Origin, place.Angles, place.Scales)
	var w [3]float64
	for k := 0; k < 3; k++ {
		s := p[k] * place.Scales[k]
		axis := axisOf(tf, k)
		for j := 0; j < 3; j++ {
			w[j] += s * axis[j]
		}
	}
	return [3]float64{place.Origin[0] + w[0], place.Origin[1] + w[1], place.Origin[2] + w[2]}
}

// axisOf returns the rotation column k of a placement: the image of local
// axis k (0 = forward, 1 = left, 2 = up), before the scale applies.
func axisOf(tf affine, k int) [3]float64 {
	switch k {
	case 0:
		return tf.fwd
	case 1:
		return tf.left
	}
	return tf.up
}
