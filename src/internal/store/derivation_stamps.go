package store

import (
	"database/sql"
	"errors"
	"fmt"
)

// inTx runs fn in one transaction: BEGIN, fn, COMMIT (the deferred rollback
// swallows every failure path). op labels the begin and commit failures; fn's
// errors pass through unwrapped (the writers label their own rows).
func (s *Store) inTx(op string, fn func(tx *sql.Tx) error) error {
	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("%s: %w", op, err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := fn(tx); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("%s: %w", op, err)
	}
	return nil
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
func (s *Store) WriteDerivation(matchID int64, derivation, inputHash string, write func(tx *sql.Tx) error) error {
	const op = "couldn't save the derivation"
	return s.inTx(op, func(tx *sql.Tx) error {
		if err := write(tx); err != nil {
			return err
		}
		return writeStampTx(tx, matchID, derivation, inputHash)
	})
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
	err := s.rdb().QueryRow(`SELECT NOT `+stampCurrentSQL("?", EncounterBuildDerivation), matchID).Scan(&stale)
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
	if err := s.rdb().QueryRow(`SELECT `+stampsCurrentSQL("?", derivs), args...).Scan(&current); err != nil {
		return false, fmt.Errorf("couldn't read the derivation stamps: %w", err)
	}
	return current, nil
}

// DerivationStamp returns the input hash stamped for one (match, derivation),
// and false when the derivation never wrote the match.
func (s *Store) DerivationStamp(matchID int64, derivation string) (string, bool, error) {
	var hash string
	err := s.rdb().QueryRow(`SELECT input_hash FROM match_derivation_stamps WHERE match_id = ? AND derivation = ?`,
		matchID, derivation).Scan(&hash)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("couldn't read the derivation stamp: %w", err)
	}
	return hash, true, nil
}
