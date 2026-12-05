package source2

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"fmt"
	"io"
)

// doorsMagic identifies the per-map door artifact ("SDR1"): the doors of one
// map, each with its closed pose and its own render geometry, written beside
// the render cache by the asset extraction (<map>.doors).
//
// Layout (little-endian throughout):
//
//	magic u32, door count u32
//	per door: class length u32 + bytes, model length u32 + bytes,
//	          origin 3 f64, angles 3 f64 (the closed/lump pose),
//	          mesh-blob length u32 + blob
//
// The mesh blob is exactly the WriteMeshes output of the door's meshes (own
// magic + count + bodies), length-prefixed so each door's section is
// self-delimiting. Meshes are in MAP SPACE at the closed pose, so a consumer
// places a door by rotating a query about the door's origin by the delta
// between its observed yaw and the stored closed yaw.
const doorsMagic = 0x31524453

// DoorGeom is one door of a map's door artifact: who it is (class + model,
// the model name for diagnostics), where it sits closed (origin + angles,
// the entity lump's own values), and its render geometry at that pose.
type DoorGeom struct {
	Class  string
	Model  string
	Origin [3]float64
	Angles [3]float64
	Meshes []Mesh
}

// WriteDoors serializes a map's doors in the door-artifact format.
func WriteDoors(w io.Writer, doors []DoorGeom) error {
	bw := bufio.NewWriterSize(w, 1<<20)
	put := func(v any) error { return binary.Write(bw, binary.LittleEndian, v) }
	if err := put(uint32(doorsMagic)); err != nil {
		return err
	}
	if err := put(uint32(len(doors))); err != nil {
		return err
	}
	for _, d := range doors {
		for _, s := range []string{d.Class, d.Model} {
			if err := put(uint32(len(s))); err != nil {
				return err
			}
			if _, err := bw.WriteString(s); err != nil {
				return err
			}
		}
		for _, v := range d.Origin {
			if err := put(v); err != nil {
				return err
			}
		}
		for _, v := range d.Angles {
			if err := put(v); err != nil {
				return err
			}
		}
		var blob bytes.Buffer
		if err := WriteMeshes(&blob, d.Meshes); err != nil {
			return err
		}
		if err := put(uint32(blob.Len())); err != nil {
			return err
		}
		if _, err := bw.Write(blob.Bytes()); err != nil {
			return err
		}
	}
	return bw.Flush()
}

// ReadDoors is the reader for WriteDoors — the artifact's format contract.
func ReadDoors(r io.Reader) ([]DoorGeom, error) {
	br := bufio.NewReaderSize(r, 1<<20)
	get := func(v any) error { return binary.Read(br, binary.LittleEndian, v) }
	var magic, count uint32
	if err := get(&magic); err != nil {
		return nil, err
	}
	if magic != doorsMagic {
		return nil, fmt.Errorf("doors: bad magic 0x%x", magic)
	}
	if err := get(&count); err != nil {
		return nil, err
	}
	out := make([]DoorGeom, 0, count)
	for i := uint32(0); i < count; i++ {
		var d DoorGeom
		for _, dst := range []*string{&d.Class, &d.Model} {
			var n uint32
			if err := get(&n); err != nil {
				return nil, err
			}
			if n > 1<<20 {
				return nil, fmt.Errorf("doors: string length %d", n)
			}
			buf := make([]byte, n)
			if _, err := io.ReadFull(br, buf); err != nil {
				return nil, err
			}
			*dst = string(buf)
		}
		for k := range d.Origin {
			if err := get(&d.Origin[k]); err != nil {
				return nil, err
			}
		}
		for k := range d.Angles {
			if err := get(&d.Angles[k]); err != nil {
				return nil, err
			}
		}
		var n uint32
		if err := get(&n); err != nil {
			return nil, err
		}
		if n > 1<<30 {
			return nil, fmt.Errorf("doors: mesh blob length %d", n)
		}
		blob := make([]byte, n)
		if _, err := io.ReadFull(br, blob); err != nil {
			return nil, err
		}
		meshes, err := ReadMeshes(bytes.NewReader(blob))
		if err != nil {
			return nil, fmt.Errorf("doors: %s: %w", d.Class, err)
		}
		d.Meshes = meshes
		out = append(out, d)
	}
	return out, nil
}
