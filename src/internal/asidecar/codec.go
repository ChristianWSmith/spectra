package asidecar

import (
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
