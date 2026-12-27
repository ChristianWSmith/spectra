package mappack

// The classic (VBIB) meshes of the tile path. The shared reader in render.go
// takes the last TEXCOORD/0 attribute it sees as UV0, whatever its semantic
// index, so a buffer that also carries the lightmap (TEXCOORD/3) or the blend
// (TEXCOORD/4) attribute can lose its UV0 entirely; it also reads neither
// COLOR/0 nor TEXCOORD/4. The tile path reads the attributes by their exact
// semantic index here. render.go is unchanged, so the app's artifacts are too.

import (
	"errors"
	"fmt"
	"math"

	"github.com/ChristianWSmith/spectra/internal/source2"
)

// tileClassicEmbedded reads a classic mesh the way classicEmbeddedMesh does
// (the same buffer pairs, draw calls and triangle order), with per-vertex
// UV0 (NaN where the buffer has none), COLOR/0 (opaque white when absent) and
// TEXCOORD/4 (zero when absent). Every vertex of the result has all three.
func tileClassicEmbedded(blocks []source2.Block, em map[string]any, draws []drawCall, rm *renderMaterials) (tileRaw, error) {
	bi := kvInt(em["vbib_block"])
	if bi < 0 || bi >= len(blocks) {
		return tileRaw{}, fmt.Errorf("vbib block %d out of range", bi)
	}
	verts, idxs, err := source2.ParseVBIB(blocks[bi].Data)
	if err != nil {
		return tileRaw{}, err
	}
	if len(verts) == 0 || len(idxs) == 0 {
		return tileRaw{}, errors.New("classic mesh without vertex or index buffers")
	}
	type bufPair struct{ v, i int }
	var order []bufPair
	groups := map[bufPair][]drawCall{}
	for _, d := range draws {
		if d.vbuf < 0 || d.vbuf >= len(verts) {
			return tileRaw{}, fmt.Errorf("draw call uses vertex buffer %d; the mesh has %d", d.vbuf, len(verts))
		}
		if d.ibuf < 0 || d.ibuf >= len(idxs) {
			return tileRaw{}, fmt.Errorf("draw call uses index buffer %d; the mesh has %d", d.ibuf, len(idxs))
		}
		p := bufPair{d.vbuf, d.ibuf}
		if _, ok := groups[p]; !ok {
			order = append(order, p)
		}
		groups[p] = append(groups[p], d)
	}
	var out tileRaw
	out.draws = draws
	for _, p := range order {
		vb, ib := verts[p.v], idxs[p.i]
		pos, uv, col, blend, err := tileVertexAttrs(vb)
		if err != nil {
			return tileRaw{}, fmt.Errorf("vertex buffer %d with index buffer %d: %w", p.v, p.i, err)
		}
		base := int32(len(out.m.Vertices))
		out.m.Vertices = append(out.m.Vertices, pos...)
		out.m.UVs = append(out.m.UVs, uv...)
		out.col = append(out.col, col...)
		out.blend = append(out.blend, blend...)
		tris, mats, err := tileIndexRanges(vb.Count, ib, groups[p], rm)
		if err != nil {
			return tileRaw{}, fmt.Errorf("vertex buffer %d with index buffer %d: %w", p.v, p.i, err)
		}
		for _, t := range tris {
			out.m.Triangles = append(out.m.Triangles, source2.Triangle{t[0] + base, t[1] + base, t[2] + base})
		}
		out.mats = append(out.mats, mats...)
	}
	out.m.Min, out.m.Max = bounds(out.m.Vertices)
	return out, nil
}

// tileVertexAttrs reads one classic vertex buffer: positions, then UV0 (the
// TEXCOORD with semantic index 0), COLOR/0 and TEXCOORD/4, per vertex. An
// attribute that is absent, or in a format this reader does not know, takes
// its default.
func tileVertexAttrs(vb source2.VBIBBuffer) (pos []source2.Vec3, uv []source2.Vec2, col, blend [][4]uint8, err error) {
	var posAttr, uvAttr, colAttr, blendAttr *source2.VBIBAttr
	for k := range vb.Attrs {
		a := &vb.Attrs[k]
		if a.Slot != 0 {
			continue
		}
		switch {
		case a.Name == "POSITION" && posAttr == nil:
			posAttr = a
		case a.Name == "TEXCOORD" && a.Index == 0 && uvAttr == nil:
			uvAttr = a
		case a.Name == "COLOR" && a.Index == 0 && colAttr == nil:
			colAttr = a
		case a.Name == "TEXCOORD" && a.Index == 4 && blendAttr == nil:
			blendAttr = a
		}
	}
	if posAttr == nil {
		return nil, nil, nil, nil, errors.New("classic vertex buffer without POSITION")
	}
	if posAttr.Format != dxgiR32G32B32Float {
		return nil, nil, nil, nil, fmt.Errorf("POSITION format %d not supported", posAttr.Format)
	}
	n, size := vb.Count, vb.ElemSize
	if n < 0 || size < int(posAttr.Offset)+12 || len(vb.Data) < n*size {
		return nil, nil, nil, nil, errors.New("vertex buffer shorter than its count")
	}
	pos = make([]source2.Vec3, n)
	for i := range pos {
		o := i*size + int(posAttr.Offset)
		pos[i] = source2.Vec3{f32le(vb.Data[o:]), f32le(vb.Data[o+4:]), f32le(vb.Data[o+8:])}
	}
	uv = make([]source2.Vec2, n)
	for i := range uv {
		uv[i] = source2.Vec2{float32(math.NaN()), float32(math.NaN())}
	}
	if uvAttr != nil {
		if got := decodeUV0(vb.Data, size, int(uvAttr.Offset), n, int(uvAttr.Format)); len(got) == n {
			uv = got
		}
	}
	col = tileRGBAAttr(vb.Data, size, n, colAttr, [4]uint8{255, 255, 255, 255})
	blend = tileRGBAAttr(vb.Data, size, n, blendAttr, [4]uint8{})
	return pos, uv, col, blend, nil
}

// tileRGBAAttr reads an RGBA byte attribute of n vertices, or fills def when
// the attribute is absent or in an unknown format (the formats of
// decodeAttrRGBA).
func tileRGBAAttr(data []byte, size, n int, a *source2.VBIBAttr, def [4]uint8) [][4]uint8 {
	out := make([][4]uint8, n)
	for i := range out {
		out[i] = def
	}
	if a == nil {
		return out
	}
	off := int(a.Offset)
	switch a.Format {
	case 28, 87:
		if off < 0 || off+4 > size {
			return out
		}
		for i := range out {
			o := i*size + off
			if a.Format == 28 {
				out[i] = [4]uint8{data[o], data[o+1], data[o+2], data[o+3]}
			} else {
				out[i] = [4]uint8{data[o+2], data[o+1], data[o], data[o+3]}
			}
		}
	case 2:
		if off < 0 || off+16 > size {
			return out
		}
		for i := range out {
			o := i*size + off
			for k := 0; k < 4; k++ {
				v := float64(f32le(data[o+4*k:])) * 255
				out[i][k] = uint8(math.Max(0, math.Min(255, math.Round(v))))
			}
		}
	}
	return out
}

// tileIndexRanges reads the triangles of one buffer pair's draw calls, as
// buildDrawRanges does (the base vertex is added to every index), and tags
// each triangle with its draw call's material.
func tileIndexRanges(vcount int, ib source2.VBIBBuffer, draws []drawCall, rm *renderMaterials) ([]source2.Triangle, []uint16, error) {
	isize := ib.ElemSize
	if isize != 2 && isize != 4 {
		return nil, nil, fmt.Errorf("index element size %d not supported", isize)
	}
	var tris []source2.Triangle
	var mats []uint16
	for _, d := range draws {
		if d.start < 0 || d.count < 0 || d.start%3 != 0 || d.count%3 != 0 {
			return nil, nil, fmt.Errorf("draw range %d+%d is not whole triangles", d.start, d.count)
		}
		if d.start+d.count > ib.Count || (d.start+d.count)*isize > len(ib.Data) {
			return nil, nil, fmt.Errorf("draw range %d+%d outside the index buffer of %d", d.start, d.count, ib.Count)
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
				if idx < 0 || idx >= int64(vcount) {
					return nil, nil, fmt.Errorf("index %d outside %d vertices", idx, vcount)
				}
				tri[k] = int32(idx)
			}
			tris = append(tris, tri)
			mats = append(mats, mat)
		}
	}
	return tris, mats, nil
}

// tilePaint is the paint rule of radar/materials.py load(): vertex colour is
// stored multiplied by its alpha, so rgb becomes min(rgb + 255 - alpha, 255).
// Applied to the three corners of a triangle (c is 12 bytes) of a solid
// material only; a corner with alpha 255 is unchanged.
func tilePaint(c []uint8) {
	for k := 0; k < 3; k++ {
		a := int(c[4*k+3])
		for x := 0; x < 3; x++ {
			c[4*k+x] = uint8(min(int(c[4*k+x])+255-a, 255))
		}
	}
}
