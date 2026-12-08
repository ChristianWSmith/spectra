package floors

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/klauspost/compress/zstd"
)

// The floor file is the magic word "SPFL" followed by one zstd frame holding
// the payload (little-endian varints throughout):
//
//	cell, offX, offY       lattice spacing and the offsets of a column centre
//	floors                 number of floor ids (ids are 0..floors-1)
//	columns                count, then per column in (gy, gx) ascending order:
//	  dy, dx               signed deltas of gy and gx from the previous column
//	  surfaces             count, then the heights in hundredths of a unit,
//	                       first absolute then non-decreasing deltas
//	  floor ids            one per height; ids are numbered in first-seen order
//
// There is no version field: the format is not released yet, so a change is a
// change of magic word and rebuild. Read rejects anything malformed.

const fileMagic = "SPFL"

// Bounds the reader enforces before it allocates anything.
const (
	maxCell           = 1 << 10
	maxColumns        = 1 << 22
	maxSurfaces       = 1 << 23
	maxColumnSurfaces = 1 << 12
	maxFileBytes      = 256 << 20
	maxPayloadBytes   = 1 << 30
)

// Column is one lattice point with its standable heights.
type Column struct {
	GX, GY  int32
	Heights []int32  // hundredths of a unit, ascending
	Floors  []uint32 // floor id of each height
}

// File is a decoded floor map.
type File struct {
	Cell    uint32
	OffX    int32
	OffY    int32
	Floors  uint32
	Columns []Column
}

// Encode returns the floor file bytes for f. It is deterministic: the same
// File always encodes to the same bytes.
func Encode(f *File) ([]byte, error) {
	if err := f.check(); err != nil {
		return nil, err
	}
	var p []byte
	p = binary.AppendUvarint(p, uint64(f.Cell))
	p = binary.AppendVarint(p, int64(f.OffX))
	p = binary.AppendVarint(p, int64(f.OffY))
	p = binary.AppendUvarint(p, uint64(f.Floors))
	p = binary.AppendUvarint(p, uint64(len(f.Columns)))
	var prevGX, prevGY int64
	for _, c := range f.Columns {
		p = binary.AppendVarint(p, int64(c.GY)-prevGY)
		p = binary.AppendVarint(p, int64(c.GX)-prevGX)
		prevGX, prevGY = int64(c.GX), int64(c.GY)
		p = binary.AppendUvarint(p, uint64(len(c.Heights)))
		for i, h := range c.Heights {
			if i == 0 {
				p = binary.AppendVarint(p, int64(h))
			} else {
				p = binary.AppendVarint(p, int64(h)-int64(c.Heights[i-1]))
			}
		}
		for _, id := range c.Floors {
			p = binary.AppendUvarint(p, uint64(id))
		}
	}
	enc, err := zstd.NewWriter(nil, zstd.WithEncoderConcurrency(1))
	if err != nil {
		return nil, err
	}
	defer enc.Close()
	out := []byte(fileMagic)
	out = enc.EncodeAll(p, out)
	return out, nil
}

// check validates an in-memory File against the same rules Decode enforces.
func (f *File) check() error {
	if f.Cell == 0 || f.Cell > maxCell {
		return fmt.Errorf("floors: cell %d out of range", f.Cell)
	}
	if f.OffX < 0 || f.OffY < 0 || uint32(f.OffX) >= f.Cell || uint32(f.OffY) >= f.Cell {
		return fmt.Errorf("floors: offsets (%d, %d) outside the cell", f.OffX, f.OffY)
	}
	if len(f.Columns) > maxColumns {
		return fmt.Errorf("floors: %d columns exceeds the bound", len(f.Columns))
	}
	total := 0
	for _, c := range f.Columns {
		if len(c.Heights) == 0 || len(c.Heights) > maxColumnSurfaces || len(c.Heights) != len(c.Floors) {
			return fmt.Errorf("floors: column (%d, %d) has %d heights and %d ids", c.GX, c.GY, len(c.Heights), len(c.Floors))
		}
		total += len(c.Heights)
	}
	if total > maxSurfaces {
		return fmt.Errorf("floors: %d surfaces exceeds the bound", total)
	}
	return nil
}

// Decode parses a floor file. Malformed input is an error, never a panic, and
// every count is bounded before it allocates.
func Decode(data []byte) (*File, error) {
	if len(data) > maxFileBytes {
		return nil, errors.New("floors: file too large")
	}
	if len(data) < len(fileMagic) || string(data[:len(fileMagic)]) != fileMagic {
		return nil, errors.New("floors: bad magic")
	}
	dec, err := zstd.NewReader(nil, zstd.WithDecoderMaxMemory(maxPayloadBytes))
	if err != nil {
		return nil, err
	}
	defer dec.Close()
	p, err := dec.DecodeAll(data[len(fileMagic):], nil)
	if err != nil {
		return nil, fmt.Errorf("floors: payload: %w", err)
	}
	r := &reader{b: p}
	f := &File{}
	cell := r.uvar()
	f.OffX = int32(r.svar())
	f.OffY = int32(r.svar())
	floors := r.uvar()
	nCols := r.uvar()
	if r.err != nil {
		return nil, r.err
	}
	if cell == 0 || cell > maxCell {
		return nil, fmt.Errorf("floors: cell %d out of range", cell)
	}
	f.Cell = uint32(cell)
	if f.OffX < 0 || f.OffY < 0 || uint32(f.OffX) >= f.Cell || uint32(f.OffY) >= f.Cell {
		return nil, fmt.Errorf("floors: offsets (%d, %d) outside the cell", f.OffX, f.OffY)
	}
	if nCols > maxColumns {
		return nil, fmt.Errorf("floors: %d columns exceeds the bound", nCols)
	}
	if floors > maxSurfaces {
		return nil, fmt.Errorf("floors: %d floors exceeds the bound", floors)
	}
	f.Floors = uint32(floors)
	f.Columns = make([]Column, 0, nCols)
	var gx, gy int64
	var nextID uint64 // ids are first-seen: each new id is exactly nextID
	total := 0
	for i := uint64(0); i < nCols; i++ {
		dy := r.svar()
		dx := r.svar()
		if r.err != nil {
			return nil, r.err
		}
		if i > 0 && (dy < 0 || (dy == 0 && dx <= 0)) {
			return nil, errors.New("floors: columns not in ascending (gy, gx) order")
		}
		gy += dy
		gx += dx
		if gx < -(1<<31) || gx >= 1<<31 || gy < -(1<<31) || gy >= 1<<31 {
			return nil, errors.New("floors: column index out of range")
		}
		n := r.uvar()
		if r.err != nil {
			return nil, r.err
		}
		if n == 0 || n > maxColumnSurfaces {
			return nil, fmt.Errorf("floors: column has %d surfaces", n)
		}
		total += int(n)
		if total > maxSurfaces {
			return nil, fmt.Errorf("floors: more than %d surfaces", maxSurfaces)
		}
		c := Column{GX: int32(gx), GY: int32(gy), Heights: make([]int32, n), Floors: make([]uint32, n)}
		var h int64
		for k := uint64(0); k < n; k++ {
			d := r.svar()
			if k == 0 {
				h = d
			} else {
				if d < 0 {
					return nil, errors.New("floors: heights not ascending")
				}
				h += d
			}
			if h < -(1<<31) || h >= 1<<31 {
				return nil, errors.New("floors: height out of range")
			}
			c.Heights[k] = int32(h)
		}
		for k := uint64(0); k < n; k++ {
			id := r.uvar()
			if r.err != nil {
				return nil, r.err
			}
			switch {
			case id == nextID:
				nextID++
			case id > nextID:
				return nil, errors.New("floors: floor id not in first-seen order")
			}
			if id >= floors {
				return nil, fmt.Errorf("floors: floor id %d outside %d floors", id, floors)
			}
			c.Floors[k] = uint32(id)
		}
		if r.err != nil {
			return nil, r.err
		}
		f.Columns = append(f.Columns, c)
	}
	if r.err != nil {
		return nil, r.err
	}
	if nextID != floors {
		return nil, fmt.Errorf("floors: %d floors declared, %d used", floors, nextID)
	}
	if r.off != len(r.b) {
		return nil, errors.New("floors: trailing bytes")
	}
	return f, nil
}

// reader is a bounds-checked varint cursor; the first failure sticks in err.
type reader struct {
	b   []byte
	off int
	err error
}

var errTruncated = errors.New("floors: truncated payload")

func (r *reader) uvar() uint64 {
	if r.err != nil {
		return 0
	}
	v, n := binary.Uvarint(r.b[r.off:])
	if n <= 0 {
		r.err = errTruncated
		return 0
	}
	r.off += n
	return v
}

func (r *reader) svar() int64 {
	if r.err != nil {
		return 0
	}
	v, n := binary.Varint(r.b[r.off:])
	if n <= 0 {
		r.err = errTruncated
		return 0
	}
	r.off += n
	return v
}

// WriteFile writes f to path atomically: the bytes go to a temporary file
// beside path, which is renamed over it only once complete.
func WriteFile(path string, f *File) error {
	data, err := Encode(f)
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

// ReadFile reads and decodes the floor file at path.
func ReadFile(path string) (*File, error) {
	st, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if st.Size() > maxFileBytes {
		return nil, errors.New("floors: file too large")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return Decode(data)
}

// Write encodes f to w.
func Write(w io.Writer, f *File) error {
	data, err := Encode(f)
	if err != nil {
		return err
	}
	_, err = io.Copy(w, bytes.NewReader(data))
	return err
}
