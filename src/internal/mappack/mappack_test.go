package mappack

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/pierrec/lz4/v4"
)

// Test fixtures are built byte-by-byte in code: synthetic vtex_c
// resources, synthetic VPKs, synthetic Steam library layouts. No Valve
// assets are committed (the acquisition posture forbids it).

// --- synthetic vtex_c ---------------------------------------------------

// buildVTex constructs a minimal Source 2 texture resource: 28-byte
// header, one DATA block (texture header + optional COMPRESSED_MIP_SIZE
// extra data), and pixel bytes after the block.
func buildVTex(t *testing.T, w, h, format int, rawPix []byte, compress bool) []byte {
	t.Helper()
	// A PNG-format mip is a whole PNG stream whose length is its own, so
	// rawPix is that stream and carries no fixed-size check.
	if format != vtexFormatPNGRGBA8888 {
		bpp := pixelBPP(format)
		if bpp == 0 {
			t.Fatalf("bad format %d", format)
		}
		want := imageSize(w, h, bpp)
		if len(rawPix) != want {
			t.Fatalf("fixture pixels %d != expected %d", len(rawPix), want)
		}
	}

	stored := rawPix
	var mipMethod uint32 = mipCompressNone
	if compress {
		dst := make([]byte, lz4.CompressBlockBound(len(rawPix)))
		n, err := lz4.CompressBlock(rawPix, dst, nil)
		// Real files only mark a mip compressed when that shrinks it
		// (VRF: compressed >= uncompressed ⇒ stored raw); mirror that —
		// small synthetic buffers often don't compress.
		if err == nil && n > 0 && n < len(rawPix) {
			stored = dst[:n]
			mipMethod = mipCompressLZ4
		}
	}

	// DATA block: texture header (40 bytes) + extra data (one
	// COMPRESSED_MIP_SIZE entry + its 12-byte header + 1 mip size).
	const texHdr = 40
	extraHdr := 12 + 12 // entry header + method/mipsOffset/mips
	sizes := 4          // one int32 (mip 0)
	dataBlockSize := texHdr + extraHdr + sizes
	// Offsets inside extra data: entry at dataBlock+40, payload base at
	// entryEnd + eoff - 8, sizes at base + 4 + mipsOff.

	buf := make([]byte, 0, 64+dataBlockSize+len(stored))
	// resource header (16 bytes: fileSize, headerVersion, version,
	// blockOffset, blockCount) — see s2v.app read-resource guide
	hdr := make([]byte, 16)
	binary.LittleEndian.PutUint32(hdr[0:4], uint32(16+12+dataBlockSize+len(stored)))
	binary.LittleEndian.PutUint16(hdr[4:6], 12) // header version
	binary.LittleEndian.PutUint16(hdr[6:8], 1)  // resource version
	binary.LittleEndian.PutUint32(hdr[8:12], 8) // blockOffset (table at 8+8=16)
	binary.LittleEndian.PutUint32(hdr[12:16], 1)
	buf = append(buf, hdr...)
	// block index entry: "DATA", offset relative to the offset field
	// (position 20), pointing at 28 → rel = 8
	entry := make([]byte, 12)
	copy(entry[0:4], "DATA")
	binary.LittleEndian.PutUint32(entry[4:8], 8)
	binary.LittleEndian.PutUint32(entry[8:12], uint32(dataBlockSize))
	buf = append(buf, entry...)

	// DATA block
	data := make([]byte, dataBlockSize)
	binary.LittleEndian.PutUint16(data[0:2], 1)           // texture version
	binary.LittleEndian.PutUint16(data[20:22], uint16(w)) // width
	binary.LittleEndian.PutUint16(data[22:24], uint16(h)) // height
	binary.LittleEndian.PutUint16(data[24:26], 1)         // depth
	data[26] = byte(format)
	data[27] = 1                                  // numMips
	binary.LittleEndian.PutUint32(data[32:36], 8) // extraDataOffset
	binary.LittleEndian.PutUint32(data[36:40], 1) // extraDataCount

	// extra entry at 40: type=4, offset such that payload sits right
	// after the entry (entryEnd=52, payload base must equal 52 →
	// 52 = 52 + eoff - 8 → eoff = 8)
	binary.LittleEndian.PutUint32(data[40:44], 4) // COMPRESSED_MIP_SIZE
	binary.LittleEndian.PutUint32(data[44:48], 8) // eoff
	binary.LittleEndian.PutUint32(data[48:52], uint32(extraHdr-12+sizes))
	// payload at 52: method, mipsOff, mips
	binary.LittleEndian.PutUint32(data[52:56], mipMethod)
	binary.LittleEndian.PutUint32(data[56:60], 8) // mipsOff: sizes at 52+4+8=64
	binary.LittleEndian.PutUint32(data[60:64], 1) // mips
	// sizes at 64: stored size
	binary.LittleEndian.PutUint32(data[64:68], uint32(len(stored)))

	buf = append(buf, data...)
	buf = append(buf, stored...)
	return buf
}

// pngBytes encodes a w×h NRGBA image as a PNG file (the mip payload of a
// PNG-format texture).
func pngBytes(t *testing.T, img *image.NRGBA) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// TestDecodeVTexPNGFormat covers format 16 (PNG_RGBA8888), the encoding of
// the raster game icons: a one-mip texture decodes to the PNG's exact
// pixels; a multi-mip stream skips the smaller PNG mips by their own
// lengths before decoding mip 0; a truncated or non-PNG mip is rejected.
func TestDecodeVTexPNGFormat(t *testing.T) {
	const w, h = 4, 3
	src := image.NewNRGBA(image.Rect(0, 0, w, h))
	for i := range src.Pix {
		src.Pix[i] = byte(i * 7)
	}
	data := buildVTex(t, w, h, vtexFormatPNGRGBA8888, pngBytes(t, src), false)
	img, err := decodeVTex(data)
	if err != nil {
		t.Fatalf("decodeVTex(png): %v", err)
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

	// Two mips, smallest stored first: the 2×1 PNG (mip 1) must be skipped
	// by its own length, then the full-size PNG (mip 0) decodes.
	small := image.NewNRGBA(image.Rect(0, 0, 2, 1))
	small.Pix[0] = 1
	mips := append(pngBytes(t, small), pngBytes(t, src)...)
	got, err := readPNGMip0(mips, w, h, 2)
	if err != nil {
		t.Fatalf("readPNGMip0 two mips: %v", err)
	}
	if got.NRGBAAt(3, 2) != src.NRGBAAt(3, 2) {
		t.Errorf("two-mip decode read the wrong mip")
	}

	// A truncated stream (IEND cut off) and non-PNG bytes are errors.
	full := pngBytes(t, src)
	if _, err := readPNGMip0(full[:len(full)-4], w, h, 1); err == nil {
		t.Error("truncated PNG mip: want error")
	}
	if _, err := readPNGMip0([]byte("not a png at all, just bytes"), w, h, 1); err == nil {
		t.Error("non-PNG mip: want error")
	}
	// A PNG whose size disagrees with the header is rejected.
	if _, err := readPNGMip0(pngBytes(t, small), w, h, 1); err == nil {
		t.Error("size mismatch: want error")
	}
}

// bgraPix builds a BGRA8888 buffer with a per-pixel gradient.
func bgraPix(w, h int) []byte {
	pix := make([]byte, w*h*4)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			o := (y*w + x) * 4
			pix[o+0] = byte(x * 7)  // B
			pix[o+1] = byte(y * 11) // G
			pix[o+2] = byte(x + y)  // R
			pix[o+3] = 255          // A
		}
	}
	return pix
}

// --- synthetic VPK ------------------------------------------------------

// buildVPK writes a pak01_dir.vpk (plus numbered archives) into dir and
// returns the dir-file path. files maps "<dir>/<name>.<ext>" → contents;
// every file lands in numbered archives (CS2's own layout — the embedded
// path is spec-derived and unused by real CS2 data).
func buildVPK(t *testing.T, dir string, files map[string][]byte) string {
	t.Helper()
	// Group by (ext, dir) for the tree.
	type fileRec struct {
		name string
		ext  string
		dir  string
		data []byte
	}
	var recs []fileRec
	for full, data := range files {
		d := filepath.Dir(full)
		base := filepath.Base(full)
		ext := ""
		if i := len(base) - 1; i > 0 {
			for j := i; j >= 0; j-- {
				if base[j] == '.' {
					ext = base[j+1:]
					base = base[:j]
					break
				}
			}
		}
		if ext == "" {
			t.Fatalf("no extension in %q", full)
		}
		recs = append(recs, fileRec{name: base, ext: ext, dir: d, data: data})
	}

	// Emit data into numbered archives (64 KiB chunks per archive to
	// exercise multi-archive indexing).
	const archiveCap = 64 << 10
	archiveIdx := 0
	archiveOff := 0
	var archiveData []byte
	// offset/length per record, filled while packing
	type packed struct {
		fileRec
		archiveIndex uint16
		offset       uint32
		length       uint32
	}
	var out []packed
	for _, r := range recs {
		if archiveOff+len(r.data) > archiveCap && len(archiveData) > 0 {
			writeArchive(t, dir, archiveIdx, archiveData)
			archiveIdx++
			archiveOff = 0
			archiveData = nil
		}
		out = append(out, packed{
			fileRec:      r,
			archiveIndex: uint16(archiveIdx),
			offset:       uint32(archiveOff),
			length:       uint32(len(r.data)),
		})
		archiveData = append(archiveData, r.data...)
		archiveOff += len(r.data)
	}
	if len(archiveData) > 0 {
		writeArchive(t, dir, archiveIdx, archiveData)
	}

	// Build the tree grouped ext → dir → files (sorted for
	// determinism — map iteration isn't deterministic).
	byExt := map[string]map[string][]string{}
	for _, p := range out {
		if byExt[p.ext] == nil {
			byExt[p.ext] = map[string][]string{}
		}
		byExt[p.ext][p.dir] = append(byExt[p.ext][p.dir], p.name)
	}
	packedByName := map[string]packed{}
	for _, p := range out {
		packedByName[p.dir+"/"+p.name+"."+p.ext] = p
	}

	var tree []byte
	putStr := func(s string) {
		tree = append(tree, s...)
		tree = append(tree, 0)
	}
	for _, ext := range sortedKeys(byExt) {
		putStr(ext)
		for _, d := range sortedKeys(byExt[ext]) {
			putStr(d)
			for _, name := range sortedStrings(byExt[ext][d]) {
				putStr(name)
				p := packedByName[d+"/"+name+"."+ext]
				var raw [18]byte
				binary.LittleEndian.PutUint16(raw[4:6], 0) // no preload
				binary.LittleEndian.PutUint16(raw[6:8], p.archiveIndex)
				binary.LittleEndian.PutUint32(raw[8:12], p.offset)
				binary.LittleEndian.PutUint32(raw[12:16], p.length)
				binary.LittleEndian.PutUint16(raw[16:18], 0xffff)
				tree = append(tree, raw[:]...)
			}
			tree = append(tree, 0) // end of paths
		}
		tree = append(tree, 0) // end of paths for this ext
	}
	tree = append(tree, 0) // end of extensions

	hdr := make([]byte, vpkHeaderSize)
	binary.LittleEndian.PutUint32(hdr[0:4], vpkMagic)
	binary.LittleEndian.PutUint32(hdr[4:8], 2)
	binary.LittleEndian.PutUint32(hdr[8:12], uint32(len(tree)))
	dirPath := filepath.Join(dir, "pak01_dir.vpk")
	if err := os.WriteFile(dirPath, append(hdr, tree...), 0o644); err != nil {
		t.Fatal(err)
	}
	return dirPath
}

func writeArchive(t *testing.T, dir string, idx int, data []byte) {
	t.Helper()
	name := filepath.Join(dir, "pak01_"+pad3(idx)+".vpk")
	if err := os.WriteFile(name, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

func pad3(n int) string {
	s := []byte{'0', '0', '0'}
	v := n
	for i := 2; i >= 0; i-- {
		s[i] = byte('0' + v%10)
		v /= 10
	}
	return string(s)
}

func sortedKeys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func sortedStrings(s []string) []string {
	out := append([]string{}, s...)
	sort.Strings(out)
	return out
}

// --- tests --------------------------------------------------------------

func TestParseKV(t *testing.T) {
	data := []byte(`
"AppState"
{
	"appid"		"730"
	"installdir"	"Counter-Strike Global Offensive"	// comment
	"nested"
	{
		"key"	"value with \"quotes\" and \\ backslash"
	}
}
`)
	kv, err := parseKV(data)
	if err != nil {
		t.Fatal(err)
	}
	state := kv["AppState"].(map[string]kvValue)
	if v, _ := kvString(state, "appid"); v != "730" {
		t.Errorf("appid = %q", v)
	}
	if v, _ := kvString(state, "installdir"); v != "Counter-Strike Global Offensive" {
		t.Errorf("installdir = %q", v)
	}
	nested := state["nested"].(map[string]kvValue)
	if v, _ := kvString(nested, "key"); v != `value with "quotes" and \ backslash` {
		t.Errorf("nested key = %q", v)
	}
}

func TestParseOverview(t *testing.T) {
	data := []byte(`"de_dust2"
{
	"pos_x"		"-2476"
	"pos_y"		"3239"
	"scale"		"4.4"
	"bombA_x"	"0.54"
	"bombA_y"	"0.76"
	"bombB_x"	"0.23"
	"bombB_y"	"0.28"
	"CTSpawn_x"	"0.28"
	"CTSpawn_y"	"0.70"
	"TSpawn_x"	"0.87"
	"TSpawn_y"	"0.36"
}
`)
	ov, err := parseOverview(data)
	if err != nil {
		t.Fatal(err)
	}
	if ov.PosX != -2476 || ov.PosY != 3239 || ov.Scale != 4.4 {
		t.Errorf("transform = %+v", ov)
	}
	if !ov.HasSites || ov.BombA != [2]float64{0.54, 0.76} || ov.BombB != [2]float64{0.23, 0.28} {
		t.Errorf("sites = %+v", ov)
	}
	if !ov.HasSpawns || ov.CTSpawn != [2]float64{0.28, 0.70} {
		t.Errorf("spawns = %+v", ov)
	}
}

func TestParseOverviewMissingTransform(t *testing.T) {
	if _, err := parseOverview([]byte(`"x" { "scale" "1" }`)); err == nil {
		t.Error("want error for missing pos_x")
	}
}

// overviewWithSections builds an overview txt carrying a verticalsections
// block from name → [min, max] pairs (the block's real KeyValues shape:
// each section is an object with AltitudeMax/AltitudeMin leaves).
func overviewWithSections(sections map[string][2]float64) []byte {
	var b []byte
	b = append(b, `"de_dust2"
{
	"pos_x"		"-100"
	"pos_y"		"200"
	"scale"		"4.0"
	"verticalsections"
	{
`...)
	for name, z := range sections {
		b = append(b, fmt.Sprintf("\t\t%q\n\t\t{\n\t\t\t\"AltitudeMax\"\t\"%v\"\n\t\t\t\"AltitudeMin\"\t\"%v\"\n\t\t}\n", name, z[1], z[0])...)
	}
	b = append(b, "\t}\n}\n"...)
	return b
}

// TestParseOverviewSections pins the verticalsections parsing: the
// nuke-style two-section shape, the absent block (single-floor map),
// malformed entries degrading to skipped (never a whole-overview error),
// and the deterministic order (default first, then alphabetical — map
// iteration order is random).
func TestParseOverviewSections(t *testing.T) {
	t.Run("nuke-style pair", func(t *testing.T) {
		ov, err := parseOverview(overviewWithSections(map[string][2]float64{
			"default": {-495, 10000},
			"lower":   {-10000, -495},
		}))
		if err != nil {
			t.Fatal(err)
		}
		if len(ov.Sections) != 2 {
			t.Fatalf("sections = %+v", ov.Sections)
		}
		// default first, lower second (sortSections order).
		want := []Section{
			{Name: "default", ZMin: -495, ZMax: 10000},
			{Name: "lower", ZMin: -10000, ZMax: -495},
		}
		for i, w := range want {
			if ov.Sections[i] != w {
				t.Errorf("section[%d] = %+v, want %+v", i, ov.Sections[i], w)
			}
		}
	})
	t.Run("absent block", func(t *testing.T) {
		ov, err := parseOverview([]byte(`"de_dust2"
{
	"pos_x"		"-100"
	"pos_y"		"200"
	"scale"		"4.0"
}
`))
		if err != nil {
			t.Fatal(err)
		}
		if len(ov.Sections) != 0 {
			t.Errorf("sections = %+v, want empty", ov.Sections)
		}
	})
	t.Run("malformed entries skipped", func(t *testing.T) {
		// One section with a missing AltitudeMin, one that is a leaf
		// instead of an object, one non-numeric — the valid one survives.
		data := []byte(`"de_dust2"
{
	"pos_x"		"-100"
	"pos_y"		"200"
	"scale"		"4.0"
	"verticalsections"
	{
		"default"
		{
			"AltitudeMax"	"10000"
		}
		"leaf"		"not-an-object"
		"badnum"
		{
			"AltitudeMax"	"10000"
			"AltitudeMin"	"oops"
		}
		"lower"
		{
			"AltitudeMax"	"-495"
			"AltitudeMin"	"-10000"
		}
	}
}
`)
		ov, err := parseOverview(data)
		if err != nil {
			t.Fatal(err)
		}
		if len(ov.Sections) != 1 || ov.Sections[0] != (Section{Name: "lower", ZMin: -10000, ZMax: -495}) {
			t.Errorf("sections = %+v, want only the valid lower section", ov.Sections)
		}
	})
	t.Run("default first then alphabetical", func(t *testing.T) {
		ov, err := parseOverview(overviewWithSections(map[string][2]float64{
			"zzz":     {0, 1},
			"aaa":     {0, 1},
			"default": {0, 1},
			"lower":   {0, 1},
			"bbb":     {0, 1},
		}))
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, s := range ov.Sections {
			got = append(got, s.Name)
		}
		want := []string{"default", "aaa", "bbb", "lower", "zzz"}
		if !slices.Equal(got, want) {
			t.Errorf("order = %v, want %v", got, want)
		}
	})
}

func TestDecodeVTexBGRA(t *testing.T) {
	const w, h = 8, 8
	// Flat bands compress well under LZ4, so the compressed iteration
	// genuinely exercises the decompress path (a gradient often expands
	// and would silently fall back to raw).
	pix := make([]byte, w*h*4)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			o := (y*w + x) * 4
			pix[o+0] = byte(x / 2) // B
			pix[o+1] = byte(y / 2) // G
			pix[o+2] = byte(9)     // R
			pix[o+3] = 255         // A
		}
	}
	for _, compress := range []bool{false, true} {
		data := buildVTex(t, w, h, vtexFormatBGRA8888, pix, compress)
		img, err := decodeVTex(data)
		if err != nil {
			t.Fatalf("compress=%v: %v", compress, err)
		}
		if img.Bounds().Dx() != w || img.Bounds().Dy() != h {
			t.Fatalf("compress=%v: bounds %v", compress, img.Bounds())
		}
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				want := color.NRGBA{R: 9, G: byte(y / 2), B: byte(x / 2), A: 255}
				got := img.NRGBAAt(x, y)
				if got != want {
					t.Fatalf("compress=%v: pixel (%d,%d) = %v, want %v", compress, x, y, got, want)
				}
			}
		}
	}
}

// dxt5Block encodes one 4×4 block: flat color + flat alpha.
func dxt5Block(r, g, b, a byte) []byte {
	blk := make([]byte, 16)
	blk[0] = a // a0
	blk[1] = a // a1 (equal → 3-color mode, but indices all select 0)
	// alpha indices all 0 (bytes 2..7 zero)
	// color: c0 = c1 = exact RGB565 of (r,g,b); index 0 → c0.
	c := rgb565Exact(r, g, b)
	binary.LittleEndian.PutUint16(blk[8:10], c)
	binary.LittleEndian.PutUint16(blk[10:12], c)
	return blk
}

func rgb565Exact(r, g, b byte) uint16 {
	return uint16(r>>3)<<11 | uint16(g>>2)<<5 | uint16(b>>3)
}

func TestDecodeVTexDXT5(t *testing.T) {
	const w, h = 4, 4
	var pix []byte
	for i := 0; i < (w/4)*(h/4); i++ {
		pix = append(pix, dxt5Block(200, 100, 50, 255)...)
	}
	for _, compress := range []bool{false, true} {
		data := buildVTex(t, w, h, vtexFormatDXT5, pix, compress)
		img, err := decodeVTex(data)
		if err != nil {
			t.Fatalf("compress=%v: %v", compress, err)
		}
		// RGB565 round-trip loses low bits: expansion is v<<3|v>>2.
		er, eg, eb := 200>>3, 100>>2, 50>>3
		want := color.NRGBA{
			R: byte(er<<3 | er>>2),
			G: byte(eg<<2 | eg>>4),
			B: byte(eb<<3 | eb>>2),
			A: 255,
		}
		got := img.NRGBAAt(2, 2)
		if got != want {
			t.Fatalf("compress=%v: center pixel = %v, want %v", compress, got, want)
		}
	}
}

func TestVPKRoundTrip(t *testing.T) {
	dir := t.TempDir()
	files := map[string][]byte{
		"panorama/images/overheadmaps/de_dust2_radar_psd.vtex_c":       []byte("radar-bytes"),
		"resource/overviews/de_dust2.txt":                              []byte("overview-text"),
		"panorama/images/overheadmaps/de_dust2_lower_radar_psd.vtex_c": []byte("lower"),
	}
	dirPath := buildVPK(t, dir, files)
	v, err := openVPK(dirPath)
	if err != nil {
		t.Fatal(err)
	}
	defer v.close()
	for name, want := range files {
		got, found, err := v.read(name)
		if err != nil || !found {
			t.Fatalf("read %s: found=%v err=%v", name, found, err)
		}
		if string(got) != string(want) {
			t.Errorf("read %s = %q, want %q", name, got, want)
		}
	}
	if _, found, _ := v.read("nope/nope.txt"); found {
		t.Error("unexpectedly found missing file")
	}
	// names() filters prefix+suffix and is sorted.
	names := v.names(radarPrefix, radarSuffix)
	if len(names) != 2 || names[0] > names[1] {
		t.Errorf("names = %v", names)
	}
}

func TestRadarBase(t *testing.T) {
	cases := map[string]string{
		"panorama/images/overheadmaps/de_mirage_radar_psd.vtex_c":        "de_mirage",
		"panorama/images/overheadmaps/de_nuke_lower_radar_psd.vtex_c":    "de_nuke_lower",
		"panorama/images/overheadmaps/de_ancient_night_radar_psd.vtex_c": "de_ancient_night",
		// No radarPrefix / no suffix / nested dir / empty stem → "".
		"other/dir/de_x_radar_psd.vtex_c":                   "",
		"panorama/images/overheadmaps/de_x.png":             "",
		"panorama/images/overheadmaps/a/b_radar_psd.vtex_c": "",
		"panorama/images/overheadmaps/_radar_psd.vtex_c":    "",
	}
	for in, want := range cases {
		if got := radarBase(in); got != want {
			t.Errorf("radarBase(%q) = %q, want %q", in, got, want)
		}
	}
}

// TestSectionRadar pins the data-driven section-radar classification:
// a <map>_<section> stem whose map's overview declares that section is a
// LAYER radar (not a pack); a stem with no declaring overview — or with a
// suffix the overview does not declare — is a plain map name. No section
// name is hardcoded in the classifier.
func TestSectionRadar(t *testing.T) {
	dir := t.TempDir()
	files := map[string][]byte{
		"resource/overviews/de_dust2.txt": []byte(`"de_dust2"
{
	"pos_x"		"-100"
	"pos_y"		"200"
	"scale"		"4.0"
	"verticalsections"
	{
		"default"
		{
			"AltitudeMax"	"10000"
			"AltitudeMin"	"-495"
		}
		"lower"
		{
			"AltitudeMax"	"-495"
			"AltitudeMin"	"-10000"
		}
	}
}
`),
	}
	dirPath := buildVPK(t, dir, files)
	v, err := openVPK(dirPath)
	if err != nil {
		t.Fatal(err)
	}
	defer v.close()

	cases := []struct {
		base    string
		mapName string
		section string
		ok      bool
	}{
		{"de_dust2_lower", "de_dust2", "lower", true}, // declared section
		{"de_dust2", "", "", false},                   // the default radar itself
		{"de_dust2_night", "", "", false},             // undeclared suffix → own map
		{"de_other_lower", "", "", false},             // no overview → not a section
	}
	for _, c := range cases {
		m, s, ok := sectionRadar(v, c.base)
		if ok != c.ok || m != c.mapName || s != c.section {
			t.Errorf("sectionRadar(%q) = (%q, %q, %v), want (%q, %q, %v)",
				c.base, m, s, ok, c.mapName, c.section, c.ok)
		}
	}
}

func TestExtractMapPacks(t *testing.T) {
	// Synthetic CS2 install: steam layout + VPK with one radar + overview.
	install := t.TempDir()
	csgo := filepath.Join(install, "game", "csgo")
	if err := os.MkdirAll(csgo, 0o755); err != nil {
		t.Fatal(err)
	}
	const w, h = 8, 8
	radar := buildVTex(t, w, h, vtexFormatBGRA8888, bgraPix(w, h), true)
	buildVPK(t, csgo, map[string][]byte{
		"panorama/images/overheadmaps/de_dust2_radar_psd.vtex_c": radar,
		"resource/overviews/de_dust2.txt": []byte(`"de_dust2"
{
	"pos_x"		"-100"
	"pos_y"		"200"
	"scale"		"4.0"
	"bombA_x"	"0.5"
	"bombA_y"	"0.6"
	"bombB_x"	"0.2"
	"bombB_y"	"0.3"
	"CTSpawn_x"	"0.1"
	"CTSpawn_y"	"0.2"
	"TSpawn_x"	"0.8"
	"TSpawn_y"	"0.9"
}
`),
	})

	out := t.TempDir()
	maps, _, errs, err := ExtractMapPacksAndGeometry(install, out)
	if err != nil {
		t.Fatal(err)
	}
	if len(errs) > 0 {
		t.Fatalf("unexpected errors: %v", errs)
	}
	if len(maps) != 1 || maps[0].Map != "de_dust2" {
		t.Fatalf("maps = %+v", maps)
	}

	// PNG decodes at radarUpscale × the logical size (the source vtex
	// has no larger mip, so the writer resamples for zoom quality).
	// meta.json below keeps the LOGICAL size on purpose.
	f, err := os.Open(filepath.Join(out, "de_dust2", "radar.png"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	img, err := png.Decode(f)
	if err != nil {
		t.Fatal(err)
	}
	if img.Bounds().Dx() != radarUpscale*w || img.Bounds().Dy() != radarUpscale*h {
		t.Errorf("png bounds = %v, want %dx%d", img.Bounds(), radarUpscale*w, radarUpscale*h)
	}

	// …and the file is a real Lanczos-3 + unsharp resample of the
	// decoded source — not a zero-filled dst, a blank/flat image, or a
	// shifted/garbled encode. The fixture ramp is ANALYTIC (B = 7x,
	// G = 11y, R = x+y — bgraPix), so the ideal upscaled value at each
	// written pixel is computable in closed form from its source
	// position; every pixel must land within a loose band of it
	// (Lanczos ringing at the border + the unsharp pass deviate a
	// little: measured max 2/255 with radius 1, amount 0.5 at both
	// radarUpscale=3 and =2 — tolerance 6 still fails any 1-SOURCE-pixel
	// misalignment, which costs ≥7/255 on the B ramp, while leaving
	// headroom for factor/parameter bumps). The B-channel span
	// separately proves the output isn't blank: a flat image can't
	// reproduce a 49-wide ramp.
	src, err := decodeVTex(radar)
	if err != nil {
		t.Fatal(err)
	}
	// clampRamp clamps a continuous ramp value into the source's
	// achievable range (the border samples can't exceed the end pixels).
	clampRamp := func(v, max float64) float64 {
		if v < 0 {
			return 0
		}
		if v > max {
			return max
		}
		return v
	}
	// rampAt is the closed form of bgraPix's gradient at a source
	// pixel, in RGBA() order (bgraPix stores B,G,R per byte) — asserted
	// against the DECODED source below, so the output comparison can't
	// drift from what the fixture actually encodes.
	rampAt := func(x, y int) [3]float64 {
		return [3]float64{float64(x + y), float64(11 * y), float64(7 * x)} // R,G,B
	}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			sr, sg, sb, _ := src.At(x, y).RGBA()
			want := rampAt(x, y)
			if int(sr>>8) != int(want[0]) || int(sg>>8) != int(want[1]) || int(sb>>8) != int(want[2]) {
				t.Fatalf("decoded source at (%d,%d) = (%d,%d,%d), want (%.0f,%.0f,%.0f) — ramp closed form is stale",
					x, y, sr>>8, sg>>8, sb>>8, want[0], want[1], want[2])
			}
		}
	}
	maxDev, minB, maxB := 0, 255, 0
	for y := 0; y < radarUpscale*h; y++ {
		for x := 0; x < radarUpscale*w; x++ {
			// Source position of this written pixel's centre (the
			// scaler maps dst x → (x+0.5)/k − 0.5 in src pixels).
			sx := (float64(x)+0.5)/float64(radarUpscale) - 0.5
			sy := (float64(y)+0.5)/float64(radarUpscale) - 0.5
			want := [3]float64{
				clampRamp(sx, w-1) + clampRamp(sy, h-1), // R = x+y
				clampRamp(11*sy, 11*(h-1)),              // G
				clampRamp(7*sx, 7*(w-1)),                // B
			}
			dr, dg, db, da := img.At(x, y).RGBA()
			got := [3]int{int(dr >> 8), int(dg >> 8), int(db >> 8)}
			if da>>8 != 255 {
				t.Fatalf("alpha at (%d,%d) = %d, want 255 (opaque radar)", x, y, da>>8)
			}
			for c := 0; c < 3; c++ {
				d := got[c] - int(want[c]+0.5)
				if d < 0 {
					d = -d
				}
				if d > maxDev {
					maxDev = d
				}
			}
			if got[2] < minB {
				minB = got[2]
			}
			if got[2] > maxB {
				maxB = got[2]
			}
		}
	}
	if maxDev > 6 {
		t.Errorf("upscaled radar.png deviates from the ideal source ramp by %d/255 (want ≤6) — the %dx resample is not faithful", maxDev, radarUpscale)
	}
	if maxB-minB < 40 {
		t.Errorf("B channel spans only %d/255 across the image (want ≥40) — output looks blank/flat", maxB-minB)
	}

	// meta.json has transform + markers.
	metaRaw, err := os.ReadFile(filepath.Join(out, "de_dust2", "meta.json"))
	if err != nil {
		t.Fatal(err)
	}
	var meta packMeta
	if err := json.Unmarshal(metaRaw, &meta); err != nil {
		t.Fatal(err)
	}
	if meta.Transform == nil {
		t.Fatalf("meta = %+v", meta)
	}
	if meta.Transform.PosX != -100 || meta.Transform.Scale != 4 {
		t.Errorf("transform = %+v", meta.Transform)
	}
	// meta.radar.width/height is the LOGICAL image space (w, not the
	// file's radarUpscale×w): the frontend maps world→image in these
	// dims and draws the PNG destination-size, so writing the upscaled
	// pixel size here would break world mapping (and the transform
	// scale above).
	if meta.Radar == nil || meta.Radar.Width != w || meta.Radar.File != "radar.png" {
		t.Errorf("radar = %+v", meta.Radar)
	}
	if meta.Sites.A == nil || meta.Sites.A.X != 0.5 || meta.Spawns.CT == nil {
		t.Errorf("markers = %+v", meta)
	}
	// Single-floor contract is UNCHANGED: no layers array, no elevation
	// keys — the raw JSON must not grow fields (byte-identical output
	// when the overview declares no verticalsections).
	if len(meta.Layers) != 0 || len(meta.ElevationRegions) != 0 {
		t.Errorf("single-floor meta grew elevation/layer fields: %+v", meta)
	}
	if strings.Contains(string(metaRaw), `"layers"`) || strings.Contains(string(metaRaw), `"elevation`) {
		t.Errorf("single-floor meta.json contains layer/elevation keys:\n%s", metaRaw)
	}
}

// TestExtractMapPacksLayers — the multi-floor pack: a map whose overview
// declares verticalsections extracts one layer image per section
// (radar.png for default, radar_<section>.png for the rest), records the
// REAL Z bands in meta.Layers (default first) with NO threshold keys
// anywhere (region-only contract — the extractor writes no `elevation`),
// and the section radar never becomes a pack of its own.
func TestExtractMapPacksLayers(t *testing.T) {
	install := t.TempDir()
	csgo := filepath.Join(install, "game", "csgo")
	if err := os.MkdirAll(csgo, 0o755); err != nil {
		t.Fatal(err)
	}
	const w, h = 8, 8
	const lw, lh = 16, 16 // the lower radar: a DIFFERENT size, so the
	//                     // assertion can tell which image landed where
	radar := buildVTex(t, w, h, vtexFormatBGRA8888, bgraPix(w, h), true)
	lower := buildVTex(t, lw, lh, vtexFormatBGRA8888, bgraPix(lw, lh), true)
	buildVPK(t, csgo, map[string][]byte{
		"panorama/images/overheadmaps/de_dust2_radar_psd.vtex_c":       radar,
		"panorama/images/overheadmaps/de_dust2_lower_radar_psd.vtex_c": lower,
		"resource/overviews/de_dust2.txt": []byte(`"de_dust2"
{
	"pos_x"		"-100"
	"pos_y"		"200"
	"scale"		"4.0"
	"verticalsections"
	{
		"lower"
		{
			"AltitudeMax"	"-495"
			"AltitudeMin"	"-10000"
		}
		"default"
		{
			"AltitudeMax"	"10000"
			"AltitudeMin"	"-495"
		}
	}
}
`),
	})

	out := t.TempDir()
	maps, _, errs, err := ExtractMapPacksAndGeometry(install, out)
	if err != nil {
		t.Fatal(err)
	}
	if len(errs) > 0 {
		t.Fatalf("unexpected errors: %v", errs)
	}
	// The lower radar is a LAYER of de_dust2, never its own pack.
	if len(maps) != 1 || maps[0].Map != "de_dust2" {
		t.Fatalf("maps = %+v, want only de_dust2", maps)
	}

	// Both layer images exist, each at radarUpscale × its logical size
	// (the writer's upscale factor); the sizes differ per layer so the
	// assertion can tell which image landed where.
	for _, tc := range []struct {
		file string
		w, h int
	}{
		{"radar.png", w, h},
		{"radar_lower.png", lw, lh},
	} {
		f, err := os.Open(filepath.Join(out, "de_dust2", tc.file))
		if err != nil {
			t.Fatalf("%s: %v", tc.file, err)
		}
		img, err := png.Decode(f)
		_ = f.Close()
		if err != nil {
			t.Fatalf("%s: %v", tc.file, err)
		}
		if img.Bounds().Dx() != radarUpscale*tc.w || img.Bounds().Dy() != radarUpscale*tc.h {
			t.Errorf("%s bounds = %v, want %dx%d", tc.file, img.Bounds(), radarUpscale*tc.w, radarUpscale*tc.h)
		}
	}

	metaRaw, err := os.ReadFile(filepath.Join(out, "de_dust2", "meta.json"))
	if err != nil {
		t.Fatal(err)
	}
	var meta packMeta
	if err := json.Unmarshal(metaRaw, &meta); err != nil {
		t.Fatal(err)
	}
	// default first (sortSections), then lower — with the REAL bands and
	// NO threshold keys (region-only: indicators configure through
	// elevation_regions, which the extractor never writes).
	if strings.Contains(string(metaRaw), `"elevation`) {
		t.Errorf("extracted meta.json grew an elevation key:\n%s", metaRaw)
	}
	// Layer width/height is the LOGICAL size (w/lw), NOT the
	// radarUpscale× file size asserted above — the renderer sizes
	// panels from these dims.
	want := []packLayer{
		{ID: "default", Name: "Upper", File: "radar.png", Width: w, Height: h, ZMin: -495, ZMax: 10000},
		{ID: "lower", Name: "Lower", File: "radar_lower.png", Width: lw, Height: lh, ZMin: -10000, ZMax: -495},
	}
	if len(meta.Layers) != len(want) {
		t.Fatalf("layers = %+v", meta.Layers)
	}
	for i, wnt := range want {
		got := meta.Layers[i]
		if got.ID != wnt.ID || got.Name != wnt.Name || got.File != wnt.File ||
			got.Width != wnt.Width || got.Height != wnt.Height ||
			got.ZMin != wnt.ZMin || got.ZMax != wnt.ZMax {
			t.Errorf("layer[%d] = %+v, want %+v", i, got, wnt)
		}
	}
}

// TestPreserveElevation — re-extraction refreshes pixels and Z bands but
// must never wipe the user's hand-authored elevation_regions; stale
// per-floor `elevation` keys are dropped on the rewrite (region-only
// design).
func TestPreserveElevation(t *testing.T) {
	install := t.TempDir()
	csgo := filepath.Join(install, "game", "csgo")
	if err := os.MkdirAll(csgo, 0o755); err != nil {
		t.Fatal(err)
	}
	const w, h = 8, 8
	radar := buildVTex(t, w, h, vtexFormatBGRA8888, bgraPix(w, h), true)
	buildVPK(t, csgo, map[string][]byte{
		"panorama/images/overheadmaps/de_dust2_radar_psd.vtex_c": radar,
		"resource/overviews/de_dust2.txt": []byte(`"de_dust2"
{
	"pos_x"		"-100"
	"pos_y"		"200"
	"scale"		"4.0"
	"verticalsections"
	{
		"default"
		{
			"AltitudeMax"	"10000"
			"AltitudeMin"	"-495"
		}
		"lower"
		{
			"AltitudeMax"	"-495"
			"AltitudeMin"	"-10000"
		}
	}
}
`),
	})
	out := t.TempDir()
	if _, _, errs, err := ExtractMapPacksAndGeometry(install, out); err != nil || len(errs) > 0 {
		t.Fatalf("first extract: err=%v errs=%v", err, errs)
	}
	metaPath := filepath.Join(out, "de_dust2", "meta.json")

	// The user authors regions in meta.json — plus stale per-floor
	// `elevation` keys (a hand-edited pack carrying keys nothing reads),
	// which the refresh must drop while keeping the regions.
	raw, err := os.ReadFile(metaPath)
	if err != nil {
		t.Fatal(err)
	}
	var meta map[string]any
	if err := json.Unmarshal(raw, &meta); err != nil {
		t.Fatal(err)
	}
	meta["elevation"] = map[string]any{"reference_z": 8.0, "above": 100.0, "below": 200.0}
	layers := meta["layers"].([]any)
	layers[0].(map[string]any)["elevation"] = map[string]any{"reference_z": -512.0, "above": 64.0, "below": 96.0}
	meta["elevation_regions"] = []any{
		map[string]any{"x": 1.0, "y": 2.0, "w": 3.0, "h": 4.0, "reference_z": 5.0, "above": 6.0, "below": 7.0,
			"z_min": -10000.0, "z_max": -495.0},
	}
	edited, err := json.MarshalIndent(meta, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(metaPath, append(edited, '\n'), 0o644); err != nil {
		t.Fatal(err)
	}

	// Re-extract (idempotent refresh) → the config survives.
	if _, _, errs, err := ExtractMapPacksAndGeometry(install, out); err != nil || len(errs) > 0 {
		t.Fatalf("re-extract: err=%v errs=%v", err, errs)
	}
	raw, err = os.ReadFile(metaPath)
	if err != nil {
		t.Fatal(err)
	}
	var got packMeta
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Layers) != 1 {
		t.Fatalf("layers after re-extract = %+v (the lower texture is absent → skipped, not fatal)", got.Layers)
	}
	if len(got.ElevationRegions) != 1 || got.ElevationRegions[0].ReferenceZ != 5 {
		t.Errorf("regions = %+v, want them preserved", got.ElevationRegions)
	}
	// The optional z scope rides along too (nil = unconstrained).
	rgn := got.ElevationRegions[0]
	if rgn.ZMin == nil || *rgn.ZMin != -10000 || rgn.ZMax == nil || *rgn.ZMax != -495 {
		t.Errorf("region z scope = [%v, %v], want [-10000, -495]", rgn.ZMin, rgn.ZMax)
	}
	// The stale per-floor keys are GONE from the rewritten JSON (the
	// `"elevation":` probe can't match `"elevation_regions":` — different
	// key name after the quote).
	if strings.Contains(string(raw), `"elevation":`) {
		t.Errorf("stale elevation keys survived the refresh:\n%s", raw)
	}
}

// TestExtractBundledElevation — the bundled frontend/public/maps copy is
// the canonical home of the hand-authored elevation_regions: a run wired
// with WithBundledMeta (mappackservice.go does this from the embedded
// frontend) writes those regions into the fresh data-dir meta, and they
// WIN over whatever a previous data-dir meta carried. With no bundled
// pack for the map the old data-dir value survives (the behavior
// TestPreserveElevation pins for an unwired run), with neither the key
// stays absent. ONLY the regions flow: the bundled copy's
// extractor-derived keys must never overwrite the fresh ones.
func TestExtractBundledElevation(t *testing.T) {
	// Synthetic CS2 install: one radar + one single-floor overview
	// (multi-floor layer extraction is pinned by TestExtractMapPacksLayers).
	install := t.TempDir()
	csgo := filepath.Join(install, "game", "csgo")
	if err := os.MkdirAll(csgo, 0o755); err != nil {
		t.Fatal(err)
	}
	const w, h = 8, 8
	radar := buildVTex(t, w, h, vtexFormatBGRA8888, bgraPix(w, h), true)
	buildVPK(t, csgo, map[string][]byte{
		"panorama/images/overheadmaps/de_dust2_radar_psd.vtex_c": radar,
		"resource/overviews/de_dust2.txt": []byte(`"de_dust2"
{
	"pos_x"		"-100"
	"pos_y"		"200"
	"scale"		"4.0"
}
`),
	})

	// The bundled fixture: regions PLUS an extractor-derived key whose
	// value deliberately differs from the overview's — only the regions
	// may travel from here.
	bundledRegions := `[{"x":1,"y":2,"w":3,"h":4,"reference_z":5,"above":6,"below":7,"z_min":-10000,"z_max":-495}]`
	bundledRaw := []byte(`{"transform":{"pos_x":1,"pos_y":2,"scale":3},"elevation_regions":` + bundledRegions + `}`)
	// A pre-existing data-dir value (different numbers, so the two can
	// never be confused in an assertion).
	dataDirRegions := `[{"x":90,"y":91,"w":92,"h":93,"reference_z":94,"above":95,"below":96}]`

	// reader is the WithBundledMeta source: b == nil behaves like a
	// machine whose bundle carries no pack for this map (stub dist, or a
	// map extracted but never bundled).
	reader := func(b []byte) func(string) []byte {
		return func(mapName string) []byte {
			if mapName == "de_dust2" {
				return b
			}
			return nil
		}
	}
	// extract runs one full extraction into a fresh outDir and returns
	// the written data-dir meta.
	extract := func(t *testing.T, out string, b []byte) packMeta {
		t.Helper()
		if _, _, errs, err := ExtractMapPacksAndGeometry(install, out, WithBundledMeta(reader(b))); err != nil || len(errs) > 0 {
			t.Fatalf("extract: err=%v errs=%v", err, errs)
		}
		raw, err := os.ReadFile(filepath.Join(out, "de_dust2", "meta.json"))
		if err != nil {
			t.Fatal(err)
		}
		var meta packMeta
		if err := json.Unmarshal(raw, &meta); err != nil {
			t.Fatal(err)
		}
		return meta
	}
	// seedDataDirRegions rewrites an already-extracted pack's meta.json
	// with data-dir-only regions — a pack whose regions were hand-edited
	// locally (or extracted before the bundled copy carried any).
	seedDataDirRegions := func(t *testing.T, out string) {
		t.Helper()
		metaPath := filepath.Join(out, "de_dust2", "meta.json")
		raw, err := os.ReadFile(metaPath)
		if err != nil {
			t.Fatal(err)
		}
		var meta map[string]any
		if err := json.Unmarshal(raw, &meta); err != nil {
			t.Fatal(err)
		}
		var regions any
		if err := json.Unmarshal([]byte(dataDirRegions), &regions); err != nil {
			t.Fatal(err)
		}
		meta["elevation_regions"] = regions
		edited, err := json.MarshalIndent(meta, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(metaPath, append(edited, '\n'), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	wantRegions := func(t *testing.T, got []packRegion, want string) {
		t.Helper()
		var wnt []packRegion
		if err := json.Unmarshal([]byte(want), &wnt); err != nil {
			t.Fatal(err)
		}
		// Compare canonical JSON, not the structs: ZMin/ZMax are
		// *float64, so slices.Equal would compare pointer addresses.
		// Both sides came from JSON text, so the encoding is a faithful
		// spelling of the values.
		gotJSON, err := json.Marshal(got)
		if err != nil {
			t.Fatal(err)
		}
		wantJSON, err := json.Marshal(wnt)
		if err != nil {
			t.Fatal(err)
		}
		if string(gotJSON) != string(wantJSON) {
			t.Errorf("elevation_regions = %s, want %s", gotJSON, wantJSON)
		}
	}

	t.Run("fresh extract carries the bundled regions", func(t *testing.T) {
		out := t.TempDir()
		meta := extract(t, out, bundledRaw)
		wantRegions(t, meta.ElevationRegions, bundledRegions)
		// ONLY the regions flow: the bundled copy's transform is
		// ignored — the fresh overview's values win.
		if meta.Transform == nil || meta.Transform.PosX != -100 || meta.Transform.PosY != 200 || meta.Transform.Scale != 4 {
			t.Errorf("transform = %+v, want the fresh overview's (-100,200,4)", meta.Transform)
		}
	})

	t.Run("bundled wins over an existing data-dir value", func(t *testing.T) {
		out := t.TempDir()
		_ = extract(t, out, nil) // first extract: no bundle wired
		seedDataDirRegions(t, out)
		meta := extract(t, out, bundledRaw) // re-extract WITH the bundle
		wantRegions(t, meta.ElevationRegions, bundledRegions)
	})

	t.Run("no bundled pack keeps the data-dir value", func(t *testing.T) {
		out := t.TempDir()
		_ = extract(t, out, nil)
		seedDataDirRegions(t, out)
		meta := extract(t, out, nil) // bundle wired, no pack for this map
		wantRegions(t, meta.ElevationRegions, dataDirRegions)
	})

	t.Run("no bundled pack and no existing value stays absent", func(t *testing.T) {
		out := t.TempDir()
		meta := extract(t, out, nil)
		if len(meta.ElevationRegions) != 0 {
			t.Errorf("elevation_regions = %+v, want absent", meta.ElevationRegions)
		}
	})

	t.Run("a bundled pack without regions leaves the data-dir value", func(t *testing.T) {
		out := t.TempDir()
		_ = extract(t, out, nil)
		seedDataDirRegions(t, out)
		meta := extract(t, out, []byte(`{"transform":{"pos_x":1,"pos_y":2,"scale":3}}`))
		wantRegions(t, meta.ElevationRegions, dataDirRegions)
	})

	t.Run("a malformed bundled copy falls back to the data-dir value", func(t *testing.T) {
		out := t.TempDir()
		_ = extract(t, out, nil)
		seedDataDirRegions(t, out)
		meta := extract(t, out, []byte("{not json"))
		wantRegions(t, meta.ElevationRegions, dataDirRegions)
	})
}

func TestFindCS2FromSteamRoot(t *testing.T) {
	// Synthetic Steam root: libraryfolders.vdf + appmanifest + install.
	root := t.TempDir()
	lib := filepath.Join(root, "steamapps")
	if err := os.MkdirAll(lib, 0o755); err != nil {
		t.Fatal(err)
	}
	vdf := []byte(`"libraryfolders"
{
	"0" { "path" "` + root + `" }
}
`)
	if err := os.WriteFile(filepath.Join(lib, "libraryfolders.vdf"), vdf, 0o644); err != nil {
		t.Fatal(err)
	}
	acf := []byte(`"AppState"
{
	"appid"		"730"
	"installdir"	"Counter-Strike Global Offensive"
}
`)
	if err := os.WriteFile(filepath.Join(lib, "appmanifest_730.acf"), acf, 0o644); err != nil {
		t.Fatal(err)
	}
	pak := filepath.Join(lib, "common", "Counter-Strike Global Offensive", "game", "csgo")
	if err := os.MkdirAll(pak, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pak, "pak01_dir.vpk"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	// steamLibraries sees the root itself + the vdf path; pakInLibrary
	// resolves through the manifest.
	libs := steamLibraries(root)
	if len(libs) < 1 {
		t.Fatal("no libraries")
	}
	got := pakInLibrary(root)
	if got != filepath.Join(pak, "pak01_dir.vpk") {
		t.Errorf("pakInLibrary = %q", got)
	}
	// resolvePak accepts the csgo dir directly.
	if p := resolvePak(pak); p != filepath.Join(pak, "pak01_dir.vpk") {
		t.Errorf("resolvePak(csgo dir) = %q", p)
	}
	// resolvePak accepts the VPK file itself.
	if p := resolvePak(filepath.Join(pak, "pak01_dir.vpk")); p == "" {
		t.Error("resolvePak(pak file) = empty")
	}
}

// --- radar upscale pipeline (Lanczos-3 + unsharp mask) -------------------

// TestLanczos3Kernel pins the hand-rolled kernel against its closed
// form: peak at the centre, even symmetry, zero crossings at every
// nonzero integer t < 3 (sinc(t) = 0 at t = 1, 2; t = 3 is the support
// edge), negative first side lobe (the ringing that makes edges
// crisp), and support exactly 3.
func TestLanczos3Kernel(t *testing.T) {
	k := lanczos3
	if k.Support != 3 {
		t.Errorf("Support = %v, want 3", k.Support)
	}
	if got := k.At(0); got != 1 {
		t.Errorf("At(0) = %v, want 1 (peak)", got)
	}
	// Even symmetry: L(-t) = L(t).
	for _, tt := range []float64{0.25, 0.5, 1.3, 2.7} {
		if k.At(-tt) != k.At(tt) {
			t.Errorf("At(-%v) = %v ≠ At(%v) = %v — kernel must be even", tt, k.At(-tt), tt, k.At(tt))
		}
	}
	// Zero crossings at t = 1, 2 (sinc(t)) and t = 3 (support edge).
	// t = 1, 2 go through math.Sin(πt), which is ~1e-17 rather than
	// exact 0 — hence the epsilon.
	for _, tt := range []float64{1, 2, 3} {
		if got := k.At(tt); math.Abs(got) > 1e-12 {
			t.Errorf("At(%v) = %v, want ~0 (zero crossing)", tt, got)
		}
	}
	// Beyond the support the kernel is 0 (the scaler never asks, but
	// the contract says so).
	if got := k.At(4); got != 0 {
		t.Errorf("At(4) = %v, want 0 (outside support)", got)
	}
	// Main lobe positive, first side lobe (1 < t < 2) negative —
	// that's the ringing that sharpens hard edges.
	if l := k.At(0.5); l <= 0 {
		t.Errorf("At(0.5) = %v, want > 0 (main lobe)", l)
	}
	if l := k.At(1.5); l >= 0 {
		t.Errorf("At(1.5) = %v, want < 0 (side lobe — the crispness source)", l)
	}
	// Closed-form spot check: L(0.5) = sinc(0.5)·sinc(1/6).
	want := sinc(0.5) * sinc(1.0/6.0)
	if got := k.At(0.5); math.Abs(got-want) > 1e-12 {
		t.Errorf("At(0.5) = %v, want %v (sinc(t)·sinc(t/3))", got, want)
	}
}

// TestUnsharpMask pins the sharpen pass: flat regions are unchanged
// (blur == pixel → no change), a hard edge gains contrast (the dark
// side darkens, the light side lightens), an extreme edge clamps
// instead of wrapping, and alpha is never touched.
func TestUnsharpMask(t *testing.T) {
	// redge builds a 16×16 field split at x=8: left = lo, right = hi,
	// with the chosen alpha on every pixel (200 — visibly not 255, so
	// an accidental alpha write shows up).
	redge := func(lo, hi, alpha uint8) *image.NRGBA {
		img := image.NewNRGBA(image.Rect(0, 0, 16, 16))
		for y := 0; y < 16; y++ {
			for x := 0; x < 16; x++ {
				o := (y*16 + x) * 4
				v := lo
				if x >= 8 {
					v = hi
				}
				img.Pix[o], img.Pix[o+1], img.Pix[o+2], img.Pix[o+3] = v, v, v, alpha
			}
		}
		return img
	}
	// at returns the 8-bit R value at (x,y) — read through NRGBAAt,
	// NOT At().RGBA(): color.NRGBA.RGBA() reports PREMULTIPLIED values,
	// which would scale every reading by alpha/255 and fake a change.
	at := func(img *image.NRGBA, x, y int) int {
		return int(img.NRGBAAt(x, y).R)
	}

	// Flat field: out == in exactly (amount·(p − p) = 0).
	flat := image.NewNRGBA(image.Rect(0, 0, 8, 8))
	for i := 0; i < len(flat.Pix); i += 4 {
		flat.Pix[i], flat.Pix[i+1], flat.Pix[i+2], flat.Pix[i+3] = 100, 150, 200, 255
	}
	got := unsharpMask(flat, unsharpRadius, unsharpAmount)
	for i := 0; i < len(got.Pix); i += 4 {
		if got.Pix[i] != 100 || got.Pix[i+1] != 150 || got.Pix[i+2] != 200 {
			t.Fatalf("flat field changed at byte %d: %v", i, got.Pix[i:i+4])
		}
	}

	// Hard edge 50 → 150 (a real radar edge): the sides move APART.
	out := unsharpMask(redge(50, 150, 200), unsharpRadius, unsharpAmount)
	if v := at(out, 7, 8); v >= 50 {
		t.Errorf("dark side at edge = %d, want < 50 (sharpened darker)", v)
	}
	if v := at(out, 8, 8); v <= 150 {
		t.Errorf("light side at edge = %d, want > 150 (sharpened lighter)", v)
	}
	// Far from the edge nothing moved.
	if v := at(out, 0, 8); v != 50 {
		t.Errorf("far-left pixel = %d, want 50 (flat regions untouched)", v)
	}
	// Alpha untouched everywhere (the contract: RGB only) — read via
	// NRGBAAt (unpremultiplied) for the reason above.
	for y := 0; y < 16; y++ {
		for x := 0; x < 16; x++ {
			if a := out.NRGBAAt(x, y).A; a != 200 {
				t.Fatalf("alpha at (%d,%d) = %d, want 200 (untouched)", x, y, a)
			}
		}
	}

	// Extreme edge 0 → 255: the clamp must hold (no uint8 wraparound
	// would send the overshoot to the opposite end of the range) and
	// the sharpen direction must survive.
	outExt := unsharpMask(redge(0, 255, 255), unsharpRadius, unsharpAmount)
	if v := at(outExt, 7, 8); v != 0 {
		t.Errorf("extreme dark edge = %d, want 0 (clamped, not wrapped)", v)
	}
	if v := at(outExt, 8, 8); v != 255 {
		t.Errorf("extreme light edge = %d, want 255 (clamped, not wrapped)", v)
	}
	// radius < 1 or amount 0 is a documented no-op.
	noop := redge(50, 150, 255)
	if unsharpMask(noop, 0, 0.5) != noop {
		t.Error("radius 0 should be a no-op")
	}
	if unsharpMask(noop, 1, 0) != noop {
		t.Error("amount 0 should be a no-op")
	}
}
