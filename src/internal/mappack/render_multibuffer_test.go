package mappack

import (
	"encoding/binary"
	"math"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/source2"
)

// vbibSpec describes one buffer of a synthetic classic VBIB block.
type vbibSpec struct {
	count, size int
	attrs       []vbibAttrSpec
	data        []byte
}

type vbibAttrSpec struct {
	name           string
	format, offset int
}

// buildClassicVBIB writes a VBIB block in the classic on-disk layout that
// source2.ParseVBIB reads: a 16-byte header, one 24-byte record per vertex
// buffer then per index buffer, and each buffer's attributes and data after.
func buildClassicVBIB(verts, idxs []vbibSpec) []byte {
	nv, ni := len(verts), len(idxs)
	out := make([]byte, 16+(nv+ni)*24)
	put := func(p int, v uint32) { binary.LittleEndian.PutUint32(out[p:], v) }
	put(0, 16)
	put(4, uint32(nv))
	put(8, uint32(16+nv*24-8))
	put(12, uint32(ni))
	write := func(rec int, b vbibSpec, isVertex bool) {
		put(rec, uint32(b.count))
		size := uint32(b.size)
		if isVertex {
			size |= 0x4000000 // not meshopt-coded
		}
		put(rec+4, size|0x4000000)
		attrStart := len(out)
		for _, a := range b.attrs {
			rec56 := make([]byte, 56)
			copy(rec56, a.name)
			binary.LittleEndian.PutUint32(rec56[36:], uint32(a.format))
			binary.LittleEndian.PutUint32(rec56[40:], uint32(a.offset))
			out = append(out, rec56...)
		}
		dataStart := len(out)
		out = append(out, b.data...)
		put(rec+8, uint32(attrStart-(rec+8)))
		put(rec+12, uint32(len(b.attrs)))
		put(rec+16, uint32(dataStart-(rec+16)))
		put(rec+20, uint32(len(b.data)))
	}
	for i, v := range verts {
		write(16+i*24, v, true)
	}
	for i, x := range idxs {
		write(16+(nv+i)*24, x, false)
	}
	return out
}

func f32Bytes(vals ...float32) []byte {
	b := make([]byte, 4*len(vals))
	for i, v := range vals {
		binary.LittleEndian.PutUint32(b[i*4:], math.Float32bits(v))
	}
	return b
}

func u16Bytes(vals ...uint16) []byte {
	b := make([]byte, 2*len(vals))
	for i, v := range vals {
		binary.LittleEndian.PutUint16(b[i*2:], v)
	}
	return b
}

// posUVBuffer is four vertices of position (x0+i, 0, 0) with UV (i/4, uvY),
// laid out as position then UV0 in a 20-byte element.
func posUVBuffer(x0, uvY float32) vbibSpec {
	var raw []byte
	for i := 0; i < 4; i++ {
		raw = append(raw, f32Bytes(x0+float32(i), 0, 0, float32(i)/4, uvY)...)
	}
	return vbibSpec{
		count: 4, size: 20,
		attrs: []vbibAttrSpec{
			{"POSITION", dxgiR32G32B32Float, 0},
			{"TEXCOORD", dxgiR32G32Float, 12},
		},
		data: raw,
	}
}

// TestClassicMeshTwoVertexAndIndexBuffers reads a mesh whose draw calls use
// vertex buffer 1 and index buffer 1 as well as the first pair, with a base
// vertex on one of them. Each pair's triangles must index its own vertices.
func TestClassicMeshTwoVertexAndIndexBuffers(t *testing.T) {
	verts := []vbibSpec{posUVBuffer(0, 0.5), posUVBuffer(10, 0.75)}
	idxs := []vbibSpec{
		{count: 6, size: 2, data: u16Bytes(0, 1, 2, 0, 2, 3)},
		{count: 3, size: 2, data: u16Bytes(0, 1, 2)},
	}
	blob := buildClassicVBIB(verts, idxs)
	blocks := []source2.Block{{Type: "DATA", Data: blob}}
	em := map[string]any{"vbib_block": 0}
	draws := []drawCall{
		{start: 0, count: 6, base: 0, material: "a", vbuf: 0, ibuf: 0},
		{start: 0, count: 3, base: 0, material: "b", vbuf: 1, ibuf: 1},
		{start: 0, count: 3, base: 1, material: "c", vbuf: 1, ibuf: 1},
	}
	rm := &renderMaterials{index: map[string]uint16{}}
	mesh, mats, err := classicEmbeddedMesh(blocks, em, draws, rm)
	if err != nil {
		t.Fatalf("classicEmbeddedMesh: %v", err)
	}
	if len(mesh.Vertices) != 8 {
		t.Fatalf("vertices = %d, want 8 (4 per buffer)", len(mesh.Vertices))
	}
	if got := mesh.Vertices[4]; got != (source2.Vec3{10, 0, 0}) {
		t.Errorf("first vertex of buffer 1 = %v, want (10,0,0)", got)
	}
	if len(mesh.UVs) != 8 || mesh.UVs[4] != (source2.Vec2{0, 0.75}) {
		t.Errorf("UVs = %v, want 8 entries with UVs[4] = (0,0.75)", mesh.UVs)
	}
	wantTris := []source2.Triangle{{0, 1, 2}, {0, 2, 3}, {4, 5, 6}, {5, 6, 7}}
	if len(mesh.Triangles) != len(wantTris) {
		t.Fatalf("triangles = %v, want %v", mesh.Triangles, wantTris)
	}
	for i := range wantTris {
		if mesh.Triangles[i] != wantTris[i] {
			t.Errorf("triangle %d = %v, want %v", i, mesh.Triangles[i], wantTris[i])
		}
	}
	wantMats := []string{"a", "a", "b", "c"}
	for i, m := range mats {
		if rm.table[m] != wantMats[i] {
			t.Errorf("triangle %d material = %q, want %q", i, rm.table[m], wantMats[i])
		}
	}
}

// TestClassicMeshBufferHandlesAreChecked rejects a draw call naming a buffer
// the block does not hold, and an index that falls outside its vertex buffer
// once the base vertex is added.
func TestClassicMeshBufferHandlesAreChecked(t *testing.T) {
	verts := []vbibSpec{posUVBuffer(0, 0), posUVBuffer(10, 0)}
	idxs := []vbibSpec{
		{count: 3, size: 2, data: u16Bytes(0, 1, 2)},
		{count: 3, size: 2, data: u16Bytes(0, 1, 2)},
	}
	blocks := []source2.Block{{Type: "DATA", Data: buildClassicVBIB(verts, idxs)}}
	em := map[string]any{"vbib_block": 0}
	cases := map[string]drawCall{
		"vertex buffer out of range": {count: 3, material: "a", vbuf: 2, ibuf: 0},
		"index buffer out of range":  {count: 3, material: "a", vbuf: 0, ibuf: 2},
		"base vertex past the end":   {count: 3, material: "a", base: 3, vbuf: 1, ibuf: 1},
	}
	for name, d := range cases {
		t.Run(name, func(t *testing.T) {
			rm := &renderMaterials{index: map[string]uint16{}}
			if _, _, err := classicEmbeddedMesh(blocks, em, []drawCall{d}, rm); err == nil {
				t.Errorf("no error for %s", name)
			}
		})
	}
}
