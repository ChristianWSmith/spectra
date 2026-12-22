package store

import (
	"context"
	"database/sql"

	"github.com/ChristianWSmith/spectra/internal/writeback"
)

// The fenced read helpers (plan 4.3, step 2.6): every read-pool read
// takes the read fence first, so it never observes a table that has a
// pending op writing to it, and then runs on the pool. The fence's
// table set comes from the query text itself (sqlTables, sqltables.go),
// memoized per statement; an unresolvable statement fences on every
// table. An op's apply must NEVER reach these helpers — an apply reads
// through its own *sql.Tx only, because a fence inside the writer
// goroutine would wait on itself; writeback's in-apply guard panics on
// the attempt in test builds.

// query runs one read on the pool behind the fence.
func (s *Store) query(q string, args ...any) (*sql.Rows, error) {
	return s.queryCtx(context.Background(), q, args...)
}

// queryRow runs one single-row read on the pool behind the fence.
func (s *Store) queryRow(q string, args ...any) *sql.Row {
	// A *sql.Row cannot carry the fence's failure, so a fence error
	// surfaces through a query that fails with it: the row's Scan
	// reports the same error the fence returned.
	if err := s.Fence(context.Background(), sqlTables(q)...); err != nil {
		return s.rdb().QueryRow(`SELECT 1 WHERE 1 = ?`, err)
	}
	return s.rdb().QueryRow(q, args...)
}

// queryCtx is query with the caller's context: the fence waits under it
// (a cancelled context returns its error instead of waiting) and the
// read runs under it too.
func (s *Store) queryCtx(ctx context.Context, q string, args ...any) (*sql.Rows, error) {
	if err := s.Fence(ctx, sqlTables(q)...); err != nil {
		return nil, err
	}
	return s.rdb().QueryContext(ctx, q, args...)
}

// fence is Fence with the caller's own skip predicate (nil = wait for
// everything that touches the tables). The metric read fence composes it
// with the exclusion that gives a just-computed unit its early return
// (metric_overlay.go); every other read passes no skip.
func (s *Store) fence(ctx context.Context, skip func(writeback.Op) bool, tables ...string) error {
	if err := s.flushCareerFor(tables); err != nil {
		return err
	}
	if s.w == nil {
		return nil
	}
	return s.w.Fence(ctx, tables, skip)
}

// querySkip runs one read on the pool behind a fence with the caller's
// skip predicate — for the metric read fence's helper reads (the
// dependency-edge query), which must not wait for the very ops the outer
// fence is about to skip.
func (s *Store) querySkip(ctx context.Context, skip func(writeback.Op) bool, q string, args ...any) (*sql.Rows, error) {
	if err := s.fence(ctx, skip, sqlTables(q)...); err != nil {
		return nil, err
	}
	return s.rdb().QueryContext(ctx, q, args...)
}

// queryRowMetric is queryRow behind the metric read fence (plan 5.5): the
// table set comes from the statement, the skip from the metrics the read
// decides. A fence failure surfaces through a failing row, as queryRow's
// does.
func (s *Store) queryRowMetric(ctx context.Context, metricIDs []int64, q string, args ...any) *sql.Row {
	skip, err := s.metricValueSkip(ctx, metricIDs)
	if err == nil {
		err = s.fence(ctx, skip, sqlTables(q)...)
	}
	if err != nil {
		return s.rdb().QueryRow(`SELECT 1 WHERE 1 = ?`, err)
	}
	return s.rdb().QueryRowContext(ctx, q, args...)
}

// queryMetric is one read of a metric freshness/value statement behind
// the metric read fence (plan 5.5): the fence's table set comes from the
// statement itself (sqlTables), and its skip from the metrics the read
// decides.
func (s *Store) queryMetric(ctx context.Context, metricIDs []int64, q string, args ...any) (*sql.Rows, error) {
	skip, err := s.metricValueSkip(ctx, metricIDs)
	if err != nil {
		return nil, err
	}
	if err := s.fence(ctx, skip, sqlTables(q)...); err != nil {
		return nil, err
	}
	return s.rdb().QueryContext(ctx, q, args...)
}

// beginReadOnly opens one read transaction on the read pool (the write
// handle itself for an in-memory store, which has no file a second
// connection could open). The caller must have taken the fence FIRST: a
// fence while holding a transaction would wait on the writer, which waits
// on the connection this transaction holds.
func (s *Store) beginReadOnly(ctx context.Context) (*sql.Tx, error) {
	return s.rdb().BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
}
