package radartiles

import (
	"reflect"
	"testing"
)

// ceiling is a flat, down-facing rectangle at height z: the underside of a roof.
func ceiling(x0, y0, x1, y1, z float64) []Tri {
	out := slab(x0, y0, x1, y1, z)
	for i := range out {
		out[i][1], out[i][2] = out[i][2], out[i][1]
	}
	return out
}

func TestColumnsMoreThanSurf(t *testing.T) {
	// Twelve floors, each with a roof 20 units above it: a cell holds at most Surf (10) surfaces,
	// the lowest ones, and every floor counts (its next surface above is a roof, not floor).
	var tris []Tri
	for k := 0; k < 12; k++ {
		z := float64(40 * k)
		tris = append(tris, slab(0, 0, 8, 8, z)...)
		tris = append(tris, ceiling(0, 0, 8, 8, z+20)...)
	}
	cols := buildColumns(tris, 0, 0, Cell, 6) // the slab covers cells 0..3 of the 6 x 6 grid
	c := 1*6 + 1                              // the cell over (2..4, 2..4)
	s0, s1 := cols.Off[c], cols.Off[c+1]
	if got := s1 - s0; got != Surf {
		t.Fatalf("cell holds %d surfaces, want %d", got, Surf)
	}
	for k := int32(0); k < Surf; k++ {
		if want := float32(40 * k); cols.Z[s0+k] != want {
			t.Errorf("surface %d at %v, want %v", k, cols.Z[s0+k], want)
		}
		if cols.Flg[s0+k]&flUp == 0 {
			t.Errorf("surface %d is not up-facing", k)
		}
	}
	// the cells off the slab have none
	if cols.Off[5+1]-cols.Off[5] != 0 {
		t.Errorf("cells outside the slab hold surfaces")
	}
}

// buildHeights is the one-shot heights of one mask: a fresh climb, then BuildHeightsFrom.
func buildHeights(in *Input, w *Walk, free *Mask) (*Heights, error) {
	return BuildHeightsFrom(BuildClimb(in, w, Around), w, free)
}

func TestHeightsMaskAgainstRebuild(t *testing.T) {
	// A floor with a wall across it: heights with a mask from one shared climb equal heights with a
	// mask from a full rebuild, and the no-mask heights are unchanged by the mask calls.
	in := &Input{Scale: .1, PosX: 0, PosY: 102.4, Z0: -1e9, Z1: 1e9}
	in.Solids = append(slab(0, 0, 104, 104, 0), box(40, 0, 0, 44, 60, 100)...)
	in.Clips = in.Solids
	in.Spawns = [][3]float64{{20, 20, 0}}
	mask := &Mask{W: 64, H: 64, Pix: make([]bool, 64*64)}
	for y := 0; y < 64; y++ {
		for x := 0; x < 20; x++ {
			mask.Pix[y*64+x] = true // the west strip is uncut
		}
	}

	w1, err := BuildWalk(in)
	if err != nil {
		t.Fatal(err)
	}
	full, err := buildHeights(in, w1, mask)
	if err != nil {
		t.Fatal(err)
	}

	w2, err := BuildWalk(in)
	if err != nil {
		t.Fatal(err)
	}
	cl := BuildClimb(in, w2, Around)
	shared, err := BuildHeightsFrom(cl, w2, mask)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(full, shared) {
		t.Fatalf("heights with a mask from a shared climb differ from a full rebuild")
	}
	none, err := BuildHeightsFrom(cl, w2, nil)
	if err != nil {
		t.Fatal(err)
	}
	w3, err := BuildWalk(in)
	if err != nil {
		t.Fatal(err)
	}
	fresh, err := buildHeights(in, w3, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(none, fresh) {
		t.Fatalf("heights without a mask from a shared climb differ from a full rebuild")
	}
}
