package mappack

import (
	"bytes"
	"image"
	"math/rand"
	"testing"
)

// bc7RandomBlock fills blk with random bits. With mode 0..7 the block's
// mode is that mode (the lowest set bit of byte 0 is at position mode); mode 8
// makes byte 0 zero, the reserved case.
func bc7RandomBlock(rng *rand.Rand, blk *[16]byte, mode int) {
	rng.Read(blk[:])
	switch {
	case mode == 8:
		blk[0] = 0
	case mode >= 0:
		blk[0] = blk[0]&^(1<<mode-1)&^(1<<mode) | 1<<mode
	}
}

// TestBC7DecodeSameAsOracle compares the block decoder with the oracle on
// random blocks: 200000 blocks covering every mode 0..7 and the reserved
// mode, some decoded into pictures smaller than a block.
func TestBC7DecodeSameAsOracle(t *testing.T) {
	rng := rand.New(rand.NewSource(7))
	const n = 200000
	reserved := 0
	for i := 0; i < n; i++ {
		mode := (i / 3) % 8
		if i%20 == 0 {
			mode = 8
		}
		var blk [16]byte
		bc7RandomBlock(rng, &blk, mode)
		w, h := 4, 4
		if i%5 == 0 {
			w, h = 1+rng.Intn(4), 1+rng.Intn(4)
		}
		want := image.NewNRGBA(image.Rect(0, 0, w, h))
		got := image.NewNRGBA(image.Rect(0, 0, w, h))
		for k := range want.Pix {
			want.Pix[k] = byte(rng.Intn(256))
		}
		copy(got.Pix, want.Pix)
		wantErr := oracleDecodeBC7Block(&blk, want, 0, 0, w, h)
		gotErr := decodeBC7Block(&blk, got, 0, 0, w, h)
		if (wantErr == nil) != (gotErr == nil) {
			t.Fatalf("block %d mode %d: error %v, want %v", i, mode, gotErr, wantErr)
		}
		if wantErr != nil {
			reserved++
		}
		if !bytes.Equal(got.Pix, want.Pix) {
			t.Fatalf("block %d mode %d (%dx%d): pixels differ, block % x", i, mode, w, h, blk)
		}
	}
	if reserved == 0 {
		t.Fatal("no reserved blocks were tested")
	}
}

// TestBC7PictureSameAsOracle compares whole pictures, including sizes that
// are not a multiple of 4, and pictures with a reserved block, which must
// stop the decode with the same error and the same bytes written before it.
func TestBC7PictureSameAsOracle(t *testing.T) {
	rng := rand.New(rand.NewSource(11))
	for it := 0; it < 300; it++ {
		w, h := 1+rng.Intn(67), 1+rng.Intn(67)
		bw, bh := (w+3)/4, (h+3)/4
		raw := make([]byte, bw*bh*16)
		for b := 0; b < bw*bh; b++ {
			mode := rng.Intn(8)
			if it%7 == 0 && b == bw*bh/2 {
				mode = 8
			}
			bc7RandomBlock(rng, (*[16]byte)(raw[b*16:b*16+16]), mode)
		}
		want := image.NewNRGBA(image.Rect(0, 0, w, h))
		got := image.NewNRGBA(image.Rect(0, 0, w, h))
		wantErr := oracleDecodeBC7(raw, want)
		gotErr := decodeBC7(raw, got, nil)
		if (wantErr == nil) != (gotErr == nil) {
			t.Fatalf("picture %dx%d: error %v, want %v", w, h, gotErr, wantErr)
		}
		if !bytes.Equal(got.Pix, want.Pix) {
			t.Fatalf("picture %dx%d: pixels differ", w, h)
		}
	}
}

// BenchmarkDecodeBC7 decodes a 1024x1024 BC7 picture whose blocks cycle
// through all eight modes.
func BenchmarkDecodeBC7(b *testing.B) {
	rng := rand.New(rand.NewSource(3))
	const size = 1024
	bw := size / 4
	raw := make([]byte, bw*bw*16)
	for k := 0; k < bw*bw; k++ {
		bc7RandomBlock(rng, (*[16]byte)(raw[k*16:k*16+16]), k%8)
	}
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	b.SetBytes(int64(len(raw)))
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if err := decodeBC7(raw, img, nil); err != nil {
			b.Fatal(err)
		}
	}
}
