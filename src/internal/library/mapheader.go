package library

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/klauspost/compress/zstd"
	"google.golang.org/protobuf/proto"

	"github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs/msg"
)

// demoHeaderMaxPayload bounds the DEM_FileHeader payload the reader will
// accept. A real header is a few hundred bytes; anything larger is not a
// header this reader understands.
const demoHeaderMaxPayload = 32 << 10

// demoHeaderMaxFileBytes bounds the file bytes the header read may touch:
// the raw bytes of a .dem, or the compressed prefix of a .dem.zst. The first
// command of a CS2 demo sits within the first few hundred bytes, so this is
// generous; a zstd block larger than it simply makes the header unreadable.
const demoHeaderMaxFileBytes = 1 << 20

// demoFilestamp is the 8-byte CS2 demo filestamp ("PBDEMS2" + NUL).
var demoFilestamp = []byte("PBDEMS2\x00")

// demoHeaderFilestampSkip is the 8 bytes after the filestamp the parser skips
// before the first command (demoinfocs parsing.go parseHeader).
const demoHeaderFilestampSkip = 8

// errNoDemoHeader reports a demo whose first command is not a readable
// DEM_FileHeader. Callers treat it as "map unknown" and fall through.
var errNoDemoHeader = errors.New("demo header unreadable")

// readDemoMapName returns the map name the demo's file header names, reading
// ONLY the first command: the 16-byte prefix, the DEM_FileHeader frame header
// and its payload. It never parses ticks, events or later frames, and never
// reads past demoHeaderMaxFileBytes of the file.
//
// Framing (demoinfocs v6 parsing.go parseHeader/parseFrame; verified against
// the golden demos): filestamp (8 bytes), 8 skipped bytes, then the command
// varint (DEM_FileHeader = 1; the 64 bit marks a snappy-compressed payload,
// which this reader does not decode), the tick varint, the size varint and
// the size-byte protobuf payload (CDemoFileHeader, field map_name).
//
// A .dem.zst is decoded only as far as that first command: the zstd decoder
// reads the compressed prefix, and nothing beyond the header is decompressed.
func readDemoMapName(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }()

	magic := make([]byte, len(zstdMagic))
	n, _ := io.ReadFull(f, magic)
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return "", err
	}
	var src io.Reader = io.LimitReader(f, demoHeaderMaxFileBytes)
	if n == len(zstdMagic) && bytes.Equal(magic, zstdMagic) {
		dec, err := zstd.NewReader(src, zstd.WithDecoderConcurrency(1))
		if err != nil {
			return "", err
		}
		defer dec.Close()
		src = dec
	}
	return readFirstDemoCommandMapName(bufio.NewReader(src))
}

// readFirstDemoCommandMapName parses the first command of an uncompressed
// demo stream and returns the header's map name.
func readFirstDemoCommandMapName(r *bufio.Reader) (string, error) {
	prefix := make([]byte, len(demoFilestamp)+demoHeaderFilestampSkip)
	if _, err := io.ReadFull(r, prefix); err != nil {
		return "", fmt.Errorf("%w: prefix: %v", errNoDemoHeader, err)
	}
	if !bytes.Equal(prefix[:len(demoFilestamp)], demoFilestamp) {
		return "", fmt.Errorf("%w: not a CS2 demo", errNoDemoHeader)
	}
	cmd, err := readDemoVarint(r)
	if err != nil {
		return "", err
	}
	if cmd != uint32(msg.EDemoCommands_DEM_FileHeader) {
		return "", fmt.Errorf("%w: first command is %d, not DEM_FileHeader", errNoDemoHeader, cmd)
	}
	if _, err := readDemoVarint(r); err != nil { // tick: ignored
		return "", err
	}
	size, err := readDemoVarint(r)
	if err != nil {
		return "", err
	}
	if size > demoHeaderMaxPayload {
		return "", fmt.Errorf("%w: header payload of %d bytes", errNoDemoHeader, size)
	}
	payload := make([]byte, size)
	if _, err := io.ReadFull(r, payload); err != nil {
		return "", fmt.Errorf("%w: payload: %v", errNoDemoHeader, err)
	}
	var hdr msg.CDemoFileHeader
	if err := proto.Unmarshal(payload, &hdr); err != nil {
		return "", fmt.Errorf("%w: decode: %v", errNoDemoHeader, err)
	}
	return hdr.GetMapName(), nil
}

// readDemoVarint reads one unsigned LEB128 varint (the demo frame encoding)
// that fits in 32 bits, matching demoinfocs' ReadVarInt32.
func readDemoVarint(r io.ByteReader) (uint32, error) {
	var res uint32
	for shift := uint(0); shift < 35; shift += 7 {
		b, err := r.ReadByte()
		if err != nil {
			return 0, fmt.Errorf("%w: varint: %v", errNoDemoHeader, err)
		}
		res |= uint32(b&0x7f) << shift
		if b&0x80 == 0 {
			return res, nil
		}
	}
	return 0, fmt.Errorf("%w: varint overflow", errNoDemoHeader)
}
