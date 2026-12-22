package analytics

import (
	"database/sql"

	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// roundAttributionCanonical is the RoundAttribution rule's canonical text (the
// declared input InRoundAttributionRule): the boundary rule and the rows it
// keeps. Editing it moves the derivation's fingerprint.
func roundAttributionCanonical() string {
	return "boundary rows move to the next stored round: a row whose tick is that round's start tick " +
		"moves to it, except kill and damage rows, which keep the round they were counted in"
}

// AttributedRound is the round an event belongs to. observed is the round that was open when the
// row was dispatched (events.observed_round); a row on the start tick of the NEXT stored round
// (observed+1, startTicks) belongs to that round, except a kill or damage row (keepsRound), which
// keeps the round its credit was counted in. A row with no next round stays where it is.
// This is the ONE copy of the boundary rule; the import keeps only the drop of a discarded
// round's boundary rows (extract agg.claimBoundary).
func AttributedRound(observed, tick int, keepsRound bool, startTicks map[int]int) int {
	if keepsRound {
		return observed
	}
	next := observed + 1
	if start, ok := startTicks[next]; ok && start == tick {
		return next
	}
	return observed
}

// AttributeRounds runs the RoundAttribution derivation for one match: it writes
// the attributed round of every row of the four round tables (store.RoundTables)
// and the derivation's fingerprint stamp, in one transaction (store.WriteDerivation).
// ComputeContextDeferCareer runs it first; the encounter build runs it before it reads the rows.
func AttributeRounds(st *store.Store, matchID int64) error {
	fp, err := fingerprintOf("RoundAttribution", Config{}, map[string]string{})
	if err != nil {
		return err
	}
	return st.WriteDerivation(matchID, "RoundAttribution", fp, matchID, store.StampedWith(stampAttributedRounds))
}

// stampAttributedRounds is AttributeRounds' apply: the rule rewrites the
// round tables in place, so its payload carries no row set — the match id
// stands in as the rows, and the stamp key rides in the same payload.
func stampAttributedRounds(tx *sql.Tx, p store.StampedRows[int64]) error {
	return attributeRoundRows(tx, p.MatchID)
}

// attributeRoundRows is the rule's write: every round table's rows get
// AttributedRound over their observed round and the rounds' start ticks.
func attributeRoundRows(tx *sql.Tx, matchID int64) error {
	starts, err := store.RoundStartTicksTx(tx, matchID)
	if err != nil {
		return err
	}
	for _, t := range store.RoundTables {
		rows, err := store.RoundRowsTx(tx, t, matchID)
		if err != nil {
			return err
		}
		rounds := make([]int, len(rows))
		for i, r := range rows {
			keeps := r.Kind == models.EventKill || r.Kind == models.EventDamage
			rounds[i] = AttributedRound(r.Observed, r.Tick, keeps, starts)
		}
		if err := store.ReplaceRoundsTx(tx, t, matchID, rows, rounds); err != nil {
			return err
		}
	}
	return nil
}
