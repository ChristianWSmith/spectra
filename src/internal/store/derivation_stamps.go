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

// replaceRowsPayload carries one match's replacement rows to their apply:
// T is the model slice, and the apply names the table's Tx writer (the
// same function the derivation pass runs beside its stamp).
type replaceRowsPayload[T any] struct {
	matchID int64
	rows    T
}

// replaceRows runs one match's full replacement of table as a single
// Derived op. The op declares the table plus the freshness marks
// replaceMatchRowsTx makes beside it, and it keys by (match, table): a
// replacement writes the whole table's rows for that match, so a newer
// pending one supersedes an older — the last write wins, which is what
// two sequential transactions would leave behind.
func (s *Store) replaceRows[T any](tenant, table string, matchID int64, rows T, apply func(tx *sql.Tx, p replaceRowsPayload[T]) error) error {
	writes := append([]string{table}, metricMarkTables...)
	key := fmt.Sprintf("%d:%s", matchID, table)
	return s.runOp(writeback.Derived(tenant, key, writes, replaceRowsPayload[T]{matchID: matchID, rows: rows}, apply))
}

// WriteDerivation is the ONE writer of a derivation's output for one match:
// write runs its Replace*Tx writers and the match_derivation_stamps row for
// (matchID, derivation) is upserted with inputHash in the SAME transaction, so
// a stamp exists exactly when every output row of that derivation committed
// (a failing write leaves neither). The stamp is what the freshness readers
// compare against the published fingerprints: the behind facet and the metric
// freshness predicates (stampCurrentSQL / stampsCurrentSQL in
// derivation_freshness.go), DerivationsCurrent (the replay analysis stream's
// currency check and the heat-event reads) and encbuild.Stale's
// DerivationStamp comparison.
//
// It is one Derived op keyed by (match, derivation): the writer replaces
// that derivation's rows for that match wholesale, so a newer pending
// write supersedes an older one and the last write wins — exactly what
// two sequential transactions would leave behind.
func (s *Store) WriteDerivation(matchID int64, derivation, inputHash string, write func(tx *sql.Tx) error) error {
	const op = "couldn't save the derivation"
	p := &writeDerivationPayload{matchID: matchID, derivation: derivation, inputHash: inputHash, write: write}
	key := fmt.Sprintf("%d:%s", matchID, derivation)
	return s.runOp(writeback.Derived(op, key, derivationWrites(derivation), p, applyWriteDerivation))
}

// writeDerivationPayload is WriteDerivation's op payload: the stamp key
// and the writer that runs beside it. The writer is built at the call
// site and owned by the op from enqueue on — the apply captures nothing.
type writeDerivationPayload struct {
	matchID    int64
	derivation string
	inputHash  string
	write      func(tx *sql.Tx) error
}

// applyWriteDerivation runs the payload's writer and upserts the stamp in
// the same transaction (writeStampTx is the one spelling of a stamp row,
// shared with the derivations written outside ComputeContextProgress —
// the EncounterBuild step).
func applyWriteDerivation(tx *sql.Tx, p *writeDerivationPayload) error {
	if err := p.write(tx); err != nil {
		return err
	}
	return writeStampTx(tx, p.matchID, p.derivation, p.inputHash)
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
