package source2

// Portions of this file follow ValveResourceFormat's NavMeshFile reader (MIT
// License, Copyright (c) 2015 ValveResourceFormat Contributors). The license
// text is in LICENSE-VRF.txt in this directory.

import (
	"encoding/binary"
	"fmt"
	"math"
)

// NavMesh is the part of a maps/<map>.nav file that the radar reads: the
// corner positions and the polygons, each polygon a list of corner indices
// in the order the file gives them. The areas, ladders and hiding spots that
// follow are not parsed.
type NavMesh struct {
	Version  int
	Corners  []Vec3
	Polygons [][]uint32
}

// ParseNav reads the header, the place names, the movable-mesh settings and
// the polygon section of a nav mesh of version 31 to 36 (the layout of
// ValveResourceFormat's NavMeshFile reader). Version 30 and older are refused.
func ParseNav(data []byte) (*NavMesh, error) {
	r := &navReader{b: data}
	magic, err := r.u32()
	if err != nil {
		return nil, err
	}
	if magic != 0xFEEDFACE {
		return nil, fmt.Errorf("nav: magic %#x", magic)
	}
	version, err := r.u32()
	if err != nil {
		return nil, err
	}
	if version < 31 || version > 36 {
		return nil, fmt.Errorf("nav: version %d outside 31..36", version)
	}
	if _, err := r.u32(); err != nil { // subversion
		return nil, err
	}
	if _, err := r.u8(); err != nil { // isAnalyzed
		return nil, err
	}
	placeCount, err := r.u16()
	if err != nil {
		return nil, err
	}
	for i := 0; i < int(placeCount); i++ {
		n, err := r.u16()
		if err != nil {
			return nil, err
		}
		if err := r.need(int(n)); err != nil {
			return nil, err
		}
		r.pos += int(n)
	}
	if _, err := r.u8(); err != nil { // hasUnnamedAreas
		return nil, err
	}
	if version >= 36 {
		if err := r.kv3(); err != nil { // movable mesh settings
			return nil, err
		}
	}
	out := &NavMesh{Version: int(version)}
	nc, err := r.u32()
	if err != nil {
		return nil, err
	}
	for i := uint32(0); i < nc; i++ {
		v, err := r.vec3()
		if err != nil {
			return nil, err
		}
		out.Corners = append(out.Corners, v)
	}
	np, err := r.u32()
	if err != nil {
		return nil, err
	}
	for i := uint32(0); i < np; i++ {
		k, err := r.u8()
		if err != nil {
			return nil, err
		}
		poly := make([]uint32, k)
		for j := range poly {
			if poly[j], err = r.u32(); err != nil {
				return nil, err
			}
			if int(poly[j]) >= len(out.Corners) {
				return nil, fmt.Errorf("nav: polygon %d corner %d outside %d corners", i, poly[j], len(out.Corners))
			}
		}
		out.Polygons = append(out.Polygons, poly)
		if version >= 35 {
			if _, err := r.u32(); err != nil { // movable mesh id
				return nil, err
			}
		}
	}
	return out, nil
}

// navReader reads little-endian values from a nav file, failing at its end.
type navReader struct {
	b   []byte
	pos int
}

func (r *navReader) need(n int) error {
	if n < 0 || r.pos+n > len(r.b) {
		return fmt.Errorf("nav: read %d bytes at %d past end %d", n, r.pos, len(r.b))
	}
	return nil
}

func (r *navReader) u8() (uint8, error) {
	if err := r.need(1); err != nil {
		return 0, err
	}
	v := r.b[r.pos]
	r.pos++
	return v, nil
}

func (r *navReader) u16() (uint16, error) {
	if err := r.need(2); err != nil {
		return 0, err
	}
	v := binary.LittleEndian.Uint16(r.b[r.pos:])
	r.pos += 2
	return v, nil
}

func (r *navReader) u32() (uint32, error) {
	if err := r.need(4); err != nil {
		return 0, err
	}
	v := binary.LittleEndian.Uint32(r.b[r.pos:])
	r.pos += 4
	return v, nil
}

func (r *navReader) vec3() (Vec3, error) {
	var v Vec3
	for i := range v {
		if err := r.need(4); err != nil {
			return v, err
		}
		v[i] = math.Float32frombits(binary.LittleEndian.Uint32(r.b[r.pos:]))
		r.pos += 4
	}
	return v, nil
}

// kv3 steps over one embedded KV3 block, aligned to 8 bytes first when the
// block does not start at the current position.
func (r *navReader) kv3() error {
	if r.pos+4 <= len(r.b) && binary.LittleEndian.Uint32(r.b[r.pos:])&0xFFFFFF00 != 0x4B563300 {
		r.pos = (r.pos + 7) &^ 7
	}
	if err := r.need(0); err != nil {
		return err
	}
	_, n, err := DecodeLen(r.b[r.pos:])
	if err != nil {
		return err
	}
	r.pos += n
	return nil
}
