package source2

import (
	"bytes"
	"encoding/binary"
	"math"
	"testing"
)

// unitCube returns a cube of half size 1 centred on the origin: its eight
// corners and its six face planes (n.x = d, outward normals).
func unitCube() (verts []Vec3, planes [][4]float32) {
	for i := 0; i < 8; i++ {
		v := Vec3{-1, -1, -1}
		for k := 0; k < 3; k++ {
			if i&(1<<k) != 0 {
				v[k] = 1
			}
		}
		verts = append(verts, v)
	}
	for k := 0; k < 3; k++ {
		for _, s := range []float32{1, -1} {
			var p [4]float32
			p[k] = s
			p[3] = 1
			planes = append(planes, p)
		}
	}
	return verts, planes
}

func hullBlobs(verts []Vec3, planes [][4]float32) map[string]any {
	var vb, pb []byte
	for _, v := range verts {
		for k := 0; k < 3; k++ {
			vb = binary.LittleEndian.AppendUint32(vb, math.Float32bits(v[k]))
		}
	}
	for _, p := range planes {
		for k := 0; k < 4; k++ {
			pb = binary.LittleEndian.AppendUint32(pb, math.Float32bits(p[k]))
		}
	}
	return map[string]any{"m_VertexPositions": vb, "m_Planes": pb}
}

// A hull without face data is triangulated from its planes; every triangle
// of the cube faces outwards, twelve in all.
func TestHullTrianglesFromPlanesAreOutward(t *testing.T) {
	verts, planes := unitCube()
	tris, ok, err := hullTriangles(hullBlobs(verts, planes))
	if err != nil || !ok {
		t.Fatalf("hullTriangles: ok=%v err=%v", ok, err)
	}
	if len(tris) != 12 {
		t.Fatalf("got %d triangles, want 12", len(tris))
	}
	for i, tr := range tris {
		n := cross3(sub(tr[1], tr[0]), sub(tr[2], tr[0]))
		c := [3]float64{}
		for _, p := range tr {
			for k := range c {
				c[k] += float64(p[k]) / 3
			}
		}
		if dot3(n, c) <= 0 {
			t.Errorf("triangle %d faces inwards: normal %v centroid %v", i, n, c)
		}
	}
}

func sub(a, b Vec3) [3]float64 {
	return [3]float64{float64(a[0] - b[0]), float64(a[1] - b[1]), float64(a[2] - b[2])}
}

// Face loops from the hull's own half-edge data: each face walks its loop
// from the edge in m_Faces, and the loop closes on that edge.
func TestHullFaceLoopsFromEdges(t *testing.T) {
	// A single triangle as a degenerate hull: three vertices, two faces
	// sharing the loop (next, twin, origin, face per half edge).
	// Two faces: face 0 walks edges 0,1,2 (origins 0,1,2); face 1 walks 3,4,5.
	hull := map[string]any{}
	hull["m_Edges"] = []byte{
		1, 3, 0, 0,
		2, 4, 1, 0,
		0, 5, 2, 0,
		4, 0, 2, 1,
		5, 1, 1, 1,
		3, 2, 0, 1,
	}
	hull["m_Faces"] = []byte{0, 3}
	loops, ok := hullFaceLoops(hull, 3, 2)
	if !ok {
		t.Fatal("hullFaceLoops rejected a closed loop")
	}
	if len(loops) != 2 || len(loops[0]) != 3 || len(loops[1]) != 3 {
		t.Fatalf("loops = %v", loops)
	}
	if loops[0][0] != 0 || loops[0][1] != 1 || loops[0][2] != 2 {
		t.Errorf("face 0 loop = %v, want [0 1 2]", loops[0])
	}
}

// ParseNav reads the polygon corners of a version 31 nav mesh without the
// areas that follow them.
func TestParseNavPolygons(t *testing.T) {
	var b bytes.Buffer
	put := func(v any) { _ = binary.Write(&b, binary.LittleEndian, v) }
	put(uint32(0xFEEDFACE))
	put(uint32(31))
	put(uint32(0)) // subversion
	put(uint8(0))  // isAnalyzed
	put(uint16(0)) // places
	put(uint8(0))  // hasUnnamedAreas
	put(uint32(3)) // corners
	for _, c := range [][3]float32{{0, 0, 0}, {10, 0, 0}, {0, 10, 5}} {
		put(c)
	}
	put(uint32(1)) // polygons
	put(uint8(3))
	put(uint32(0))
	put(uint32(1))
	put(uint32(2))
	nav, err := ParseNav(b.Bytes())
	if err != nil {
		t.Fatalf("ParseNav: %v", err)
	}
	if nav.Version != 31 || len(nav.Corners) != 3 || nav.Corners[2] != (Vec3{0, 10, 5}) {
		t.Fatalf("corners = %v (version %d)", nav.Corners, nav.Version)
	}
	if len(nav.Polygons) != 1 || len(nav.Polygons[0]) != 3 || nav.Polygons[0][2] != 2 {
		t.Fatalf("polygons = %v", nav.Polygons)
	}
	if _, err := ParseNav(b.Bytes()[:b.Len()-2]); err == nil {
		t.Error("truncated nav mesh parsed without error")
	}
}
