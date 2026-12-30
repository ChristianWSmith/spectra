// Package asidecar is the per-match ANALYSIS sidecar: the full-precision,
// analysis-owned capture of one parsed demo that the encounter build and the
// analysis readers consume. It is deliberately independent of the replay
// sidecar (internal/sidecar): the replay contract (q16 positions, its slot
// table, its streams and format) never changes for this package, and nothing
// outside analysis code reads this file. Small duplication is accepted; no
// container, stream registry or header is shared with the replay sidecar.
//
// Why a separate package and not a new stream in internal/sidecar: the owner's
// one-to-one rule (Replay ↔ replay sidecar) forbids the analysis inputs from
// living in the Replay container, and the replay encoding is q16 and
// sampled, which the analysis side must not inherit. The package name follows
// the directory it lives in (asidecar: analysis sidecar).
//
// File: <match dir>/analysis/analysis.bin, written atomically (tmp + rename)
// when the Writer closes, after the parse has succeeded. Layout:
//
//	header   (24 bytes): "SPAN" | version u32 LE | index offset u64 LE | index length u64 LE
//	blocks   zstd-compressed frame blocks, then tick blocks, then the doors and
//	         smoke sections (each an independent zstd frame)
//	index    JSON document at the index offset: keys, weapon table, block
//	         tables (first/last tick, count, offset, length) and section refs
//
// Frame blocks hold up to BlockSize frames. Inside a block, samples are
// grouped per player (columnar), each float column is XOR-delta encoded
// against the player's previous sample and written as byte planes, so the
// zstd stage sees long runs of stable high bytes. Every float is stored by
// its bit pattern, so a round trip is exact (NaN payloads included).
//
// The frame float columns are x, y, z, yaw, pitch and the eye height (the pawn's
// m_vecViewOffset.m_vecZ; bits 0 = the demo recorded none).
//
// Determinism: keys and weapons are numbered in first-appearance order, block
// groups are sorted by key index, and JSON is emitted from fixed structs.
// The same input always produces the same bytes.
package asidecar

import (
	"errors"
	"fmt"
	"path/filepath"

	"github.com/klauspost/compress/zstd"
)

const (
	// DirName is the subdirectory of a match's sidecar directory that holds the
	// analysis file. Its own directory keeps the two contracts separate on disk.
	DirName = "analysis"
	// FileName is the analysis file inside DirName.
	FileName = "analysis.bin"
	// Version is the analysis file format version.
	// PRE-RELEASE FREEZE (owner, 2026-12-14): frozen at its introduction value
	// of 1 until the first release — NO contract version is ever bumped
	// pre-release (developer data is disposable; a stale file fails to open and
	// is cleared by wipe + re-import, never by a version move). After 1.0,
	// bump on any byte-level change.
	Version = 1
	// BlockSize is the number of frames (and counted tick samples) per block:
	// the granularity of range access.
	BlockSize = 512

	magic      = "SPAN"
	headerSize = 24
)

// ErrCorrupt marks a file whose structure does not parse.
var ErrCorrupt = errors.New("asidecar: corrupt analysis file")

// unreadableMessage is the one user-facing text for an analysis file that is missing or
// cannot be read. Every reader of the file shows it.
const unreadableMessage = "this match's analysis file is missing or can't be read; re-import this match to fix it"

// Unreadable wraps an open error of the analysis file for the user: the message is
// unreadableMessage, and the cause stays unwrappable (errors.Is still finds
// os.ErrNotExist or ErrCorrupt). A nil err gives nil.
func Unreadable(err error) error {
	if err == nil {
		return nil
	}
	return &unreadableError{cause: err}
}

type unreadableError struct{ cause error }

func (e *unreadableError) Error() string { return unreadableMessage }
func (e *unreadableError) Unwrap() error { return e.cause }

// Path returns the analysis file path for a match's sidecar directory.
func Path(matchDir string) string {
	return filepath.Join(matchDir, DirName, FileName)
}

// blockRef is one entry of a block table: the ticks it spans and where its
// compressed bytes live.
type blockRef struct {
	First int32  `json:"first"`
	Last  int32  `json:"last"`
	N     int    `json:"n"`
	Off   uint64 `json:"off"`
	Len   uint64 `json:"len"`
}

// section locates a compressed section (doors, smoke voxels).
type section struct {
	Off uint64 `json:"off"`
	Len uint64 `json:"len"`
}

// index is the JSON document at the end of the file.
type index struct {
	Version int        `json:"version"`
	Keys    []uint64   `json:"keys"`    // player key by index (first-appearance order)
	Weapons []string   `json:"weapons"` // weapon name by index ("" is a valid entry)
	Frames  []blockRef `json:"frames"`
	Ticks   []blockRef `json:"ticks"`
	Doors   section    `json:"doors"`
	Smokes  section    `json:"smokes"`
	// Voice is the voice facts section. Every file written by this layout
	// has it with a non-zero length (an empty section still compresses to
	// bytes), so a file without it predates the layout and fails to open.
	Voice section `json:"voice"`
}

// sideCode maps the side strings the extract sinks deliver onto 2 bits.
func sideCode(s string) (byte, error) {
	switch s {
	case "":
		return 0, nil
	case "t":
		return 1, nil
	case "ct":
		return 2, nil
	}
	return 0, fmt.Errorf("asidecar: unknown side %q", s)
}

// sideString is sideCode's inverse.
func sideString(c byte) (string, error) {
	switch c {
	case 0:
		return "", nil
	case 1:
		return "t", nil
	case 2:
		return "ct", nil
	}
	return "", fmt.Errorf("%w: side code %d", ErrCorrupt, c)
}

// flag bits of a frame sample's flags byte.
const (
	flagAir  = 1 << 0
	flagDuck = 1 << 1
	sideBit  = 2 // two bits starting here
)

func putLE32(b []byte, v uint32) {
	b[0], b[1], b[2], b[3] = byte(v), byte(v>>8), byte(v>>16), byte(v>>24)
}

func putLE64(b []byte, v uint64) {
	putLE32(b, uint32(v))
	putLE32(b[4:], uint32(v>>32))
}

// zEnc and zDec are shared, stateless zstd coders.
var (
	zEnc = mustZstdEncoder()
	zDec = mustZstdDecoder()
)

func mustZstdEncoder() *zstd.Encoder {
	enc, err := zstd.NewWriter(nil)
	if err != nil {
		panic(fmt.Sprintf("asidecar: zstd encoder: %v", err))
	}
	return enc
}

func mustZstdDecoder() *zstd.Decoder {
	dec, err := zstd.NewReader(nil)
	if err != nil {
		panic(fmt.Sprintf("asidecar: zstd decoder: %v", err))
	}
	return dec
}

func compress(b []byte) []byte { return zEnc.EncodeAll(b, nil) }

func decompress(b []byte) ([]byte, error) {
	out, err := zDec.DecodeAll(b, nil)
	if err != nil {
		return nil, fmt.Errorf("%w: zstd: %v", ErrCorrupt, err)
	}
	return out, nil
}

// checkHeader validates the fixed header and returns the index bounds.
func checkHeader(data []byte) (idxOff, idxLen uint64, err error) {
	if len(data) < headerSize || string(data[:4]) != magic {
		return 0, 0, fmt.Errorf("%w: bad header", ErrCorrupt)
	}
	ver := le32(data[4:8])
	if ver != Version {
		return 0, 0, fmt.Errorf("%w: version %d, want %d", ErrCorrupt, ver, Version)
	}
	idxOff = le64(data[8:16])
	idxLen = le64(data[16:24])
	if idxOff < headerSize || idxOff > uint64(len(data)) || idxLen > uint64(len(data))-idxOff {
		return 0, 0, fmt.Errorf("%w: index out of range", ErrCorrupt)
	}
	return idxOff, idxLen, nil
}

func le32(b []byte) uint32 {
	return uint32(b[0]) | uint32(b[1])<<8 | uint32(b[2])<<16 | uint32(b[3])<<24
}

func le64(b []byte) uint64 {
	return uint64(le32(b)) | uint64(le32(b[4:]))<<32
}
