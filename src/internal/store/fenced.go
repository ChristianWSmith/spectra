package store

import (
	"context"
	"database/sql"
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
