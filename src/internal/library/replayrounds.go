package library

import (
	"bytes"
	"errors"
	"fmt"

	"github.com/ChristianWSmith/spectra/internal/sidecar"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// The post-analysis rewrite of the replay's two round-carrying import
// documents (owner ruling, 2026-12-14).
//
// rows.json and events.json are written ONCE at import, BEFORE analysis runs,
// with the round the import observed at dispatch (observed_round). The
// RoundAttribution derivation (analysis) moves a boundary row — a row on the
// start tick of the next stored round — to that round, so the Match view showed
// the next round while Replay's feed still scoped the row to the previous one.
// Nothing rewrote these documents; this does, after every run's DB commits.
//
// Both analysis paths reach it: the import's analyze pass and a recompute both
// end in PublishAnalysis, which calls RewriteReplayRounds before it writes
// analysis.json and the meta "current" state. Ordering follows the analysis
// stream's own rule: never BEFORE the analysis rows commit (PublishAnalysis
// runs after it), never torn (every write is temp+rename,
// sidecar.writeFileAtomic), and a failure aborts the publish so the match stays
// honestly pending — recovered by the next publish.
//
// Versioning (owner freeze, 2026-12-14): no version moves here. The documents
// grow no field and carry no version — the rounds are corrected VALUES of the
// same columns, so a stored document is simply stale until the next analysis
// run rewrites it.
//
// Nothing else changes: rows.json is rebuilt with the same builder the import
// writes it with (ReplayRows), and events.json keeps every field and row it
// holds — only its chat rounds are patched (sidecar.RewriteChatRounds), keyed
// by the chat id. A document the import never wrote stays absent (Replay
// reports the stream unavailable; absence is its honest answer), and a
// document whose bytes do not change is not rewritten.

// RewriteReplayRounds rewrites rows.json and events.json in dir (one match's
// sidecar directory) with the ATTRIBUTED rounds the store holds for matchID:
// rows.json from the store read ReplayRows carries, events.json's chat rounds
// from store.ChatRounds. Both are no-ops when the document is absent or
// already current. PublishAnalysis calls it after the analysis commit; the
// goldens call it directly to pin the equivalence (sidecar round == DB
// attributed round).
func RewriteReplayRounds(st *store.Store, matchID int64, dir string) error {
	if err := rewriteRowsRounds(st, matchID, dir); err != nil {
		return err
	}
	rounds, err := st.ChatRounds(matchID)
	if err != nil {
		return err
	}
	if err := sidecar.RewriteChatRounds(dir, rounds); err != nil && !errors.Is(err, sidecar.ErrNoStream) {
		return err
	}
	return nil
}

// rewriteRowsRounds rebuilds rows.json from the store (ReplayRows reads the
// events table's attributed round) and writes it only when its bytes moved. A
// missing document is not created: the import writes it once, and a match
// whose write failed or never ran has no document by design.
func rewriteRowsRounds(st *store.Store, matchID int64, dir string) error {
	old, err := sidecar.ReadRows(dir)
	if err != nil {
		if errors.Is(err, sidecar.ErrNoStream) {
			return nil
		}
		return err
	}
	rows, err := ReplayRows(st, matchID)
	if err != nil {
		return fmt.Errorf("couldn't read the replay rows: %w", err)
	}
	raw, err := sidecar.EncodeRows(rows)
	if err != nil {
		return err
	}
	if bytes.Equal(old, raw) {
		return nil
	}
	return sidecar.WriteRows(dir, rows)
}
