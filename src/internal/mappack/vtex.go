package mappack

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	"image/draw"
	"image/png"
	"math/bits"

	"github.com/klauspost/compress/zstd"
	"github.com/pierrec/lz4/v4"
)

// Source 2 vtex_c decoder: resource container → texture header → pixel
// data → image.NRGBA. The container layout (28-byte header, block index
// with position-relative offsets, DATA block) follows
// https://s2v.app/ValveResourceFormat/guides/read-resource.html and the
// texture header follows VRF's Texture.Read; enum values come from
// VTexFormat/VTexExtraData. CS2 radars are 1024×1024, 1 mip, either
// BGRA8888 (format 28) or DXT5 (format 2) with an LZ4-compressed mip —
// verified across every *_radar_psd.vtex_c in pak01_dir.vpk (CS2.md).

// VTexFormat values used here (VTexFormat.cs).
const (
	vtexFormatDXT1     = 1
	vtexFormatDXT5     = 2
	vtexFormatRGBA8888 = 4
	vtexFormatBC7      = 20
	// vtexFormatPNGRGBA8888 (16) and vtexFormatPNGDXT5 (18) store every mip
	// as a complete PNG stream (VRF decodes PNG_DXT5 IDENTICALLY to
	// PNG_RGBA8888 — the enum name describes the in-memory layout the
	// texture had before it was baked to PNG, not the stored bytes): no
	// fixed size, decoded by readPNGMip0. The raster game icons
	// (teamcounter_skull_png.vtex_c, 91×91, one mip) use 16; the per-map
	// loading-screen slides (panorama/images/map_icons/screenshots/…)
	// use 18.
	vtexFormatPNGRGBA8888 = 16
	vtexFormatPNGDXT5     = 18
	vtexFormatBC4         = 27 // ATI1N: one channel
	vtexFormatBGRA8888    = 28
)

// isPNGStreamFormat reports whether format stores each mip as a complete
// PNG file (see the two PNG_* constants): those textures skip the
// fixed-size mip walk entirely and decode through readPNGMip0.
func isPNGStreamFormat(format int) bool {
	return format == vtexFormatPNGRGBA8888 || format == vtexFormatPNGDXT5
}

// COMPRESSED_MIP_SIZE (extra data type 4) compression methods.
const (
	mipCompressNone = 0
	mipCompressLZ4  = 1
	mipCompressZstd = 2
)

// resourceBlock parses a Source 2 resource container (16-byte header:
// fileSize, headerVersion, version, blockOffset, blockCount) and returns
// the offset and size of the block named by fourCC. The block index is a
// run of 12-byte entries {FourCC, rel offset, size} where the offset is
// relative to the position of the offset field itself (s2v.app
// read-resource guide). The ONE block-table parser: decodeVTex (textures),
// decodeVSVG (equipment silhouettes) and decodeVSnd (audio — the CTRL
// block of a v5 .vsnd_c) share it.
// kind prefixes error messages with the caller's resource name.
func resourceBlock(data []byte, fourCC, kind string) (off, size int, err error) {
	const resHeaderSize = 16
	if len(data) < resHeaderSize {
		return 0, 0, fmt.Errorf("%s: %d bytes is too short for a header", kind, len(data))
	}
	blockCount := int(binary.LittleEndian.Uint32(data[12:16]))
	tablePos := int(8 + binary.LittleEndian.Uint32(data[8:12]))
	found := false
	for i := 0; i < blockCount; i++ {
		p := tablePos + i*12
		if p+12 > len(data) {
			return 0, 0, fmt.Errorf("%s: block table overruns file", kind)
		}
		if string(data[p:p+4]) == fourCC {
			off = p + 4 + int(binary.LittleEndian.Uint32(data[p+4:p+8]))
			size = int(binary.LittleEndian.Uint32(data[p+8 : p+12]))
			found = true
		}
	}
	if !found || off < 0 || size < 0 || off+size > len(data) {
		return 0, 0, fmt.Errorf("%s: missing or truncated %s block", kind, fourCC)
	}
	return off, size, nil
}

// resourceDataBlock is resourceBlock for the DATA block — the texture and
// silhouette decoders keep their call sites so the block-table walk itself
// stays in one place (resourceBlock).
func resourceDataBlock(data []byte, kind string) (off, size int, err error) {
	return resourceBlock(data, "DATA", kind)
}

// decodeVTex parses a Source 2 texture resource and returns mip 0 (the
// full-resolution image) as NRGBA.
func decodeVTex(data []byte) (*image.NRGBA, error) {
	return decodeVTexRows(data, nil)
}

// decodeVTexRows is decodeVTex with the block rows of a BC decode run by rows (nil: in order).
func decodeVTexRows(data []byte, rows blockRows) (*image.NRGBA, error) {
	w, h, format, raw, err := vtexRawMip0(data)
	if err != nil {
		return nil, err
	}
	return decodePixels(raw, w, h, format, rows)
}

// vtexRawMip0 is decodeVTex's container/header parse, smaller-mip skip and
// mip-0 decompression, stopping at the raw top-level pixel bytes. Formats
// stored as complete PNG streams (PNG_RGBA8888, PNG_DXT5) are decoded and
// returned as raw RGBA8888. It exists as the container half of decodeVTex so a caller
// can reach the raw blocks without re-deriving the walk (decodePixels
// decodes every format the walk sizes).
func vtexRawMip0(data []byte) (int, int, int, []byte, error) {
	// --- resource container header (16 bytes: fileSize, headerVersion,
	// version, blockOffset, blockCount) ---
	const resHeaderSize = 16
	if len(data) < resHeaderSize {
		return 0, 0, 0, nil, fmt.Errorf("vtex: %d bytes is too short for a header", len(data))
	}
	if headerVersion := binary.LittleEndian.Uint16(data[4:6]); headerVersion != 12 {
		return 0, 0, 0, nil, fmt.Errorf("vtex: header version %d (want 12)", headerVersion)
	}
	dataOff, dataSize, err := resourceDataBlock(data, "vtex")
	if err != nil {
		return 0, 0, 0, nil, err
	}
	if dataSize < 40 {
		return 0, 0, 0, nil, fmt.Errorf("vtex: missing or truncated DATA block")
	}

	// --- texture header inside the DATA block (VRF Texture.Read) ---
	d := data[dataOff : dataOff+dataSize]
	if ver := binary.LittleEndian.Uint16(d[0:2]); ver != 1 {
		return 0, 0, 0, nil, fmt.Errorf("vtex: texture version %d (want 1)", ver)
	}
	width := int(binary.LittleEndian.Uint16(d[20:22]))
	height := int(binary.LittleEndian.Uint16(d[22:24]))
	depth := int(binary.LittleEndian.Uint16(d[24:26]))
	format := int(d[26])
	numMips := int(d[27])
	if width <= 0 || height <= 0 || depth <= 0 {
		return 0, 0, 0, nil, fmt.Errorf("vtex: bad dimensions %dx%dx%d", width, height, depth)
	}
	if numMips < 1 {
		return 0, 0, 0, nil, fmt.Errorf("vtex: numMips=%d", numMips)
	}

	// Extra data: extraDataOffset(u32)@32, extraDataCount(u32)@36; the
	// table starts at 40 + (extraDataOffset - 8), entries are
	// {type(u32), offset(u32), size(u32)} with payload at
	// entryEnd + offset - 8 (VRF: position after the 12-byte entry,
	// then += offset - 8).
	mipMethod := uint32(mipCompressNone)
	var compressedSizes []int
	extraDataOffset := int(binary.LittleEndian.Uint32(d[32:36]))
	extraDataCount := int(binary.LittleEndian.Uint32(d[36:40]))
	pos := dataOff + 40 + (extraDataOffset - 8)
	for i := 0; i < extraDataCount; i++ {
		if pos+12 > len(data) {
			return 0, 0, 0, nil, fmt.Errorf("vtex: extra data table overruns file")
		}
		etype := binary.LittleEndian.Uint32(data[pos : pos+4])
		eoff := int(binary.LittleEndian.Uint32(data[pos+4 : pos+8]))
		next := pos + 12
		if etype == 4 { // COMPRESSED_MIP_SIZE
			base := next + eoff - 8
			if base+12 > len(data) {
				return 0, 0, 0, nil, fmt.Errorf("vtex: compressed mip table overruns file")
			}
			method := binary.LittleEndian.Uint32(data[base : base+4])
			mipsOff := int(binary.LittleEndian.Uint32(data[base+4 : base+8]))
			mips := int(binary.LittleEndian.Uint32(data[base+8 : base+12]))
			switch method {
			case mipCompressNone, mipCompressLZ4, mipCompressZstd:
			default:
				return 0, 0, 0, nil, fmt.Errorf("vtex: unknown mip compression method %d", method)
			}
			mipMethod = method
			if mips > 0 {
				if mips > numMips {
					mips = numMips
				}
				// sizes array at (after the 12-byte header) + mipsOff - 8
				sizesAt := base + 4 + mipsOff
				if sizesAt+4*mips > len(data) {
					return 0, 0, 0, nil, fmt.Errorf("vtex: mip size array overruns file")
				}
				compressedSizes = make([]int, mips)
				for m := 0; m < mips; m++ {
					compressedSizes[m] = int(int32(binary.LittleEndian.Uint32(
						data[sizesAt+4*m : sizesAt+4*m+4])))
				}
			}
		}
		pos = next
	}

	// --- pixel data: mips stored smallest-first after the DATA block ---
	pix := data[dataOff+dataSize:]
	raw, err := readMip0Raw(pix, width, height, format, numMips, compressedSizes, mipMethod)
	if isPNGStreamFormat(format) {
		format = vtexFormatRGBA8888 // the PNG stream was decoded into an RGBA raster
	}
	return width, height, format, raw, err
}

// readMip0Raw skips the smaller mips (stored first) and decompresses mip 0,
// returning its raw pixel bytes. PNG-stream textures are decoded here and
// returned as RGBA8888 bytes (the one format the streams normalize to).
func readMip0Raw(pix []byte, w, h, format, numMips int, compressed []int, method uint32) ([]byte, error) {
	if isPNGStreamFormat(format) {
		img, err := readPNGMip0(pix, w, h, numMips)
		if err != nil {
			return nil, err
		}
		return img.Pix, nil
	}
	bpp := pixelBPP(format)
	if bpp == 0 {
		return nil, fmt.Errorf("vtex: unsupported format %d", format)
	}
	uncompressed := imageSize(w, h, bpp)

	// Skip smaller mips (mip m is w>>m × h>>m); stored size is the
	// compressed length when compression kicked in for that mip.
	skip := 0
	for m := numMips - 1; m >= 1; m-- {
		u := imageSize(w>>m, h>>m, bpp)
		sz := u
		if m < len(compressed) && compressed[m] > 0 && compressed[m] < u {
			sz = compressed[m]
		}
		skip += sz
	}
	if skip > len(pix) {
		return nil, fmt.Errorf("vtex: mip skip %d exceeds %d pixel bytes", skip, len(pix))
	}
	body := pix[skip:]

	// Mip 0: stored compressed when that is smaller than uncompressed.
	stored := uncompressed
	if len(compressed) > 0 && compressed[0] > 0 && compressed[0] < uncompressed {
		stored = compressed[0]
	}
	if stored > len(body) {
		return nil, fmt.Errorf("vtex: mip0 needs %d bytes, have %d", stored, len(body))
	}
	raw := body[:stored]
	if stored < uncompressed {
		dec := make([]byte, uncompressed)
		switch method {
		case mipCompressLZ4:
			n, err := lz4.UncompressBlock(raw, dec)
			if err != nil {
				return nil, fmt.Errorf("vtex: lz4: %w", err)
			}
			if n != uncompressed {
				return nil, fmt.Errorf("vtex: lz4 decoded %d bytes, want %d", n, uncompressed)
			}
		case mipCompressZstd:
			out, err := zstdDecompress(raw, uncompressed)
			if err != nil {
				return nil, fmt.Errorf("vtex: zstd: %w", err)
			}
			dec = out
		default:
			return nil, fmt.Errorf("vtex: mip compressed but method is %d", method)
		}
		raw = dec
	}
	return raw, nil
}

// readPNGMip0 is readMip0 for the PNG-stream formats (vtexFormatPNGRGBA8888
// and vtexFormatPNGDXT5 — same stored layout, see isPNGStreamFormat). Each
// mip is a whole PNG file, so there is no size table to consult: the smaller
// mips (stored first, mip numMips-1 down to 1) are skipped by walking each
// stream to its IEND chunk, then mip 0's stream is decoded and checked
// against the header size. Only a mip whose PNG decodes to exactly w×h is
// accepted.
func readPNGMip0(pix []byte, w, h, numMips int) (*image.NRGBA, error) {
	for m := numMips - 1; m >= 1; m-- {
		n, err := pngStreamLen(pix)
		if err != nil {
			return nil, fmt.Errorf("vtex: mip %d: %w", m, err)
		}
		pix = pix[n:]
	}
	n, err := pngStreamLen(pix)
	if err != nil {
		return nil, fmt.Errorf("vtex: mip0: %w", err)
	}
	src, err := png.Decode(bytes.NewReader(pix[:n]))
	if err != nil {
		return nil, fmt.Errorf("vtex: mip0 png: %w", err)
	}
	b := src.Bounds()
	if b.Dx() != w || b.Dy() != h {
		return nil, fmt.Errorf("vtex: mip0 png is %dx%d, header says %dx%d", b.Dx(), b.Dy(), w, h)
	}
	out := image.NewNRGBA(image.Rect(0, 0, w, h))
	draw.Draw(out, out.Bounds(), src, b.Min, draw.Src)
	return out, nil
}

// pngStreamLen returns the byte length of the PNG file at the start of b:
// the 8-byte signature followed by length/type/data/CRC chunks through the
// IEND chunk. Chunk lengths are checked against the data, so a truncated
// or non-PNG stream is an error rather than a bad slice.
func pngStreamLen(b []byte) (int, error) {
	const sig = "\x89PNG\r\n\x1a\n"
	if len(b) < 8 || string(b[:8]) != sig {
		return 0, fmt.Errorf("no PNG signature")
	}
	pos := uint64(8)
	for {
		if pos+8 > uint64(len(b)) {
			return 0, fmt.Errorf("PNG chunk header overruns data")
		}
		n := uint64(binary.BigEndian.Uint32(b[pos : pos+4]))
		typ := string(b[pos+4 : pos+8])
		pos += 12 + n // length, type, data, CRC
		if pos > uint64(len(b)) {
			return 0, fmt.Errorf("PNG chunk %q overruns data", typ)
		}
		if typ == "IEND" {
			return int(pos), nil
		}
	}
}

// zstdDecompress expands a single Zstd-compressed mip.
func zstdDecompress(src []byte, want int) ([]byte, error) {
	d, err := zstd.NewReader(nil)
	if err != nil {
		return nil, err
	}
	defer d.Close()
	out, err := d.DecodeAll(src, make([]byte, 0, want))
	if err != nil {
		return nil, err
	}
	if len(out) != want {
		return nil, fmt.Errorf("zstd decoded %d bytes, want %d", len(out), want)
	}
	return out, nil
}

// pixelBPP returns bytes per pixel for linear formats, or bytes per 4×4
// block for the block-compressed ones (DXT1 8, DXT5/BC7 16); 0 when
// unsupported.
func pixelBPP(format int) int {
	switch format {
	case vtexFormatBGRA8888, vtexFormatRGBA8888:
		return 4
	case vtexFormatDXT1, vtexFormatBC4:
		return 8
	case vtexFormatDXT5, vtexFormatBC7:
		return 16
	default:
		return 0
	}
}

// imageSize is the stored byte size of a w×h image at bpp (block sizes
// round dimensions up to 4 and multiply by the block's byte count).
func imageSize(w, h, bpp int) int {
	if bpp == 8 || bpp == 16 {
		bw, bh := (w+3)/4, (h+3)/4
		if bw < 1 {
			bw = 1
		}
		if bh < 1 {
			bh = 1
		}
		return bw * bh * bpp
	}
	return w * h * bpp
}

// decodePixels converts raw top-level pixels to NRGBA.
func decodePixels(raw []byte, w, h, format int, rows blockRows) (*image.NRGBA, error) {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	switch format {
	case vtexFormatBGRA8888:
		want := w * h * 4
		if len(raw) < want {
			return nil, fmt.Errorf("vtex: BGRA data %d < %d", len(raw), want)
		}
		for i := 0; i < w*h; i++ {
			o := i * 4
			img.Pix[o+0] = raw[o+2] // R
			img.Pix[o+1] = raw[o+1] // G
			img.Pix[o+2] = raw[o+0] // B
			img.Pix[o+3] = raw[o+3] // A
		}
		return img, nil
	case vtexFormatRGBA8888:
		want := w * h * 4
		if len(raw) < want {
			return nil, fmt.Errorf("vtex: RGBA data %d < %d", len(raw), want)
		}
		copy(img.Pix, raw[:want])
		return img, nil
	case vtexFormatDXT1:
		if err := decodeDXT1(raw, img, rows); err != nil {
			return nil, err
		}
		return img, nil
	case vtexFormatDXT5:
		if err := decodeDXT5(raw, img); err != nil {
			return nil, err
		}
		return img, nil
	case vtexFormatBC4:
		if err := decodeBC4(raw, img); err != nil {
			return nil, err
		}
		return img, nil
	case vtexFormatBC7:
		if err := decodeBC7(raw, img, rows); err != nil {
			return nil, err
		}
		return img, nil
	}
	return nil, fmt.Errorf("vtex: unsupported format %d", format)
}

// decodeDXT1 decodes BC1/DXT1 blocks (8 bytes per 4×4: two RGB565
// endpoints then 32 index bits, 2 per texel in raster order) into img.
// DXT1 has no separate alpha block — its 1-bit alpha is the BC1
// three-color mode. When color0 > color1 (unsigned 16-bit compare) the
// block carries four opaque colors. When color0 <= color1 the palette is
// color0, color1, their average, and transparent black: texel index 3 then
// decodes to RGBA (0,0,0,0), the classic S3TC punch-through. DXGI
// BC1_UNORM — the format the external DDS bridge maps DXT1 to — decodes
// identically.
func decodeDXT1(raw []byte, img *image.NRGBA, rows blockRows) error {
	w, h := img.Bounds().Dx(), img.Bounds().Dy()
	bw, bh := (w+3)/4, (h+3)/4
	want := bw * bh * 8
	if len(raw) < want {
		return fmt.Errorf("vtex: DXT1 data %d < %d", len(raw), want)
	}
	return blockRowsOf(rows)(bh, func(by int) error {
		var blk [8]byte
		for bx := 0; bx < bw; bx++ {
			copy(blk[:], raw[(by*bw+bx)*8:])
			decodeDXT1Block(&blk, img, bx*4, by*4, w, h)
		}
		return nil
	})
}

func decodeDXT1Block(blk *[8]byte, img *image.NRGBA, x0, y0, w, h int) {
	c0 := binary.LittleEndian.Uint16(blk[0:2])
	c1 := binary.LittleEndian.Uint16(blk[2:4])
	r0, g0, b0 := rgb565(c0)
	r1, g1, b1 := rgb565(c1)
	var pal [4][4]byte // RGBA
	pal[0] = [4]byte{r0, g0, b0, 255}
	pal[1] = [4]byte{r1, g1, b1, 255}
	if c0 > c1 {
		// Four opaque colors (D3D11 BC1: color_2 = (2*c0+c1)/3, …).
		pal[2] = [4]byte{
			byte((2*int(r0) + int(r1)) / 3),
			byte((2*int(g0) + int(g1)) / 3),
			byte((2*int(b0) + int(b1)) / 3),
			255,
		}
		pal[3] = [4]byte{
			byte((int(r0) + 2*int(r1)) / 3),
			byte((int(g0) + 2*int(g1)) / 3),
			byte((int(b0) + 2*int(b1)) / 3),
			255,
		}
	} else {
		// Three-color + punch-through: index 3 is transparent black.
		pal[2] = [4]byte{
			byte((int(r0) + int(r1)) / 2),
			byte((int(g0) + int(g1)) / 2),
			byte((int(b0) + int(b1)) / 2),
			255,
		}
		pal[3] = [4]byte{0, 0, 0, 0}
	}
	bits := binary.LittleEndian.Uint32(blk[4:8])
	for t := 0; t < 16; t++ {
		x, y := x0+t%4, y0+t/4
		if x >= w || y >= h {
			continue
		}
		c := pal[(bits>>(2*t))&3]
		o := img.PixOffset(x, y)
		img.Pix[o+0] = c[0]
		img.Pix[o+1] = c[1]
		img.Pix[o+2] = c[2]
		img.Pix[o+3] = c[3]
	}
}

// decodeDXT5 decodes BC3/DXT5 blocks (16 bytes per 4×4: 8 bytes alpha —
// two endpoints + 3-bit indices — then a BC1 color block) into img.
func decodeDXT5(raw []byte, img *image.NRGBA) error {
	w, h := img.Bounds().Dx(), img.Bounds().Dy()
	bw, bh := (w+3)/4, (h+3)/4
	want := bw * bh * 16
	if len(raw) < want {
		return fmt.Errorf("vtex: DXT5 data %d < %d", len(raw), want)
	}
	var blk [16]byte
	for by := 0; by < bh; by++ {
		for bx := 0; bx < bw; bx++ {
			copy(blk[:], raw[(by*bw+bx)*16:])
			decodeDXT5Block(&blk, img, bx*4, by*4, w, h)
		}
	}
	return nil
}

// decodeBC4 decodes the one-channel format as grey: its blocks are the alpha
// half of a DXT5 block, and the channel is written to R, G and B (opaque).
func decodeBC4(raw []byte, img *image.NRGBA) error {
	w, h := img.Bounds().Dx(), img.Bounds().Dy()
	bw, bh := (w+3)/4, (h+3)/4
	want := bw * bh * 8
	if len(raw) < want {
		return fmt.Errorf("vtex: BC4 data %d < %d", len(raw), want)
	}
	var blk [16]byte
	for by := 0; by < bh; by++ {
		for bx := 0; bx < bw; bx++ {
			blk = [16]byte{}
			copy(blk[:8], raw[(by*bw+bx)*8:])
			decodeDXT5Block(&blk, img, bx*4, by*4, w, h)
		}
	}
	for o := 0; o < len(img.Pix); o += 4 {
		v := img.Pix[o+3]
		img.Pix[o], img.Pix[o+1], img.Pix[o+2], img.Pix[o+3] = v, v, v, 255
	}
	return nil
}

func decodeDXT5Block(blk *[16]byte, img *image.NRGBA, x0, y0, w, h int) {
	// Alpha palette: two endpoints + interpolated values — 6 steps when
	// a0 > a1, else 4 steps + 0 + 255.
	a0, a1 := blk[0], blk[1]
	var alpha [8]byte
	alpha[0], alpha[1] = a0, a1
	if a0 > a1 {
		for i := 1; i <= 6; i++ {
			alpha[1+i] = byte((int(a0)*(7-i) + int(a1)*i) / 7)
		}
	} else {
		for i := 1; i <= 4; i++ {
			alpha[1+i] = byte((int(a0)*(5-i) + int(a1)*i) / 5)
		}
		alpha[6], alpha[7] = 0, 255
	}
	// 48-bit little-endian alpha indices, 3 bits per texel.
	var alphaBits uint64
	for i := 0; i < 6; i++ {
		alphaBits |= uint64(blk[2+i]) << (8 * i)
	}

	// Color palette: RGB565 endpoints; 4 colors when c0 > c1, else
	// 3 colors + black (BC1 opaque modes — alpha comes from above).
	c0 := binary.LittleEndian.Uint16(blk[8:10])
	c1 := binary.LittleEndian.Uint16(blk[10:12])
	r0, g0, b0 := rgb565(c0)
	r1, g1, b1 := rgb565(c1)
	var pal [4][3]byte
	pal[0] = [3]byte{r0, g0, b0}
	pal[1] = [3]byte{r1, g1, b1}
	if c0 > c1 {
		pal[2] = [3]byte{
			byte((2*int(r0) + int(r1)) / 3),
			byte((2*int(g0) + int(g1)) / 3),
			byte((2*int(b0) + int(b1)) / 3),
		}
		pal[3] = [3]byte{
			byte((int(r0) + 2*int(r1)) / 3),
			byte((int(g0) + 2*int(g1)) / 3),
			byte((int(b0) + 2*int(b1)) / 3),
		}
	} else {
		pal[2] = [3]byte{
			byte((int(r0) + int(r1)) / 2),
			byte((int(g0) + int(g1)) / 2),
			byte((int(b0) + int(b1)) / 2),
		}
		pal[3] = [3]byte{0, 0, 0}
	}
	colorBits := binary.LittleEndian.Uint32(blk[12:16])

	for t := 0; t < 16; t++ {
		x, y := x0+t%4, y0+t/4
		if x >= w || y >= h {
			continue
		}
		a := alpha[(alphaBits>>(3*t))&7]
		c := pal[(colorBits>>(2*t))&3]
		o := img.PixOffset(x, y)
		img.Pix[o+0] = c[0]
		img.Pix[o+1] = c[1]
		img.Pix[o+2] = c[2]
		img.Pix[o+3] = a
	}
}

func rgb565(v uint16) (r, g, b byte) {
	r5 := uint32(v >> 11)
	g6 := uint32((v >> 5) & 0x3f)
	b5 := uint32(v & 0x1f)
	return byte(r5<<3 | r5>>2), byte(g6<<2 | g6>>4), byte(b5<<3 | b5>>2)
}

// --- BC7 (DXGI format 20) ------------------------------------------------
//
// BC7 decodes per the D3D11 specification §19.5.14, whose tables match the
// OpenGL BPTC extension's exactly (both transcribed here and cross-checked
// against ImageMagick's and DirectXTex's implementations): an 8-mode block
// layout of mode bits, optional partition/rotation/index-selection fields,
// quantized endpoint pairs per subset, optional P-bits, then one or two
// index streams. The mode is encoded as N zero bits then a 1 from the
// block LSB; a low byte of zero (mode ≥ 8) is reserved — we error on it
// rather than the spec's all-zero block, so a corrupt texture falls to the
// unknown label bucket instead of rendering silently transparent.

// bc7Mode is one BC7 block mode's field layout: subsets, field widths and
// index stream widths (D3D11 Table 19.5.14.4 / BPTC Table.M).
type bc7Mode struct {
	subsets       int
	partitionBits int
	rotationBits  int
	indexSelBits  int
	colorBits     int
	alphaBits     int
	pbits         int  // total P-bit count (0 = none)
	sharedP       bool // one P-bit per subset (mode 1) instead of per endpoint
	indexBits     int  // primary index stream width
	index2Bits    int  // secondary index stream width (0 = none)
}

var bc7Modes = [8]bc7Mode{
	0: {subsets: 3, partitionBits: 4, colorBits: 4, pbits: 6, indexBits: 3},
	1: {subsets: 2, partitionBits: 6, colorBits: 6, pbits: 2, sharedP: true, indexBits: 3},
	2: {subsets: 3, partitionBits: 6, colorBits: 5, indexBits: 2},
	3: {subsets: 2, partitionBits: 6, colorBits: 7, pbits: 4, indexBits: 2},
	4: {subsets: 1, rotationBits: 2, indexSelBits: 1, colorBits: 5, alphaBits: 6, indexBits: 2, index2Bits: 3},
	5: {subsets: 1, rotationBits: 2, colorBits: 7, alphaBits: 8, indexBits: 2, index2Bits: 2},
	6: {subsets: 1, colorBits: 7, alphaBits: 7, pbits: 2, indexBits: 4},
	7: {subsets: 2, partitionBits: 6, colorBits: 5, alphaBits: 5, pbits: 4, indexBits: 2},
}

// bc7Part2: the 64 two-subset partition patterns (OpenGL BPTC Table.P2;
// row = partition id, entry = subset per texel in raster order).
var bc7Part2 = [64][16]uint8{
	{0, 0, 1, 1, 0, 0, 1, 1, 0, 0, 1, 1, 0, 0, 1, 1},
	{0, 0, 0, 1, 0, 0, 0, 1, 0, 0, 0, 1, 0, 0, 0, 1},
	{0, 1, 1, 1, 0, 1, 1, 1, 0, 1, 1, 1, 0, 1, 1, 1},
	{0, 0, 0, 1, 0, 0, 1, 1, 0, 0, 1, 1, 0, 1, 1, 1},
	{0, 0, 0, 0, 0, 0, 0, 1, 0, 0, 0, 1, 0, 0, 1, 1},
	{0, 0, 1, 1, 0, 1, 1, 1, 0, 1, 1, 1, 1, 1, 1, 1},
	{0, 0, 0, 1, 0, 0, 1, 1, 0, 1, 1, 1, 1, 1, 1, 1},
	{0, 0, 0, 0, 0, 0, 0, 1, 0, 0, 1, 1, 0, 1, 1, 1},
	{0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 1, 0, 0, 1, 1},
	{0, 0, 1, 1, 0, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1},
	{0, 0, 0, 0, 0, 0, 0, 1, 0, 1, 1, 1, 1, 1, 1, 1},
	{0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 1, 0, 1, 1, 1},
	{0, 0, 0, 1, 0, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1},
	{0, 0, 0, 0, 0, 0, 0, 0, 1, 1, 1, 1, 1, 1, 1, 1},
	{0, 0, 0, 0, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1},
	{0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 1, 1, 1, 1},
	{0, 0, 0, 0, 1, 0, 0, 0, 1, 1, 1, 0, 1, 1, 1, 1},
	{0, 1, 1, 1, 0, 0, 0, 1, 0, 0, 0, 0, 0, 0, 0, 0},
	{0, 0, 0, 0, 0, 0, 0, 0, 1, 0, 0, 0, 1, 1, 1, 0},
	{0, 1, 1, 1, 0, 0, 1, 1, 0, 0, 0, 1, 0, 0, 0, 0},
	{0, 0, 1, 1, 0, 0, 0, 1, 0, 0, 0, 0, 0, 0, 0, 0},
	{0, 0, 0, 0, 1, 0, 0, 0, 1, 1, 0, 0, 1, 1, 1, 0},
	{0, 0, 0, 0, 0, 0, 0, 0, 1, 0, 0, 0, 1, 1, 0, 0},
	{0, 1, 1, 1, 0, 0, 1, 1, 0, 0, 1, 1, 0, 0, 0, 1},
	{0, 0, 1, 1, 0, 0, 0, 1, 0, 0, 0, 1, 0, 0, 0, 0},
	{0, 0, 0, 0, 1, 0, 0, 0, 1, 0, 0, 0, 1, 1, 0, 0},
	{0, 1, 1, 0, 0, 1, 1, 0, 0, 1, 1, 0, 0, 1, 1, 0},
	{0, 0, 1, 1, 0, 1, 1, 0, 0, 1, 1, 0, 1, 1, 0, 0},
	{0, 0, 0, 1, 0, 1, 1, 1, 1, 1, 1, 0, 1, 0, 0, 0},
	{0, 0, 0, 0, 1, 1, 1, 1, 1, 1, 1, 1, 0, 0, 0, 0},
	{0, 1, 1, 1, 0, 0, 0, 1, 1, 0, 0, 0, 1, 1, 1, 0},
	{0, 0, 1, 1, 1, 0, 0, 1, 1, 0, 0, 1, 1, 1, 0, 0},
	{0, 1, 0, 1, 0, 1, 0, 1, 0, 1, 0, 1, 0, 1, 0, 1},
	{0, 0, 0, 0, 1, 1, 1, 1, 0, 0, 0, 0, 1, 1, 1, 1},
	{0, 1, 0, 1, 1, 0, 1, 0, 0, 1, 0, 1, 1, 0, 1, 0},
	{0, 0, 1, 1, 0, 0, 1, 1, 1, 1, 0, 0, 1, 1, 0, 0},
	{0, 0, 1, 1, 1, 1, 0, 0, 0, 0, 1, 1, 1, 1, 0, 0},
	{0, 1, 0, 1, 0, 1, 0, 1, 1, 0, 1, 0, 1, 0, 1, 0},
	{0, 1, 1, 0, 1, 0, 0, 1, 0, 1, 1, 0, 1, 0, 0, 1},
	{0, 1, 0, 1, 1, 0, 1, 0, 1, 0, 1, 0, 0, 1, 0, 1},
	{0, 1, 1, 1, 0, 0, 1, 1, 1, 1, 0, 0, 1, 1, 1, 0},
	{0, 0, 0, 1, 0, 0, 1, 1, 1, 1, 0, 0, 1, 0, 0, 0},
	{0, 0, 1, 1, 0, 0, 1, 0, 0, 1, 0, 0, 1, 1, 0, 0},
	{0, 0, 1, 1, 1, 0, 1, 1, 1, 1, 0, 1, 1, 1, 0, 0},
	{0, 1, 1, 0, 1, 0, 0, 1, 1, 0, 0, 1, 0, 1, 1, 0},
	{0, 0, 1, 1, 1, 1, 0, 0, 1, 1, 0, 0, 0, 0, 1, 1},
	{0, 1, 1, 0, 0, 1, 1, 0, 1, 0, 0, 1, 1, 0, 0, 1},
	{0, 0, 0, 0, 0, 1, 1, 0, 0, 1, 1, 0, 0, 0, 0, 0},
	{0, 1, 0, 0, 1, 1, 1, 0, 0, 1, 0, 0, 0, 0, 0, 0},
	{0, 0, 1, 0, 0, 1, 1, 1, 0, 0, 1, 0, 0, 0, 0, 0},
	{0, 0, 0, 0, 0, 0, 1, 0, 0, 1, 1, 1, 0, 0, 1, 0},
	{0, 0, 0, 0, 0, 1, 0, 0, 1, 1, 1, 0, 0, 1, 0, 0},
	{0, 1, 1, 0, 1, 1, 0, 0, 1, 0, 0, 1, 0, 0, 1, 1},
	{0, 0, 1, 1, 0, 1, 1, 0, 1, 1, 0, 0, 1, 0, 0, 1},
	{0, 1, 1, 0, 0, 0, 1, 1, 1, 0, 0, 1, 1, 1, 0, 0},
	{0, 0, 1, 1, 1, 0, 0, 1, 1, 1, 0, 0, 0, 1, 1, 0},
	{0, 1, 1, 0, 1, 1, 0, 0, 1, 1, 0, 0, 1, 0, 0, 1},
	{0, 1, 1, 0, 0, 0, 1, 1, 0, 0, 1, 1, 1, 0, 0, 1},
	{0, 1, 1, 1, 1, 1, 1, 0, 1, 0, 0, 0, 0, 0, 0, 1},
	{0, 0, 0, 1, 1, 0, 0, 0, 1, 1, 1, 0, 0, 1, 1, 1},
	{0, 0, 0, 0, 1, 1, 1, 1, 0, 0, 1, 1, 0, 0, 1, 1},
	{0, 0, 1, 1, 0, 0, 1, 1, 1, 1, 1, 1, 0, 0, 0, 0},
	{0, 0, 1, 0, 0, 0, 1, 0, 1, 1, 1, 0, 1, 1, 1, 0},
	{0, 1, 0, 0, 0, 1, 0, 0, 0, 1, 1, 1, 0, 1, 1, 1},
}

// bc7Part3: the 64 three-subset partition patterns (BPTC Table.P3).
var bc7Part3 = [64][16]uint8{
	{0, 0, 1, 1, 0, 0, 1, 1, 0, 2, 2, 1, 2, 2, 2, 2},
	{0, 0, 0, 1, 0, 0, 1, 1, 2, 2, 1, 1, 2, 2, 2, 1},
	{0, 0, 0, 0, 2, 0, 0, 1, 2, 2, 1, 1, 2, 2, 1, 1},
	{0, 2, 2, 2, 0, 0, 2, 2, 0, 0, 1, 1, 0, 1, 1, 1},
	{0, 0, 0, 0, 0, 0, 0, 0, 1, 1, 2, 2, 1, 1, 2, 2},
	{0, 0, 1, 1, 0, 0, 1, 1, 0, 0, 2, 2, 0, 0, 2, 2},
	{0, 0, 2, 2, 0, 0, 2, 2, 1, 1, 1, 1, 1, 1, 1, 1},
	{0, 0, 1, 1, 0, 0, 1, 1, 2, 2, 1, 1, 2, 2, 1, 1},
	{0, 0, 0, 0, 0, 0, 0, 0, 1, 1, 1, 1, 2, 2, 2, 2},
	{0, 0, 0, 0, 1, 1, 1, 1, 1, 1, 1, 1, 2, 2, 2, 2},
	{0, 0, 0, 0, 1, 1, 1, 1, 2, 2, 2, 2, 2, 2, 2, 2},
	{0, 0, 1, 2, 0, 0, 1, 2, 0, 0, 1, 2, 0, 0, 1, 2},
	{0, 1, 1, 2, 0, 1, 1, 2, 0, 1, 1, 2, 0, 1, 1, 2},
	{0, 1, 2, 2, 0, 1, 2, 2, 0, 1, 2, 2, 0, 1, 2, 2},
	{0, 0, 1, 1, 0, 1, 1, 2, 1, 1, 2, 2, 1, 2, 2, 2},
	{0, 0, 1, 1, 2, 0, 0, 1, 2, 2, 0, 0, 2, 2, 2, 0},
	{0, 0, 0, 1, 0, 0, 1, 1, 0, 1, 1, 2, 1, 1, 2, 2},
	{0, 1, 1, 1, 0, 0, 1, 1, 2, 0, 0, 1, 2, 2, 0, 0},
	{0, 0, 0, 0, 1, 1, 2, 2, 1, 1, 2, 2, 1, 1, 2, 2},
	{0, 0, 2, 2, 0, 0, 2, 2, 0, 0, 2, 2, 1, 1, 1, 1},
	{0, 1, 1, 1, 0, 1, 1, 1, 0, 2, 2, 2, 0, 2, 2, 2},
	{0, 0, 0, 1, 0, 0, 0, 1, 2, 2, 2, 1, 2, 2, 2, 1},
	{0, 0, 0, 0, 0, 0, 1, 1, 0, 1, 2, 2, 0, 1, 2, 2},
	{0, 0, 0, 0, 1, 1, 0, 0, 2, 2, 1, 0, 2, 2, 1, 0},
	{0, 1, 2, 2, 0, 1, 2, 2, 0, 0, 1, 1, 0, 0, 0, 0},
	{0, 0, 1, 2, 0, 0, 1, 2, 1, 1, 2, 2, 2, 2, 2, 2},
	{0, 1, 1, 0, 1, 2, 2, 1, 1, 2, 2, 1, 0, 1, 1, 0},
	{0, 0, 0, 0, 0, 1, 1, 0, 1, 2, 2, 1, 1, 2, 2, 1},
	{0, 0, 2, 2, 1, 1, 0, 2, 1, 1, 0, 2, 0, 0, 2, 2},
	{0, 1, 1, 0, 0, 1, 1, 0, 2, 0, 0, 2, 2, 2, 2, 2},
	{0, 0, 1, 1, 0, 1, 2, 2, 0, 1, 2, 2, 0, 0, 1, 1},
	{0, 0, 0, 0, 2, 0, 0, 0, 2, 2, 1, 1, 2, 2, 2, 1},
	{0, 0, 0, 0, 0, 0, 0, 2, 1, 1, 2, 2, 1, 2, 2, 2},
	{0, 2, 2, 2, 0, 0, 2, 2, 0, 0, 1, 2, 0, 0, 1, 1},
	{0, 0, 1, 1, 0, 0, 1, 2, 0, 0, 2, 2, 0, 2, 2, 2},
	{0, 1, 2, 0, 0, 1, 2, 0, 0, 1, 2, 0, 0, 1, 2, 0},
	{0, 0, 0, 0, 1, 1, 1, 1, 2, 2, 2, 2, 0, 0, 0, 0},
	{0, 1, 2, 0, 1, 2, 0, 1, 2, 0, 1, 2, 0, 1, 2, 0},
	{0, 1, 2, 0, 2, 0, 1, 2, 1, 2, 0, 1, 0, 1, 2, 0},
	{0, 0, 1, 1, 2, 2, 0, 0, 1, 1, 2, 2, 0, 0, 1, 1},
	{0, 0, 1, 1, 1, 1, 2, 2, 2, 2, 0, 0, 0, 0, 1, 1},
	{0, 1, 0, 1, 0, 1, 0, 1, 2, 2, 2, 2, 2, 2, 2, 2},
	{0, 0, 0, 0, 0, 0, 0, 0, 2, 1, 2, 1, 2, 1, 2, 1},
	{0, 0, 2, 2, 1, 1, 2, 2, 0, 0, 2, 2, 1, 1, 2, 2},
	{0, 0, 2, 2, 0, 0, 1, 1, 0, 0, 2, 2, 0, 0, 1, 1},
	{0, 2, 2, 0, 1, 2, 2, 1, 0, 2, 2, 0, 1, 2, 2, 1},
	{0, 1, 0, 1, 2, 2, 2, 2, 2, 2, 2, 2, 0, 1, 0, 1},
	{0, 0, 0, 0, 2, 1, 2, 1, 2, 1, 2, 1, 2, 1, 2, 1},
	{0, 1, 0, 1, 0, 1, 0, 1, 0, 1, 0, 1, 2, 2, 2, 2},
	{0, 2, 2, 2, 0, 1, 1, 1, 0, 2, 2, 2, 0, 1, 1, 1},
	{0, 0, 0, 2, 1, 1, 1, 2, 0, 0, 0, 2, 1, 1, 1, 2},
	{0, 0, 0, 0, 2, 1, 1, 2, 2, 1, 1, 2, 2, 1, 1, 2},
	{0, 2, 2, 2, 0, 1, 1, 1, 0, 1, 1, 1, 0, 2, 2, 2},
	{0, 0, 0, 2, 1, 1, 1, 2, 1, 1, 1, 2, 0, 0, 0, 2},
	{0, 1, 1, 0, 0, 1, 1, 0, 0, 1, 1, 0, 2, 2, 2, 2},
	{0, 0, 0, 0, 0, 0, 0, 0, 2, 1, 1, 2, 2, 1, 1, 2},
	{0, 1, 1, 0, 0, 1, 1, 0, 2, 2, 2, 2, 2, 2, 2, 2},
	{0, 0, 2, 2, 0, 0, 1, 1, 0, 0, 1, 1, 0, 0, 2, 2},
	{0, 0, 2, 2, 1, 1, 2, 2, 1, 1, 2, 2, 0, 0, 2, 2},
	{0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 2, 1, 1, 2},
	{0, 0, 0, 2, 0, 0, 0, 1, 0, 0, 0, 2, 0, 0, 0, 1},
	{0, 2, 2, 2, 1, 2, 2, 2, 0, 2, 2, 2, 1, 2, 2, 2},
	{0, 1, 0, 1, 2, 2, 2, 2, 2, 2, 2, 2, 2, 2, 2, 2},
	{0, 1, 1, 1, 2, 0, 1, 1, 2, 2, 0, 1, 2, 2, 2, 0},
}

// bc7Anchor2/3a/3b: the fix-up (anchor) texel of subset 1 / subsets 1
// and 2 (BPTC Tables A2, A3a, A3b); subset 0's anchor is always texel 0.
// An anchor texel's index is stored one bit short (its MSB is implied 0).
var bc7Anchor2 = [64]uint8{15, 15, 15, 15, 15, 15, 15, 15, 15, 15, 15, 15, 15, 15, 15, 15, 15, 2, 8, 2, 2, 8, 8, 15, 2, 8, 2, 2, 8, 8, 2, 2, 15, 15, 6, 8, 2, 8, 15, 15, 2, 8, 2, 2, 2, 15, 15, 6, 6, 2, 6, 8, 15, 15, 2, 2, 15, 15, 15, 15, 15, 2, 2, 15}
var bc7Anchor3a = [64]uint8{3, 3, 15, 15, 8, 3, 15, 15, 8, 8, 6, 6, 6, 5, 3, 3, 3, 3, 8, 15, 3, 3, 6, 10, 5, 8, 8, 6, 8, 5, 15, 15, 8, 15, 3, 5, 6, 10, 8, 15, 15, 3, 15, 5, 15, 15, 15, 15, 3, 15, 5, 5, 5, 8, 5, 10, 5, 10, 8, 13, 15, 12, 3, 3}
var bc7Anchor3b = [64]uint8{15, 8, 8, 3, 15, 15, 3, 8, 15, 15, 15, 15, 15, 15, 15, 8, 15, 8, 15, 3, 15, 8, 15, 8, 3, 15, 6, 10, 15, 15, 10, 8, 15, 3, 15, 10, 10, 8, 9, 10, 6, 15, 8, 15, 3, 6, 6, 8, 15, 3, 15, 15, 15, 15, 15, 15, 15, 15, 15, 15, 3, 15, 15, 8}

// Interpolation weights for 2/3/4-bit indices (D3D11 / BPTC).
var (
	bc7Weight2 = [4]uint16{0, 21, 43, 64}
	bc7Weight3 = [8]uint16{0, 9, 18, 27, 37, 46, 55, 64}
	bc7Weight4 = [16]uint16{0, 4, 9, 13, 17, 21, 26, 30, 34, 38, 43, 47, 51, 55, 60, 64}
)

// bc7Reader reads LSB-first fields from a 16-byte BC7 block. A read past
// bit 128 latches err instead of panicking; decodeBC7Block reports it.
type bc7Reader struct {
	blk *[16]byte
	pos int // next bit to read
	err bool
}

// get returns the next n bits (n is at most 8 for BC7 fields) as a value.
// The block is read as two little-endian 64-bit words, so a field that
// crosses the word boundary costs two shifts.
func (r *bc7Reader) get(n int) uint32 {
	if n <= 0 || r.pos+n > 128 {
		r.err = true
		return 0
	}
	if n <= 8 {
		// A field of at most 8 bits starting in byte b ends inside bytes
		// b and b+1 (or only in byte 15 when b is 15).
		b := r.pos >> 3
		var v uint32
		if b <= 14 {
			v = uint32(binary.LittleEndian.Uint16(r.blk[b:])) >> (r.pos & 7)
		} else {
			v = uint32(r.blk[b]) >> (r.pos & 7)
		}
		r.pos += n
		return v & (1<<n - 1)
	}
	var v uint64
	switch {
	case r.pos == 0:
		v = binary.LittleEndian.Uint64(r.blk[0:8])
	case r.pos < 64:
		v = binary.LittleEndian.Uint64(r.blk[0:8])>>r.pos | binary.LittleEndian.Uint64(r.blk[8:16])<<(64-r.pos)
	default:
		v = binary.LittleEndian.Uint64(r.blk[8:16]) >> (r.pos - 64)
	}
	r.pos += n
	return uint32(v & (1<<n - 1))
}

// decodeBC7 decodes BC7 (format 20) blocks into img.
func decodeBC7(raw []byte, img *image.NRGBA, rows blockRows) error {
	w, h := img.Bounds().Dx(), img.Bounds().Dy()
	bw, bh := (w+3)/4, (h+3)/4
	want := bw * bh * 16
	if len(raw) < want {
		return fmt.Errorf("vtex: BC7 data %d < %d", len(raw), want)
	}
	return blockRowsOf(rows)(bh, func(by int) error {
		for bx := 0; bx < bw; bx++ {
			blk := (*[16]byte)(raw[(by*bw+bx)*16:])
			if err := decodeBC7Block(blk, img, bx*4, by*4, w, h); err != nil {
				return err
			}
		}
		return nil
	})
}

// bc7Unquant expands a prec-bit endpoint component to 8 bits: shift the
// MSB to bit 7, then replicate it into the revealed low bits.
func bc7Unquant(v uint32, prec int) uint8 {
	if prec >= 8 {
		return uint8(v)
	}
	x := v << (8 - prec)
	return uint8(x | (x >> prec))
}

// bc7Interp interpolates one channel: ((64-w)*e0 + w*e1 + 32) >> 6.
func bc7Interp(e0, e1 uint8, idx, prec int) uint8 {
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

// decodeBC7Block decodes one 16-byte BC7 block onto img at (x0,y0). The
// colour and alpha of every index value are worked out once per subset
// (the palette), and each texel is then a table lookup. Texels outside a
// picture whose size is not a multiple of 4 are not written.
func decodeBC7Block(blk *[16]byte, img *image.NRGBA, x0, y0, w, h int) error {
	mode := bits.TrailingZeros8(blk[0])
	if mode > 7 {
		return fmt.Errorf("vtex: BC7 reserved block mode")
	}
	info := &bc7Modes[mode]
	br := &bc7Reader{blk: blk, pos: mode + 1}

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
			ep[i][ch] = bc7Unquant(v, precC)
		}
		if info.alphaBits > 0 {
			v := uint32(raw[i][3])
			if info.pbits > 0 {
				v = v<<1 | uint32(pb[pi])
			}
			ep[i][3] = bc7Unquant(v, precA)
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
	// anc[s] is subset s's anchor texel; subset 0's is always texel 0.
	var anc [3]int
	switch info.subsets {
	case 2:
		anc[1] = int(bc7Anchor2[pid])
	case 3:
		anc[1] = int(bc7Anchor3a[pid])
		anc[2] = int(bc7Anchor3b[pid])
	}

	// Primary index stream (all modes), then secondary (modes 4,5). The
	// anchor texel of each subset stores one bit fewer; the secondary
	// stream's single subset anchors texel 0.
	var idx1, idx2 [16]uint8
	for t := 0; t < 16; t++ {
		nb := info.indexBits
		if t == anc[subset[t]] {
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

	// Palette[stream][subset][index] holds the four channels of one index
	// value. Stream 0 is the primary index stream, stream 1 the secondary.
	// Colour takes the secondary stream when the selector is set (mode 4,
	// sel 1); alpha takes the secondary stream in modes 4 (sel 0) and 5,
	// and the primary otherwise.
	colorStream := 0
	if info.indexSelBits > 0 && sel == 1 {
		colorStream = 1
	}
	alphaStream := 0
	if info.index2Bits > 0 && colorStream == 0 {
		alphaStream = 1
	}
	// Only the alpha channel is taken from a palette when the block has alpha.
	nch := 3
	if info.alphaBits > 0 {
		nch = 4
	}
	var pal [2][3][16][4]uint8
	for st := 0; st < 2; st++ {
		prec, ns := info.indexBits, info.subsets
		if st == 1 {
			if info.index2Bits == 0 {
				break
			}
			prec, ns = info.index2Bits, 1
		}
		for s := 0; s < ns; s++ {
			e0, e1 := ep[2*s], ep[2*s+1]
			for i := 0; i < 1<<prec; i++ {
				for ch := 0; ch < nch; ch++ {
					pal[st][s][i][ch] = bc7Interp(e0[ch], e1[ch], i, prec)
				}
			}
		}
	}

	// px holds the 16 texels in raster order, four bytes each.
	var px [64]uint8
	for t := 0; t < 16; t++ {
		s := subset[t]
		ci := idx1[t]
		if colorStream == 1 {
			ci = idx2[t]
		}
		ai := idx1[t]
		if alphaStream == 1 {
			ai = idx2[t]
		}
		out := px[4*t : 4*t+4 : 4*t+4]
		out[0] = pal[colorStream][s][ci][0]
		out[1] = pal[colorStream][s][ci][1]
		out[2] = pal[colorStream][s][ci][2]
		if info.alphaBits == 0 {
			out[3] = 255
		} else {
			out[3] = pal[alphaStream][s][ai][3]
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
	}

	if x0+4 <= w && y0+4 <= h {
		// Whole block inside the picture: each row is one copy.
		for r := 0; r < 4; r++ {
			o := img.PixOffset(x0, y0+r)
			copy(img.Pix[o:o+16], px[16*r:16*r+16])
		}
		return nil
	}
	for t := 0; t < 16; t++ {
		x, y := x0+t%4, y0+t/4
		if x >= w || y >= h {
			continue
		}
		o := img.PixOffset(x, y)
		copy(img.Pix[o:o+4], px[4*t:4*t+4])
	}
	return nil
}
