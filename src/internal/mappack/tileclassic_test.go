package mappack

import (
	"encoding/binary"
	"math"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/source2"
)

// TestTileVertexAttrsByIndex: a classic buffer whose last TEXCOORD/0 slot-0
// attribute is the lightmap (TEXCOORD/3, R32G32B32 float). The UV0 is still
// the TEXCOORD with index 0; colour and blend are read from their own
// attributes.
func TestTileVertexAttrsByIndex(t *testing.T) {
	const size = 32
	data := make([]byte, 2*size)
	for i := 0; i < 2; i++ {
		o := i * size
		binary.LittleEndian.PutUint32(data[o:], math.Float32bits(float32(i)))        // position x
		binary.LittleEndian.PutUint32(data[o+12:], math.Float32bits(.25+float32(i))) // uv0 u
		binary.LittleEndian.PutUint32(data[o+16:], math.Float32bits(.5))             // lightmap junk
		data[o+24], data[o+25], data[o+26], data[o+27] = 10, 20, 30, 40              // colour
		data[o+28], data[o+29], data[o+30], data[o+31] = 1, 2, 3, 128                // blend
	}
	vb := source2.VBIBBuffer{Count: 2, ElemSize: size, Data: data, Attrs: []source2.VBIBAttr{
		{Name: "POSITION", Format: dxgiR32G32B32Float, Offset: 0},
		{Name: "TEXCOORD", Index: 0, Format: dxgiR32G32Float, Offset: 12},
		{Name: "TEXCOORD", Index: 3, Format: dxgiR32G32B32Float, Offset: 16},
		{Name: "COLOR", Index: 0, Format: 28, Offset: 24},
		{Name: "TEXCOORD", Index: 4, Format: 28, Offset: 28},
	}}
	pos, uv, col, blend, err := tileVertexAttrs(vb)
	if err != nil {
		t.Fatal(err)
	}
	if pos[1][0] != 1 || uv[1][0] != 1.25 || uv[1][1] != .5 {
		t.Errorf("vertex 1: pos %v uv %v", pos[1], uv[1])
	}
	if col[1] != [4]uint8{10, 20, 30, 40} || blend[1] != [4]uint8{1, 2, 3, 128} {
		t.Errorf("vertex 1: colour %v blend %v", col[1], blend[1])
	}

	// Without a TEXCOORD/0 the UVs are NaN, and colour is opaque white.
	vb.Attrs = []source2.VBIBAttr{{Name: "POSITION", Format: dxgiR32G32B32Float}, {Name: "TEXCOORD", Index: 3, Format: dxgiR32G32Float, Offset: 12}}
	_, uv, col, blend, err = tileVertexAttrs(vb)
	if err != nil {
		t.Fatal(err)
	}
	if !math.IsNaN(float64(uv[0][0])) || col[0] != [4]uint8{255, 255, 255, 255} || blend[0] != [4]uint8{} {
		t.Errorf("no UV0: uv %v colour %v blend %v", uv[0], col[0], blend[0])
	}
}

// TestTilePaint is the paint rule of radar/materials.py load(): rgb +
// (255 - alpha), at most 255; an alpha of 255 leaves the colour alone.
func TestTilePaint(t *testing.T) {
	c := []uint8{
		100, 100, 100, 128, // 100 + 127
		9, 9, 9, 255, // opaque: unchanged
		0, 0, 0, 0, // black with no alpha is no paint: white
	}
	tilePaint(c)
	want := []uint8{227, 227, 227, 128, 9, 9, 9, 255, 255, 255, 255, 0}
	for i := range want {
		if c[i] != want[i] {
			t.Fatalf("paint = %v, want %v", c, want)
		}
	}
	d := []uint8{200, 10, 30, 100, 0, 0, 0, 255, 0, 0, 0, 255}
	tilePaint(d)
	if d[0] != 255 || d[1] != 165 || d[2] != 185 {
		t.Errorf("paint = %v, want [255 165 185 ...]", d[:4])
	}
}
