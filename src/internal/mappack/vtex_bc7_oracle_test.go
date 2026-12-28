package mappack

import (
	"fmt"
	"image"
	"math/bits"
)

// This file keeps the BC7 decoder as it was before the table-driven rewrite
// in vtex.go. It is the oracle: the tests decode the same blocks with both and
// require the same bytes, the same error, and the same partly written picture.

// oldBC7Reader is the bit by bit reader the oracle decoder uses.
type oldBC7Reader struct {
	blk *[16]byte
	pos int
	err bool
}

func (r *oldBC7Reader) get(n int) uint32 {
	if n <= 0 || r.pos+n > 128 {
		r.err = true
		return 0
	}
	v := oldBC7Get(r.blk, r.pos, n)
	r.pos += n
	return v
}

// oracleDecodeBC7 decodes BC7 (format 20) blocks into img.
func oracleDecodeBC7(raw []byte, img *image.NRGBA) error {
	w, h := img.Bounds().Dx(), img.Bounds().Dy()
	bw, bh := (w+3)/4, (h+3)/4
	want := bw * bh * 16
	if len(raw) < want {
		return fmt.Errorf("vtex: BC7 data %d < %d", len(raw), want)
	}
	var blk [16]byte
	for by := 0; by < bh; by++ {
		for bx := 0; bx < bw; bx++ {
			copy(blk[:], raw[(by*bw+bx)*16:])
			if err := oracleDecodeBC7Block(&blk, img, bx*4, by*4, w, h); err != nil {
				return err
			}
		}
	}
	return nil
}

// oracleUnquant expands a prec-bit endpoint component to 8 bits: shift the
// MSB to bit 7, then replicate it into the revealed low bits.
func oracleUnquant(v uint32, prec int) uint8 {
	if prec >= 8 {
		return uint8(v)
	}
	x := v << (8 - prec)
	return uint8(x | (x >> prec))
}

// oracleInterp interpolates one channel: ((64-w)*e0 + w*e1 + 32) >> 6.
func oracleInterp(e0, e1 uint8, idx, prec int) uint8 {
	var w int
	switch prec {
	case 2:
		w = int(bc7Weight2[idx])
	case 3:
		w = int(bc7Weight3[idx])
	default:
		w = int(bc7Weight4[idx])
	}
	return uint8(((64-w)*int(e0) + w*int(e1) + 32) >> 6)
}

// oracleDecodeBC7Block decodes one 16-byte BC7 block onto img at (x0,y0).
func oracleDecodeBC7Block(blk *[16]byte, img *image.NRGBA, x0, y0, w, h int) error {
	mode := bits.TrailingZeros8(blk[0])
	if mode > 7 {
		return fmt.Errorf("vtex: BC7 reserved block mode")
	}
	info := &bc7Modes[mode]
	br := &oldBC7Reader{blk: blk, pos: mode + 1}

	pid, rot, sel := 0, 0, 0
	if info.partitionBits > 0 {
		pid = int(br.get(info.partitionBits))
	}
	if info.rotationBits > 0 {
		rot = int(br.get(info.rotationBits))
	}
	if info.indexSelBits > 0 {
		sel = int(br.get(info.indexSelBits))
	}

	// Endpoints: channel-major (all R, then G, then B, then A), endpoint
	// index = 2*subset + endpoint within each channel.
	n := 2 * info.subsets
	var raw [6][4]uint8
	for ch := 0; ch < 3; ch++ {
		for i := 0; i < n; i++ {
			raw[i][ch] = uint8(br.get(info.colorBits))
		}
	}
	if info.alphaBits > 0 {
		for i := 0; i < n; i++ {
			raw[i][3] = uint8(br.get(info.alphaBits))
		}
	}

	// P-bits follow the endpoints: shared (one per subset, mode 1) or
	// unique (one per endpoint). Each P-bit becomes the component LSB.
	var pb [6]uint8
	switch {
	case info.sharedP:
		pb[0], pb[1] = uint8(br.get(1)), uint8(br.get(1))
	case info.pbits > 0:
		for i := 0; i < n; i++ {
			pb[i] = uint8(br.get(1))
		}
	}
	precC := info.colorBits
	precA := info.alphaBits
	if info.pbits > 0 {
		precC++
		if precA > 0 {
			precA++
		}
	}
	var ep [6][4]uint8
	for i := 0; i < n; i++ {
		pi := i
		if info.sharedP {
			pi = i / 2
		}
		for ch := 0; ch < 3; ch++ {
			v := uint32(raw[i][ch])
			if info.pbits > 0 {
				v = v<<1 | uint32(pb[pi])
			}
			ep[i][ch] = oracleUnquant(v, precC)
		}
		if info.alphaBits > 0 {
			v := uint32(raw[i][3])
			if info.pbits > 0 {
				v = v<<1 | uint32(pb[pi])
			}
			ep[i][3] = oracleUnquant(v, precA)
		} else {
			ep[i][3] = 255
		}
	}

	// Subset per texel (raster order) and each subset's anchor texel.
	var subset [16]uint8
	switch info.subsets {
	case 2:
		subset = bc7Part2[pid]
	case 3:
		subset = bc7Part3[pid]
	}
	anchor := func(s int) int {
		if s == 0 {
			return 0
		}
		switch info.subsets {
		case 2:
			return int(bc7Anchor2[pid])
		case 3:
			if s == 1 {
				return int(bc7Anchor3a[pid])
			}
			return int(bc7Anchor3b[pid])
		}
		return 0 // single subset: only anchor is texel 0 (handled above)
	}

	// Primary index stream (all modes), then secondary (modes 4,5). The
	// anchor texel of each subset stores one bit fewer; the secondary
	// stream's single subset anchors texel 0.
	var idx1, idx2 [16]uint8
	for t := 0; t < 16; t++ {
		nb := info.indexBits
		if t == anchor(int(subset[t])) {
			nb--
		}
		idx1[t] = uint8(br.get(nb))
	}
	if info.index2Bits > 0 {
		for t := 0; t < 16; t++ {
			nb := info.index2Bits
			if t == 0 {
				nb--
			}
			idx2[t] = uint8(br.get(nb))
		}
	}
	if br.err || br.pos != 128 {
		return fmt.Errorf("vtex: BC7 block field layout overruns 128 bits")
	}

	for t := 0; t < 16; t++ {
		x, y := x0+t%4, y0+t/4
		if x >= w || y >= h {
			continue
		}
		s := int(subset[t])
		e0, e1 := ep[2*s], ep[2*s+1]
		// Color index: the selector (mode 4) routes the secondary
		// stream to color when set; everyone else uses the primary.
		ci, cp := int(idx1[t]), info.indexBits
		if info.indexSelBits > 0 && sel == 1 {
			ci, cp = int(idx2[t]), info.index2Bits
		}
		var out [4]uint8
		for ch := 0; ch < 3; ch++ {
			out[ch] = oracleInterp(e0[ch], e1[ch], ci, cp)
		}
		switch {
		case info.alphaBits == 0:
			out[3] = 255
		case info.index2Bits == 0: // modes 6,7: one combined index
			out[3] = oracleInterp(e0[3], e1[3], ci, cp)
		case info.indexSelBits > 0 && sel == 1: // mode 4: alpha takes primary
			out[3] = oracleInterp(e0[3], e1[3], int(idx1[t]), info.indexBits)
		default: // modes 4 (sel 0) and 5: alpha takes secondary
			out[3] = oracleInterp(e0[3], e1[3], int(idx2[t]), info.index2Bits)
		}
		// Rotation (modes 4,5) swaps the scalar channel back after
		// interpolation: 1 = A↔R, 2 = A↔G, 3 = A↔B.
		switch rot {
		case 1:
			out[0], out[3] = out[3], out[0]
		case 2:
			out[1], out[3] = out[3], out[1]
		case 3:
			out[2], out[3] = out[3], out[2]
		}
		o := img.PixOffset(x, y)
		img.Pix[o+0] = out[0]
		img.Pix[o+1] = out[1]
		img.Pix[o+2] = out[2]
		img.Pix[o+3] = out[3]
	}
	return nil
}
