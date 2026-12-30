package mappack

import (
	"image"
	"image/color"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/source2"
)

// Tests for the pixel decoders in vtex.go: DXT1 (BC1) and BC7. Fixtures
// are built byte-by-byte from the format specs (D3D11 §19.5.6/§19.5.14,
// OpenGL BPTC) — no external assets.

// --- DXT1 (BC1) ----------------------------------------------------------

// TestDecodeVTexDXT1Opaque: a four-color block (color0 > color1). Every
// palette entry is hand-derived from the D3D11 BC1 spec: endpoints
// promoted RGB565→888 by bit replication, color_2 = (2*c0+c1)/3,
// color_3 = (c0+2*c1)/3, all texels opaque.
func TestDecodeVTexDXT1Opaque(t *testing.T) {
	const w, h = 8, 4 // two blocks
	// Block A: c0 = 0xF800 (red 565 → 255,0,0), c1 = 0x07FF (cyan 565 → 0,255,255).
	// c0 (63488) > c1 (2047) → four-color mode.
	//   color_2 = (2*255+0)/3=170, (2*0+255)/3=85, (2*0+255)/3=85
	//   color_3 = (255+0)/3=85, (0+2*255)/3=170, (0+2*255)/3=170
	blkA := []byte{
		0x00, 0xF8, // color0 = 0xF800
		0xFF, 0x07, // color1 = 0x07FF
		// indices: texel t → t%4 (0,1,2,3 repeating), 2 bits each.
		// t=0..3 → 00 01 10 11 = 0b11100100, t=4..7 same, t=8..11 same, t=12..15 same.
		0xE4, 0xE4, 0xE4, 0xE4,
	}
	// Block B: c0 = 0x07E0 (green 565 → 0,255,0), c1 = 0x001F (blue 565 →
	// 0,0,255); c0 (2016) > c1 (31) → four-color mode.
	//   color_2 = (2*0+0)/3=0, (2*255+0)/3=170, (2*0+255)/3=85
	//   color_3 = (0+0)/3=0, (255+0)/3=85, (0+2*255)/3=170
	blkB := []byte{
		0xE0, 0x07,
		0x1F, 0x00,
		0xE4, 0xE4, 0xE4, 0xE4,
	}
	raw := append(append([]byte{}, blkA...), blkB...)
	data := buildVTex(t, w, h, vtexFormatDXT1, raw, false)
	img, err := decodeVTex(data)
	if err != nil {
		t.Fatal(err)
	}
	if img.Bounds().Dx() != w || img.Bounds().Dy() != h {
		t.Fatalf("bounds = %v", img.Bounds())
	}
	// Block A texel (0,0) index 0 → color0 (255,0,0); (1,0) index 1 → color1
	// (0,255,255); (2,0) index 2 → color_2 (170,85,85); (3,0) index 3 → color_3 (85,170,170).
	want := [4]color.NRGBA{
		{255, 0, 0, 255},
		{0, 255, 255, 255},
		{170, 85, 85, 255},
		{85, 170, 170, 255},
	}
	for i, x := range []int{0, 1, 2, 3} {
		if got := img.NRGBAAt(x, 0); got != want[i] {
			t.Errorf("block A texel (%d,0) = %v, want %v", x, got, want[i])
		}
	}
	// Block B (offset x=4): index 0 → green (0,255,0), 1 → blue (0,0,255),
	// 2 → (0,170,85), 3 → (0,85,170).
	wantB := [4]color.NRGBA{
		{0, 255, 0, 255},
		{0, 0, 255, 255},
		{0, 170, 85, 255},
		{0, 85, 170, 255},
	}
	for i, x := range []int{4, 5, 6, 7} {
		if got := img.NRGBAAt(x, 0); got != wantB[i] {
			t.Errorf("block B texel (%d,0) = %v, want %v", x, got, wantB[i])
		}
	}
}

// TestDecodeVTexDXT1PunchThrough: a three-color block (color0 <= color1).
// Index 3 is transparent black (0,0,0,0) — the DXT1 1-bit alpha — and
// color_2 = (c0+c1)/2. All other texels are opaque.
func TestDecodeVTexDXT1PunchThrough(t *testing.T) {
	const w, h = 4, 4
	// c0 = 0x07FF (cyan: 0,255,255), c1 = 0xF800 (red: 255,0,0);
	// c0 (2047) < c1 (63488) → three-color mode.
	//   color_2 = (0+255)/2=127, (255+0)/2=127, (255+0)/2=127
	//   color_3 = (0,0,0) alpha 0
	// indices: texel 0 → 3 (transparent), texel 1 → 0, texel 2 → 1,
	// texel 3 → 2, rest → 0.
	//   bits: t0=11, t1=00, t2=01, t3=10 → byte0 = 11 00 01 10 (LSB first:
	//   t0 occupies bits 0-1) = 0b10010011 = 0x93; t4..7 = 0; t8..15 = 0.
	raw := []byte{
		0xFF, 0x07, 0x00, 0xF8,
		0x93, 0x00, 0x00, 0x00,
	}
	data := buildVTex(t, w, h, vtexFormatDXT1, raw, false)
	img, err := decodeVTex(data)
	if err != nil {
		t.Fatal(err)
	}
	if got := img.NRGBAAt(0, 0); got != (color.NRGBA{0, 0, 0, 0}) {
		t.Errorf("texel (0,0) = %v, want transparent black (0,0,0,0)", got)
	}
	if got := img.NRGBAAt(1, 0); got != (color.NRGBA{0, 255, 255, 255}) {
		t.Errorf("texel (1,0) = %v, want color0 cyan opaque", got)
	}
	if got := img.NRGBAAt(2, 0); got != (color.NRGBA{255, 0, 0, 255}) {
		t.Errorf("texel (2,0) = %v, want color1 red opaque", got)
	}
	if got := img.NRGBAAt(3, 0); got != (color.NRGBA{127, 127, 127, 255}) {
		t.Errorf("texel (3,0) = %v, want color_2 (127,127,127) opaque", got)
	}
	// Remaining texels (index 0) are color0, opaque.
	if got := img.NRGBAAt(0, 3); got != (color.NRGBA{0, 255, 255, 255}) {
		t.Errorf("texel (0,3) = %v, want color0 opaque", got)
	}
}

// --- BC7 -----------------------------------------------------------------

// bc7Builder writes BC7 block fields LSB-first, mirroring the spec's
// field order (D3D11 §19.5.14.4): mode, partition, rotation, index
// selection, color, alpha, P-bits, primary indices, secondary indices.
type bc7Builder struct {
	blk [16]byte
	pos int
}

func (b *bc7Builder) put(v uint32, n int) {
	for i := 0; i < n; i++ {
		if v&(1<<i) != 0 {
			b.blk[b.pos>>3] |= 1 << (b.pos & 7)
		}
		b.pos++
	}
}

// putMode writes the mode field: mode N is N zero bits then a 1 (i.e.
// the value 1<<N across N+1 bits).
func (b *bc7Builder) putMode(mode int) {
	b.put(1<<mode, mode+1)
}

// TestDecodeVTexBC7Mode6Trivial: mode 6 (single subset, RGBA 7.7.7.7 with
// a unique P-bit per endpoint, 4-bit indices) — the "trivial" mode. Block
// layout: 7 mode bits + 2×4×7 endpoint bits + 2 P-bits + (16×4 − 1 anchor)
// index bits = 128.
//
// Case 1 (flat): both endpoints equal → every texel that color.
// raw R=0x7F, P=1 → value 0xFF at precision 8 → 255; raw G/B=0, P=1 →
// value 1 (precision 8, no further shift) → 1; A raw 0x7F, P=1 → 255.
// Case 2 (interpolation): e0 raw (0,0,0,0) P=0 → (0,0,0,0); e1 raw
// (0x7F,…,0x7F) P=1 → (255,255,255,255). Index→weight (aWeight4):
// idx 0 → 0, idx 1 → 4, idx 8 → 34, idx 15 → 64;
// value = ((64−w)*0 + w*255 + 32) >> 6.
func TestDecodeVTexBC7Mode6Trivial(t *testing.T) {
	// --- flat block ---
	var b bc7Builder
	b.putMode(6)
	// endpoints channel-major: R(e0),R(e1),G(e0),G(e1),B(e0),B(e1),A(e0),A(e1)
	for _, raw := range []uint32{0x7F, 0x7F, 0, 0, 0, 0, 0x7F, 0x7F} {
		b.put(raw, 7)
	}
	b.put(1, 1) // P(e0)
	b.put(1, 1) // P(e1)
	// indices: all 0; anchor texel 0 stores 3 bits, the rest 4.
	b.put(0, 3)
	for i := 1; i < 16; i++ {
		b.put(0, 4)
	}
	if b.pos != 128 {
		t.Fatalf("flat block used %d bits, want 128", b.pos)
	}
	data := buildVTex(t, 4, 4, vtexFormatBC7, b.blk[:], false)
	img, err := decodeVTex(data)
	if err != nil {
		t.Fatal(err)
	}
	// raw 0x7F with P=1 → 0xFF at precision 8 → 255; raw 0 with P=1 → 1
	// (precision 8: no further shift); alpha likewise.
	want := color.NRGBA{255, 1, 1, 255}
	for y := 0; y < 4; y++ {
		for x := 0; x < 4; x++ {
			if got := img.NRGBAAt(x, y); got != want {
				t.Fatalf("flat texel (%d,%d) = %v, want %v", x, y, got, want)
			}
		}
	}

	// --- interpolation block ---
	var c bc7Builder
	c.putMode(6)
	// e0 = (0,0,0,0) raw with P=0; e1 = (0x7F,…,0x7F) raw with P=1 → 255.
	for _, raw := range []uint32{0, 0x7F, 0, 0x7F, 0, 0x7F, 0, 0x7F} {
		c.put(raw, 7)
	}
	c.put(0, 1) // P(e0)
	c.put(1, 1) // P(e1)
	// indices: texel0 = 0 (3-bit anchor), texel1 = 1, texel2 = 8, texel15 = 15,
	// everything else 0. Each value's expected channel (all channels equal):
	//   idx 0  → w=0  → (0*0 + 0 + 32)>>6 = 0
	//   idx 1  → w=4  → (60*0 + 4*255 + 32)>>6 = 1052>>6 = 16
	//   idx 8  → w=34 → (30*0 + 34*255 + 32)>>6 = 8702>>6 = 135
	//   idx 15 → w=64 → (0 + 64*255 + 32)>>6 = 16352>>6 = 255
	idx := [16]uint32{}
	idx[1], idx[2], idx[15] = 1, 8, 15
	for t := 0; t < 16; t++ {
		if t == 0 {
			c.put(idx[t], 3) // anchor: one bit short
		} else {
			c.put(idx[t], 4)
		}
	}
	if c.pos != 128 {
		t.Fatalf("interp block used %d bits, want 128", c.pos)
	}
	data = buildVTex(t, 4, 4, vtexFormatBC7, c.blk[:], false)
	img, err = decodeVTex(data)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		x, y int
		want uint8
	}{{0, 0, 0}, {1, 0, 16}, {2, 0, 135}, {15 % 4, 15 / 4, 255}} {
		got := img.NRGBAAt(tc.x, tc.y)
		want := color.NRGBA{tc.want, tc.want, tc.want, tc.want}
		if got != want {
			t.Errorf("interp texel (%d,%d) = %v, want %v (index %d)",
				tc.x, tc.y, got, want, tc.y*4+tc.x)
		}
	}
}

// TestDecodeVTexBC7Mode0Partition: mode 0 (3 subsets, 4 partition bits,
// RGB 4.4.4.1 with a unique P-bit per endpoint, 3-bit indices). Block:
// 1 + 4 + 6×3×4 + 6 + (16×3 − 3 anchors) = 128 bits.
//
// Partition id 0 selects bc7Part3[0] = {0,0,1,1,0,0,1,1,0,2,2,1,2,2,2,2}.
// Every subset's endpoints carry a flat color so any index decodes to the
// same value — the test then pins subset routing, endpoint extraction,
// P-bit merge and unquantization:
//
//	subset 0 texels → (255,8,8): R raw 0xF with P=1 → 31 → 255;
//	                   G/B raw 0 with P=1 → 1 → unquantize(1,5): 1<<3=8, 8|0=8
//	subset 1 texels → (8,255,8); subset 2 → (8,8,255)
//
// Anchors (bc7Part3 row 0): subset 0 → texel 0, subset 1 → A3a[0] = 3,
// subset 2 → A3b[0] = 15 — each stores 2 bits instead of 3.
func TestDecodeVTexBC7Mode0Partition(t *testing.T) {
	var b bc7Builder
	b.putMode(0)
	b.put(0, 4) // partition id 0
	// Endpoints channel-major over 6 endpoints (2 per subset):
	// R(e0s0),R(e1s0),R(e0s1),R(e1s1),R(e0s2),R(e1s2), then G, then B.
	for _, raw := range []uint32{0xF, 0xF, 0, 0, 0, 0} { // R
		b.put(raw, 4)
	}
	for _, raw := range []uint32{0, 0, 0xF, 0xF, 0, 0} { // G
		b.put(raw, 4)
	}
	for _, raw := range []uint32{0, 0, 0, 0, 0xF, 0xF} { // B
		b.put(raw, 4)
	}
	for i := 0; i < 6; i++ {
		b.put(1, 1) // unique P-bit per endpoint, all 1
	}
	// All indices 0; anchors at texels 0 (s0), 3 (s1), 15 (s2) → 2 bits.
	for t := 0; t < 16; t++ {
		if t == 0 || t == 3 || t == 15 {
			b.put(0, 2)
		} else {
			b.put(0, 3)
		}
	}
	if b.pos != 128 {
		t.Fatalf("block used %d bits, want 128", b.pos)
	}
	data := buildVTex(t, 4, 4, vtexFormatBC7, b.blk[:], false)
	img, err := decodeVTex(data)
	if err != nil {
		t.Fatal(err)
	}
	part := bc7Part3[0]
	wantBySubset := map[uint8]color.NRGBA{
		0: {255, 8, 8, 255},
		1: {8, 255, 8, 255},
		2: {8, 8, 255, 255},
	}
	for y := 0; y < 4; y++ {
		for x := 0; x < 4; x++ {
			s := part[y*4+x]
			if got := img.NRGBAAt(x, y); got != wantBySubset[s] {
				t.Errorf("texel (%d,%d) subset %d = %v, want %v",
					x, y, s, got, wantBySubset[s])
			}
		}
	}
}

// TestDecodeVTexBC7Mode1SharedPBit: mode 1 (2 subsets, 6 partition bits,
// RGB 6.6.6.1 with a P-bit SHARED per subset, 3-bit indices). Block:
// 2 + 6 + 4×3×6 + 2 + (16×3 − 2 anchors) = 128 bits.
//
// Partition id 0 selects bc7Part2[0] = {0,0,1,1,…} (columns 0-1 subset 0,
// columns 2-3 subset 1). Shared P: P0 → endpoints 0,1 (subset 0), P1 →
// endpoints 2,3 (subset 1). All endpoints raw R=0x3F, G=B=0:
//
//	subset 0 (P=0): R raw 0x3F → 0x7E → unquantize(126,7): 126<<1=252,
//	                 252|(252>>7)=252|1=253 → (253,0,0)
//	subset 1 (P=1): R → 0x7F → 127 → 127<<1=254, 254|1=255 → (255,2,2)
//	                 (G/B raw 0 with P=1 → 1 → 1<<1=2 → 2)
//
// Anchors (bc7Part2 row 0): subset 0 → texel 0, subset 1 → A2[0] = 15.
func TestDecodeVTexBC7Mode1SharedPBit(t *testing.T) {
	var b bc7Builder
	b.putMode(1)
	b.put(0, 6)                                            // partition id 0
	for _, raw := range []uint32{0x3F, 0x3F, 0x3F, 0x3F} { // R, 4 endpoints
		b.put(raw, 6)
	}
	for i := 0; i < 4; i++ {
		b.put(0, 6) // G
	}
	for i := 0; i < 4; i++ {
		b.put(0, 6) // B
	}
	b.put(0, 1) // shared P for subset 0's endpoints
	b.put(1, 1) // shared P for subset 1's endpoints
	// All indices 0; anchors at texels 0 (s0) and 15 (s1) → 2 bits.
	for t := 0; t < 16; t++ {
		if t == 0 || t == 15 {
			b.put(0, 2)
		} else {
			b.put(0, 3)
		}
	}
	if b.pos != 128 {
		t.Fatalf("block used %d bits, want 128", b.pos)
	}
	data := buildVTex(t, 4, 4, vtexFormatBC7, b.blk[:], false)
	img, err := decodeVTex(data)
	if err != nil {
		t.Fatal(err)
	}
	part := bc7Part2[0]
	for y := 0; y < 4; y++ {
		for x := 0; x < 4; x++ {
			want := color.NRGBA{253, 0, 0, 255}
			if part[y*4+x] == 1 {
				want = color.NRGBA{255, 2, 2, 255}
			}
			if got := img.NRGBAAt(x, y); got != want {
				t.Errorf("texel (%d,%d) subset %d = %v, want %v",
					x, y, part[y*4+x], got, want)
			}
		}
	}
}

// TestDecodeVTexBC7Mode5Rotation: mode 5 (single subset, RGB 7.7.7 +
// 8-bit alpha, separate 2-bit index streams, 2 rotation bits). Block:
// 6 + 2 + 2×3×7 + 2×8 + (16×2 − 1) + (16×2 − 1) = 128 bits.
//
// Color endpoints flat (255,0,0); alpha endpoints e0=0, e1=255; all
// color indices 0 → color (255,0,0), all alpha indices 0 → alpha 0.
// Rotation 1 swaps A↔R after interpolation → (0,0,0,255).
// Without the rotation the pixel would be (255,0,0,0) — the swap is the
// whole point of the test.
func TestDecodeVTexBC7Mode5Rotation(t *testing.T) {
	var b bc7Builder
	b.putMode(5)
	b.put(1, 2) // rotation = 1 (swap A and R)
	// color: R(e0)=0x7F, R(e1)=0x7F, G=0,0, B=0,0 — 7 bits each.
	for _, raw := range []uint32{0x7F, 0x7F, 0, 0, 0, 0} {
		b.put(raw, 7)
	}
	// alpha: A(e0)=0x00, A(e1)=0xFF — 8 bits each.
	b.put(0x00, 8)
	b.put(0xFF, 8)
	// primary (color) indices, all 0; anchor texel 0 → 1 bit.
	b.put(0, 1)
	for i := 1; i < 16; i++ {
		b.put(0, 2)
	}
	// secondary (alpha) indices, all 0; anchor texel 0 → 1 bit.
	b.put(0, 1)
	for i := 1; i < 16; i++ {
		b.put(0, 2)
	}
	if b.pos != 128 {
		t.Fatalf("block used %d bits, want 128", b.pos)
	}
	data := buildVTex(t, 4, 4, vtexFormatBC7, b.blk[:], false)
	img, err := decodeVTex(data)
	if err != nil {
		t.Fatal(err)
	}
	want := color.NRGBA{0, 0, 0, 255} // (255,0,0,A=0) with A↔R swapped
	for y := 0; y < 4; y++ {
		for x := 0; x < 4; x++ {
			if got := img.NRGBAAt(x, y); got != want {
				t.Fatalf("texel (%d,%d) = %v, want %v", x, y, got, want)
			}
		}
	}
}

// TestDecodeVTexBC7ReservedMode: a zero low byte is a reserved mode
// (≥ 8) — decode must refuse it rather than invent pixels.
func TestDecodeVTexBC7ReservedMode(t *testing.T) {
	raw := make([]byte, 16) // all zero → mode ≥ 8
	data := buildVTex(t, 4, 4, vtexFormatBC7, raw, false)
	if _, err := decodeVTex(data); err == nil {
		t.Fatal("reserved-mode block decoded without error")
	}
}

// TestDecodeVTexRejectsTruncated: neither decoder may panic or accept a
// short pixel payload — truncated input is an error.
func TestDecodeVTexRejectsTruncated(t *testing.T) {
	cases := map[string]struct {
		format int
		pix    []byte
	}{
		"dxt1 short": {vtexFormatDXT1, make([]byte, 7)}, // needs 8
		"bc7 short":  {vtexFormatBC7, make([]byte, 15)}, // needs 16
	}
	for name, tc := range cases {
		// decodePixels is the decoder entry the container walk feeds;
		// buildVTex rejects short fixtures by construction.
		if img, err := decodePixels(tc.pix, 4, 4, tc.format, nil); err == nil {
			t.Errorf("%s: decoded %v without error", name, img)
		}
	}
}

// TestDecodePixelsGarbageNoPanic: random block bytes must never panic.
// Reserved modes and layout overruns are errors; anything else decodes
// deterministically (garbage in, defined pixels out).
func TestDecodePixelsGarbageNoPanic(t *testing.T) {
	// xorshift over both block formats; fixed seed → deterministic.
	seed := uint32(0x9E3779B9)
	next := func() byte {
		seed ^= seed << 13
		seed ^= seed >> 17
		seed ^= seed << 5
		return byte(seed)
	}
	for _, tc := range []struct {
		format int
		bpp    int
	}{{vtexFormatDXT1, 8}, {vtexFormatBC7, 16}} {
		for i := 0; i < 256; i++ {
			// a 4×4 image is exactly one block for both formats.
			pix := make([]byte, tc.bpp)
			for j := range pix {
				pix[j] = next()
			}
			func() {
				defer func() {
					if r := recover(); r != nil {
						t.Fatalf("format %d garbage panicked: %v", tc.format, r)
					}
				}()
				_, _ = decodePixels(pix, 4, 4, tc.format, nil)
			}()
		}
	}
}

// TestImageSizeBlockFormats: DXT1 blocks are 8 bytes, DXT5/BC7 16 —
// the mip walk sizes every stored mip from this.
func TestImageSizeBlockFormats(t *testing.T) {
	if got := imageSize(4, 4, 8); got != 8 {
		t.Errorf("4×4 DXT1 = %d, want 8", got)
	}
	if got := imageSize(5, 5, 8); got != 32 { // 2×2 blocks × 8
		t.Errorf("5×5 DXT1 = %d, want 32", got)
	}
	if got := imageSize(4, 4, 16); got != 16 {
		t.Errorf("4×4 BC7 = %d, want 16", got)
	}
	if got := imageSize(1024, 1024, 8); got != 1024*1024/2 {
		t.Errorf("1024² DXT1 = %d, want %d", got, 1024*1024/2)
	}
}

// TestDecodeBC4Grey pins the one-channel format (27): a 4×4 block whose
// endpoints are 200 and 10, with the top two rows on index 0 (200) and the
// bottom two on index 1 (10). Every texel comes out grey and opaque.
func TestDecodeBC4Grey(t *testing.T) {
	raw := make([]byte, 8)
	raw[0], raw[1] = 200, 10
	var bits uint64
	for tx := 0; tx < 16; tx++ {
		if tx >= 8 {
			bits |= 1 << (3 * tx)
		}
	}
	for i := 0; i < 6; i++ {
		raw[2+i] = byte(bits >> (8 * i))
	}
	img, err := decodePixels(raw, 4, 4, vtexFormatBC4, nil)
	if err != nil {
		t.Fatal(err)
	}
	for y := 0; y < 4; y++ {
		want := uint8(200)
		if y >= 2 {
			want = 10
		}
		for x := 0; x < 4; x++ {
			got := img.NRGBAAt(x, y)
			if got != (color.NRGBA{want, want, want, 255}) {
				t.Fatalf("texel (%d,%d) = %v, want grey %d", x, y, got, want)
			}
		}
	}
	if _, err := decodePixels(raw[:7], 4, 4, vtexFormatBC4, nil); err == nil {
		t.Fatal("truncated BC4 data decoded without error")
	}
}

// bc7AlphaTexture builds a 4×4 mode-6 BC7 texture (one block) whose left
// half is fully transparent and right half fully opaque: e0 = RGBA
// (…, raw a=0, P=0) → alpha 0; e1 = (…, raw a=0x7F, P=1) → alpha 255;
// color index 0 on the left half, 15 on the right half (mode 6 uses one
// combined index for color and alpha).
func bc7AlphaTexture(t *testing.T) []byte {
	t.Helper()
	var b bc7Builder
	b.putMode(6)
	// color e0/e1: any distinct RGB, raw 7-bit (values chosen per channel);
	// alpha e0/e1 raw 7-bit (mode 6 is RGBA 7.7.7.7 + 1 P-bit each).
	for _, raw := range []uint32{0x10, 0x7F, 0x20, 0x7F, 0x30, 0x7F} {
		b.put(raw, 7)
	}
	b.put(0, 7) // A(e0) raw → P=0 → 0
	b.put(0x7F, 7)
	b.put(0, 1) // P(e0)
	b.put(1, 1) // P(e1)
	// indices: left half (texels 0-7... no — raster order: texels 0-3 row0,
	// 4-7 row1, …; "left half" = x<2 = texels {0,1,4,5,8,9,12,13}) = 0,
	// right half = 15. Anchor texel 0 stores 3 bits.
	for tx := 0; tx < 16; tx++ {
		x := tx % 4
		idx := uint32(15)
		if x < 2 {
			idx = 0
		}
		if tx == 0 {
			b.put(idx, 3)
		} else {
			b.put(idx, 4)
		}
	}
	if b.pos != 128 {
		t.Fatalf("bc7AlphaTexture used %d bits, want 128", b.pos)
	}
	return b.blk[:]
}

// TestLabelPathComposesBC7Material pins the composed-coverage label path
// on a BC7 color texture: before the BC7 decoder existed, decodeBaseTexture
// failed on format 20 and the material fell to the unknown bucket. With the
// decoder, the same material composes to a real label — solid when the draw
// maps the opaque half, clear when it maps the transparent half — and the
// label drives nothing else (the buckets and precedence are pinned in
// render_alpha_test.go).
func TestLabelPathComposesBC7Material(t *testing.T) {
	const texPath = "materials/test/bc7_alpha.vtex_c"
	vtex := buildVTex(t, 4, 4, vtexFormatBC7, bc7AlphaTexture(t), false)
	v := fakeReader{texPath: vtex}

	decl := &materialDecl{
		shader:   "csgo_vertexlitgeneric",
		flags:    map[string]bool{"F_ALPHA_TEST": true},
		colorTex: "materials/test/bc7_alpha.vtex",
	}
	table := []string{"bc7.vmat"}
	// Draw covering the whole texture: 8/16 opaque = 0.5 → solid.
	uvsFull, trisFull := quadUVs(0, 0, 1, 1)
	mapsFull := []source2.Mesh{{Vertices: make([]source2.Vec3, 4), Triangles: trisFull, UVs: uvsFull}}
	labels := materialLabels(table, []*materialDecl{decl}, mapsFull, [][]uint16{{0, 0}}, v)
	if labels[0] != labelSolid {
		t.Errorf("full draw label = %s, want solid (BC7 texture composed)", labelNames[labels[0]])
	}
	// Draw over the transparent half only: cov 0 → clear.
	uvsLeft, trisLeft := quadUVs(0, 0, 0.5, 1)
	mapsLeft := []source2.Mesh{{Vertices: make([]source2.Vec3, 4), Triangles: trisLeft, UVs: uvsLeft}}
	labels = materialLabels(table, []*materialDecl{decl}, mapsLeft, [][]uint16{{0, 0}}, v)
	if labels[0] != labelClear {
		t.Errorf("transparent-half draw label = %s, want clear", labelNames[labels[0]])
	}
	// Same material with the texture absent still falls to unknown — the
	// decode failure path is unchanged.
	labels = materialLabels(table, []*materialDecl{decl}, mapsFull, [][]uint16{{0, 0}}, fakeReader{})
	if labels[0] != labelUnknown {
		t.Errorf("missing-texture label = %s, want unknown", labelNames[labels[0]])
	}
}

// --- PNG-stream textures -------------------------------------------------

// TestDecodeVTexPNGDXT5Format covers format 18 (PNG_DXT5): the per-map
// loading-screen slides store every mip as a whole PNG stream, exactly
// like format 16 — VRF decodes the two identically — so 18 routes
// through readPNGMip0 rather than the fixed-size mip walk (which
// pixelBPP refuses by construction: it has no entry for a PNG stream).
// A one-mip texture decodes to the PNG's exact pixels; a multi-mip
// stream skips the smaller PNGs by their own lengths first.
func TestDecodeVTexPNGDXT5Format(t *testing.T) {
	if pixelBPP(vtexFormatPNGDXT5) != 0 {
		t.Fatalf("pixelBPP(%d) = %d — a PNG stream has no linear size, the walk must not take it",
			vtexFormatPNGDXT5, pixelBPP(vtexFormatPNGDXT5))
	}
	const w, h = 6, 4
	src := image.NewNRGBA(image.Rect(0, 0, w, h))
	for i := range src.Pix {
		src.Pix[i] = byte(i*7 + 1)
	}
	data := buildVTex(t, w, h, vtexFormatPNGDXT5, pngBytes(t, src), false)
	img, err := decodeVTex(data)
	if err != nil {
		t.Fatalf("decodeVTex(PNG_DXT5): %v", err)
	}
	if img.Bounds().Dx() != w || img.Bounds().Dy() != h {
		t.Fatalf("bounds %v, want %dx%d", img.Bounds(), w, h)
	}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			if got, want := img.NRGBAAt(x, y), src.NRGBAAt(x, y); got != want {
				t.Fatalf("pixel (%d,%d) = %v, want %v", x, y, got, want)
			}
		}
	}

	// Two mips, smallest stored first: the 3×2 PNG (mip 1) is skipped by
	// its own length before mip 0 decodes — the same walk format 16 uses.
	small := image.NewNRGBA(image.Rect(0, 0, 3, 2))
	for i := range small.Pix {
		small.Pix[i] = byte(i + 1)
	}
	mips := append(pngBytes(t, small), pngBytes(t, src)...)
	got, err := readPNGMip0(mips, w, h, 2)
	if err != nil {
		t.Fatalf("readPNGMip0 two mips: %v", err)
	}
	if got.NRGBAAt(w-1, h-1) != src.NRGBAAt(w-1, h-1) {
		t.Error("two-mip decode read the wrong mip")
	}
}
