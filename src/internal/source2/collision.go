package source2

// Portions of this package follow ValveResourceFormat (MIT License, Copyright
// (c) 2015 ValveResourceFormat Contributors). The license text is in
// LICENSE-VRF.txt in this directory.

import (
	"encoding/binary"
	"fmt"
	"math"
)

// CollisionAttribute is one entry of a PHYS root's m_collisionAttributes: the
// interaction tags a triangle carries (interact_as: what it is, interact_with
// and interact_exclude: what it touches or ignores).
type CollisionAttribute struct {
	Group           string
	InteractAs      []string
	InteractWith    []string
	InteractExclude []string
	DetailLayers    []string
}

// CollisionTri is one world collision triangle with the shape it came from.
// Pos is in world units (the part-local space of the model, which is the
// world space for a world_physics model). Hull is true for a convex hull
// piece and false for a triangle mesh. Shape numbers every hull and mesh of
// the model in order (per part: hulls, then meshes), as the research
// extractor does. Attr is the shape holder's collision attribute index and
// Surface its surface property index.
type CollisionTri struct {
	Pos     [3]Vec3
	Hull    bool
	Shape   int32
	Attr    int32
	Surface int32
}

// Collision is the world collision of one PHYS block: the attribute table and
// every triangle. Triangles are listed meshes first, then hull pieces, each in
// shape order, so a triangle's position in Tris is stable for a given model.
type Collision struct {
	Attributes []CollisionAttribute
	Tris       []CollisionTri
	// DegenerateHulls counts hulls skipped because they had too few vertices
	// or no closed face loops to triangulate.
	DegenerateHulls int
}

// PhysicsCollision returns the attribute table and every triangle of a PHYS
// block's root. Mesh triangles keep the mesh's own winding. Hull pieces are
// fan-triangulated from the hull's face loops (m_Edges, m_Faces), which
// already run outwards; a hull without usable face data is triangulated from
// its planes and vertices instead (hullFacesFromPlanes).
func PhysicsCollision(kv *KV3) (*Collision, error) {
	root, ok := kv.Root.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("physics: root is not an object")
	}
	out := &Collision{}
	attrs, _ := root["m_collisionAttributes"].([]any)
	for _, a := range attrs {
		am, _ := a.(map[string]any)
		out.Attributes = append(out.Attributes, CollisionAttribute{
			Group:           stringOf(am["m_CollisionGroupString"]),
			InteractAs:      stringsOf(am["m_InteractAsStrings"]),
			InteractWith:    stringsOf(am["m_InteractWithStrings"]),
			InteractExclude: stringsOf(am["m_InteractExcludeStrings"]),
			DetailLayers:    stringsOf(am["m_DetailLayerStrings"]),
		})
	}
	parts, _ := root["m_parts"].([]any)
	var meshTris, hullTris []CollisionTri
	shape := int32(0)
	for _, p := range parts {
		part, _ := p.(map[string]any)
		rn, _ := part["m_rnShape"].(map[string]any)
		hs, _ := rn["m_hulls"].([]any)
		for _, h := range hs {
			holder, _ := h.(map[string]any)
			hull, _ := holder["m_Hull"].(map[string]any)
			attr := intOf(holder["m_nCollisionAttributeIndex"])
			surf := intOf(holder["m_nSurfacePropertyIndex"])
			tris, ok, err := hullTriangles(hull)
			if err != nil {
				return nil, fmt.Errorf("physics: hull %d: %w", shape, err)
			}
			if !ok {
				out.DegenerateHulls++
			}
			for _, t := range tris {
				hullTris = append(hullTris, CollisionTri{Pos: t, Hull: true, Shape: shape, Attr: attr, Surface: surf})
			}
			shape++
		}
		ms, _ := rn["m_meshes"].([]any)
		for _, m := range ms {
			holder, _ := m.(map[string]any)
			mesh, _ := holder["m_Mesh"].(map[string]any)
			mm, err := parseMesh(mesh)
			if err != nil {
				return nil, err
			}
			if at := mm.Validate(); at >= 0 {
				return nil, fmt.Errorf("physics: shape %d triangle %d indexes outside its vertices", shape, at)
			}
			attr := intOf(holder["m_nCollisionAttributeIndex"])
			surf := intOf(holder["m_nSurfacePropertyIndex"])
			for _, t := range mm.Triangles {
				meshTris = append(meshTris, CollisionTri{
					Pos:     [3]Vec3{mm.Vertices[t[0]], mm.Vertices[t[1]], mm.Vertices[t[2]]},
					Shape:   shape,
					Attr:    attr,
					Surface: surf,
				})
			}
			shape++
		}
	}
	out.Tris = append(meshTris, hullTris...)
	return out, nil
}

// hullTriangles returns a hull's triangles, outwards, and whether the hull
// was usable. Faces come from the hull's own data when every face loop
// closes, else from its planes and vertices.
func hullTriangles(hull map[string]any) ([][3]Vec3, bool, error) {
	pb, ok := hull["m_Planes"].([]byte)
	if !ok || len(pb)%16 != 0 {
		return nil, false, fmt.Errorf("m_Planes is not a plane blob")
	}
	vb, _ := hull["m_VertexPositions"].([]byte)
	if len(vb) == 0 {
		vb, _ = hull["m_Vertices"].([]byte)
	}
	if len(vb) < 12 || len(vb)%12 != 0 {
		return nil, false, nil
	}
	verts := make([]Vec3, len(vb)/12)
	for i := range verts {
		verts[i] = vec3Bytes(vb[i*12:])
	}
	loops, ok := hullFaceLoops(hull, len(verts), len(pb)/16)
	if !ok {
		loops = hullFacesFromPlanes(pb, verts)
	}
	if len(verts) < 4 || len(loops) < 4 {
		return nil, false, nil
	}
	var tris [][3]Vec3
	for _, loop := range loops {
		for i := 1; i+1 < len(loop); i++ {
			tris = append(tris, [3]Vec3{verts[loop[0]], verts[loop[i]], verts[loop[i+1]]})
		}
	}
	return tris, len(tris) > 0, nil
}

// hullFaceLoops walks each face's edge loop in m_Edges (four bytes per half
// edge: next, twin, origin vertex, face) from the first edge in m_Faces (one
// byte per face). It returns the vertex loop of every face, or false when the
// data does not describe a closed loop for every plane.
func hullFaceLoops(hull map[string]any, nv, nf int) ([][]int, bool) {
	eb, _ := hull["m_Edges"].([]byte)
	fb, _ := hull["m_Faces"].([]byte)
	ne := len(eb) / 4
	if len(eb)%4 != 0 || len(fb) != nf || nf == 0 {
		return nil, false
	}
	loops := make([][]int, 0, nf)
	for f := 0; f < nf; f++ {
		first := int(fb[f])
		var loop []int
		e := first
		for steps := 0; ; steps++ {
			if e >= ne || steps > 255 || int(eb[e*4+3]) != f {
				return nil, false
			}
			o := int(eb[e*4+2])
			if o >= nv {
				return nil, false
			}
			loop = append(loop, o)
			e = int(eb[e*4])
			if e == first {
				break
			}
		}
		if len(loop) < 3 {
			return nil, false
		}
		loops = append(loops, loop)
	}
	return loops, true
}

// hullFacesFromPlanes derives the face loops of a hull from its planes: a
// face's vertices are the ones on its plane (within a small tolerance), and
// they are ordered by angle around their mean, counter-clockwise seen from
// outside (the plane normal). A plane with fewer than three such vertices
// gives no face.
func hullFacesFromPlanes(pb []byte, verts []Vec3) [][]int {
	var loops [][]int
	for f := 0; f+16 <= len(pb); f += 16 {
		n := [3]float64{
			float64(math.Float32frombits(binary.LittleEndian.Uint32(pb[f:]))),
			float64(math.Float32frombits(binary.LittleEndian.Uint32(pb[f+4:]))),
			float64(math.Float32frombits(binary.LittleEndian.Uint32(pb[f+8:]))),
		}
		d := float64(math.Float32frombits(binary.LittleEndian.Uint32(pb[f+12:])))
		var on []int
		var mean [3]float64
		for i, v := range verts {
			if math.Abs(n[0]*float64(v[0])+n[1]*float64(v[1])+n[2]*float64(v[2])-d) <= 0.05 {
				on = append(on, i)
				for k := 0; k < 3; k++ {
					mean[k] += float64(v[k])
				}
			}
		}
		if len(on) < 3 {
			continue
		}
		for k := range mean {
			mean[k] /= float64(len(on))
		}
		// In-plane axes u, w with u x w = n.
		ax := [3]float64{1, 0, 0}
		if math.Abs(n[0]) > .9 {
			ax = [3]float64{0, 1, 0}
		}
		u := cross3(n, ax)
		u = scale3(u, 1/math.Sqrt(dot3(u, u)))
		w := cross3(n, u)
		ang := func(i int) float64 {
			p := [3]float64{float64(verts[i][0]) - mean[0], float64(verts[i][1]) - mean[1], float64(verts[i][2]) - mean[2]}
			return math.Atan2(dot3(p, w), dot3(p, u))
		}
		// Insertion sort by angle: a face has few vertices.
		for i := 1; i < len(on); i++ {
			for j := i; j > 0 && ang(on[j]) < ang(on[j-1]); j-- {
				on[j], on[j-1] = on[j-1], on[j]
			}
		}
		loops = append(loops, on)
	}
	return loops
}

func cross3(a, b [3]float64) [3]float64 {
	return [3]float64{a[1]*b[2] - a[2]*b[1], a[2]*b[0] - a[0]*b[2], a[0]*b[1] - a[1]*b[0]}
}

func dot3(a, b [3]float64) float64 { return a[0]*b[0] + a[1]*b[1] + a[2]*b[2] }

func scale3(a [3]float64, s float64) [3]float64 { return [3]float64{a[0] * s, a[1] * s, a[2] * s} }

func stringOf(v any) string {
	s, _ := v.(string)
	return s
}

func stringsOf(v any) []string {
	arr, _ := v.([]any)
	var out []string
	for _, x := range arr {
		if s, ok := x.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

// intOf reads an integer KV3 value (the decoder yields uint64, int64 or float64).
func intOf(v any) int32 {
	switch t := v.(type) {
	case uint64:
		return int32(t)
	case int64:
		return int32(t)
	case float64:
		return int32(t)
	}
	return -1
}
