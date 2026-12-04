package source2

// Portions of this package follow ValveResourceFormat (MIT License, Copyright
// (c) 2015 ValveResourceFormat Contributors). The license text is in
// LICENSE-VRF.txt in this directory.

import (
	"bufio"
	"encoding/binary"
	"fmt"
	"io"
)

// worldColMagic identifies the binary world-collision cache ("SWC1").
const worldColMagic = 0x31435753

// WriteMeshes serializes meshes to the world-collision cache format:
// magic u32, mesh count u32, then per mesh: min and max (6 f32), vertex count,
// triangle count, node count (u32 each), vertices (3 f32), triangles (3 i32),
// nodes (type u8, pad 3, child u32, triangle offset u32, min and max 6 f32).
// Little-endian throughout.
func WriteMeshes(w io.Writer, meshes []Mesh) error {
	bw := bufio.NewWriterSize(w, 1<<20)
	if err := writeMeshSection(bw, meshes); err != nil {
		return err
	}
	return bw.Flush()
}

// WriteShapes writes the world-collision cache with the convex hulls
// appended after the mesh section: the WriteMeshes layout, then hull count
// (u32) and per hull: plane count (u32), planes (4 f32 each), centroid
// (3 f32), bounds min/max (6 f32), vertex count (u32), vertices (3 f32).
// A mesh-only reader (ReadMeshes) stops after the mesh section, so the
// render cache and older worldcol readers are unaffected; ReadShapes is
// the reader for files written here.
func WriteShapes(w io.Writer, meshes []Mesh, hulls []Hull) error {
	bw := bufio.NewWriterSize(w, 1<<20)
	if err := writeMeshSection(bw, meshes); err != nil {
		return err
	}
	put := func(v any) error { return binary.Write(bw, binary.LittleEndian, v) }
	if err := put(uint32(len(hulls))); err != nil {
		return err
	}
	for _, h := range hulls {
		if err := put(uint32(len(h.Planes))); err != nil {
			return err
		}
		for _, p := range h.Planes {
			if err := put(p); err != nil {
				return err
			}
		}
		if err := put([3]float32{h.Centroid[0], h.Centroid[1], h.Centroid[2]}); err != nil {
			return err
		}
		if err := put([6]float32{h.Min[0], h.Min[1], h.Min[2], h.Max[0], h.Max[1], h.Max[2]}); err != nil {
			return err
		}
		if err := put(uint32(len(h.Vertices))); err != nil {
			return err
		}
		for _, v := range h.Vertices {
			if err := put(v); err != nil {
				return err
			}
		}
	}
	return bw.Flush()
}

// writeMeshSection is the shared magic + mesh body of WriteMeshes/WriteShapes.
func writeMeshSection(bw *bufio.Writer, meshes []Mesh) error {
	put := func(v any) error { return binary.Write(bw, binary.LittleEndian, v) }
	if err := put(uint32(worldColMagic)); err != nil {
		return err
	}
	if err := put(uint32(len(meshes))); err != nil {
		return err
	}
	for _, m := range meshes {
		if err := put([6]float32{m.Min[0], m.Min[1], m.Min[2], m.Max[0], m.Max[1], m.Max[2]}); err != nil {
			return err
		}
		if err := put([3]uint32{uint32(len(m.Vertices)), uint32(len(m.Triangles)), uint32(len(m.Nodes))}); err != nil {
			return err
		}
		if err := put(m.Vertices); err != nil {
			return err
		}
		if err := put(m.Triangles); err != nil {
			return err
		}
		for _, n := range m.Nodes {
			rec := struct {
				Type     uint8
				Pad      [3]uint8
				ChildOff uint32
				TriOff   uint32
				Min, Max Vec3
			}{Type: n.Type, ChildOff: n.ChildOffset, TriOff: n.TriangleOffset, Min: n.Min, Max: n.Max}
			if err := put(&rec); err != nil {
				return err
			}
		}
	}
	return nil
}

// ReadMeshes loads a cache written by WriteMeshes. Trailing bytes (the hull
// section of a WriteShapes file) are ignored.
func ReadMeshes(r io.Reader) ([]Mesh, error) {
	br := bufio.NewReaderSize(r, 1<<20)
	return readMeshSection(br)
}

// ReadShapes loads a cache written by WriteShapes: the mesh section followed
// by the hull section.
func ReadShapes(r io.Reader) ([]Mesh, []Hull, error) {
	br := bufio.NewReaderSize(r, 1<<20)
	meshes, err := readMeshSection(br)
	if err != nil {
		return nil, nil, err
	}
	get := func(v any) error { return binary.Read(br, binary.LittleEndian, v) }
	var hullCount uint32
	if err := get(&hullCount); err != nil {
		return nil, nil, err
	}
	hulls := make([]Hull, hullCount)
	for i := range hulls {
		var planes uint32
		if err := get(&planes); err != nil {
			return nil, nil, err
		}
		h := &hulls[i]
		h.Planes = make([][4]float32, planes)
		for k := range h.Planes {
			if err := get(&h.Planes[k]); err != nil {
				return nil, nil, err
			}
		}
		var cent [3]float32
		var bounds [6]float32
		if err := get(&cent); err != nil {
			return nil, nil, err
		}
		if err := get(&bounds); err != nil {
			return nil, nil, err
		}
		h.Centroid = Vec3{cent[0], cent[1], cent[2]}
		h.Min = Vec3{bounds[0], bounds[1], bounds[2]}
		h.Max = Vec3{bounds[3], bounds[4], bounds[5]}
		var verts uint32
		if err := get(&verts); err != nil {
			return nil, nil, err
		}
		h.Vertices = make([]Vec3, verts)
		if err := get(h.Vertices); err != nil {
			return nil, nil, err
		}
	}
	return meshes, hulls, nil
}

// readMeshSection is the magic + mesh body shared by ReadMeshes/ReadShapes.
func readMeshSection(br *bufio.Reader) ([]Mesh, error) {
	get := func(v any) error { return binary.Read(br, binary.LittleEndian, v) }
	var magic, count uint32
	if err := get(&magic); err != nil {
		return nil, err
	}
	if magic != worldColMagic {
		return nil, fmt.Errorf("worldcol: bad magic %#x", magic)
	}
	if err := get(&count); err != nil {
		return nil, err
	}
	meshes := make([]Mesh, count)
	for i := range meshes {
		var bounds [6]float32
		var sizes [3]uint32
		if err := get(&bounds); err != nil {
			return nil, err
		}
		if err := get(&sizes); err != nil {
			return nil, err
		}
		m := &meshes[i]
		m.Min = Vec3{bounds[0], bounds[1], bounds[2]}
		m.Max = Vec3{bounds[3], bounds[4], bounds[5]}
		m.Vertices = make([]Vec3, sizes[0])
		if err := get(m.Vertices); err != nil {
			return nil, err
		}
		m.Triangles = make([]Triangle, sizes[1])
		if err := get(m.Triangles); err != nil {
			return nil, err
		}
		m.Nodes = make([]Node, sizes[2])
		for k := range m.Nodes {
			var rec struct {
				Type     uint8
				Pad      [3]uint8
				ChildOff uint32
				TriOff   uint32
				Min, Max Vec3
			}
			if err := get(&rec); err != nil {
				return nil, err
			}
			m.Nodes[k] = Node{Min: rec.Min, Max: rec.Max, Type: rec.Type, ChildOffset: rec.ChildOff, TriangleOffset: rec.TriOff}
		}
	}
	return meshes, nil
}
