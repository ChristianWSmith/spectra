package store

import "database/sql"

// WriterPoolStats reports the pool statistics of the store's one write
// handle (s.db): the single connection every read and write in this package
// queues on. The writer-contention probe (contention_test.go, this
// package's external test) records WaitCount and WaitDuration from it as
// its baseline. It lives in export_test.go on purpose: a helper reachable
// only from tests must not sit in a production file, where the dead-code
// scan classifies it as test-only (failing), and export_test.go is compiled
// only into this package's test binary.
func (s *Store) WriterPoolStats() sql.DBStats { return s.db.Stats() }
