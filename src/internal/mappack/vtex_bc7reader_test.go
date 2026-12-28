package mappack

import (
	"math/rand"
	"testing"
)

// oldBC7Get is the bit by bit reader that bc7Reader.get replaced: field bit i is bit pos+i of the block.
func oldBC7Get(blk *[16]byte, pos, n int) uint32 {
	var v uint32
	for i := 0; i < n; i++ {
		b := pos + i
		if blk[b>>3]&(1<<(b&7)) != 0 {
			v |= 1 << i
		}
	}
	return v
}

// TestBC7ReaderSameAsBitByBit checks the byte-wise bc7Reader.get against the bit by bit reading, for
// every field width the BC7 modes use and every start bit, on random blocks.
func TestBC7ReaderSameAsBitByBit(t *testing.T) {
	rng := rand.New(rand.NewSource(9))
	for trial := 0; trial < 200; trial++ {
		var blk [16]byte
		rng.Read(blk[:])
		for n := 1; n <= 32; n++ {
			for pos := 0; pos+n <= 128; pos++ {
				r := &bc7Reader{blk: &blk, pos: pos}
				got := r.get(n)
				if want := oldBC7Get(&blk, pos, n); got != want || r.pos != pos+n || r.err {
					t.Fatalf("block %x: get(%d) at bit %d = %x (pos %d, err %v), want %x", blk, n, pos, got, r.pos, r.err, want)
				}
			}
		}
	}
}
