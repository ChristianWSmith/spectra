package store

import (
	"database/sql"
	"testing"
)

// WriterPoolStats reports the pool statistics of the store's one write
// handle (s.db): the single connection every read and write in this package
// queues on. The writer-contention probe (contention_test.go, this
// package's external test) records WaitCount and WaitDuration from it as
// its baseline. It lives in export_test.go on purpose: a helper reachable
// only from tests must not sit in a production file, where the dead-code
// scan classifies it as test-only (failing), and export_test.go is
// compiled only into this package's test binary.
func (s *Store) WriterPoolStats() sql.DBStats { return s.db.Stats() }

// ManualWriteback puts every store this test opens into Manual mode: a
// pending write applies only when a read fences on it or its ticket
// waits, which is how a test observes the fence holding a write back.
// It sets the SPECTRA_TEST_WRITEBACK switch Open reads (the same switch
// the plan's full-suite second pass uses); t.Setenv restores it.
func ManualWriteback(t testing.TB) { t.Setenv(testWritebackEnv, "manual") }
