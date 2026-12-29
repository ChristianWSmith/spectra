package mappack

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"strings"

	"github.com/ChristianWSmith/spectra/internal/atomicfile"
	"github.com/ChristianWSmith/spectra/internal/source2"
)

// dxgiR32G32B32Float is the DXGI format of a float32 x3 position.
const dxgiR32G32B32Float = 6

// ExtractRenderGeometry reads a map's render geometry (the worldnodes render
// models, which hold the textured world) from the local CS2 install and writes
// it to outDir/<map>.render in the worldcol mesh format, with positions in map
// space. The map's door entities are written beside it to outDir/<map>.doors
// (the door artifact: each door's closed pose and its own geometry) — see
// render_policy.go for why doors are not part of the static world. cs2Dir is
// the install's game/csgo directory (the one holding maps/).
func ExtractRenderGeometry(cs2Dir, mapName, outDir string) (string, int, error) {
	if !MapAllowed(cs2Dir, mapName) {
		return "", 0, fmt.Errorf("render: %s is not a supported map", mapName)
	}
	mv, err := openVPK(filepath.Join(cs2Dir, "maps", mapName+".vpk"))
	if err != nil {
		return "", 0, fmt.Errorf("render: %w", err)
	}
	defer mv.close()
	// Shared content (props under models/) lives in the common archive.
	shared, err := openVPK(filepath.Join(cs2Dir, "pak01_dir.vpk"))
	if err != nil {
		return "", 0, fmt.Errorf("render: shared content: %w", err)
	}
	defer shared.close()
	v := chainedVPK{mv, shared}
	sw, err := buildStaticWorld(mv, v, mapName)
	if err != nil {
		return "", 0, err
	}
	all, allMats, labels, models := sw.meshes, sw.mats, sw.labels, sw.models
	children := sw.children
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return "", 0, err
	}
	out := filepath.Join(outDir, mapName+".render")
	tmp := out + ".tmp"
	f, err := os.Create(tmp)
	if err != nil {
		return "", 0, err
	}
	if err := source2.WriteMeshes(f, all); err != nil {
		f.Close()
		_ = os.Remove(tmp) // best-effort cleanup; the original error is returned
		return "", 0, err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmp) // best-effort cleanup; the original error is returned
		return "", 0, err
	}
	if err := atomicfile.Rename(tmp, out); err != nil {
		_ = os.Remove(tmp)
		return "", 0, err
	}
	if err := writeMaterials(out+".mats", sw.table, allMats, labels); err != nil {
		return "", 0, err
	}
	// The moved geometry: door entities leave the static world above and
	// land in their own artifact beside it (<map>.doors), each door at its
	// closed lump pose. A map with no doors writes no file — absence is the
	// "no doors on this map" answer, not an error.
	if err := writeDoorArtifact(v, outDir, mapName, children); err != nil {
		return "", 0, err
	}
	return out, models, nil
}

// staticWorld is the static render world of one map as the extraction builds
// it: the meshes WITH UV0 (the .render file drops the UVs), the per-triangle
// material ids, the material name table, the per-material labels and
// declarations, and the manifest children the door routing reads. The render
// writer and the in-memory LoadRenderWorld share it, so both see exactly the
// same geometry.
type staticWorld struct {
	meshes   []source2.Mesh
	mats     [][]uint16
	table    []string
	labels   []uint8
	decls    []*materialDecl
	children []any
	models   int
}

// buildStaticWorld runs the static-world extraction for one map over the
// chained archives v (mv is the map's own archive, read for the world and
// node resources).
func buildStaticWorld(mv *vpk, v resourceReader, mapName string) (*staticWorld, error) {
	mapData, found, err := mv.read("maps/" + mapName + ".vmap_c")
	if err != nil || !found {
		return nil, fmt.Errorf("render: map resource: found=%v err=%v", found, err)
	}
	blocks, err := source2.ParseResource(mapData)
	if err != nil {
		return nil, fmt.Errorf("render: %w", err)
	}
	red2, ok := source2.FindBlock(blocks, "RED2")
	if !ok {
		return nil, fmt.Errorf("render: %s has no manifest block", mapName)
	}
	manifest, err := source2.Decode(red2)
	if err != nil {
		return nil, fmt.Errorf("render: manifest: %w", err)
	}
	root, _ := manifest.Root.(map[string]any)
	children, _ := root["m_ChildResourceList"].([]any)
	rm := &renderMaterials{index: map[string]uint16{}}
	// The world resource names the world nodes; each node file places its models.
	nodes, err := worldNodePaths(mv, mapName)
	if err != nil {
		return nil, fmt.Errorf("render: %w", err)
	}
	all, allMats, wst, err := worldNodeGeometry(v, mapName, nodes, rm)
	if err != nil {
		return nil, fmt.Errorf("render: %w", err)
	}
	models := wst.SceneObjects + wst.Aggregates
	pm, pmats, _, err := placedMeshes(v, mapName, children, rm)
	if err != nil {
		return nil, fmt.Errorf("render: %w", err)
	}
	all = append(all, pm...)
	allMats = append(allMats, pmats...)
	// Declarations are read once per distinct material; from them and the
	// pre-drop geometry the composed-coverage label of every material is
	// computed (render_alpha.go). Option A's declaration rule takes
	// precedence, and a material the label calls clear drops like a
	// declaration drop.
	decls := materialDecls(rm.table, v)
	labels := materialLabels(rm.table, decls, all, allMats, v)
	skip := make([]bool, len(rm.table))
	for i := range skip {
		skip[i] = skipByDecl(decls[i], rm.table[i]) || labels[i] == labelClear
	}
	// The .render.mats sidecar below records rm.table in full: the material
	// table is complete at this point (every draw call registered its name
	// while the meshes were built), and only the triangle lists shrink in
	// the drop.
	all, allMats = dropSkippedMaterials(all, allMats, skip)
	if len(all) == 0 {
		return nil, fmt.Errorf("render: %s has no render meshes", mapName)
	}
	return &staticWorld{meshes: all, mats: allMats, table: rm.table, labels: labels, decls: decls, children: children, models: models}, nil
}

// writeDoorArtifact extracts a map's door entities into outDir/<map>.doors
// (the source2 door-artifact format). The material policy is the static
// one — declarations first, then the composed-coverage label — computed over
// the DOORS' geometry alone, so the static .render and its labels are
// exactly what they were with doors excluded.
func writeDoorArtifact(v resourceReader, outDir, mapName string, manifestChildren []any) error {
	doors, drm, err := doorMeshes(v, manifestChildren)
	if err != nil {
		return fmt.Errorf("render: doors: %w", err)
	}
	if len(doors) == 0 {
		return nil
	}
	var all []source2.Mesh
	var allMats [][]uint16
	for _, d := range doors {
		all = append(all, d.meshes...)
		allMats = append(allMats, d.mats...)
	}
	decls := materialDecls(drm.table, v)
	labels := materialLabels(drm.table, decls, all, allMats, v)
	skip := make([]bool, len(drm.table))
	for i := range skip {
		skip[i] = skipByDecl(decls[i], drm.table[i]) || labels[i] == labelClear
	}
	geom := make([]source2.DoorGeom, 0, len(doors))
	for _, d := range doors {
		d.meshes, d.mats = dropSkippedMaterials(d.meshes, d.mats, skip)
		geom = append(geom, source2.DoorGeom{
			Class: d.class, Model: d.model, Origin: d.origin, Angles: d.angles,
			Meshes: d.meshes,
		})
	}
	path := filepath.Join(outDir, mapName+".doors")
	tmp := path + ".tmp"
	f, err := os.Create(tmp)
	if err != nil {
		return err
	}
	if err := source2.WriteDoors(f, geom); err != nil {
		f.Close()
		_ = os.Remove(tmp) // best-effort cleanup; the original error is returned
		return err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmp) // best-effort cleanup; the original error is returned
		return err
	}
	if err := atomicfile.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

// drawCall is one range of a render model's index buffer, with its material.
type drawCall struct {
	start, count, base int
	material           string
	vbuf, ibuf         int // vertex and index buffer handles (hBuffer)
}

// renderMaterials is the table of material names and each triangle's material.
type renderMaterials struct {
	table []string
	index map[string]uint16
}

func (rm *renderMaterials) id(name string) uint16 {
	if i, ok := rm.index[name]; ok {
		return i
	}
	rm.table = append(rm.table, name)
	rm.index[name] = uint16(len(rm.table) - 1)
	return rm.index[name]
}

// renderModelMeshes decodes the embedded meshes of one render model, with each
// triangle's material id, from the model's CTRL and MDAT blocks.
func renderModelMeshes(v resourceReader, name string, rm *renderMaterials) ([]source2.Mesh, [][]uint16, error) {
	ms, mats, _, err := renderModelParts(v, name, rm)
	return ms, mats, err
}

// renderModelParts is renderModelMeshes with each embedded mesh's draw calls.
func renderModelParts(v resourceReader, name string, rm *renderMaterials) ([]source2.Mesh, [][]uint16, [][]drawCall, error) {
	data, found, err := v.read(name + "_c")
	if err != nil || !found {
		return nil, nil, nil, fmt.Errorf("read: found=%v err=%v", found, err)
	}
	blocks, err := source2.ParseResource(data)
	if err != nil {
		return nil, nil, nil, err
	}
	ctrlB, ok := source2.FindBlock(blocks, "CTRL")
	if !ok {
		return nil, nil, nil, errors.New("no CTRL block")
	}
	kv, err := source2.Decode(ctrlB)
	if err != nil {
		return nil, nil, nil, err
	}
	root, _ := kv.Root.(map[string]any)
	emb, _ := root["embedded_meshes"].([]any)
	// A model with several embedded meshes holds its levels of detail. The
	// highest detail (lowest mesh index) is the one that is drawn up close, so it
	// is the one kept.
	keep := lowestLOD(emb)
	var out []source2.Mesh
	var mats [][]uint16
	var draws [][]drawCall
	for _, mi := range keep {
		em, _ := emb[mi].(map[string]any)
		block := kvInt(em["m_nDataBlock"])
		if _, classic := em["data_block"]; classic {
			block = kvInt(em["data_block"])
		}
		dc, err := drawCallsOfBlock(blocks, block)
		if err != nil {
			return nil, nil, nil, err
		}
		m, tm, err := embeddedMesh(blocks, em, dc, rm)
		if err != nil {
			return nil, nil, nil, err
		}
		out = append(out, m)
		mats = append(mats, tm)
		draws = append(draws, dc)
	}
	return out, mats, draws, nil
}

// lowestLOD returns the indices of the embedded meshes to keep: all of them when
// there is one, else the ones with the lowest mesh index.
func lowestLOD(emb []any) []int {
	if len(emb) <= 1 {
		var out []int
		for i := range emb {
			out = append(out, i)
		}
		return out
	}
	idx := func(e any) int {
		em, _ := e.(map[string]any)
		if _, ok := em["m_nMeshIndex"]; ok {
			return kvInt(em["m_nMeshIndex"])
		}
		return kvInt(em["mesh_index"])
	}
	lowest := idx(emb[0])
	for _, e := range emb[1:] {
		if x := idx(e); x < lowest {
			lowest = x
		}
	}
	var out []int
	for i, e := range emb {
		if idx(e) == lowest {
			out = append(out, i)
		}
	}
	return out
}

// drawCallsOfBlock returns the draw calls of one MDAT block, flattened over its
// scene objects.
func drawCallsOfBlock(blocks []source2.Block, block int) ([]drawCall, error) {
	if block < 0 || block >= len(blocks) || blocks[block].Type != "MDAT" {
		return nil, fmt.Errorf("data block %d is not an MDAT block", block)
	}
	kv, err := source2.Decode(blocks[block].Data)
	if err != nil {
		return nil, err
	}
	root, _ := kv.Root.(map[string]any)
	objs, _ := root["m_sceneObjects"].([]any)
	var out []drawCall
	for _, o := range objs {
		om, _ := o.(map[string]any)
		out = append(out, drawCallsOf(om)...)
	}
	return out, nil
}

// drawCallsOf reads one scene object's draw calls.
func drawCallsOf(om map[string]any) []drawCall {
	dcs, _ := om["m_drawCalls"].([]any)
	var list []drawCall
	for _, d := range dcs {
		dm, _ := d.(map[string]any)
		vbuf, ibuf := 0, 0
		if vbs, ok := dm["m_vertexBuffers"].([]any); ok && len(vbs) > 0 {
			vb, _ := vbs[0].(map[string]any)
			vbuf = kvInt(vb["m_hBuffer"])
		}
		if ib, ok := dm["m_indexBuffer"].(map[string]any); ok {
			ibuf = kvInt(ib["m_hBuffer"])
		}
		list = append(list, drawCall{
			start:    kvInt(dm["m_nStartIndex"]),
			count:    kvInt(dm["m_nIndexCount"]),
			base:     kvInt(dm["m_nBaseVertex"]),
			material: fmt.Sprint(dm["m_material"]),
			vbuf:     vbuf,
			ibuf:     ibuf,
		})
	}
	return list
}

func embeddedMesh(blocks []source2.Block, em map[string]any, draws []drawCall, rm *renderMaterials) (source2.Mesh, []uint16, error) {
	if _, classic := em["vbib_block"]; classic {
		return classicEmbeddedMesh(blocks, em, draws, rm)
	}
	vbs, _ := em["m_vertexBuffers"].([]any)
	ibs, _ := em["m_indexBuffers"].([]any)
	if len(vbs) == 0 || len(ibs) == 0 {
		return source2.Mesh{}, nil, errors.New("embedded mesh without vertex or index buffers")
	}
	// The position buffer is the first vertex buffer with a POSITION field.
	// The texture coordinates (UV0) come from the buffer holding a TEXCOORD
	// field — on the world meshes, the same buffer.
	var posBuf, uvBuf map[string]any
	var posOff, uvOff, uvFmt int
	for _, b := range vbs {
		bm, _ := b.(map[string]any)
		fields, _ := bm["m_inputLayoutFields"].([]any)
		for _, f := range fields {
			fm, _ := f.(map[string]any)
			switch fmt.Sprint(fm["m_pSemanticName"]) {
			case "POSITION":
				if posBuf == nil && kvInt(fm["m_nSlot"]) == 0 {
					if kvInt(fm["m_Format"]) != dxgiR32G32B32Float {
						return source2.Mesh{}, nil, fmt.Errorf("POSITION format %d not supported", kvInt(fm["m_Format"]))
					}
					posBuf, posOff = bm, kvInt(fm["m_nOffset"])
				}
			case "TEXCOORD":
				if uvBuf == nil && kvInt(fm["m_nSlot"]) == 0 {
					uvBuf, uvOff, uvFmt = bm, kvInt(fm["m_nOffset"]), kvInt(fm["m_Format"])
				}
			}
		}
	}
	if posBuf == nil {
		return source2.Mesh{}, nil, errors.New("no POSITION buffer")
	}
	vraw, err := decodeBuffer(blocks, posBuf, true)
	if err != nil {
		return source2.Mesh{}, nil, fmt.Errorf("vertices: %w", err)
	}
	ib, _ := ibs[0].(map[string]any)
	iraw, err := decodeBuffer(blocks, ib, false)
	if err != nil {
		return source2.Mesh{}, nil, fmt.Errorf("indices: %w", err)
	}
	uvs := bufferUV0(blocks, posBuf, uvBuf, uvOff, uvFmt, vraw)
	return buildMesh(vraw, kvInt(posBuf["m_nElementSizeInBytes"]), posOff, kvInt(posBuf["m_nElementCount"]),
		uvs, iraw, kvInt(ib["m_nElementSizeInBytes"]), kvInt(ib["m_nElementCount"]), draws, rm)
}

// bufferUV0 extracts UV0 from the buffer holding the TEXCOORD field: the
// position buffer's bytes when it is the same buffer (the common case),
// a separate decode otherwise. Missing or unsupported TEXCOORD yields nil —
// the mesh's alpha materials then fall to the unknown bucket (no UVs to
// compose with), never to a misread coordinate.
func bufferUV0(blocks []source2.Block, posBuf, uvBuf map[string]any, uvOff, uvFmt int, vraw []byte) []source2.Vec2 {
	if uvBuf == nil {
		return nil
	}
	uvRaw, uvSize, uvCount := vraw, kvInt(posBuf["m_nElementSizeInBytes"]), kvInt(posBuf["m_nElementCount"])
	if kvInt(uvBuf["m_nBlockIndex"]) != kvInt(posBuf["m_nBlockIndex"]) ||
		kvInt(uvBuf["m_nElementSizeInBytes"]) != kvInt(posBuf["m_nElementSizeInBytes"]) {
		b, err := decodeBuffer(blocks, uvBuf, true)
		if err != nil {
			return nil
		}
		uvRaw, uvSize, uvCount = b, kvInt(uvBuf["m_nElementSizeInBytes"]), kvInt(uvBuf["m_nElementCount"])
	}
	return decodeUV0(uvRaw, uvSize, uvOff, uvCount, uvFmt)
}

// DXGI texture-coordinate formats the UV0 reader accepts (dxgiformat.h,
// verified against DirectX-Headers): R32G32_FLOAT is CS2's world/model UV0
// layout (observed on every probed worldnode mesh); the 16-bit forms are
// accepted defensively. Any other TEXCOORD format returns nil.
const (
	dxgiR32G32Float = 16 // 2×float32
	dxgiR16G16Float = 34 // 2×float16
	dxgiR16G16UNorm = 35 // 2×uint16, normalized
	dxgiR16G16SNorm = 37 // 2×int16, signed normalized (the prop models' UV0)
)

// decodeUV0 reads per-vertex texture coordinates from a vertex buffer's raw
// bytes at the TEXCOORD field's offset.
func decodeUV0(raw []byte, elemSize, off, count, format int) []source2.Vec2 {
	var step int
	switch format {
	case dxgiR32G32Float:
		step = 8
	case dxgiR16G16Float, dxgiR16G16UNorm, dxgiR16G16SNorm:
		step = 4
	default:
		return nil
	}
	if count <= 0 || elemSize < step || off < 0 || off+step > elemSize || len(raw) < count*elemSize {
		return nil
	}
	out := make([]source2.Vec2, count)
	for i := 0; i < count; i++ {
		o := i*elemSize + off
		switch format {
		case dxgiR32G32Float:
			out[i] = source2.Vec2{f32le(raw[o:]), f32le(raw[o+4:])}
		case dxgiR16G16Float:
			out[i] = source2.Vec2{f16to32le(raw[o], raw[o+1]), f16to32le(raw[o+2], raw[o+3])}
		case dxgiR16G16SNorm:
			out[i] = source2.Vec2{snorm16(raw[o], raw[o+1]), snorm16(raw[o+2], raw[o+3])}
		default:
			out[i] = source2.Vec2{float32(le16(raw[o], raw[o+1])) / 65535, float32(le16(raw[o+2], raw[o+3])) / 65535}
		}
	}
	return out
}

// snorm16 is a little-endian signed-normalized half: int16 over 32767,
// clamped at -1 (the -32768 endpoint maps to -1, not slightly beyond).
func snorm16(b0, b1 byte) float32 {
	v := int16(le16(b0, b1))
	if v == -32768 {
		return -1
	}
	return float32(v) / 32767
}

func le16(b0, b1 byte) uint16 { return uint16(b0) | uint16(b1)<<8 }

// f16to32le converts a little-endian IEEE half to float32.
func f16to32le(b0, b1 byte) float32 {
	bits := uint32(b0) | uint32(b1)<<8
	sign := float32(1)
	if bits&0x8000 != 0 {
		sign = -1
		bits &^= 0x8000
	}
	exp := int(bits>>10) & 0x1f
	mant := bits & 0x3ff
	switch exp {
	case 0:
		return sign * float32(mant) * float32(math.Ldexp(1, -24))
	case 31:
		return sign * float32(math.Inf(1))
	}
	return sign * (1 + float32(mant)/1024) * float32(math.Ldexp(1, exp-15))
}

// classicEmbeddedMesh reads a mesh of the older format: its buffers are in the
// VBIB (or MBUF) block its vbib_block names. A draw call names its vertex and
// index buffers by handle (the position in the block's lists); a mesh whose
// draw calls all use buffer 0 is read as one buffer pair, and otherwise each
// pair of buffers used is read on its own and the results are joined.
func classicEmbeddedMesh(blocks []source2.Block, em map[string]any, draws []drawCall, rm *renderMaterials) (source2.Mesh, []uint16, error) {
	bi := kvInt(em["vbib_block"])
	if bi < 0 || bi >= len(blocks) {
		return source2.Mesh{}, nil, fmt.Errorf("vbib block %d out of range", bi)
	}
	verts, idxs, err := source2.ParseVBIB(blocks[bi].Data)
	if err != nil {
		return source2.Mesh{}, nil, err
	}
	if len(verts) == 0 || len(idxs) == 0 {
		return source2.Mesh{}, nil, errors.New("classic mesh without vertex or index buffers")
	}
	firstOnly := true
	for _, d := range draws {
		if d.vbuf < 0 || d.vbuf >= len(verts) {
			return source2.Mesh{}, nil, fmt.Errorf("draw call uses vertex buffer %d; the mesh has %d", d.vbuf, len(verts))
		}
		if d.ibuf < 0 || d.ibuf >= len(idxs) {
			return source2.Mesh{}, nil, fmt.Errorf("draw call uses index buffer %d; the mesh has %d", d.ibuf, len(idxs))
		}
		if d.vbuf != 0 || d.ibuf != 0 {
			firstOnly = false
		}
	}
	if firstOnly {
		return buildClassicMesh(verts[0], idxs[0], draws, rm)
	}
	return buildClassicGroups(verts, idxs, draws, rm)
}

// buildClassicMesh reads a mesh whose draw calls all use one vertex and one
// index buffer.
func buildClassicMesh(vb, ib source2.VBIBBuffer, draws []drawCall, rm *renderMaterials) (source2.Mesh, []uint16, error) {
	posOff, uvs, err := vertexPositionsAndUVs(vb)
	if err != nil {
		return source2.Mesh{}, nil, err
	}
	return buildMesh(vb.Data, vb.ElemSize, posOff, vb.Count, uvs, ib.Data, ib.ElemSize, ib.Count, draws, rm)
}

// buildClassicGroups reads a mesh whose draw calls use several buffer pairs.
// Each pair's draw calls are read against that pair, the vertices of each pair
// are appended in order, and the triangles are offset to match.
func buildClassicGroups(verts, idxs []source2.VBIBBuffer, draws []drawCall, rm *renderMaterials) (source2.Mesh, []uint16, error) {
	type bufPair struct{ v, i int }
	var order []bufPair
	groups := map[bufPair][]drawCall{}
	for _, d := range draws {
		p := bufPair{d.vbuf, d.ibuf}
		if _, ok := groups[p]; !ok {
			order = append(order, p)
		}
		groups[p] = append(groups[p], d)
	}
	var out source2.Mesh
	var tmat []uint16
	uvsKnown := true
	var uvs []source2.Vec2
	for _, p := range order {
		sub, mats, err := buildDrawRanges(verts[p.v], idxs[p.i], groups[p], rm)
		if err != nil {
			return source2.Mesh{}, nil, fmt.Errorf("vertex buffer %d with index buffer %d: %w", p.v, p.i, err)
		}
		base := int32(len(out.Vertices))
		out.Vertices = append(out.Vertices, sub.Vertices...)
		if sub.UVs == nil {
			uvsKnown = false
		}
		uvs = append(uvs, sub.UVs...)
		for _, t := range sub.Triangles {
			out.Triangles = append(out.Triangles, source2.Triangle{t[0] + base, t[1] + base, t[2] + base})
		}
		tmat = append(tmat, mats...)
	}
	if uvsKnown && len(uvs) == len(out.Vertices) {
		out.UVs = uvs
	}
	out.Min, out.Max = bounds(out.Vertices)
	return out, tmat, nil
}

// buildDrawRanges reads the draw calls of one buffer pair: each draw call's
// index range is a whole number of triangles inside the index buffer, and its
// base vertex is added to every index before the bounds check.
func buildDrawRanges(vb, ib source2.VBIBBuffer, draws []drawCall, rm *renderMaterials) (source2.Mesh, []uint16, error) {
	posOff, uvs, err := vertexPositionsAndUVs(vb)
	if err != nil {
		return source2.Mesh{}, nil, err
	}
	vsize := vb.ElemSize
	if vb.Count < 0 || vsize < posOff+12 || len(vb.Data) < vb.Count*vsize {
		return source2.Mesh{}, nil, errors.New("vertex buffer shorter than its count")
	}
	isize := ib.ElemSize
	if isize != 2 && isize != 4 {
		return source2.Mesh{}, nil, fmt.Errorf("index element size %d not supported", isize)
	}
	var out source2.Mesh
	out.Vertices = make([]source2.Vec3, vb.Count)
	for i := range out.Vertices {
		o := i*vsize + posOff
		out.Vertices[i] = source2.Vec3{f32le(vb.Data[o:]), f32le(vb.Data[o+4:]), f32le(vb.Data[o+8:])}
	}
	if uvs != nil && len(uvs) == vb.Count {
		out.UVs = uvs
	}
	var tmat []uint16
	for _, d := range draws {
		if d.start < 0 || d.count < 0 || d.start%3 != 0 || d.count%3 != 0 {
			return out, nil, fmt.Errorf("draw range %d+%d is not whole triangles", d.start, d.count)
		}
		if d.start+d.count > ib.Count || (d.start+d.count)*isize > len(ib.Data) {
			return out, nil, fmt.Errorf("draw range %d+%d outside the index buffer of %d", d.start, d.count, ib.Count)
		}
		mat := rm.id(d.material)
		for t := d.start / 3; t < (d.start+d.count)/3; t++ {
			var tri source2.Triangle
			for k := 0; k < 3; k++ {
				o := (t*3 + k) * isize
				var idx int64
				if isize == 2 {
					idx = int64(uint16(ib.Data[o]) | uint16(ib.Data[o+1])<<8)
				} else {
					idx = int64(uint32(ib.Data[o]) | uint32(ib.Data[o+1])<<8 | uint32(ib.Data[o+2])<<16 | uint32(ib.Data[o+3])<<24)
				}
				idx += int64(d.base)
				if idx < 0 || idx >= int64(vb.Count) {
					return out, nil, fmt.Errorf("index %d outside %d vertices", idx, vb.Count)
				}
				tri[k] = int32(idx)
			}
			out.Triangles = append(out.Triangles, tri)
			tmat = append(tmat, mat)
		}
	}
	out.Min, out.Max = bounds(out.Vertices)
	return out, tmat, nil
}

// vertexPositionsAndUVs finds a vertex buffer's POSITION offset and decodes its
// UV0 coordinates when it has them.
func vertexPositionsAndUVs(vb source2.VBIBBuffer) (int, []source2.Vec2, error) {
	var pos, uv *source2.VBIBAttr
	var posOff int
	for k := range vb.Attrs {
		a := vb.Attrs[k]
		if a.Name == "POSITION" && a.Slot == 0 {
			if a.Format != dxgiR32G32B32Float {
				return 0, nil, fmt.Errorf("POSITION format %d not supported", a.Format)
			}
			pos = &vb.Attrs[k]
			posOff = int(a.Offset)
		}
	}
	if pos == nil {
		return 0, nil, errors.New("classic vertex buffer without POSITION")
	}
	for k := range vb.Attrs {
		a := vb.Attrs[k]
		if a.Name == "TEXCOORD" && a.Slot == 0 {
			uv = &vb.Attrs[k]
		}
	}
	var uvs []source2.Vec2
	if uv != nil {
		uvs = decodeUV0(vb.Data, vb.ElemSize, int(uv.Offset), vb.Count, int(uv.Format))
	}
	return posOff, uvs, nil
}

// buildMesh assembles a mesh from decoded vertex positions, UV0 coordinates
// and index triples, and tags each triangle with its draw call's material,
// applying the base vertex.
func buildMesh(vraw []byte, vsize, posOff, vcount int, uvs []source2.Vec2, iraw []byte, isize, icount int, draws []drawCall, rm *renderMaterials) (source2.Mesh, []uint16, error) {
	var out source2.Mesh
	out.Vertices = make([]source2.Vec3, vcount)
	for i := 0; i < vcount; i++ {
		o := i*vsize + posOff
		out.Vertices[i] = source2.Vec3{f32le(vraw[o:]), f32le(vraw[o+4:]), f32le(vraw[o+8:])}
	}
	if uvs != nil && len(uvs) != vcount {
		uvs = nil // coordinates must index the same vertices; without them the alpha labels stay unknown
	}
	out.UVs = uvs
	if icount%3 != 0 {
		return out, nil, errors.New("index count not a multiple of 3")
	}
	out.Triangles = make([]source2.Triangle, icount/3)
	tmat := make([]uint16, icount/3)
	for _, d := range draws {
		for t := d.start / 3; t < (d.start+d.count)/3 && t < len(tmat); t++ {
			tmat[t] = rm.id(d.material)
		}
	}
	for t := range out.Triangles {
		base := 0
		for _, d := range draws {
			if t >= d.start/3 && t < (d.start+d.count)/3 {
				base = d.base
				break
			}
		}
		for k := 0; k < 3; k++ {
			o := (t*3 + k) * isize
			var idx uint32
			if isize == 2 {
				idx = uint32(iraw[o]) | uint32(iraw[o+1])<<8
			} else {
				idx = uint32(iraw[o]) | uint32(iraw[o+1])<<8 | uint32(iraw[o+2])<<16 | uint32(iraw[o+3])<<24
			}
			idx += uint32(base)
			if int(idx) >= vcount {
				return out, nil, fmt.Errorf("index %d outside %d vertices", idx, vcount)
			}
			out.Triangles[t][k] = int32(idx)
		}
	}
	out.Min, out.Max = bounds(out.Vertices)
	return out, tmat, nil
}

// decodeBuffer returns a buffer's raw bytes: decompressed when it is meshopt
// coded, the stored bytes otherwise. ZSTD-coded buffers are not supported yet.
func decodeBuffer(blocks []source2.Block, b map[string]any, vertex bool) ([]byte, error) {
	count := kvInt(b["m_nElementCount"])
	size := kvInt(b["m_nElementSizeInBytes"])
	bi := kvInt(b["m_nBlockIndex"])
	if bi < 0 || bi >= len(blocks) {
		return nil, fmt.Errorf("block index %d out of range", bi)
	}
	raw := blocks[bi].Data
	if b["m_bCompressedZSTD"] == true {
		return nil, errors.New("ZSTD-coded buffer not supported")
	}
	if b["m_bMeshoptCompressed"] != true {
		return raw, nil
	}
	if vertex {
		return source2.DecodeVertexBuffer(count, size, raw)
	}
	return source2.DecodeIndexBuffer(count, size, raw)
}

func kvInt(v any) int {
	switch x := v.(type) {
	case int64:
		return int(x)
	case uint64:
		return int(x)
	case int32:
		return int(x)
	case uint32:
		return int(x)
	case int:
		return x
	}
	return -1
}

func f32le(b []byte) float32 {
	u := uint32(b[0]) | uint32(b[1])<<8 | uint32(b[2])<<16 | uint32(b[3])<<24
	return float32frombits(u)
}

func bounds(vs []source2.Vec3) (source2.Vec3, source2.Vec3) {
	var lo, hi source2.Vec3
	if len(vs) == 0 {
		return lo, hi
	}
	lo, hi = vs[0], vs[0]
	for _, v := range vs[1:] {
		for i := 0; i < 3; i++ {
			if v[i] < lo[i] {
				lo[i] = v[i]
			}
			if v[i] > hi[i] {
				hi[i] = v[i]
			}
		}
	}
	return lo, hi
}

func float32frombits(u uint32) float32 { return math.Float32frombits(u) }

// writeMaterials writes the material sidecar: the name table with each
// material's composed-coverage label, then each mesh's triangle material ids.
// Layout (little-endian): uint32 table count, then per material uint32 name
// length, name bytes, uint8 label (labelSolid/labelClear/labelUnknown); uint32
// mesh count, then per mesh uint32 triangle count and uint16 ids.
func writeMaterials(path string, table []string, mats [][]uint16, labels []uint8) error {
	if len(labels) != len(table) {
		return fmt.Errorf("materials: %d labels for %d entries", len(labels), len(table))
	}
	tmp := path + ".tmp"
	f, err := os.Create(tmp)
	if err != nil {
		return err
	}
	w := bufio.NewWriterSize(f, 1<<20)
	put := func(v any) error { return binary.Write(w, binary.LittleEndian, v) }
	err = put(uint32(len(table)))
	for i, n := range table {
		if err == nil {
			err = put(uint32(len(n)))
		}
		if err == nil {
			_, err = w.WriteString(n)
		}
		if err == nil {
			err = put(labels[i])
		}
	}
	if err == nil {
		err = put(uint32(len(mats)))
	}
	for _, m := range mats {
		if err == nil {
			err = put(uint32(len(m)))
		}
		if err == nil {
			err = put(m)
		}
	}
	if err == nil {
		err = w.Flush()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		_ = os.Remove(tmp) // best-effort cleanup; the original error is returned
		return err
	}
	if err := atomicfile.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

// readMaterials is the reader for writeMaterials — the sidecar's format
// contract (names with labels, then the per-mesh triangle ids).
func readMaterials(path string) ([]string, [][]uint16, []uint8, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, nil, nil, err
	}
	r := bytes.NewReader(raw)
	get := func(v any) error { return binary.Read(r, binary.LittleEndian, v) }
	var count uint32
	if err := get(&count); err != nil {
		return nil, nil, nil, err
	}
	table := make([]string, count)
	labels := make([]uint8, count)
	for i := range table {
		var n uint32
		if err := get(&n); err != nil {
			return nil, nil, nil, err
		}
		name := make([]byte, n)
		if _, err := io.ReadFull(r, name); err != nil {
			return nil, nil, nil, err
		}
		table[i] = string(name)
		if err := get(&labels[i]); err != nil {
			return nil, nil, nil, err
		}
	}
	var meshes uint32
	if err := get(&meshes); err != nil {
		return nil, nil, nil, err
	}
	mats := make([][]uint16, meshes)
	for i := range mats {
		var n uint32
		if err := get(&n); err != nil {
			return nil, nil, nil, err
		}
		ids := make([]uint16, n)
		if err := get(ids); err != nil {
			return nil, nil, nil, err
		}
		mats[i] = ids
	}
	return table, mats, labels, nil
}

// worldNodePaths returns the world node files a map's world resource names: each
// prefix (backslashes, no extension) becomes <prefix>.vwnod.
func worldNodePaths(mv *vpk, mapName string) ([]string, error) {
	data, found, err := mv.read("maps/" + mapName + "/world.vwrld_c")
	if err != nil || !found {
		return nil, fmt.Errorf("world.vwrld: found=%v err=%v", found, err)
	}
	blocks, err := source2.ParseResource(data)
	if err != nil {
		return nil, err
	}
	d, ok := source2.FindBlock(blocks, "DATA")
	if !ok {
		return nil, errors.New("world.vwrld: no DATA")
	}
	kv, err := source2.Decode(d)
	if err != nil {
		return nil, err
	}
	root, _ := kv.Root.(map[string]any)
	nodes, _ := root["m_worldNodes"].([]any)
	var out []string
	for _, n := range nodes {
		nm, _ := n.(map[string]any)
		prefix := strings.ReplaceAll(fmt.Sprint(nm["m_worldNodePrefix"]), "\\", "/")
		if prefix == "" {
			continue
		}
		out = append(out, prefix+".vwnod")
	}
	if len(out) == 0 {
		return nil, errors.New("world.vwrld names no world nodes")
	}
	return out, nil
}

// materialDecls reads each distinct material's compiled declarations once
// per map extraction — the decodes are cached by name (the same in-run
// caching occlusionSkips had), and an undecodable material (nil decl) falls
// back to the name list. The full probe over a map's materials costs under
// 0.5 s over cached VPK indexes (FINDINGS.md §5, "Cost").
func materialDecls(table []string, v resourceReader) []*materialDecl {
	decls := make([]*materialDecl, len(table))
	cache := make(map[string]*materialDecl, len(table))
	for i, name := range table {
		d, ok := cache[name]
		if !ok {
			d = readMaterialDecl(v, name)
			cache[name] = d
		}
		decls[i] = d
	}
	return decls
}

// dropSkippedMaterials removes the triangles whose material is left out of
// the render geometry (skip, indexed by material id), and their material ids
// with them.
func dropSkippedMaterials(ms []source2.Mesh, mats [][]uint16, skip []bool) ([]source2.Mesh, [][]uint16) {
	for i := range ms {
		var keep []source2.Triangle
		var keepMats []uint16
		for t, tr := range ms[i].Triangles {
			if !skip[mats[i][t]] {
				keep = append(keep, tr)
				keepMats = append(keepMats, mats[i][t])
			}
		}
		ms[i].Triangles = keep
		mats[i] = keepMats
	}
	return ms, mats
}
