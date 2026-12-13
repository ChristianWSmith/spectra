package asidecar

import (
	"encoding/binary"
	"fmt"
	"sort"
)

// groupOrder returns the sample indices ordered by key (stable, so each key's
// members keep their stored order, which is frame order). The writer and the
// reader both group a block this way.
func groupOrder(keys []uint32) []int {
	order := make([]int, len(keys))
	for i := range order {
		order[i] = i
	}
	sort.SliceStable(order, func(a, b int) bool { return keys[order[a]] < keys[order[b]] })
	return order
}

// appendPlanes writes vals as XOR-delta byte planes: each value is XORed with
// its predecessor (the first with 0), then the low byte of every value comes
// first, then the second byte, and so on for width bytes. Stable high planes
// become runs of identical bytes that zstd packs tightly.
func appendPlanes(dst []byte, vals []uint64, width int) []byte {
	deltas := make([]uint64, len(vals))
	var prev uint64
	for i, v := range vals {
		deltas[i] = v ^ prev
		prev = v
	}
	for p := 0; p < width; p++ {
		shift := uint(8 * p)
		for _, d := range deltas {
			dst = append(dst, byte(d>>shift))
		}
	}
	return dst
}

// cursor is a bounds-checked reader over one decompressed block.
type cursor struct {
	b   []byte
	off int
}

func (c *cursor) remaining() int { return len(c.b) - c.off }

func (c *cursor) uvarint() (uint64, error) {
	v, n := binary.Uvarint(c.b[c.off:])
	if n <= 0 {
		return 0, fmt.Errorf("%w: uvarint", ErrCorrupt)
	}
	c.off += n
	return v, nil
}

func (c *cursor) varint() (int64, error) {
	v, n := binary.Varint(c.b[c.off:])
	if n <= 0 {
		return 0, fmt.Errorf("%w: varint", ErrCorrupt)
	}
	c.off += n
	return v, nil
}

// count reads a uvarint that sizes a following run of at least minBytes per
// element, and rejects counts the remaining bytes cannot hold.
func (c *cursor) count(minBytes int) (int, error) {
	v, err := c.uvarint()
	if err != nil {
		return 0, err
	}
	if minBytes < 1 {
		minBytes = 1
	}
	if v > uint64(c.remaining()/minBytes) {
		return 0, fmt.Errorf("%w: count %d exceeds block", ErrCorrupt, v)
	}
	return int(v), nil
}

// planes reads n values written by appendPlanes with the given width.
func (c *cursor) planes(n, width int) ([]uint64, error) {
	if n*width > c.remaining() {
		return nil, fmt.Errorf("%w: short planes", ErrCorrupt)
	}
	deltas := make([]uint64, n)
	for p := 0; p < width; p++ {
		shift := uint(8 * p)
		for i := 0; i < n; i++ {
			deltas[i] |= uint64(c.b[c.off+p*n+i]) << shift
		}
	}
	c.off += n * width
	var prev uint64
	for i := range deltas {
		deltas[i] ^= prev
		prev = deltas[i]
	}
	return deltas, nil
}

// take returns the next n raw bytes.
func (c *cursor) take(n int) ([]byte, error) {
	if n > c.remaining() {
		return nil, fmt.Errorf("%w: short block", ErrCorrupt)
	}
	out := c.b[c.off : c.off+n]
	c.off += n
	return out, nil
}
