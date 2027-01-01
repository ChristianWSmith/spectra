package mappack

import (
	"bytes"
	"context"
	"math/rand"
	"sync/atomic"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/budget/budgettest"
)

// TestBlockRowsDecodeSameAsSerial decodes random DXT1 and BC7 pictures of odd and even sizes serially and
// with helpers from a pool that has free tokens, and compares the pictures and the errors byte for byte.
// Truncated data and reserved BC7 blocks must fail the same way on both paths. The rows must really run
// beside each other (more than one in flight at once), and every token must be given back.
func TestBlockRowsDecodeSameAsSerial(t *testing.T) {
	rng := rand.New(rand.NewSource(11))
	sizes := [][2]int{{1, 1}, {4, 4}, {5, 3}, {7, 9}, {16, 1}, {33, 65}, {64, 64}, {130, 37}}
	var inFlight, peak atomic.Int64
	for _, sz := range sizes {
		w, h := sz[0], sz[1]
		bw, bh := (w+3)/4, (h+3)/4
		for _, format := range []int{vtexFormatDXT1, vtexFormatBC7} {
			per := 8
			if format == vtexFormatBC7 {
				per = 16
			}
			for trial := 0; trial < 20; trial++ {
				raw := make([]byte, bw*bh*per)
				rng.Read(raw)
				if format == vtexFormatBC7 && trial%3 == 0 {
					for i := 0; i < bw*bh; i += 1 + rng.Intn(3) {
						raw[i*16] = 0
					}
				}
				if trial%7 == 6 {
					raw = raw[:len(raw)-1-rng.Intn(len(raw))/2]
				}
				want, werr := decodePixels(raw, w, h, format, nil)

				b := budgettest.New(8)

				b.SetHeadroom(0) // hermetic: the real free-memory gate must not decide these tests
				rows := spareRowsOf(withSpare(context.Background(), b))
				counted := func(bh int, fn func(by int) error) error {
					return rows(bh, func(by int) error {
						n := inFlight.Add(1)
						for {
							p := peak.Load()
							if n <= p || peak.CompareAndSwap(p, n) {
								break
							}
						}
						defer inFlight.Add(-1)
						return fn(by)
					})
				}
				got, gerr := decodePixels(raw, w, h, format, counted)
				if (werr == nil) != (gerr == nil) || (werr != nil && werr.Error() != gerr.Error()) {
					t.Fatalf("%dx%d format %d trial %d: error %v, serial %v", w, h, format, trial, gerr, werr)
				}
				if werr == nil && !bytes.Equal(got.Pix, want.Pix) {
					t.Fatalf("%dx%d format %d trial %d: pictures differ", w, h, format, trial)
				}
				if b.Size() != 8 || b.HoldCount() != 0 {
					t.Fatalf("pool state after decode: size %d holds %d", b.Size(), b.HoldCount())
				}
			}
		}
	}
	if peak.Load() < 2 {
		t.Fatal("rows never ran beside each other: the parallel path was not exercised")
	}
}

// TestBlockRowsTakesOnlyFreeTokens checks that a decode never waits for the pool: with every token held the
// rows run on the calling goroutine and all of them run.
func TestBlockRowsTakesOnlyFreeTokens(t *testing.T) {
	b := budgettest.New(2)
	b.SetHeadroom(0) // hermetic: the real free-memory gate must not decide these tests
	b.Acquire(nil, "a", "")
	b.Acquire(nil, "b", "")
	rows := 0
	if err := runBlockRows(10, b, func(by int) error { rows++; return nil }); err != nil {
		t.Fatal(err)
	}
	if rows != 10 {
		t.Fatalf("rows run %d, want 10", rows)
	}
}
