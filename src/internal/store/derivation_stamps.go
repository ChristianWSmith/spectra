package store

import (
	"database/sql"
	"errors"
	"fmt"

	"github.com/ChristianWSmith/spectra/internal/writeback"
)

// inTx runs fn inside one write-back op: the op is enqueued on the
// store's single writer and the caller waits for it, so the commit
// still precedes the return — every caller keeps the synchronous
// behavior it has today (plan 4.1). op labels admission failures; fn's
// errors pass through unwrapped (the writers label their own rows): the
// apply's error is what a failed op reports, not the writer's generic
// drop sentinel, so callers matching on driver text (isUniqueErr) keep
// working. The op declares no tables yet — every caller waits, so no
// read can slip past its write — and carries the Derived class until
// the write sites convert (step 2.8) with explicit Writes and classes:
// Derived keeps a failing apply recoverable, exactly as a failed
// transaction is today (the caller gets the error, the writer runs on).
func (s *Store) inTx(op string, fn func(tx *sql.Tx) error) error {
	var applyErr error
	tk, err := s.enqueue(writeback.Op{
		Tenant: op,
		Class:  writeback.ClassDerived,
		Apply: func(tx *sql.Tx, _ any) error {
			applyErr = fn(tx)
			return applyErr
		},
	})
	if err != nil {
		return fmt.Errorf("%s: %w", op, err)
	}
	if werr := tk.Wait(); werr != nil {
		// The writer goroutine wrote applyErr inside the apply that
		// closed the ticket's done channel, so this read is ordered
		// after it; a failure with no recorded apply error (a seal or
		// halt before the op ran) wears the writer's error.
		if applyErr != nil {
			return applyErr
		}
		return fmt.Errorf("%s: %w", op, werr)
	}
	return nil
}

// WriteDerivation is the ONE writer of a derivation's output for one match:
// apply writes its Replace*Tx rows AND the match_derivation_stamps row for
// (matchID, derivation) with inputHash, in the SAME transaction — Stamped,
// StampedWith andStamped[struct{}](nil) are the applies that do both, so a stamp
// exists exactly when every output row of that derivation committed (a
// failing write leaves neither). The stamp is what the freshness readers
// compare against the published fingerprints: the behind facet and the metric
// freshness predicates (stampCurrentSQL / stampsCurrentSQL in
// derivation_freshness.go), DerivationsCurrent (the replay analysis stream's
// currency check and the heat-event reads) and encbuild.Stale's
// DerivationStamp comparison.
//
// The rows travel in the payload (StampedRows) and apply is a NAMED
// function — Stamped adapts a table writer, or a package-level apply for
// a writer that is not one table — so no function is captured by the op
// and the writer's payload-mutation check covers the rows (plan 4.4).
//
// It is one Derived op keyed by (match, derivation): the writer replaces
// that derivation's rows for that match wholesale, so a newer pending
// write supersedes an older one and the last write wins — exactly what
// two sequential transactions would leave behind.
func (s *Store) WriteDerivation[T any](matchID int64, derivation, inputHash string, rows T, apply func(tx *sql.Tx, p StampedRows[T]) error) error {
	const op = "couldn't save the derivation"
	key := fmt.Sprintf("%d:%s", matchID, derivation)
	p := StampedRows[T]{MatchID: matchID, Derivation: derivation, InputHash: inputHash, Rows: rows}
	return s.runOp(writeback.Derived(op, key, derivationWrites(derivation), p, apply))
}

// StampedRows is one derivation write's op payload: the rows the writer
// replaces and the stamp key. It is data only — no function travels in
// it — so the writer's snapshot covers every value the apply reads.
type StampedRows[T any] struct {
	MatchID    int64
	Derivation string
	InputHash  string
	Rows       T
}

// Stamped adapts a table writer — the *Tx writers' (tx, matchID, rows)
// shape — into the apply that writes the rows and upserts the derivation
// stamp in ONE transaction. What the returned function captures is the
// writer itself, a package-level function that never changes; every
// value the apply touches arrives in StampedRows.
// A nil write is the no-rows case: the stamp only (a fixture that needs
// the freshness stamp and has no row set of its own).
func Stamped[T any](write func(tx *sql.Tx, matchID int64, rows T) error) func(tx *sql.Tx, p StampedRows[T]) error {
	return func(tx *sql.Tx, p StampedRows[T]) error {
		if write != nil {
			if err := write(tx, p.MatchID, p.Rows); err != nil {
				return err
			}
		}
		return writeStampTx(tx, p.MatchID, p.Derivation, p.InputHash)
	}
}

// StampedWith is Stamped for a row write that is not one table: write
// runs first, then the stamp, in the transaction — the guarantee
// WriteDerivation exists for (a stamp exists exactly when the rows
// committed) stays with the helper, so a custom apply writes rows only.
func StampedWith[T any](write func(tx *sql.Tx, p StampedRows[T]) error) func(tx *sql.Tx, p StampedRows[T]) error {
	return func(tx *sql.Tx, p StampedRows[T]) error {
		if err := write(tx, p); err != nil {
			return err
		}
		return writeStampTx(tx, p.MatchID, p.Derivation, p.InputHash)
	}
}

// derivationWrites is WriteDerivation's table set: the tables the
// derivation produces (the store's table classification names each
// table's producers, held against the analytics registry by
// TestDerivationRegistryAgreesWithTableClasses), the stamp row itself,
// and the freshness marks a replacement writer makes beside its rows.
func derivationWrites(derivation string) []string {
	out := append(tablesProducedBy(derivation), "match_derivation_stamps")
	return append(out, metricMarkTables...)
}

// writeStampTx upserts the (matchID, derivation) stamp in the caller's
// transaction: the one spelling of a stamp row, shared by WriteDerivation and
// the derivations written outside ComputeContextProgress (the EncounterBuild step).
func writeStampTx(tx *sql.Tx, matchID int64, derivation, inputHash string) error {
	if _, err := tx.Exec(`INSERT INTO match_derivation_stamps (match_id, derivation, input_hash)
		VALUES (?, ?, ?)
		ON CONFLICT(match_id, derivation) DO UPDATE SET input_hash = excluded.input_hash`,
		matchID, derivation, inputHash); err != nil {
		return fmt.Errorf("couldn't save the derivation: %w", err)
	}
	return nil
}

// EncounterBuildStale reports whether the match's EncounterBuild stamp is not
// current under the live fingerprint and the map's PUBLISHED geometry hash
// (a missing stamp counts: fail closed). It compares rows only: the
// recompute runner's visibility classification goes through encbuild.Stale,
// which republishes the map's current hash first, so a re-exported map's
// matches read stale there even before this query sees the new hash. Such a
// match is NOT routed anywhere else: its windows are rebuilt from the
// analysis sidecar under the compute slot (encbuild.EncounterBuildStep), and
// a match with no geometry fails that run.
func (s *Store) EncounterBuildStale(matchID int64) (bool, error) {
	var stale bool
	err := s.queryRow(`SELECT NOT `+stampCurrentSQL("?", EncounterBuildDerivation), matchID).Scan(&stale)
	if err != nil {
		return false, fmt.Errorf("couldn't read the encounter build stamp: %w", err)
	}
	return stale, nil
}

// DerivationsCurrent reports whether the match's stamps for every derivation in
// derivs are current under the published fingerprints (stampsCurrentSQL). A
// missing stamp or fingerprint counts as not current (fail closed); an empty
// derivs list is trivially current.
func (s *Store) DerivationsCurrent(matchID int64, derivs []string) (bool, error) {
	args := make([]any, len(derivs))
	for i := range derivs {
		args[i] = matchID
	}
	var current bool
	if err := s.queryRow(`SELECT `+stampsCurrentSQL("?", derivs), args...).Scan(&current); err != nil {
		return false, fmt.Errorf("couldn't read the derivation stamps: %w", err)
	}
	return current, nil
}

// DerivationStamp returns the input hash stamped for one (match, derivation),
// and false when the derivation never wrote the match.
func (s *Store) DerivationStamp(matchID int64, derivation string) (string, bool, error) {
	var hash string
	err := s.queryRow(`SELECT input_hash FROM match_derivation_stamps WHERE match_id = ? AND derivation = ?`,
		matchID, derivation).Scan(&hash)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("couldn't read the derivation stamp: %w", err)
	}
	return hash, true, nil
}
