package store

import (
	"database/sql"
	"sync"
)

// readHandles maps a *Store to its lazily-opened read pool — the handle
// every non-transactional read runs on. The Store struct lives in store.go
// (owned elsewhere), so the pool cannot be a struct field; the side table
// keyed by pointer gives the same once-per-store behavior as roHandles
// (the console) and metricROHandles (the metric path). Store.Close
// releases it (via CloseRO).
var readHandles sync.Map // *Store -> *sql.DB

// readPoolSize is the pool's connection count. The write handle is capped
// at ONE connection (single-writer design), so a read issued while a write
// transaction is open queues behind it no matter how short the read is:
// the pool gives non-transactional reads their own connections, and WAL
// readers never block the writer.
const readPoolSize = 8

// rdb is the handle every non-transactional read runs on: the read pool
// (roDSN — mode=ro plus query_only — with readPoolSize connections), or
// the write handle for an in-memory store, which has no file a second
// connection could open (openRO rejects it, so rdb never asks). The
// in-memory decision is made once, in Open, and stored on the Store.
//
// A read inside a write transaction does not come here: it runs on its
// own *sql.Tx, so the transaction it must see is the one it holds.
func (s *Store) rdb() *sql.DB {
	if s.inMem {
		return s.db
	}
	if h, ok := readHandles.Load(s); ok {
		return h.(*sql.DB)
	}
	// Only reachable for a Store whose pool was never opened (Open fails
	// before returning a store whose pool could not open): fall back to
	// the write handle rather than panic.
	return s.db
}
