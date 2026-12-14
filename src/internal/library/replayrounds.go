package library

import (
	"bytes"
	"errors"
	"fmt"

	"github.com/ChristianWSmith/spectra/internal/sidecar"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// The post-analysis rewrite of the replay's round-carrying import documents
// (owner ruling, 2026-12-14; the sound and generic extension authorized by the
// lead the same day — a sidecar doc's round scoping must match the Match view,
// and feed.js reads sounds.json too).
//
// rows.json, events.json, sounds.json and generic.json are written ONCE at
// import, BEFORE analysis runs, with the round the import observed at dispatch
// (observed_round). The RoundAttribution derivation (analysis) moves a
// boundary row — a row on the start tick of the next stored round — to that
// round, so the Match view showed the next round while Replay's feed still
// scoped the row to the previous one. Nothing rewrote these documents; this
// does, after every run's DB commits.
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
// writes it with (ReplayRows); the other three keep every field and row they
// hold — only their round column is patched, keyed the way each block
// identifies a row (chat id, generic row id, sound row position). A document
// the import never wrote stays absent (Replay reports the stream unavailable;
// absence is its honest answer), and a document whose bytes do not change is
// not written (a patch that moves nothing costs no mtime — the generic patch
// is a no-op on today's pool, and stays for the identical class).

// RewriteReplayRounds rewrites the four round-carrying documents in dir (one
// match's sidecar directory) with the ATTRIBUTED rounds the store holds for
// matchID: rows.json from the store read ReplayRows carries, and the chat,
// sound and generic rounds from store.ChatRounds / store.SoundRounds /
// store.GenericRounds through the sidecar's per-document patches. Every one is
// a no-op when the document is absent or already current. PublishAnalysis calls
// it after the analysis commit; the goldens call it directly to pin the
// equivalence (sidecar round == DB attributed round).
func RewriteReplayRounds(st *store.Store, matchID int64, dir string) error {
	if err := rewriteRowsRounds(st, matchID, dir); err != nil {
		return err
	}
	return patchRoundDocs(st, matchID, dir)
}

// patchRoundDocs patches the round column of the three dictionary-coded
// documents (events.json's chat, sounds.json's rows, generic.json's rows),
// each keyed the way its own block identifies a row. An absent document is
// skipped (ErrNoStream: nothing to patch), and the sidecar writes each one
// only when its bytes moved.
func patchRoundDocs(st *store.Store, matchID int64, dir string) error {
	chat, err := st.ChatRounds(matchID)
	if err != nil {
		return err
	}
	if err := sidecar.RewriteChatRounds(dir, chat); err != nil && !errors.Is(err, sidecar.ErrNoStream) {
		return err
	}
	sounds, err := st.SoundRounds(matchID)
	if err != nil {
		return err
	}
	if err := sidecar.RewriteSoundRounds(dir, sounds); err != nil && !errors.Is(err, sidecar.ErrNoStream) {
		return err
	}
	generic, err := st.GenericRounds(matchID)
	if err != nil {
		return err
	}
	if err := sidecar.RewriteGenericRounds(dir, generic); err != nil && !errors.Is(err, sidecar.ErrNoStream) {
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
