package mappack

import (
	"bytes"
	"image"
	"reflect"
	"sort"
	"testing"
)

// heldFakePic is a synthetic decoded picture of a file: its pixels depend on the file name and the size.
func heldFakePic(path string, most int) (*image.NRGBA, error) {
	w, h := 8+len(path)%5, 6
	im := image.NewNRGBA(image.Rect(0, 0, w, h))
	for i := range im.Pix {
		im.Pix[i] = uint8(i*7 + len(path)*13 + most)
	}
	return im, nil
}

// heldCountingLoad is heldFakePic with a count of the loads, per file.
type heldCountingLoad struct{ calls map[string]int }

func (l *heldCountingLoad) load(path string, most int) (*image.NRGBA, error) {
	l.calls[path]++
	return heldFakePic(path, most)
}

// heldFreshDecode is the texture of key without any sharing: its file, tinted on its own copy.
func heldFreshDecode(t *testing.T, key tileTexKey, most int) *image.NRGBA {
	t.Helper()
	im, err := heldFakePic(key.path, most)
	if err != nil {
		t.Fatal(err)
	}
	if key.layer.layered {
		var mask *image.NRGBA
		if key.layer.mask != "" {
			mask, _ = heldFakePic(key.layer.mask, most)
		}
		tileLayerTint(im, mask, key.layer)
	}
	return im
}

// TestTileHeldVariantNeverChangesBase checks that tinting a layered texture works on a copy: the held
// base picture keeps its bytes, and a plain texture of the same file still gives those bytes.
func TestTileHeldVariantNeverChangesBase(t *testing.T) {
	ld := &heldCountingLoad{calls: map[string]int{}}
	var h tileHeld
	base, err := h.decode(ld.load, tileTexKey{path: "a.vtex"}, 1024)
	if err != nil {
		t.Fatal(err)
	}
	snap := append([]uint8(nil), base.Pix...)
	layer := tileLayer{layered: true, mask: "m.vtex", tint: [3]float32{.2, .5, 1}, bright: 1, contrast: 1, model: 1}
	variant, err := h.decode(ld.load, tileTexKey{path: "a.vtex", layer: layer}, 1024)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Equal(variant.Pix, snap) {
		t.Fatal("the variant is not tinted: the test does not test anything")
	}
	if !bytes.Equal(h.base.Pix, snap) {
		t.Fatal("tinting a variant changed the held base picture")
	}
	again, err := h.decode(ld.load, tileTexKey{path: "a.vtex"}, 1024)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(again.Pix, snap) {
		t.Fatal("a plain texture after a variant is not the base picture")
	}
	if ld.calls["a.vtex"] != 1 {
		t.Fatalf("base file loaded %d times, want once", ld.calls["a.vtex"])
	}
}

// TestTileHeldSameAsFreshDecode checks every texture of a sequence against an unshared decode of the
// same key, and that a file is decoded again only when the loads move on to another file or mask.
func TestTileHeldSameAsFreshDecode(t *testing.T) {
	l1 := tileLayer{layered: true, mask: "m.vtex", tint: [3]float32{1, .5, .25}, bright: 1, contrast: 1, model: 1}
	l2 := tileLayer{layered: true, mask: "m.vtex", tint: [3]float32{.3, .3, 1}, bright: .8, contrast: 1.2, model: 1}
	l3 := tileLayer{layered: true, mask: "n.vtex", tint: [3]float32{1, 1, 1}, bright: 1, contrast: 1, model: 0}
	keys := []tileTexKey{
		{path: "a.vtex"}, {path: "a.vtex", layer: l1}, {path: "a.vtex", layer: l2},
		{path: "a.vtex", layer: l3}, {path: "b.vtex", layer: l1}, {path: "b.vtex"}, {path: "a.vtex", layer: l1},
	}
	ld := &heldCountingLoad{calls: map[string]int{}}
	var h tileHeld
	for _, k := range keys {
		got, err := h.decode(ld.load, k, 1024)
		if err != nil {
			t.Fatal(err)
		}
		if want := heldFreshDecode(t, k, 1024); !bytes.Equal(got.Pix, want.Pix) || got.Rect != want.Rect {
			t.Fatalf("key %+v: held decode differs from a fresh decode", k)
		}
	}
	// a (base), m (mask), n (mask), b (base), m again (mask changed to n and back), a again (base)
	want := map[string]int{"a.vtex": 2, "b.vtex": 1, "m.vtex": 2, "n.vtex": 1}
	if !reflect.DeepEqual(ld.calls, want) {
		t.Fatalf("loads per file %v, want %v", ld.calls, want)
	}
}

// TestTileHeldRelease checks that release drops every held picture.
func TestTileHeldRelease(t *testing.T) {
	ld := &heldCountingLoad{calls: map[string]int{}}
	var h tileHeld
	layer := tileLayer{layered: true, mask: "m.vtex", tint: [3]float32{1, 1, 1}, bright: 1, contrast: 1, model: 1}
	if _, err := h.decode(ld.load, tileTexKey{path: "a.vtex", layer: layer}, 1024); err != nil {
		t.Fatal(err)
	}
	h.release()
	if h.base != nil || h.mask != nil || h.maskHeld || h.baseKey != "" {
		t.Fatal("release kept a held picture")
	}
}

// TestTileLoadOrderGroupsFiles checks that the load order is a permutation of the indices, that the
// textures of one file are next to each other, and that the masks of a file are grouped too.
func TestTileLoadOrderGroupsFiles(t *testing.T) {
	layer := func(m string) tileLayer { return tileLayer{layered: true, mask: m} }
	refs := []tileTexRef{
		{key: tileTexKey{path: "b.vtex"}},
		{key: tileTexKey{path: "a.vtex", layer: layer("m.vtex")}},
		{key: tileTexKey{path: "b.vtex", layer: layer("m.vtex")}},
		{key: tileTexKey{path: "a.vtex"}},
		{key: tileTexKey{path: "a.vtex", layer: layer("k.vtex")}},
		{key: tileTexKey{path: "b.vtex", layer: layer("m.vtex")}},
	}
	order := tileLoadOrder(refs)
	if got := append([]int(nil), order...); len(got) != len(refs) {
		t.Fatalf("%d loads for %d textures", len(got), len(refs))
	} else {
		sort.Ints(got)
		for i := range got {
			if got[i] != i {
				t.Fatalf("load order %v is not a permutation", order)
			}
		}
	}
	if want := []int{3, 4, 1, 0, 2, 5}; !reflect.DeepEqual(order, want) {
		t.Fatalf("load order %v, want %v", order, want)
	}
}
