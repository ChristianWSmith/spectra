package mappack

// The uncut render geometry of one map, held in memory: every triangle the
// game draws, with its corners' positions, UV0, vertex colour and blend
// attribute, its material, its object and the object's tint. This is the
// research exporter's orthographic base (tools/game-tools.patch: ortho.go and
// ortho_build.go) without its statistics, JSON files and density report, and
// with the arrays kept in memory instead of written. Nothing is culled except
// the tools materials, which radar/materials.py load() drops too.
//
// It reads through the production readers (embedded meshes, placement, the
// declaration reader and the composed-coverage labels) and differs only in
// what it keeps: the COLOR/0 and TEXCOORD/4 attributes, and no skip rule.

import (
	"errors"
	"fmt"
	"math"
	"path/filepath"
	"strings"

	"github.com/ChristianWSmith/spectra/internal/source2"
)

// Per-triangle flag bits. The first eight are the exporter's flag.u8.
const (
	tileFlagSkipByDecl  = 1   // the app's skipByDecl would drop it
	tileFlagLabelClear  = 2   // the app's composed-coverage label is clear
	tileFlagExcluded    = 4   // an entity class the app leaves out of the static world
	tileFlagDoor        = 8   // a door entity
	tileFlagOverlay     = 16  // overlay or decal (static overlay shader, or an overlay render order)
	tileFlagTools       = 32  // tools material (nodraw, clip, skip, ...): never drawn, not kept
	tileFlagTranslucent = 64  // F_TRANSLUCENT declared
	tileFlagAlphaTested = 128 // F_ALPHA_TEST declared
)

// tileGeometry is a map's kept triangles as parallel arrays, in the
// exporter's order without the tools triangles. Triangle t owns Pos[9t:9t+9],
// UV[6t:6t+6], Col[12t:12t+12], Blend[12t:12t+12] and Tint[3t:3t+3].
// Memory: 96 bytes per triangle (36 position, 24 UV, 12 colour, 12 blend,
// 4 material, 4 object, 1 flag, 3 tint).
type tileGeometry struct {
	Pos   []float32 // three corners, x y z each (world units)
	UV    []float32 // three corners, u v of UV0 (NaN where the mesh has no UV)
	Col   []uint8   // three corners, RGBA vertex colour (opaque white when absent; plants 255)
	Blend []uint8   // three corners, RGBA blend attribute (zero when absent)
	Mat   []int32   // index into tileBase.Mats
	Obj   []int32   // object index (the object's tint is Tint)
	Flag  []uint8   // tile flag bits above
	Tint  []uint8   // the object's own paint, RGB 0..255
}

// tileBase is one map's render geometry and the materials it refers to.
type tileBase struct {
	Geo  tileGeometry
	Mats []vmatParams
	// Holes and Clear say, per material, whether any of its triangles is
	// alpha tested, or translucent or overlay. Counted over every triangle,
	// tools included, as radar/materials.py load() counts them.
	Holes, Clear []bool

	v     resourceReader
	files []*vpk // the archives v reads from; Close releases them
}

// Close releases the archives the base reads its textures from.
func (b *tileBase) Close() {
	for _, f := range b.files {
		f.close()
	}
	b.files = nil
}

// tilePiece is one world-space mesh with its object and attribute arrays.
type tilePiece struct {
	m       source2.Mesh
	mats    []uint16
	col     [][4]uint8
	blend   [][4]uint8
	obj     int32
	objFlag uint8
}

// tileRaw is one embedded mesh of a model (its highest level of detail) with
// its per-vertex attributes and draw calls.
type tileRaw struct {
	m     source2.Mesh
	mats  []uint16
	col   [][4]uint8
	blend [][4]uint8
	draws []drawCall
}

// tileBuilder holds the state of one build.
type tileBuilder struct {
	v       resourceReader
	rm      *renderMaterials
	tints   [][3]uint8 // per object: its own paint, see tileObjectTint
	pieces  []tilePiece
	cache   map[string][]tileRaw // per model name, read once
	cacheOK map[string]bool
}

// tileField is one vertex-layout field found in a vertex buffer.
type tileField struct {
	buf map[string]any
	off int
	fmt int
}

// buildTileBase reads one map's uncut render geometry from the install under
// cs2Dir. The map must be a competitive map (the research rule: hostage
// maps too, held to the same name pattern).
func buildTileBase(cs2Dir, mapName string) (out *tileBase, err error) {
	if !IsMapName("de_"+strings.TrimPrefix(strings.TrimPrefix(mapName, "cs_"), "de_")) || !mapVPKPresent(cs2Dir, mapName) {
		return nil, fmt.Errorf("tile geometry: %s is not a supported map", mapName)
	}
	mv, err := openVPK(filepath.Join(cs2Dir, "maps", mapName+".vpk"))
	if err != nil {
		return nil, fmt.Errorf("tile geometry: %w", err)
	}
	shared, err := openVPK(filepath.Join(cs2Dir, "pak01_dir.vpk"))
	if err != nil {
		mv.close()
		return nil, fmt.Errorf("tile geometry: shared content: %w", err)
	}
	// The archives stay open for the textures of the table; on failure they close here.
	defer func() {
		if err != nil {
			mv.close()
			shared.close()
		}
	}()
	v := chainedVPK{mv, shared}

	mapData, found, err := mv.read("maps/" + mapName + ".vmap_c")
	if err != nil || !found {
		return nil, fmt.Errorf("tile geometry: map resource: found=%v err=%v", found, err)
	}
	blocks, err := source2.ParseResource(mapData)
	if err != nil {
		return nil, err
	}
	red2, ok := source2.FindBlock(blocks, "RED2")
	if !ok {
		return nil, fmt.Errorf("tile geometry: %s has no manifest block", mapName)
	}
	manifest, err := source2.Decode(red2)
	if err != nil {
		return nil, err
	}
	root, _ := manifest.Root.(map[string]any)
	children, _ := root["m_ChildResourceList"].([]any)
	nodes, err := worldNodePaths(mv, mapName)
	if err != nil {
		return nil, err
	}

	b := &tileBuilder{
		v: v, rm: &renderMaterials{index: map[string]uint16{}},
		cache: map[string][]tileRaw{}, cacheOK: map[string]bool{},
	}
	for _, n := range nodes {
		if err := b.addWorldNode(n); err != nil {
			return nil, fmt.Errorf("tile geometry: %w", err)
		}
	}
	if err := b.addEntities(children); err != nil {
		return nil, fmt.Errorf("tile geometry: entities: %w", err)
	}

	table := b.rm.table
	decls := materialDecls(table, v)
	mats := make([]vmatParams, len(table))
	for i, name := range table {
		mats[i] = readVmat(v, name)
	}

	matFlag, leaf := b.materialFlags(table, decls, mats)
	// Paint applies to every material but plants, overlays and effects (radar/materials.py load()).
	solid := make([]bool, len(table))
	for i := range mats {
		switch mats[i].Shader {
		case "csgo_foliage", "csgo_static_overlay", "csgo_effects":
		default:
			solid[i] = true
		}
	}

	out = &tileBase{Mats: mats, Holes: make([]bool, len(table)), Clear: make([]bool, len(table)), v: v, files: []*vpk{mv, shared}}
	out.Geo = b.emit(matFlag, leaf, solid, out.Holes, out.Clear)
	b.pieces = nil
	return out, nil
}

// materialFlags computes each material's flag bits (the exporter's matFlag)
// and whether it is a plant. The composed-coverage labels are computed over
// the whole base, which is released when this returns.
func (b *tileBuilder) materialFlags(table []string, decls []*materialDecl, mats []vmatParams) (matFlag []uint8, leaf []bool) {
	meshes := make([]source2.Mesh, len(b.pieces))
	pmats := make([][]uint16, len(b.pieces))
	for i := range b.pieces {
		meshes[i] = b.pieces[i].m
		pmats[i] = b.pieces[i].mats
	}
	labels := materialLabels(table, decls, meshes, pmats, b.v)
	matFlag = make([]uint8, len(table))
	leaf = make([]bool, len(table))
	for i, name := range table {
		var f uint8
		d := decls[i]
		if skipByDecl(d, name) {
			f |= tileFlagSkipByDecl
		}
		if labels[i] == labelClear {
			f |= tileFlagLabelClear
		}
		if isToolsMaterial(name) {
			f |= tileFlagTools
		}
		if mats[i].Shader == "csgo_static_overlay" {
			f |= tileFlagOverlay
		}
		if (d != nil && d.flags["F_TRANSLUCENT"]) || mats[i].Ints["F_TRANSLUCENT"] != 0 {
			f |= tileFlagTranslucent
		}
		if (d != nil && d.flags["F_ALPHA_TEST"]) || mats[i].Ints["F_ALPHA_TEST"] != 0 {
			f |= tileFlagAlphaTested
		}
		matFlag[i] = f
		leaf[i] = mats[i].Shader == "csgo_foliage"
	}
	return matFlag, leaf
}

// emit writes the kept triangles into the arrays, allocated once at their
// final size. holes and clear are set over every triangle, tools included.
// Plant materials keep their colour at 255: their colour attribute is wind
// strength there, not a colour (radar/materials.py load()).
func (b *tileBuilder) emit(matFlag []uint8, leaf, solid []bool, holes, clear []bool) tileGeometry {
	n := 0
	for pi := range b.pieces {
		p := &b.pieces[pi]
		for _, mid := range p.mats {
			if (p.objFlag|matFlag[mid])&tileFlagTools == 0 {
				n++
			}
		}
	}
	g := tileGeometry{
		Pos: make([]float32, 9*n), UV: make([]float32, 6*n), Col: make([]uint8, 12*n), Blend: make([]uint8, 12*n),
		Mat: make([]int32, n), Obj: make([]int32, n), Flag: make([]uint8, n), Tint: make([]uint8, 3*n),
	}
	nan := float32(math.NaN())
	k := 0
	for pi := range b.pieces {
		p := &b.pieces[pi]
		for t, tri := range p.m.Triangles {
			mid := int(p.mats[t])
			fl := p.objFlag | matFlag[mid]
			if fl&tileFlagAlphaTested != 0 {
				holes[mid] = true
			}
			if fl&(tileFlagTranslucent|tileFlagOverlay) != 0 {
				clear[mid] = true
			}
			if fl&tileFlagTools != 0 {
				continue
			}
			for c := 0; c < 3; c++ {
				vi := tri[c]
				vtx := p.m.Vertices[vi]
				copy(g.Pos[9*k+3*c:], vtx[:])
				if p.m.UVs != nil {
					u := p.m.UVs[vi]
					g.UV[6*k+2*c], g.UV[6*k+2*c+1] = u[0], u[1]
				} else {
					g.UV[6*k+2*c], g.UV[6*k+2*c+1] = nan, nan
				}
				dst := g.Col[12*k+4*c : 12*k+4*c+4]
				switch {
				case leaf[mid]:
					dst[0], dst[1], dst[2], dst[3] = 255, 255, 255, 255
				case p.col != nil:
					copy(dst, p.col[vi][:])
				default:
					dst[0], dst[1], dst[2], dst[3] = 255, 255, 255, 255
				}
				if p.blend != nil {
					copy(g.Blend[12*k+4*c:], p.blend[vi][:])
				}
			}
			if solid[mid] {
				tilePaint(g.Col[12*k : 12*k+12])
			}
			g.Mat[k] = int32(mid)
			g.Obj[k] = p.obj
			g.Flag[k] = fl
			copy(g.Tint[3*k:], b.tints[p.obj][:])
			k++
		}
	}
	return g
}

// tileObjectTint is an object's own paint as radar/materials.py load() takes
// it: the RGB of its tint, [1 1 1] when it has none; a tint with any channel
// above 1 is written 0..255 and is divided by 255; then clipped to 0..1 and
// rounded to bytes (half to even, as numpy rounds).
func tileObjectTint(t *[4]float64) [3]uint8 {
	c := [3]float64{1, 1, 1}
	if t != nil {
		c = [3]float64{t[0], t[1], t[2]}
	}
	if math.Max(c[0], math.Max(c[1], c[2])) > 1 {
		for i := range c {
			c[i] /= 255
		}
	}
	var out [3]uint8
	for i, x := range c {
		x = math.Min(1, math.Max(0, x))
		out[i] = uint8(math.RoundToEven(x * 255))
	}
	return out
}

// addObject registers an object id; its tint is kept for every triangle.
func (b *tileBuilder) addObject(tint *[4]float64) int32 {
	b.tints = append(b.tints, tileObjectTint(tint))
	return int32(len(b.tints) - 1)
}

// tintOf reads a render tint [r g b a] (0..1 or 0..255 floats).
func tintOf(v any) *[4]float64 {
	l, ok := v.([]any)
	if !ok || len(l) < 3 {
		return nil
	}
	var t [4]float64
	t[3] = 1
	for i := 0; i < len(l) && i < 4; i++ {
		t[i] = entityNumber(l[i])
	}
	return &t
}

// tileEmbedded reads one embedded mesh of a modern (MDAT) model: the same
// position, index and UV0 reads as embeddedMesh, plus COLOR/0 and TEXCOORD/4
// (the blend attribute). UV0 is TEXCOORD semantic index 0 exactly.
func tileEmbedded(blocks []source2.Block, em map[string]any, draws []drawCall, rm *renderMaterials) (tileRaw, error) {
	if _, classic := em["vbib_block"]; classic {
		return tileClassicEmbedded(blocks, em, draws, rm)
	}
	vbs, _ := em["m_vertexBuffers"].([]any)
	ibs, _ := em["m_indexBuffers"].([]any)
	if len(vbs) == 0 || len(ibs) == 0 {
		return tileRaw{}, errors.New("embedded mesh without vertex or index buffers")
	}
	var pos, uv, col, blend *tileField
	for _, b := range vbs {
		bm, _ := b.(map[string]any)
		fields, _ := bm["m_inputLayoutFields"].([]any)
		for _, f := range fields {
			fm, _ := f.(map[string]any)
			if kvInt(fm["m_nSlot"]) != 0 {
				continue
			}
			sem := fmt.Sprint(fm["m_pSemanticName"])
			idx := kvInt(fm["m_nSemanticIndex"])
			fr := &tileField{buf: bm, off: kvInt(fm["m_nOffset"]), fmt: kvInt(fm["m_Format"])}
			switch {
			case sem == "POSITION" && pos == nil:
				if fr.fmt != dxgiR32G32B32Float {
					return tileRaw{}, fmt.Errorf("POSITION format %d not supported", fr.fmt)
				}
				pos = fr
			case sem == "TEXCOORD" && idx == 0 && uv == nil:
				uv = fr
			case sem == "COLOR" && idx == 0 && col == nil:
				col = fr
			case sem == "TEXCOORD" && idx == 4 && blend == nil:
				blend = fr
			}
		}
	}
	if pos == nil {
		return tileRaw{}, errors.New("no POSITION buffer")
	}
	vraw, err := decodeBuffer(blocks, pos.buf, true)
	if err != nil {
		return tileRaw{}, fmt.Errorf("vertices: %w", err)
	}
	vsize := kvInt(pos.buf["m_nElementSizeInBytes"])
	vcount := kvInt(pos.buf["m_nElementCount"])
	ib, _ := ibs[0].(map[string]any)
	iraw, err := decodeBuffer(blocks, ib, false)
	if err != nil {
		return tileRaw{}, fmt.Errorf("indices: %w", err)
	}
	var uvs []source2.Vec2
	if uv != nil {
		if raw, err := decodeBuffer(blocks, uv.buf, true); err == nil {
			uvs = decodeUV0(raw, kvInt(uv.buf["m_nElementSizeInBytes"]), uv.off, kvInt(uv.buf["m_nElementCount"]), uv.fmt)
		}
	}
	colors := decodeAttrRGBA(blocks, col, vcount)
	blends := decodeAttrRGBA(blocks, blend, vcount)
	m, mats, err := buildMesh(vraw, vsize, pos.off, vcount, uvs, iraw, kvInt(ib["m_nElementSizeInBytes"]), kvInt(ib["m_nElementCount"]), draws, rm)
	if err != nil {
		return tileRaw{}, err
	}
	return tileRaw{m: m, mats: mats, col: colors, blend: blends, draws: draws}, nil
}

// decodeAttrRGBA reads an RGBA attribute per vertex. nil when the attribute is
// absent, unreadable, has another count than the positions, or is in a format
// this reader does not know. Known: R8G8B8A8_UNORM (28), B8G8R8A8_UNORM (87),
// R32G32B32A32_FLOAT (2).
func decodeAttrRGBA(blocks []source2.Block, f *tileField, vcount int) [][4]uint8 {
	if f == nil {
		return nil
	}
	size := kvInt(f.buf["m_nElementSizeInBytes"])
	count := kvInt(f.buf["m_nElementCount"])
	if count != vcount {
		return nil
	}
	raw, err := decodeBuffer(blocks, f.buf, true)
	if err != nil {
		return nil
	}
	out := make([][4]uint8, count)
	for i := 0; i < count; i++ {
		o := i*size + f.off
		switch f.fmt {
		case 28:
			if o+4 > len(raw) {
				return nil
			}
			out[i] = [4]uint8{raw[o], raw[o+1], raw[o+2], raw[o+3]}
		case 87:
			if o+4 > len(raw) {
				return nil
			}
			out[i] = [4]uint8{raw[o+2], raw[o+1], raw[o], raw[o+3]}
		case 2:
			if o+16 > len(raw) {
				return nil
			}
			for k := 0; k < 4; k++ {
				v := float64(f32le(raw[o+4*k:])) * 255
				out[i][k] = uint8(math.Max(0, math.Min(255, math.Round(v))))
			}
		default:
			return nil
		}
	}
	return out
}

// modelParts reads a render model's embedded meshes. Only the lowest level of
// detail (the highest detail) is kept, as the app does.
func (b *tileBuilder) modelParts(model string) ([]tileRaw, error) {
	data, found, err := b.v.read(model + "_c")
	if err != nil || !found {
		return nil, fmt.Errorf("read: found=%v err=%v", found, err)
	}
	blocks, err := source2.ParseResource(data)
	if err != nil {
		return nil, err
	}
	ctrlB, ok := source2.FindBlock(blocks, "CTRL")
	if !ok {
		return nil, errors.New("no CTRL block")
	}
	kv, err := source2.Decode(ctrlB)
	if err != nil {
		return nil, err
	}
	root, _ := kv.Root.(map[string]any)
	emb, _ := root["embedded_meshes"].([]any)
	var out []tileRaw
	for _, mi := range lowestLOD(emb) {
		em, _ := emb[mi].(map[string]any)
		block := kvInt(em["m_nDataBlock"])
		if _, classic := em["data_block"]; classic {
			block = kvInt(em["data_block"])
		}
		dc, err := drawCallsOfBlock(blocks, block)
		if err != nil {
			return nil, err
		}
		r, err := tileEmbedded(blocks, em, dc, b.rm)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, nil
}

// subsetRaw copies one draw call's triangles into a compact mesh of its own
// vertices, carrying the colour and blend attributes along.
func subsetRaw(r tileRaw, d drawCall) tilePiece {
	remap := map[int32]int32{}
	var out source2.Mesh
	var outMats []uint16
	var col, blend [][4]uint8
	first := d.start / 3
	last := (d.start + d.count) / 3
	if last > len(r.m.Triangles) {
		last = len(r.m.Triangles)
	}
	for t := first; t < last; t++ {
		var tri source2.Triangle
		for k := 0; k < 3; k++ {
			vi := r.m.Triangles[t][k]
			ni, ok := remap[vi]
			if !ok {
				ni = int32(len(out.Vertices))
				out.Vertices = append(out.Vertices, r.m.Vertices[vi])
				if r.m.UVs != nil {
					out.UVs = append(out.UVs, r.m.UVs[vi])
				}
				if r.col != nil {
					col = append(col, r.col[vi])
				}
				if r.blend != nil {
					blend = append(blend, r.blend[vi])
				}
				remap[vi] = ni
			}
			tri[k] = ni
		}
		out.Triangles = append(out.Triangles, tri)
		outMats = append(outMats, r.mats[t])
	}
	out.Min, out.Max = bounds(out.Vertices)
	if r.col == nil {
		col = nil
	}
	if r.blend == nil {
		blend = nil
	}
	return tilePiece{m: out, mats: outMats, col: col, blend: blend}
}

// overlayBit is the overlay flag of a scene object or aggregate.
func overlayBit(om map[string]any) uint8 {
	if kvInt(om["m_nOverlayRenderOrder"]) > 0 {
		return tileFlagOverlay
	}
	return 0
}

// addScene places one world-node scene object (the same placement the app uses).
func (b *tileBuilder) addScene(om map[string]any) error {
	model := modelPath(om["m_renderableModel"])
	if model == "" || strings.Contains(model, "skybox") {
		return nil // 3D skyboxes are not in map space
	}
	parts, err := b.modelParts(model)
	if err != nil {
		return fmt.Errorf("scene model %s: %w", model, err)
	}
	id := b.addObject(tintOf(om["m_vTintColor"]))
	tf := matrixFrom(om["m_vTransform"]).affine
	for _, p := range parts {
		b.pieces = append(b.pieces, tilePiece{
			m: transformMesh(p.m, tf), mats: p.mats, col: p.col, blend: p.blend,
			obj: id, objFlag: overlayBit(om),
		})
	}
	return nil
}

// addAggregate cuts an aggregate object into fragments, keeping the highest
// level of detail of each (aggregateFragments' rule).
func (b *tileBuilder) addAggregate(om map[string]any) error {
	model := modelPath(om["m_renderableModel"])
	if model == "" || strings.Contains(model, "skybox") {
		return nil
	}
	parts, err := b.modelParts(model)
	if err != nil {
		return fmt.Errorf("aggregate model %s: %w", model, err)
	}
	if len(parts) != 1 {
		return fmt.Errorf("aggregate model %s: %d embedded meshes, want 1", model, len(parts))
	}
	frags, _ := om["m_aggregateMeshes"].([]any)
	fTrans, _ := om["m_fragmentTransforms"].([]any)
	combined := map[int]uint64{}
	for _, f := range frags {
		fm, _ := f.(map[string]any)
		setup := kvInt(fm["m_nLODSetupIndex"])
		if _, ok := fm["m_nLODSetupIndex"]; !ok {
			setup = -1
		}
		combined[setup] |= uint64(kvInt(fm["m_nLODGroupMask"]))
	}
	ti := 0
	r := parts[0]
	for _, f := range frags {
		fm, _ := f.(map[string]any)
		dci := kvInt(fm["m_nDrawCallIndex"])
		if dci < 0 || dci >= len(r.draws) {
			return fmt.Errorf("aggregate %s: draw call %d of %d", model, dci, len(r.draws))
		}
		tf := identityPlacement()
		if bb, _ := fm["m_bHasTransform"].(bool); bb {
			if ti >= len(fTrans) {
				return errors.New("fragment transform missing")
			}
			tf = matrixFrom(fTrans[ti])
			ti++
		}
		setup := kvInt(fm["m_nLODSetupIndex"])
		if _, ok := fm["m_nLODSetupIndex"]; !ok {
			setup = -1
		}
		lodMask := uint64(kvInt(fm["m_nLODGroupMask"]))
		if lodMask != 0 && !inLowestSetLevel(lodMask, combined[setup]) {
			continue
		}
		p := subsetRaw(r, r.draws[dci])
		if len(p.m.Triangles) == 0 {
			continue
		}
		p.m = transformMesh(p.m, tf.affine)
		p.obj = b.addObject(tintOf(fm["m_vTintColor"]))
		p.objFlag = overlayBit(om)
		b.pieces = append(b.pieces, p)
	}
	return nil
}

// addWorldNode walks one world node's scene and aggregate objects.
func (b *tileBuilder) addWorldNode(node string) error {
	data, found, err := b.v.read(node + "_c")
	if err != nil || !found {
		return fmt.Errorf("world node %s: found=%v err=%v", node, found, err)
	}
	blocks, err := source2.ParseResource(data)
	if err != nil {
		return err
	}
	d, ok := source2.FindBlock(blocks, "DATA")
	if !ok {
		return fmt.Errorf("world node %s: no DATA", node)
	}
	kv, err := source2.Decode(d)
	if err != nil {
		return err
	}
	root, _ := kv.Root.(map[string]any)
	objs, _ := root["m_sceneObjects"].([]any)
	for _, o := range objs {
		om, _ := o.(map[string]any)
		if err := b.addScene(om); err != nil {
			return err
		}
	}
	aobjs, _ := root["m_aggregateSceneObjects"].([]any)
	for _, o := range aobjs {
		om, _ := o.(map[string]any)
		if err := b.addAggregate(om); err != nil {
			return err
		}
	}
	return nil
}

// addEntities places every entity model. Excluded classes and doors are kept
// here, tagged with their flag; doors at their closed (lump) pose.
func (b *tileBuilder) addEntities(children []any) error {
	return eachPlacedEntity(b.v, children, func(vals map[string]any) error {
		class := fmt.Sprint(vals["classname"])
		model := strings.TrimSuffix(vals["model"].(string), "_c")
		if !strings.HasSuffix(model, ".vmdl") {
			return nil
		}
		kind, kerr := modelKind(b.v, model)
		if kerr != nil || kind != "render" {
			return nil
		}
		if !b.cacheOK[model] {
			parts, err := b.modelParts(model)
			if err != nil {
				return nil
			}
			b.cache[model] = parts
			b.cacheOK[model] = true
		}
		parts := b.cache[model]
		var flag uint8
		if excluded(class) {
			flag |= tileFlagExcluded
		}
		if doorClass(class) {
			flag |= tileFlagDoor
		}
		id := b.addObject(tintOf(vals["rendercolor"]))
		tf := placement(vals)
		for _, p := range parts {
			b.pieces = append(b.pieces, tilePiece{
				m: transformMesh(p.m, tf), mats: p.mats, col: p.col, blend: p.blend,
				obj: id, objFlag: flag,
			})
		}
		return nil
	})
}

// isToolsMaterial names the engine's tools materials (nodraw, clip, ...).
func isToolsMaterial(name string) bool {
	low := strings.ToLower(name)
	return strings.Contains(low, "tools/") || strings.Contains(low, "/tools") || strings.Contains(low, "nodraw") || strings.HasPrefix(low, "tools")
}
