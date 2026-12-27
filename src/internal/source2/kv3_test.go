package source2

import (
	"encoding/binary"
	"math"
	"reflect"
	"sort"
	"testing"

	"github.com/klauspost/compress/zstd"
	"github.com/pierrec/lz4/v4"
)

// Wire-typed test values: each one encodes as one binary node type and decodes
// to the Go type the decoder yields for it (see normalizeKV3).
type (
	kvBool bool    // nBoolean (one byte)
	kvI8   int8    // nInt8 (one byte) -> int64
	kvU8   uint8   // nUint8 (one byte) -> uint64
	kvI32  int32   // nInt32 (four bytes) -> int64
	kvU32  uint32  // nUint32 (four bytes; 0 and 1 are nUint32Zero/One) -> uint64
	kvU64  uint64  // nUint64 (eight bytes) -> uint64
	kvF32  float32 // nFloat (four bytes) -> float64
	kvBlob []byte  // nBinaryBlob (the bytes go to the blob table) -> []byte
	kvArr  struct {
		t    byte // nArrayTyped (count in the 4-byte lane), nArrayByteLen or nArrayAux (count in the 1-byte lane)
		vals []any
	}
)

// kvWriter encodes a document into the lanes of one buffer, in the order the
// decoder reads them.
type kvWriter struct {
	b1, b4, b8 []byte
	strs       []string
	strID      map[string]uint32
	types      []byte
	blobs      [][]byte
}

func (w *kvWriter) str(s string) uint32 {
	if id, ok := w.strID[s]; ok {
		return id
	}
	id := uint32(len(w.strs))
	w.strs = append(w.strs, s)
	w.strID[s] = id
	return id
}

func (w *kvWriter) u32(v uint32) { w.b4 = binary.LittleEndian.AppendUint32(w.b4, v) }

func typeOfKV3(v any) byte {
	switch x := v.(type) {
	case nil:
		return nNull
	case bool:
		if x {
			return nBoolTrue
		}
		return nBoolFalse
	case kvBool:
		return nBoolean
	case kvI8:
		return nInt8
	case kvU8:
		return nUint8
	case kvI32:
		return nInt32
	case kvU32:
		switch x {
		case 0:
			return nUint32Zero
		case 1:
			return nUint32One
		}
		return nUint32
	case kvU64:
		return nUint64
	case int64:
		switch x {
		case 0:
			return nInt64Zero
		case 1:
			return nInt64One
		}
		return nInt64
	case float64:
		switch x {
		case 0:
			return nDoubleZero
		case 1:
			return nDoubleOne
		}
		return nDouble
	case kvF32:
		return nFloat
	case string:
		return nString
	case kvBlob:
		return nBinaryBlob
	case []any:
		return nArray
	case map[string]any:
		return nObject
	case kvArr:
		return x.t
	}
	panic("kv3 test: no node type for value")
}

// payload writes a value's bytes (its node type is written by the caller).
func (w *kvWriter) payload(v any) {
	switch x := v.(type) {
	case nil, bool:
	case kvBool:
		w.b1 = append(w.b1, map[bool]byte{false: 0, true: 1}[bool(x)])
	case kvI8:
		w.b1 = append(w.b1, byte(x))
	case kvU8:
		w.b1 = append(w.b1, byte(x))
	case kvI32:
		w.b4 = binary.LittleEndian.AppendUint32(w.b4, uint32(x))
	case kvU32:
		if x != 0 && x != 1 {
			w.u32(uint32(x))
		}
	case kvU64:
		w.b8 = binary.LittleEndian.AppendUint64(w.b8, uint64(x))
	case int64:
		if x != 0 && x != 1 {
			w.b8 = binary.LittleEndian.AppendUint64(w.b8, uint64(x))
		}
	case float64:
		if x != 0 && x != 1 {
			w.b8 = binary.LittleEndian.AppendUint64(w.b8, math.Float64bits(x))
		}
	case kvF32:
		w.b4 = binary.LittleEndian.AppendUint32(w.b4, math.Float32bits(float32(x)))
	case string:
		w.u32(w.str(x))
	case kvBlob:
		w.blobs = append(w.blobs, x)
	case []any:
		w.u32(uint32(len(x)))
		for _, e := range x {
			w.member(e)
		}
	case map[string]any:
		w.u32(uint32(len(x)))
		keys := make([]string, 0, len(x))
		for k := range x {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			w.types = append(w.types, typeOfKV3(x[k]))
			w.u32(w.str(k))
			w.payload(x[k])
		}
	case kvArr:
		if x.t == nArrayTyped {
			w.u32(uint32(len(x.vals)))
		} else {
			w.b1 = append(w.b1, byte(len(x.vals)))
		}
		// One element type for the whole array: the first element's type.
		sub := typeOfKV3(x.vals[0])
		w.types = append(w.types, sub)
		for _, e := range x.vals {
			w.payload(e)
		}
	default:
		panic("kv3 test: no payload for value")
	}
}

// member writes a value that is preceded by its node type in the type stream.
func (w *kvWriter) member(v any) {
	w.types = append(w.types, typeOfKV3(v))
	w.payload(v)
}

// buildKV3 encodes doc as a binary KV3 block of the given version (3 or 4) and
// compression (0, 1 for LZ4 or 2 for zstd).
func buildKV3(version int, comp uint32, doc any) []byte {
	w := &kvWriter{strID: map[string]uint32{}}
	// The root is written as a member: the type stream starts with its type.
	w.member(doc)
	// Lane 4 starts with the string count; the string table follows the lanes.
	b4 := binary.LittleEndian.AppendUint32(nil, uint32(len(w.strs)))
	b4 = append(b4, w.b4...)
	var strBytes []byte
	for _, s := range w.strs {
		strBytes = append(strBytes, s...)
		strBytes = append(strBytes, 0)
	}
	var buf []byte
	buf = append(buf, w.b1...)
	pad := func(a int) {
		for len(buf)%a != 0 {
			buf = append(buf, 0)
		}
	}
	pad(4)
	buf = append(buf, b4...)
	pad(8)
	buf = append(buf, w.b8...)
	buf = append(buf, strBytes...)
	buf = append(buf, w.types...)
	// Blob lengths, the table trailer and (LZ4) the compressed frame sizes.
	var blobAll []byte
	for _, b := range w.blobs {
		blobAll = append(blobAll, b...)
	}
	var frames []byte
	var blobStream []byte
	if len(w.blobs) > 0 {
		for _, b := range w.blobs {
			buf = binary.LittleEndian.AppendUint32(buf, uint32(len(b)))
		}
		buf = binary.LittleEndian.AppendUint32(buf, kv3Trailer)
		switch comp {
		case 0:
			blobStream = blobAll
		case 1:
			// One chain of frames per blob, each at most kv3FrameSize bytes.
			for _, b := range w.blobs {
				for start := 0; start < len(b); {
					end := min(start+kv3FrameSize, len(b))
					dst := make([]byte, lz4.CompressBlockBound(end-start))
					n, err := lz4.CompressBlock(b[start:end], dst, nil)
					if err != nil || n == 0 {
						panic("kv3 test: lz4 frame")
					}
					frames = binary.LittleEndian.AppendUint16(frames, uint16(n))
					blobStream = append(blobStream, dst[:n]...)
					start = end
				}
			}
		}
	}
	if len(w.blobs) == 0 {
		buf = binary.LittleEndian.AppendUint32(buf, kv3Trailer)
	} else if comp == 1 {
		buf = append(buf, frames...)
	}
	// With zstd blobs the blob bytes are part of the one zstd stream.
	if comp == 2 && len(w.blobs) > 0 {
		blobStream = blobAll
	}

	// Compressed buffer (or raw); zstd blobs share the buffer's stream.
	sizeUncompBuf := len(buf)
	var stream []byte
	var sizeComp int
	switch comp {
	case 0:
		stream = append(stream, buf...)
		stream = append(stream, blobStream...)
		sizeComp = len(buf)
	case 1:
		dst := make([]byte, lz4.CompressBlockBound(len(buf)))
		n, err := lz4.CompressBlock(buf, dst, nil)
		if err != nil || n == 0 {
			panic("kv3 test: lz4 buffer")
		}
		stream = append(stream, dst[:n]...)
		sizeComp = n
		stream = append(stream, blobStream...)
	case 2:
		zin := append(append([]byte{}, buf...), blobStream...)
		enc, err := zstd.NewWriter(nil)
		if err != nil {
			panic(err)
		}
		out := enc.EncodeAll(zin, nil)
		_ = enc.Close()
		stream = append(stream, out...)
		sizeComp = len(out)
	}
	if len(w.blobs) > 0 {
		stream = binary.LittleEndian.AppendUint32(stream, kv3Trailer)
	}

	var out []byte
	out = binary.LittleEndian.AppendUint32(out, 0x4B563300|uint32(version))
	out = append(out, make([]byte, 16)...) // format GUID
	out = binary.LittleEndian.AppendUint32(out, comp)
	out = binary.LittleEndian.AppendUint16(out, 0)
	frame := uint16(0)
	if comp == 1 {
		frame = kv3FrameSize
	}
	out = binary.LittleEndian.AppendUint16(out, frame)
	for _, v := range []int{len(w.b1), len(b4) / 4, len(w.b8) / 8, len(strBytes) + len(w.types)} {
		out = binary.LittleEndian.AppendUint32(out, uint32(int32(v)))
	}
	out = binary.LittleEndian.AppendUint16(out, 0) // countObjects (hint)
	out = binary.LittleEndian.AppendUint16(out, 0) // countArrays (hint)
	for _, v := range []int{sizeUncompBuf, sizeComp, len(w.blobs), len(blobAll)} {
		out = binary.LittleEndian.AppendUint32(out, uint32(int32(v)))
	}
	if version == 4 {
		out = binary.LittleEndian.AppendUint32(out, 0) // countBytes2
		out = binary.LittleEndian.AppendUint32(out, 0) // sizeBlockCompSizes
	}
	return append(out, stream...)
}

// normalizeKV3 gives the Go value the decoder yields for a test document.
func normalizeKV3(v any) any {
	switch x := v.(type) {
	case kvBool:
		return bool(x)
	case kvI8:
		return int64(x)
	case kvU8:
		return uint64(x)
	case kvI32:
		return int64(x)
	case kvU32:
		return uint64(x)
	case kvU64:
		return uint64(x)
	case kvF32:
		return float64(x)
	case kvBlob:
		return []byte(x)
	case int64, float64, string, bool, nil:
		return x
	case []any:
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = normalizeKV3(e)
		}
		return out
	case map[string]any:
		out := map[string]any{}
		for k, e := range x {
			out[k] = normalizeKV3(e)
		}
		return out
	case kvArr:
		out := make([]any, len(x.vals))
		for i, e := range x.vals {
			out[i] = normalizeKV3(e)
		}
		return out
	}
	panic("kv3 test: normalize")
}

// kvDoc is a document with every node type of the older versions, nested
// containers, repeated strings, blobs of several sizes (one over a frame).
func kvDoc() map[string]any {
	big := make([]byte, 3*kv3FrameSize/2)
	for i := range big {
		big[i] = byte(i % 251)
	}
	return map[string]any{
		"null":     nil,
		"t":        true,
		"f":        false,
		"bool":     kvBool(true),
		"i64":      int64(-1234567890123),
		"i64zero":  int64(0),
		"i64one":   int64(1),
		"u64":      kvU64(1 << 40),
		"i32":      kvI32(-70000),
		"u32":      kvU32(4000000000),
		"u32zero":  kvU32(0),
		"u32one":   kvU32(1),
		"i8":       kvI8(-5),
		"u8":       kvU8(250),
		"dbl":      3.25,
		"dblzero":  float64(0),
		"dblone":   float64(1),
		"flt":      kvF32(0.5),
		"str":      "hello",
		"str2":     "hello",
		"blob":     kvBlob([]byte("small blob")),
		"blobbig":  kvBlob(big),
		"blob0":    kvBlob([]byte{7}),
		"typed":    kvArr{t: nArrayTyped, vals: []any{kvI32(1), kvI32(2), kvI32(3)}},
		"bytelen":  kvArr{t: nArrayByteLen, vals: []any{kvU8(9), kvU8(8)}},
		"aux":      kvArr{t: nArrayAux, vals: []any{kvI8(-1), kvI8(2)}},
		"list":     []any{nil, "x", kvU32(7), map[string]any{"deep": []any{int64(0), 2.0}}},
		"nested":   map[string]any{"a": map[string]any{"b": "c"}, "empty": []any{}},
		"emptyobj": map[string]any{},
	}
}

func decodeOK(t *testing.T, data []byte, want any) {
	t.Helper()
	kv, n, err := DecodeLen(data)
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	if n != len(data) {
		t.Fatalf("consumed %d of %d bytes", n, len(data))
	}
	if !reflect.DeepEqual(kv.Root, normalizeKV3(want)) {
		t.Fatalf("root mismatch:\n got %#v\nwant %#v", kv.Root, normalizeKV3(want))
	}
}

func TestKV3LegacyVersionsRoundTrip(t *testing.T) {
	for _, version := range []int{3, 4} {
		for _, comp := range []uint32{0, 1, 2} {
			doc := kvDoc()
			data := buildKV3(version, comp, doc)
			kv, _, err := DecodeLen(data)
			if err != nil {
				t.Fatalf("v%d comp %d: %v", version, comp, err)
			}
			if kv.Version != version {
				t.Fatalf("version %d reported as %d", version, kv.Version)
			}
			decodeOK(t, data, doc)
		}
	}
}

func TestKV3LegacyNoBlobs(t *testing.T) {
	doc := map[string]any{"a": kvU32(3), "list": []any{"s", int64(-9)}}
	for _, version := range []int{3, 4} {
		for _, comp := range []uint32{0, 1, 2} {
			decodeOK(t, buildKV3(version, comp, doc), doc)
		}
	}
}

// Every cut of every block must be an error (never a panic or a success).
func TestKV3LegacyCutInput(t *testing.T) {
	doc := map[string]any{"s": "abc", "n": kvI32(5), "b": kvBlob([]byte("blobdata")), "l": []any{kvU8(1), 2.5}}
	for _, version := range []int{3, 4} {
		for _, comp := range []uint32{0, 1, 2} {
			data := buildKV3(version, comp, doc)
			for cut := 0; cut < len(data); cut++ {
				if _, _, err := DecodeLen(data[:cut]); err == nil {
					t.Fatalf("v%d comp %d: cut at %d of %d decoded", version, comp, cut, len(data))
				}
			}
		}
	}
}

// A block whose trailer is wrong is refused: the one in the buffer (no blobs)
// and the one after the blobs.
func TestKV3LegacyBadTrailer(t *testing.T) {
	doc := map[string]any{"n": kvI32(5)}
	data := buildKV3(3, 0, doc)
	bad := append([]byte{}, data...)
	bad[len(bad)-1] ^= 0xFF
	if _, _, err := DecodeLen(bad); err == nil {
		t.Fatal("bad buffer trailer accepted")
	}
	withBlob := map[string]any{"b": kvBlob([]byte("xyz"))}
	for _, comp := range []uint32{0, 1, 2} {
		good := buildKV3(3, comp, withBlob)
		if _, _, err := DecodeLen(good); err != nil {
			t.Fatalf("comp %d: %v", comp, err)
		}
		bad := append([]byte{}, good...)
		bad[len(bad)-1] ^= 0xFF
		if _, _, err := DecodeLen(bad); err == nil {
			t.Fatalf("comp %d: bad blob trailer accepted", comp)
		}
	}
}

func TestKV3UnsupportedVersions(t *testing.T) {
	for _, version := range []byte{1, 2, 6} {
		data := buildKV3(3, 0, map[string]any{})
		data[0] = version
		if _, _, err := DecodeLen(data); err == nil {
			t.Fatalf("version %d accepted", version)
		}
	}
}

// Overwriting any four bytes of an uncompressed block with 0xFF (lengths and
// counts become huge, types and lanes run out) must end in an error or a
// result, never a panic or an oversized allocation.
func TestKV3LegacyCorruptNoPanic(t *testing.T) {
	doc := map[string]any{"s": "abc", "n": kvI32(5), "b": kvBlob([]byte("blobdata")), "l": []any{kvU8(1), 2.5}}
	for _, version := range []int{3, 4} {
		for _, comp := range []uint32{0, 1} {
			data := buildKV3(version, comp, doc)
			for at := 0; at+4 <= len(data); at++ {
				bad := append([]byte{}, data...)
				copy(bad[at:], []byte{0xFF, 0xFF, 0xFF, 0xFF})
				_, _, _ = DecodeLen(bad)
			}
		}
	}
}
