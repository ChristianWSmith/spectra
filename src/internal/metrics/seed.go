package metrics

import (
	"database/sql"
	_ "embed"
	"fmt"
)

// seedSQL is the committed synthetic corpus ("synthetic match
// corpus committed as tiny SQL seed — no demo bytes"): 3 matches ×
// 8 players × 24 rounds with hand-computable aggregates (formulas in the
// file header). The same loader feeds the metrics fixture/property tests,
// the SQL console tests, and — via the generated variant in perf_test.go —
// the 100-match preview benchmark.
//
//go:embed testdata/seed.sql
var seedSQL string

// LoadSeed executes the synthetic corpus into db (one driver script run).
// The store schema must already be applied (store.Open) and db must be
// able to write — loaders open a second short-lived connection next to the
// store handle, which WAL tolerates.
//
// The script runs inside ONE transaction: it is ~3,400 statements, and
// autocommitting them individually costs one WAL sync apiece — on a slow
// disk that is minutes of fixture setup, which presented as a hang in
// every suite that seeds. Seeded all-or-nothing is also the right
// semantics: a partial corpus is worse than none.
func LoadSeed(db *sql.DB) error {
	tx, err := db.Begin()
	if err != nil {
		return fmt.Errorf("couldn't load the sample match data: %w", err)
	}
	if _, err := tx.Exec(seedSQL); err != nil {
		_ = tx.Rollback()
		return fmt.Errorf("couldn't load the sample match data: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("couldn't load the sample match data: %w", err)
	}
	return nil
}
