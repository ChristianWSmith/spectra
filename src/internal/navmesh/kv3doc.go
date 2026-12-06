package navmesh

// The inline Binary-KV3 documents inside a .nav file (v36 stores three
// mid-structure blocks and a trailing custom-data block). The DECODER is
// source2.Decode (kv3.go — THE canonical binary-KV3 reader, VRF-derived);
// this file only computes where each inline document ends so the byte
// reader can resume — the arithmetic below mirrors kv3.go's readHeader /
// readBuffer / readBlobs / parseBuffer2 exactly, and every path is pinned
// by the install-gated parser tests (a wrong length desynchronizes the
// structural parse and fails the whole-file EOF check).
//
// Layout consumed for ONE document (binary KV3 v5):
//
//	4   magic: LE u32 0x4B563305 — bytes 05 33 56 4B (version in byte 0)
//	16  format GUID (not validated by the decoder)
//	4   compression (0 raw, 1 LZ4, 2 zstd)
//	2   dictionary id (must be 0)
//	2   frame size (16384 when compression == 1, else 0)
//	16  countBytes1/4/8, countTypes (i32 each)
//	4   countObjects, countArrays (u16 hints)
//	16  sizeUncompTotal, sizeCompTotal, countBlocks, sizeBinaryBlobs
//	8   countBytes2, sizeBlockCompSizes
//	48  v5 tail (12 × i32): sizeUncompBuf1..sizeCompBuf2, buffer-2 lane
//	    counts, then object/node/array count hints
//	—   buffer 1: raw sizeUncompBuf1 (compression 0) or sizeCompBuf1 bytes
//	—   buffer 2: raw sizeUncompBuf2 (compression 0) or sizeCompBuf2 bytes;
//	    its LAST 4 bytes are the 0xFFEEDD00 trailer when countBlocks == 0
//	    (the blob table + trailer + frame-size table live inside buffer 2
//	    when countBlocks > 0)
//	—   when countBlocks > 0: the blob stream, then a second u32 trailer:
//	    sizeBinaryBlobs bytes at compression 0, or
//	    (sizeCompTotal − sizeCompBuf1 − sizeCompBuf2) at compression 2
//
// The mid-structure blocks in shipped nav files are small uncompressed
// tables (compression 0, countBlocks 0); compression 1 with countBlocks > 0
// is refused (its frame-size table lives inside buffer 2 — recomputing it
// here would fork the canonical decoder).

import (
	"encoding/binary"
	"fmt"

	"github.com/ChristianWSmith/spectra/internal/source2"
)

const (
	kv3HeaderLenV5 = 120 // 4 magic + 16 GUID + 100 fixed header (v5 tail incl.)
	kv3Trailer     = 0xFFEEDD00
)

// kv3 reads one aligned inline Binary-KV3 document at the cursor, decoding
// it with source2.Decode and advancing exactly its length.
func (r *reader) kv3(what string) (*source2.KV3, error) {
	// VRF ReadKV3: align to 8 before every inline document.
	r.pos = (r.pos + 7) &^ 7
	if r.pos >= len(r.b) {
		return nil, fmt.Errorf("navmesh: %s kv3: at %d, past end %d", what, r.pos, len(r.b))
	}
	n, err := kv3DocLen(r.b[r.pos:])
	if err != nil {
		return nil, fmt.Errorf("navmesh: %s kv3: %w", what, err)
	}
	doc, derr := source2.Decode(r.b[r.pos : r.pos+n])
	if derr != nil {
		// A length that lets the canonical decoder fail is a length bug or a
		// format we do not know — refuse, never guess.
		return nil, fmt.Errorf("navmesh: %s kv3 (len %d): %w", what, n, derr)
	}
	r.pos += n
	return doc, nil
}

// kv3DocLen returns the total byte length of one binary-KV3 v5 document
// starting at data[0]. Mirrors source2.kv3's reader arithmetic (see the file
// comment); refuses variants we have not verified against shipped files.
func kv3DocLen(data []byte) (int, error) {
	if len(data) < kv3HeaderLenV5 {
		return 0, unsupported(fmt.Sprintf("kv3 truncated at header (%d bytes)", len(data)))
	}
	if binary.LittleEndian.Uint32(data)&0xFFFFFF00 != 0x4B563300 {
		return 0, unsupported(fmt.Sprintf("kv3 magic %#x", binary.LittleEndian.Uint32(data)))
	}
	if v := data[0]; v != 5 {
		return 0, unsupported(fmt.Sprintf("kv3 version %d (accepted: 5)", v))
	}
	u32At := func(off int) uint32 { return binary.LittleEndian.Uint32(data[off:]) }
	i32At := func(off int) int32 { return int32(u32At(off)) }

	compression := u32At(20) // after 4 magic + 16 GUID
	if compression > 2 {
		return 0, unsupported(fmt.Sprintf("kv3 compression %d", compression))
	}
	if dict := binary.LittleEndian.Uint16(data[24:]); dict != 0 {
		return 0, unsupported(fmt.Sprintf("kv3 dictionary %d", dict))
	}
	// Frame sizes at 26: 16384 for compression 1, else 0 (kv3.go readHeader).
	if frame := binary.LittleEndian.Uint16(data[26:]); frame != map[bool]uint16{true: 16384, false: 0}[compression == 1] {
		return 0, unsupported(fmt.Sprintf("kv3 frame size %d for compression %d", frame, compression))
	}

	// Fixed v5 header ends at kv3HeaderLenV5; field offsets below are from
	// kv3.go readHeader's reading order.
	const (
		offSizeUncompTotal = 48
		offSizeCompTotal   = 52
		offCountBlocks     = 56
		offSizeBinaryBlobs = 60
		offSizeUncompBuf1  = 72
		offSizeCompBuf1    = 76
		offSizeUncompBuf2  = 80
		offSizeCompBuf2    = 84
	)
	sizeUncompTotal := i32At(offSizeUncompTotal)
	sizeCompTotal := i32At(offSizeCompTotal)
	countBlocks := i32At(offCountBlocks)
	sizeBinaryBlobs := i32At(offSizeBinaryBlobs)
	sizeUncompBuf1 := i32At(offSizeUncompBuf1)
	sizeCompBuf1 := i32At(offSizeCompBuf1)
	sizeUncompBuf2 := i32At(offSizeUncompBuf2)
	sizeCompBuf2 := i32At(offSizeCompBuf2)
	for _, v := range []int{int(sizeUncompTotal), int(sizeCompTotal), int(countBlocks),
		int(sizeBinaryBlobs), int(sizeUncompBuf1), int(sizeCompBuf1),
		int(sizeUncompBuf2), int(sizeCompBuf2)} {
		if v < 0 {
			return 0, fmt.Errorf("navmesh: kv3 negative size %d", v)
		}
	}
	if sizeUncompTotal != sizeUncompBuf1+sizeUncompBuf2 {
		return 0, fmt.Errorf("navmesh: kv3 uncompressed total %d != buffers %d+%d",
			sizeUncompTotal, sizeUncompBuf1, sizeUncompBuf2)
	}

	var bufBytes int
	if compression == 0 {
		bufBytes = int(sizeUncompBuf1 + sizeUncompBuf2)
	} else {
		bufBytes = int(sizeCompBuf1 + sizeCompBuf2)
	}

	var blobBytes int
	if countBlocks > 0 {
		switch compression {
		case 0:
			blobBytes = int(sizeBinaryBlobs) + 4 // blob bytes + stream trailer
		case 2:
			blobBytes = int(sizeCompTotal-sizeCompBuf1-sizeCompBuf2) + 4
		case 1:
			return 0, unsupported("kv3 LZ4 with binary blobs (frame table inside buffer 2)")
		}
	}

	n := kv3HeaderLenV5 + bufBytes + blobBytes
	if n > len(data) {
		return 0, fmt.Errorf("navmesh: kv3 length %d past end %d", n, len(data))
	}
	return n, nil
}
