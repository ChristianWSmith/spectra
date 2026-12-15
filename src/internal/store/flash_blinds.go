package store

import (
	"database/sql"

	"github.com/ChristianWSmith/spectra/internal/models"
)

// ReplaceFlashBlinds swaps a match's utility_flash_blinds rows in one transaction
// (analyze writes them, from analytics.FlashPairs and the utility seq mapping).
func (s *Store) ReplaceFlashBlinds(matchID int64, rows []models.FlashBlind) error {
	const op = "couldn't save the flash blinds"
	return s.replaceRows(op, "utility_flash_blinds", matchID, rows, applyReplaceFlashBlinds)
}

// applyReplaceFlashBlinds runs the table's replacement writer through its op (the Tx form
// the derivation pass runs beside its stamp).
func applyReplaceFlashBlinds(tx *sql.Tx, p replaceRowsPayload[[]models.FlashBlind]) error {
	return ReplaceFlashBlindsTx(tx, p.matchID, p.rows)
}

// ReplaceFlashBlindsTx is ReplaceFlashBlinds inside the caller's transaction (WriteDerivation runs it beside the stamp).
func ReplaceFlashBlindsTx(tx *sql.Tx, matchID int64, rows []models.FlashBlind) error {
	const op = "couldn't save the flash blinds"
	return replaceMatchRowsTx(tx, op, "utility_flash_blinds",
		"match_id, flash_seq, blind_seq, round, thrower, victim, blind_tick, flash_tick, flash_end_tick, dur_ms, counts, capped_ms, killed_while_blind, kill_seq, assist_seq, killer, killer_is_thrower, killer_on_thrower_side",
		matchID, len(rows),
		func(stmt *sql.Stmt, i int) error {
			r := rows[i]
			var dur any
			if r.DurMs != nil {
				dur = *r.DurMs
			}
			var killSeq, assistSeq any
			if r.KillSeq != nil {
				killSeq = *r.KillSeq
			}
			if r.AssistSeq != nil {
				assistSeq = *r.AssistSeq
			}
			if _, err := stmt.Exec(matchID, r.FlashSeq, r.BlindSeq, r.Round, scrub(r.Thrower), scrub(r.Victim),
				r.BlindTick, r.FlashTick, r.FlashEndTick, dur, r.Counts, r.CappedMS, r.KilledWhileBlind,
				killSeq, assistSeq, scrub(r.Killer), r.KillerIsThrower, r.KillerOnThrowerSide); err != nil {
				return err
			}
			return nil
		})
}
