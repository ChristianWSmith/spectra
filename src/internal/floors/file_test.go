package floors

import (
	"bytes"
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"

	"github.com/klauspost/compress/zstd"
)

// sampleFile is a small hand-built floor map: two columns, three floors used
// in first-seen order.
func sampleFile() *File {
	return &File{
		Cell: CellSize, OffX: CellSize / 2, OffY: CellSize / 2, Floors: 2,
		Columns: []Column{
			{GX: -3, GY: 0, Heights: []int32{0, 6400}, Floors: []uint32{0, 1}},
			{GX: 5, GY: 0, Heights: []int32{-120}, Floors: []uint32{0}},
			{GX: -2, GY: 7, Heights: []int32{1000, 1018}, Floors: []uint32{1, 1}},
		},
	}
}

func TestDecodeRejectsMalformedFiles(t *testing.T) {
	good, err := Encode(sampleFile())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Decode(good); err != nil {
		t.Fatalf("good file rejected: %v", err)
	}
	cases := map[string][]byte{
		"empty":       {},
		"short magic": []byte("SP"),
		"bad magic":   append([]byte("XXXX"), good[4:]...),
		"truncated":   good[:len(good)/2],
		"not zstd":    append([]byte(fileMagic), []byte("not a zstd frame at all")...),
	}
	cases["trailing junk"] = trailingPayload(t, sampleFile(), []byte{0x01})
	for name, data := range cases {
		if _, err := Decode(data); err == nil {
			t.Errorf("%s: Decode accepted a malformed file", name)
		}
	}
}

// A payload whose counts are absurd is refused before any allocation.
func TestDecodeBoundsCounts(t *testing.T) {
	var p []byte
	p = binary.AppendUvarint(p, CellSize)
	p = binary.AppendVarint(p, 8)
	p = binary.AppendVarint(p, 8)
	p = binary.AppendUvarint(p, 1)
	p = binary.AppendUvarint(p, 1<<40) // column count far past the bound
	if _, err := Decode(framePayload(t, p)); err == nil {
		t.Fatal("Decode accepted a column count past the bound")
	}
	p = nil
	p = binary.AppendUvarint(p, CellSize)
	p = binary.AppendVarint(p, 8)
	p = binary.AppendVarint(p, 8)
	p = binary.AppendUvarint(p, 1)
	p = binary.AppendUvarint(p, 1)
	p = binary.AppendVarint(p, 0)
	p = binary.AppendVarint(p, 0)
	p = binary.AppendUvarint(p, 1<<30) // surfaces in one column past the bound
	if _, err := Decode(framePayload(t, p)); err == nil {
		t.Fatal("Decode accepted a surface count past the bound")
	}
}

// Floor ids must be numbered in first-seen order and match the declared count.
func TestDecodeRejectsNonCanonicalFloorIDs(t *testing.T) {
	f := sampleFile()
	f.Columns[0].Floors = []uint32{1, 0} // id 1 before id 0
	b, err := Encode(f)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Decode(b); err == nil {
		t.Fatal("Decode accepted floor ids out of first-seen order")
	}
	g := sampleFile()
	g.Floors = 3 // declared floor count that the columns never use
	b, err = Encode(g)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Decode(b); err == nil {
		t.Fatal("Decode accepted a floor count the columns do not use")
	}
}

func TestFileBytesAreDeterministic(t *testing.T) {
	a, err := Encode(sampleFile())
	if err != nil {
		t.Fatal(err)
	}
	b, err := Encode(sampleFile())
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(a, b) {
		t.Fatal("two encodes of one File differ")
	}
}

// framePayload wraps raw payload bytes in the file magic and a zstd frame.
func framePayload(t *testing.T, p []byte) []byte {
	t.Helper()
	b, err := encodeRaw(p)
	if err != nil {
		t.Fatal(err)
	}
	return append([]byte(fileMagic), b...)
}

// trailingPayload encodes f and appends extra raw bytes to its payload.
func trailingPayload(t *testing.T, f *File, extra []byte) []byte {
	t.Helper()
	b, err := Encode(f)
	if err != nil {
		t.Fatal(err)
	}
	p, err := decodePayload(b)
	if err != nil {
		t.Fatal(err)
	}
	return framePayload(t, append(p, extra...))
}

func TestWriteFileLeavesNoTempFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "x.floors")
	if err := WriteFile(path, sampleFile()); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path + ".tmp"); !os.IsNotExist(err) {
		t.Fatalf("temporary file left behind: %v", err)
	}
	if _, err := ReadFile(path); err != nil {
		t.Fatal(err)
	}
}

// encodeRaw zstd-compresses p the way Encode frames a payload.
func encodeRaw(p []byte) ([]byte, error) {
	enc, err := zstd.NewWriter(nil, zstd.WithEncoderConcurrency(1))
	if err != nil {
		return nil, err
	}
	defer func() { _ = enc.Close() }()
	return enc.EncodeAll(p, nil), nil
}

// decodePayload returns the raw payload inside a floor file.
func decodePayload(data []byte) ([]byte, error) {
	dec, err := zstd.NewReader(nil)
	if err != nil {
		return nil, err
	}
	defer dec.Close()
	return dec.DecodeAll(data[len(fileMagic):], nil)
}
