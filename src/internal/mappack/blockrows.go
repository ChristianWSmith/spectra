package mappack

import (
	"context"
	"sync"
	"sync/atomic"

	"github.com/ChristianWSmith/spectra/internal/budget"
)

// blockRows runs fn for each block row 0..bh-1 of one texture decode. Every row writes only its own
// pixels of an already-allocated picture, so rows may run in any order. The error returned is that of
// the lowest failing row, which is the one a serial pass returns first. nil runs the rows in order.
type blockRows func(bh int, fn func(by int) error) error

// maxBlockHelpers caps the helpers one decode takes from the pool.
const maxBlockHelpers = 7

// spareKey carries the machine's work-token pool of a render down to the texture decodes.
type spareKey struct{}

// withSpare puts the token pool of the render in ctx.
func withSpare(ctx context.Context, b *budget.Budget) context.Context {
	return context.WithValue(ctx, spareKey{}, b)
}

// spareRowsOf is the blockRows of ctx: helpers taken from the render's token pool, or nil (serial) when the
// context carries no pool.
func spareRowsOf(ctx context.Context) blockRows {
	b, _ := ctx.Value(spareKey{}).(*budget.Budget)
	if b == nil {
		return nil
	}
	return func(bh int, fn func(by int) error) error {
		return runBlockRows(bh, b, fn)
	}
}

// runBlockRows runs the rows on the calling goroutine plus as many helpers as the pool has free tokens
// right now. Helpers never wait for a token, so a decode never blocks on the pool. The tokens are the
// parallel-work setting's: they are given back when the decode ends.
func runBlockRows(bh int, b *budget.Budget, fn func(by int) error) error {
	helpers, give := b.TakeSpare(min(bh-1, maxBlockHelpers))
	defer give()
	if helpers == 0 {
		for by := 0; by < bh; by++ {
			if err := fn(by); err != nil {
				return err
			}
		}
		return nil
	}
	var next atomic.Int64
	var mu sync.Mutex
	failRow := bh
	var failErr error
	work := func() {
		for {
			by := int(next.Add(1) - 1)
			if by >= bh {
				return
			}
			if err := fn(by); err != nil {
				mu.Lock()
				if by < failRow {
					failRow, failErr = by, err
				}
				mu.Unlock()
			}
		}
	}
	var wg sync.WaitGroup
	for k := 0; k < helpers; k++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			work()
		}()
	}
	work()
	wg.Wait()
	return failErr
}

// blockRowsOf is rows, or the in-order pass when rows is nil.
func blockRowsOf(rows blockRows) blockRows {
	if rows != nil {
		return rows
	}
	return func(bh int, fn func(by int) error) error {
		for by := 0; by < bh; by++ {
			if err := fn(by); err != nil {
				return err
			}
		}
		return nil
	}
}
