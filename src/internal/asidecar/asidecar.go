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
// Determinism: keys and weapons are numbered in first-appearance order, block
// groups are sorted by key index, and JSON is emitted from fixed structs.
// The same input always produces the same bytes.
package asidecar

import (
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
	// Version is the analysis file format version. Bump on any byte-level change.
	Version = 1
	// BlockSize is the number of frames (and counted tick samples) per block:
	// the granularity of range access.
	BlockSize = 512

	magic      = "SPAN"
	headerSize = 24
)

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

// zEnc is a shared, stateless zstd encoder.
var zEnc = mustZstd()

func mustZstd() *zstd.Encoder {
	enc, err := zstd.NewWriter(nil)
	if err != nil {
		panic(fmt.Sprintf("asidecar: zstd encoder: %v", err))
	}
	return enc
}

func compress(b []byte) []byte { return zEnc.EncodeAll(b, nil) }
