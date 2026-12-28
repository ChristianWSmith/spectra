package store

import (
	"context"
	"database/sql"
	_ "embed"
	"errors"
	"fmt"
	"strings"

	"github.com/ChristianWSmith/spectra/internal/writeback"
)

//go:embed schema.sql
var schemaSQL string

// schemaWrites is the schema op's table set: the full set, honestly
// declared — the baseline CREATEs every table, so on a fresh database the
// op creates all of them, and its seed INSERTs, the retire prunes and the
// run_expr/dependency writes reach a handful of the same tables. The set
// is derived from tableClasses, THE classification of every schema table,
// rather than retyped here: TestMetricReadableClassifiesEverySchemaTable
// pins that classification to be exactly the schema's table set in both
// directions, so a table added to schema.sql and classified appears in
// this list, and one removed disappears. Over-declaring is safe (a fence
// waits a little more than it must, and only while Open is still running);
// under-declaring would let a read race the schema.
var schemaWrites = classTablesWhere(func(tableClass) bool { return true })

// schemaFragments are the shared SQL pieces the builtin metric seeds splice in
// (one copy each: the seed expr holds the placeholder, and applySchema writes
// the expanded text, so the stored expr is the complete formula). Every piece
// lands inside a seed literal, so each is quote-doubled on the way in.
var schemaFragments = []struct {
	placeholder string
	sql         string
}{
	{clutchPlaceholder, ClutchCTE},
	{alivePlaceholder, AliveCTE},
	{killsPlaceholder, killsCountedCTE},
	{killsEKPlaceholder, killsCountedEKCTE},
	{killsAKPlaceholder, killsCountedAKCTE},
	{killsEKRPlaceholder, killsCountedEKRCTE},
	{killsRoundPlaceholder, killsRoundCTE},
	{damageRoundPlaceholder, damageRoundCTE},
	{blindPlaceholder, blindCTE},
	{flashPairPlaceholder, flashPairCTE},
	{utilityWeaponsPlaceholder, utilityWeaponsSQL},
	{damagePlaceholder, damageCountedCTE},
	{playerStatsColsPlaceholder, playerStatsColsSQL},
	{rollupOpenPlaceholder, rollupOpenSQL},
	{rollupClosePlaceholder, rollupCloseSQL},
	{rollupMatchOpenPlaceholder, rollupMatchOpenSQL},
	{playerStatsHumansPlaceholder, playerStatsHumansSQL},
	{careerHeadPlaceholder, careerHeadSQL},
	{playerFoldJoinPlaceholder, playerFoldJoinSQL},
	{playerRoundColsPlaceholder, playerRoundColsSQL},
	{playerRoundFoldJoinPlaceholder, playerRoundFoldJoinSQL},
	{playerRoundRosterJoinPlaceholder, playerRoundRosterJoinSQL},
	{sideDomainPlaceholder, sideDomainSQL},
	{roundTeamWinsPlaceholder, roundTeamWinsSQL},
	{buyClassRoundsPlaceholder, buyClassRoundsCTE},
	{buyClassPlayedPlaceholder, buyClassPlayedCTE},
	{buyRoleRoundsPlaceholder, buyRoleRoundsCTE},
}

// spliceFragments replaces every fragment placeholder in a seed text with the
// fragment's SQL, quote-doubled. applySchema and the macro expanders both splice
// through it, so a fragment is spliced the same way wherever it appears.
func spliceFragments(seed string) string {
	for _, f := range schemaFragments {
		seed = strings.ReplaceAll(seed, f.placeholder, sqlLiteral(f.sql))
	}
	return seed
}

// sqlLiteral is sql as it sits inside a single-quoted seed literal.
func sqlLiteral(sql string) string { return strings.ReplaceAll(sql, "'", "''") }

// applySchema admits the schema op on the store's writer and FENCES on
// the schema's tables before returning (plan §7 step 8.1: no write waits
// on its ticket — a caller that must observe its write fences on it), so
// the baseline has committed when Open's next, unfenced reads run and
// every caller of this method (Open and the prune tests) sees the applied
// schema on return. If the op was dropped (its apply failed), the fence
// still returns and the unfenced reads below fail on the missing tables
// instead — a lost baseline is idempotent and redone on the next Open.
// CLASS (step 2.8): Derived — plan 2.1 lists the Open-time writes as
// derived: the baseline is idempotent (CREATE ... IF NOT EXISTS, seed
// INSERT OR IGNORE) and re-runs on every Open, so a lost one is simply
// redone. Unkeyed: there is nothing to coalesce with.
func (s *Store) applySchema() error {
	if err := s.runOp(writeback.Derived("couldn't initialize the database", "", schemaWrites, struct{}{}, applySchemaOp)); err != nil {
		return err
	}
	if err := s.fenceRaw(context.Background(), schemaWrites...); err != nil {
		return fmt.Errorf("couldn't initialize the database: %w", err)
	}
	return nil
}

// applySchemaOp runs the baseline schema (schema.sql) inside the writer's
// transaction. Every statement is idempotent (CREATE ... IF NOT EXISTS,
// seed INSERT OR IGNORE), so applying it to a database that already has
// the schema is a cheap no-op — fresh and existing databases take the
// same path on every Open and end up with identical schemas. The one
// version write is user_version: a library at 0 (new or from before
// versioning) is set to LibraryVersion here, in the same transaction, after
// Open has refused any other number. A stale database predating the
// baseline is simply left as-is (it does not get upgraded).
//
// The writer owns the transaction: no BEGIN, COMMIT or rollback here —
// an error returns out and the writer rolls the op's own savepoint back,
// so one failed step undoes the whole application, as the explicit
// rollback did before the conversion.
func applySchemaOp(tx *sql.Tx, _ struct{}) error {
	var userVersion int
	if err := tx.QueryRow(`PRAGMA user_version`).Scan(&userVersion); err != nil {
		return fmt.Errorf("couldn't initialize the database: %w", err)
	}
	if userVersion == 0 {
		if _, err := tx.Exec(fmt.Sprintf(`PRAGMA user_version = %d`, LibraryVersion)); err != nil {
			return fmt.Errorf("couldn't initialize the database: %w", err)
		}
	}
	// The marker row is created exactly once, in this transaction and
	// only when this transaction creates its table (plan 3.4): probe
	// sqlite_master BEFORE the baseline runs — a table that already
	// exists keeps its row forever (an Open that finds the table
	// without the row refuses rather than re-seeding, so this probe is
	// the only thing that ever inserts).
	var one int
	err := tx.QueryRow(`SELECT 1 FROM sqlite_master WHERE type = 'table' AND name = 'writeback_applied'`).Scan(&one)
	createMarker := false
	switch {
	case errors.Is(err, sql.ErrNoRows):
		createMarker = true
	case err != nil:
		return fmt.Errorf("couldn't initialize the database: %w", err)
	}
	// The seed keeps its metric statements in macro form (expr), the form the editor shows. Every
	// macro sits inside a metric statement, so nothing else in the seed needs expanding.
	if _, err := tx.Exec(schemaSQL); err != nil {
		return fmt.Errorf("couldn't initialize the database: %w", err)
	}
	if createMarker {
		// Same transaction as the CREATE above: a crash between them
		// cannot leave a table without its row (plan 3.4).
		if _, err := tx.Exec(`INSERT INTO writeback_applied (id, durable_seq, batch_seq) VALUES (1, 0, 0)`); err != nil {
			return fmt.Errorf("couldn't initialize the database: %w", err)
		}
	}
	if err := pruneRetiredBuiltins(tx); err != nil {
		return fmt.Errorf("couldn't initialize the database: %w", err)
	}
	if err := pruneRetiredBuiltinComponents(tx); err != nil {
		return fmt.Errorf("couldn't initialize the database: %w", err)
	}
	// Each builtin's run form is its expanded macro form (the same expansion a user statement gets).
	if err := fillRunExprs(tx); err != nil {
		return fmt.Errorf("couldn't initialize the database: %w", err)
	}
	if err := deriveBuiltinDeps(tx); err != nil {
		return fmt.Errorf("couldn't initialize the database: %w", err)
	}
	return nil
}

// fillRunExprs writes run_expr for every metric row that has none yet: the expansion of its macro
// form. Rows are read before any write (the store's one connection cannot hold a cursor across an UPDATE).
func fillRunExprs(tx *sql.Tx) error {
	rows, err := tx.Query(`SELECT id, expr FROM metrics WHERE run_expr = ''`)
	if err != nil {
		return err
	}
	type todo struct {
		id   int64
		expr string
	}
	var all []todo
	for rows.Next() {
		var t todo
		if err := rows.Scan(&t.id, &t.expr); err != nil {
			rows.Close()
			return err
		}
		all = append(all, t)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, t := range all {
		run, err := ExpandMetricMacros(t.expr)
		if err != nil {
			return fmt.Errorf("metric %d: %w", t.id, err)
		}
		if _, err := tx.Exec(`UPDATE metrics SET run_expr = ? WHERE id = ?`, run, t.id); err != nil {
			return err
		}
	}
	return nil
}
