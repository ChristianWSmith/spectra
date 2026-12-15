package store

import (
	"database/sql"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/thresholds"
	"github.com/ChristianWSmith/spectra/internal/writeback"
)

// This file is the M3 persistence surface: analysis_config, the per-match
// derived-row replace/getters (round_classifications, player_round_stats,
// clutches, kill tags, utility_events), the economy view over the stored
// loss-bonus rows (round_loss_bonus), combat stats computed from stored rows, saved-filter
// presets and the player_career rollup. Every string write passes scrub.

// DefaultConfig is the seeded analysis_config row (configurable
// definitions with transparent rules). The buy thresholds are NOT part of
// it: they are the loadout definitions (models.DefaultBuyLoadouts, seeded
// by GetLoadouts) valued against the current extracted prices.
// TradeWindowS and TradeOppDistance default to
// models.DefaultTradeWindowS and models.DefaultTradeOppDistance, the one
// definition of the trade-kill rule's defaults (tradeopps.go). The
// TradeOppDistance default is the radius in world units (a living teammate
// of the victim within it of the death position is a trade opportunity).
// 1000 u (~25 m) is the range in which trades actually happen:
// teammates close that much ground inside the default 5 s trade window at
// CS2 run speeds (215 u/s with a rifle, 250 u/s knife), and a radius
// inside the melee zone (5 m ≈ 200 u) would only ever select deaths that
// get traded anyway — leaving the gated count at ~0 on real demos.
//
// A change to any of these values moves the published analysis
// fingerprints (SetConfig), which is what sends analyzed matches behind:
// their derivation stamps no longer equal the live rows, so RecomputeAll
// rewrites the stored outputs under the new rules (AGENTS.md
// "Analysis-rule derived values": read-time thresholding of rule outputs
// is forbidden). Saving identical values is a no-op.
var DefaultConfig = models.AnalysisConfig{
	TradeWindowS:      models.DefaultTradeWindowS,
	TradeOppDistance:  models.DefaultTradeOppDistance,
	BlindFloorMS:      thresholds.UtilBlindFloorMS,
	AimEngageWindowMS: thresholds.AimEngageWindowMS,
	AimShotConeDeg:    thresholds.AimShotConeDeg,
	AimTTKGraceMS:     thresholds.AimTTKKillGraceMS,
	BurstGapMS:        thresholds.BurstGapMS,
	BurstMinShots:     thresholds.BurstMinShots,
	VisGridN:          thresholds.VisGridN,
	VisRequired:       thresholds.VisRequired,
	VisMinTicks:       thresholds.VisMinTicks,
	VisGapTicks:       thresholds.VisGapTicks,
	VisMaxDistance:    thresholds.VisMaxDistance,
}

// Setting keys of analysis_settings (user-settable analysis values that are not
// analysis_config columns). Adding one: a const here, a row in analysisSettingDefaults
// (its default from the thresholds registry), a field on models.AnalysisConfig read
// and written in settingsOf / applySettings below, and a declared derivation Input.
const (
	settingBlindFloorMS      = "blind_floor_ms"
	settingAimEngageWindowMS = "aim_engage_window_ms"
	settingAimShotConeDeg    = "aim_shot_cone_deg"
	settingAimTTKGraceMS     = "aim_ttk_grace_ms"
	settingBurstGapMS        = "burst_gap_ms"
	settingBurstMinShots     = "burst_min_shots"
	settingVisGridN          = "vis_grid_n"
	settingVisRequired       = "vis_required"
	settingVisMinTicks       = "vis_min_ticks"
	settingVisGapTicks       = "vis_gap_ticks"
	settingVisMaxDistance    = "vis_max_distance"
)

// analysisSettingDefaults is every analysis_settings key with its seeded default.
var analysisSettingDefaults = []struct {
	key   string
	value float64
}{
	{settingBlindFloorMS, thresholds.UtilBlindFloorMS},
	{settingAimEngageWindowMS, thresholds.AimEngageWindowMS},
	{settingAimShotConeDeg, thresholds.AimShotConeDeg},
	{settingAimTTKGraceMS, thresholds.AimTTKKillGraceMS},
	{settingBurstGapMS, thresholds.BurstGapMS},
	{settingBurstMinShots, thresholds.BurstMinShots},
	{settingVisGridN, thresholds.VisGridN},
	{settingVisRequired, thresholds.VisRequired},
	{settingVisMinTicks, thresholds.VisMinTicks},
	{settingVisGapTicks, thresholds.VisGapTicks},
	{settingVisMaxDistance, thresholds.VisMaxDistance},
}

// settingsOf is the analysis_settings row set a config carries.
func settingsOf(c models.AnalysisConfig) map[string]float64 {
	return map[string]float64{
		settingBlindFloorMS:      c.BlindFloorMS,
		settingAimEngageWindowMS: c.AimEngageWindowMS,
		settingAimShotConeDeg:    c.AimShotConeDeg,
		settingAimTTKGraceMS:     c.AimTTKGraceMS,
		settingBurstGapMS:        c.BurstGapMS,
		settingBurstMinShots:     c.BurstMinShots,
		settingVisGridN:          float64(c.VisGridN),
		settingVisRequired:       float64(c.VisRequired),
		settingVisMinTicks:       float64(c.VisMinTicks),
		settingVisGapTicks:       float64(c.VisGapTicks),
		settingVisMaxDistance:    float64(c.VisMaxDistance),
	}
}

// applySettings fills a config's settings fields from the stored rows.
func applySettings(c *models.AnalysisConfig, vals map[string]float64) {
	c.BlindFloorMS = vals[settingBlindFloorMS]
	c.AimEngageWindowMS = vals[settingAimEngageWindowMS]
	c.AimShotConeDeg = vals[settingAimShotConeDeg]
	c.AimTTKGraceMS = vals[settingAimTTKGraceMS]
	c.BurstGapMS = vals[settingBurstGapMS]
	c.BurstMinShots = vals[settingBurstMinShots]
	c.VisGridN = int(vals[settingVisGridN])
	c.VisRequired = int(vals[settingVisRequired])
	c.VisMinTicks = int(vals[settingVisMinTicks])
	c.VisGapTicks = int(vals[settingVisGapTicks])
	c.VisMaxDistance = int(vals[settingVisMaxDistance])
}

// readSettingsPayload is readSettings's op payload: the stored values
// the apply read (after seeding the missing defaults) through its own
// transaction.
type readSettingsPayload struct {
	vals map[string]float64
}

// applyReadSettings seeds any missing analysis_settings default (ON CONFLICT DO NOTHING,
// the same concurrent-first-read rule as the config row) and returns every stored value.
// The seed and the read are one ordered sequence: a first reader can no
// longer observe the table between them.
func applyReadSettings(tx *sql.Tx, p *readSettingsPayload) error {
	for _, d := range analysisSettingDefaults {
		if _, err := tx.Exec(
			`INSERT INTO analysis_settings (key, value) VALUES (?, ?) ON CONFLICT(key) DO NOTHING`,
			d.key, d.value,
		); err != nil {
			return fmt.Errorf("couldn't load the analysis settings: %w", err)
		}
	}
	rows, err := tx.Query(`SELECT key, value FROM analysis_settings`)
	if err != nil {
		return fmt.Errorf("couldn't load the analysis settings: %w", err)
	}
	defer rows.Close()
	out := map[string]float64{}
	for rows.Next() {
		var k string
		var v float64
		if err := rows.Scan(&k, &v); err != nil {
			return fmt.Errorf("couldn't load the analysis settings: %w", err)
		}
		out[k] = v
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("couldn't load the analysis settings: %w", err)
	}
	p.vals = out
	return nil
}

// readSettings runs the settings seed-and-read as one unkeyed Derived
// op: the defaults it seeds are re-derivable, and its answer belongs to
// its own caller (a superseded read would hand one caller another's
// values).
func (s *Store) readSettings() (map[string]float64, error) {
	p := &readSettingsPayload{}
	if err := s.runOp(writeback.Derived("couldn't load the analysis settings", "",
		[]string{"analysis_settings"}, p, applyReadSettings)); err != nil {
		return nil, err
	}
	return p.vals, nil
}

// Per-table column lists (G1): each const is the row WITHOUT the
// match_id key column — the Replace* INSERT prefixes `match_id, `, the
// getter selects the list verbatim. Order is the scan/insert order.
const (
	analysisConfigCols = `trade_window_s, trade_opp_distance`

	roundClassCols = `round, label, confidence, explanation`

	roundSideClassCols = `round, side, class, why, team, verdict, buy_group`

	roundLossBonusCols = `round, side, loss_count, loss_bonus`

	roundFreePistolsCols = `round, side, value`

	playerRoundCols = `round, steam_id, name, traded, kast, money_start, equip, spent, side, kill_tier`

	killTagCols = `seq, tick, round, kind, a_steam, a_name, b_steam, b_name, distance, won_by`

	// killTagStoreCols: the kill_tags columns the writer stores: the GetKillTags
	// columns plus the opening row's traded flag and weapon (never read back).
	killTagStoreCols = killTagCols + `, traded, weapon`

	// aliveCountCols: the round_alive_counts row without match_id (analytics.AliveCounts).
	aliveCountCols = `round, tick, seq, side, alive`

	// tradeKillTagCols: the trade_kill_tags row without match_id and kind (every
	// row is a trade). The GetKillTags union projects it as kind 'trade'.
	tradeKillTagCols = `seq, tick, round, a_steam, a_name, b_steam, b_name, distance, won_by`

	// killCreditCols: the kill_credit row without match_id (seq = events.seq).
	killCreditCols = `seq, counts_as_kill, team_kill, counts_as_death, is_leaver_self_kill, assist_kind`

	// roundEntryCols and playerStreakCols: the entry-streak rows without match_id.
	roundEntryCols   = `round, first_kill_steam, first_death_steam`
	playerStreakCols = `steam_id, entry_kills, entry_deaths, best_streak`

	// damageCreditCols: the damage_credit row without match_id (seq = events.seq).
	damageCreditCols = `seq, counts, team_damage, self_damage, converted, capped_dmg`

	// clutchCols: the clutches row without match_id (the 1vN situation of analytics.Clutches).
	clutchCols = `round, steam_id, side, size, start_tick, end_tick, how, won, equip, bomb_state, kill_ticks, name`

	utilityCols = `seq, tick, throw_tick, round, thrower, thrower_name, kind, throw_x, throw_y, det_x, det_y,
		damage, flash_ms, affected, site, trajectory_ref`

	// playerCareerCols is the rollup's identity columns — GetCareer's read
	// and rebuildCareer's INSERT. longest_win_streak (schema.sql) is written
	// by rebuildCareer's own UPDATE, so it is deliberately not in this list:
	// the profile read does not serve it (the record metric does).
	playerCareerCols = `steam_id, name, matches, wins, updated_at`

	matchTradeOppsCols = `steam_id, opps, attempts, traded, mate_deaths`
	// matchTradeForcedOppsCols is the forced-opportunity provenance row
	// (the forced subset of match_trade_opps.opps — schema.sql's
	// match_trade_forced_opps).
	matchTradeForcedOppsCols = `steam_id, forced_opps`
)

// GetConfig returns the analysis_config row, seeding the defaults on first
// use (single-row table: id = 1). The seed is an UPSERT MISS: concurrent
// first reads — N import jobs reaching the analyze stage together, or one
// racing the frontend's GetConfig binding — can all miss the SELECT, so
// the INSERT must lose gracefully (ON CONFLICT DO NOTHING) and every
// caller re-reads the row that actually landed; a check-then-insert here
// would fail all but the first reader with a raw UNIQUE constraint error.
func (s *Store) GetConfig() (models.AnalysisConfig, error) {
	c, err := s.getConfigRow()
	if err != nil {
		return models.AnalysisConfig{}, err
	}
	vals, err := s.readSettings()
	if err != nil {
		return models.AnalysisConfig{}, err
	}
	applySettings(&c, vals)
	return c, nil
}

// configRowPayload is getConfigRow's op payload: the trade fields the
// apply read (or seeded) through its own transaction — the read-modify-
// write of the first-use seed, so the SELECT, the INSERT and the re-read
// are one ordered sequence instead of three statements another seeder
// could slip between.
type configRowPayload struct {
	cfg models.AnalysisConfig
}

// applyGetConfigRow reads (seeding on first use) the analysis_config row's trade fields.
// The seed is an UPSERT MISS: concurrent first reads — N import jobs reaching the
// analyze stage together, or one racing the frontend's GetConfig binding — can all
// miss the SELECT, so the INSERT must lose gracefully (ON CONFLICT DO NOTHING) and every
// caller re-reads the row that actually landed; a check-then-insert here
// would fail all but the first reader with a raw UNIQUE constraint error.
func applyGetConfigRow(tx *sql.Tx, p *configRowPayload) error {
	err := tx.QueryRow(
		`SELECT `+analysisConfigCols+` FROM analysis_config WHERE id = 1`,
	).Scan(&p.cfg.TradeWindowS, &p.cfg.TradeOppDistance)
	if errors.Is(err, sql.ErrNoRows) {
		if _, err := tx.Exec(
			`INSERT INTO analysis_config (id, `+analysisConfigCols+`)
			 VALUES (1, ?, ?)
			 ON CONFLICT(id) DO NOTHING`,
			DefaultConfig.TradeWindowS,
			DefaultConfig.TradeOppDistance,
		); err != nil {
			return fmt.Errorf("couldn't load the parameters: %w", err)
		}
		// Re-read whatever row is there now: mine (defaults), or a
		// concurrent seeder's / SetConfig's that won the race.
		if err := tx.QueryRow(
			`SELECT `+analysisConfigCols+` FROM analysis_config WHERE id = 1`,
		).Scan(&p.cfg.TradeWindowS, &p.cfg.TradeOppDistance); err != nil {
			return fmt.Errorf("couldn't load the parameters: %w", err)
		}
		return nil
	}
	if err != nil {
		return fmt.Errorf("couldn't load the parameters: %w", err)
	}
	return nil
}

// getConfigRow reads (seeding on first use) the analysis_config row's trade fields.
// It is an unkeyed Derived op: the seed is trivially re-derivable (the
// registered defaults), and the answer belongs to its own caller, so
// nothing here may coalesce away.
func (s *Store) getConfigRow() (models.AnalysisConfig, error) {
	p := &configRowPayload{}
	if err := s.runOp(writeback.Derived("couldn't load the parameters", "", []string{"analysis_config"}, p, applyGetConfigRow)); err != nil {
		return models.AnalysisConfig{}, err
	}
	return p.cfg, nil
}

// SetConfig upserts the analysis_config row AND the buy-loadout definitions
// in one transaction, and returns the stored pair.
//
// A rule-value edit is a direct recalculation of the affected metrics (ruling
// 26, no stub metrics): in the same transaction, every metric whose touched
// set holds the edited rule's analysis table is bumped, with its dependents
// through metric_deps.
//
// loadouts is the FOUR loadout definitions the buy thresholds derive from; a
// change to any of them reaches the same tables the old eco-threshold pair
// reached (round_classifications + round_side_classes), because the derived
// team thresholds are what the classification stores. The derived dollar
// values themselves are never written (models/buyloadouts.go).
//
// fpsByRate carries ONE fingerprint map per effective tick rate — the rates
// FingerprintTickRates covers (analytics.LiveFingerprintsByRate builds it) —
// and publishes them here, in this same transaction: a rule save must move
// the published fingerprint at EVERY rate, or a non-default-rate match's
// stamp would keep matching the pre-save row and read fresh under the old
// rules.
// setConfigPayload is SetConfig's op payload: the rule values, the four
// loadout definitions and the prospective fingerprints, owned by the op
// from enqueue on.
type setConfigPayload struct {
	c         models.AnalysisConfig
	loadouts  models.BuyLoadouts
	fpsByRate map[float64]map[string]string
}

// applySetConfig upserts the analysis_config row AND the buy-loadout
// definitions, publishes the fingerprints and bumps the metrics the rule
// change reaches — all in one transaction (the method's doc below is the
// statement of why).
func applySetConfig(tx *sql.Tx, p *setConfigPayload) error {
	c, loadouts, fpsByRate := p.c, p.loadouts, p.fpsByRate
	if _, err := tx.Exec(
		`INSERT INTO analysis_config (id, `+analysisConfigCols+`)
		 VALUES (1, ?, ?)
		 ON CONFLICT(id) DO UPDATE SET trade_window_s = excluded.trade_window_s,
			trade_opp_distance = excluded.trade_opp_distance`,
		c.TradeWindowS, c.TradeOppDistance,
	); err != nil {
		return fmt.Errorf("couldn't save the parameters: %w", err)
	}
	for key, v := range settingsOf(c) {
		if _, err := tx.Exec(
			`INSERT INTO analysis_settings (key, value) VALUES (?, ?)
			 ON CONFLICT(key) DO UPDATE SET value = excluded.value`,
			key, v,
		); err != nil {
			return fmt.Errorf("couldn't save the parameters: %w", err)
		}
	}
	if _, err := tx.Exec(`DELETE FROM buy_loadouts WHERE id = 1`); err != nil {
		return fmt.Errorf("couldn't save the buy loadouts: %w", err)
	}
	if err := insertLoadouts(tx, loadouts); err != nil {
		return fmt.Errorf("couldn't save the buy loadouts: %w", err)
	}
	// The live fingerprints move with the rules in this same transaction, at
	// every rate a publish covers: a changed derivation bumps every metric
	// touching its tables (by derivation and rate, publishFingerprintsTx).
	if err := publishFingerprintsTx(tx, fpsByRate); err != nil {
		return err
	}
	return nil
}

// setConfigWrites is SetConfig's table set: the rule rows (config,
// settings, loadouts), the fingerprint publish and the metrics that
// publish bumps.
var setConfigWrites = []string{
	"analysis_config", "analysis_settings", "buy_loadouts",
	"analysis_fingerprints", "metrics",
}

// SetConfig upserts the analysis_config row AND the buy-loadout definitions
// in one transaction, and returns the stored pair.
//
// A rule-value edit is a direct recalculation of the affected metrics (ruling
// 26, no stub metrics): in the same transaction, every metric whose touched
// set holds the edited rule's analysis table is bumped, with its dependents
// through metric_deps.
//
// loadouts is the FOUR loadout definitions the buy thresholds derive from; a
// change to any of them reaches the same tables the old eco-threshold pair
// reached (round_classifications + round_side_classes), because the derived
// team thresholds are what the classification stores. The derived dollar
// values themselves are never written (models/buyloadouts.go).
//
// fpsByRate carries ONE fingerprint map per effective tick rate — the rates
// FingerprintTickRates covers (analytics.LiveFingerprintsByRate builds it) —
// and publishes them here, in this same transaction: a rule save must move
// the published fingerprint at EVERY rate, or a non-default-rate match's
// stamp would keep matching the pre-save row and read fresh under the old
// rules.
//
// It is one Derived op (the rule rows are re-derivable from a defaults
// seed and a re-save), unkeyed: each save's answer is read back by its
// own caller, so two saves must never coalesce into one.
func (s *Store) SetConfig(c models.AnalysisConfig, loadouts models.BuyLoadouts, fpsByRate map[float64]map[string]string) (models.AnalysisConfig, models.BuyLoadouts, error) {
	p := &setConfigPayload{c: c, loadouts: loadouts, fpsByRate: fpsByRate}
	if err := s.runOp(writeback.Derived("couldn't save the parameters", "", setConfigWrites, p, applySetConfig)); err != nil {
		return models.AnalysisConfig{}, models.BuyLoadouts{}, err
	}
	cfg, err := s.GetConfig()
	if err != nil {
		return models.AnalysisConfig{}, models.BuyLoadouts{}, err
	}
	stored, err := s.GetLoadouts()
	if err != nil {
		return models.AnalysisConfig{}, models.BuyLoadouts{}, err
	}
	return cfg, stored, nil
}

// ReplaceRoundClassifications swaps a match's round_classifications rows in
// one transaction (delete-then-insert).
func (s *Store) ReplaceRoundClassifications(matchID int64, rows []models.RoundClassification) error {
	const op = "couldn't save the round classifications"
	return s.replaceRows(op, "round_classifications", matchID, rows, applyReplaceRoundClassifications)
}

// applyReplaceRoundClassifications runs the table's replacement writer through its op (the Tx form
// the derivation pass runs beside its stamp).
func applyReplaceRoundClassifications(tx *sql.Tx, p replaceRowsPayload[[]models.RoundClassification]) error {
	return ReplaceRoundClassificationsTx(tx, p.matchID, p.rows)
}

// ReplaceRoundClassificationsTx is ReplaceRoundClassifications inside the caller's transaction (WriteDerivation runs it beside the stamp).
func ReplaceRoundClassificationsTx(tx *sql.Tx, matchID int64, rows []models.RoundClassification) error {
	const op = "couldn't save the round classifications"
	return replaceMatchRowsTx(tx, op, "round_classifications", "match_id, "+roundClassCols, matchID, len(rows),
		func(stmt *sql.Stmt, i int) error {
			r := rows[i]
			if _, err := stmt.Exec(matchID, r.Round, scrub(r.Label), r.Confidence, scrub(r.Explanation)); err != nil {
				return fmt.Errorf("%s: %w", op, err)
			}
			return nil
		})
}

// ReplacePlayerRounds swaps a match's player_round_stats rows in one
// transaction.
func (s *Store) ReplacePlayerRounds(matchID int64, rows []models.PlayerRoundStat) error {
	const op = "couldn't save the per-round player stats"
	return s.replaceRows(op, "player_round_stats", matchID, rows, applyReplacePlayerRounds)
}

// applyReplacePlayerRounds runs the table's replacement writer through its op (the Tx form
// the derivation pass runs beside its stamp).
func applyReplacePlayerRounds(tx *sql.Tx, p replaceRowsPayload[[]models.PlayerRoundStat]) error {
	return ReplacePlayerRoundsTx(tx, p.matchID, p.rows)
}

// ReplacePlayerRoundsTx is ReplacePlayerRounds inside the caller's transaction (WriteDerivation runs it beside the stamp).
func ReplacePlayerRoundsTx(tx *sql.Tx, matchID int64, rows []models.PlayerRoundStat) error {
	const op = "couldn't save the per-round player stats"
	return replaceMatchRowsTx(tx, op, "player_round_stats", "match_id, "+playerRoundCols, matchID, len(rows),
		func(stmt *sql.Stmt, i int) error {
			r := rows[i]
			if _, err := stmt.Exec(
				matchID, r.Round, scrub(r.SteamID), scrub(r.Name),
				b2i(r.Traded), b2i(r.KAST),
				r.MoneyStart, r.Equip, r.Spent, scrub(r.Side), r.KillTier,
			); err != nil {
				return fmt.Errorf("%s: %w", op, err)
			}
			return nil
		})
}

// ReplaceKillTags swaps a match's kill tags rows in one transaction
// (seq is rewritten 0..n-1 in slice order so the PK stays dense).
func (s *Store) ReplaceKillTags(matchID int64, rows []models.KillTag) error {
	const op = "couldn't save the kill tags"
	return s.replaceRows(op, "kill_tags", matchID, rows, applyReplaceKillTags)
}

// applyReplaceKillTags runs the table's replacement writer through its op (the Tx form
// the derivation pass runs beside its stamp).
func applyReplaceKillTags(tx *sql.Tx, p replaceRowsPayload[[]models.KillTag]) error {
	return ReplaceKillTagsTx(tx, p.matchID, p.rows)
}

// ReplaceKillTagsTx is ReplaceKillTags inside the caller's transaction (WriteDerivation runs it beside the stamp).
func ReplaceKillTagsTx(tx *sql.Tx, matchID int64, rows []models.KillTag) error {
	const op = "couldn't save the kill tags"
	return replaceMatchRowsTx(tx, op, "kill_tags", "match_id, "+killTagStoreCols, matchID, len(rows),
		func(stmt *sql.Stmt, i int) error {
			r := rows[i]
			if _, err := stmt.Exec(
				matchID, i, r.Tick, r.Round, scrub(r.Kind), scrub(r.ASteam), scrub(r.AName),
				scrub(r.BSteam), scrub(r.BName), r.Distance, scrub(r.WonBy), b2i(r.Traded), scrub(r.Weapon),
			); err != nil {
				return fmt.Errorf("%s: %w", op, err)
			}
			return nil
		})
}

// ReplaceKillCredit swaps a match's kill_credit rows in one transaction. The
// seq is the kill event's events.seq (the key readers join on), NOT the slice
// index, and the rows are the one-per-live-kill output of analytics.KillCredit.
func (s *Store) ReplaceKillCredit(matchID int64, rows []models.KillCredit) error {
	const op = "couldn't save the kill credit"
	return s.replaceRows(op, "kill_credit", matchID, rows, applyReplaceKillCredit)
}

// applyReplaceKillCredit runs the table's replacement writer through its op (the Tx form
// the derivation pass runs beside its stamp).
func applyReplaceKillCredit(tx *sql.Tx, p replaceRowsPayload[[]models.KillCredit]) error {
	return ReplaceKillCreditTx(tx, p.matchID, p.rows)
}

// ReplaceKillCreditTx is ReplaceKillCredit inside the caller's transaction (WriteDerivation runs it beside the stamp).
func ReplaceKillCreditTx(tx *sql.Tx, matchID int64, rows []models.KillCredit) error {
	const op = "couldn't save the kill credit"
	return replaceMatchRowsTx(tx, op, "kill_credit", "match_id, "+killCreditCols, matchID, len(rows),
		func(stmt *sql.Stmt, i int) error {
			r := rows[i]
			if _, err := stmt.Exec(
				matchID, r.Seq, b2i(r.CountsAsKill), b2i(r.TeamKill), b2i(r.CountsAsDeath),
				b2i(r.IsLeaverSelfKill), scrub(r.AssistKind),
			); err != nil {
				return fmt.Errorf("%s: %w", op, err)
			}
			return nil
		})
}

// ReplaceEntryStreaksTx writes a match's round_entries and player_streaks rows
// (analytics.EntryStreaks) inside the caller's transaction (WriteDerivation runs
// it beside the stamp).
func ReplaceEntryStreaksTx(tx *sql.Tx, matchID int64, rounds []models.RoundEntry, players []models.PlayerStreak) error {
	const op = "couldn't save the entry streaks"
	if err := replaceMatchRowsTx(tx, op, "round_entries", "match_id, "+roundEntryCols, matchID, len(rounds),
		func(stmt *sql.Stmt, i int) error {
			r := rounds[i]
			if _, err := stmt.Exec(matchID, r.Round, scrub(r.FirstKill), scrub(r.FirstDeath)); err != nil {
				return fmt.Errorf("%s: %w", op, err)
			}
			return nil
		}); err != nil {
		return err
	}
	return replaceMatchRowsTx(tx, op, "player_streaks", "match_id, "+playerStreakCols, matchID, len(players),
		func(stmt *sql.Stmt, i int) error {
			p := players[i]
			if _, err := stmt.Exec(matchID, scrub(p.SteamID), p.EntryKills, p.EntryDeaths, p.BestStreak); err != nil {
				return fmt.Errorf("%s: %w", op, err)
			}
			return nil
		})
}

// ReplaceAliveCounts swaps a match's round_alive_counts rows in one transaction.
func (s *Store) ReplaceAliveCounts(matchID int64, rows []models.AliveCount) error {
	const op = "couldn't save the alive counts"
	return s.replaceRows(op, "round_alive_counts", matchID, rows, applyReplaceAliveCounts)
}

// applyReplaceAliveCounts runs the table's replacement writer through its op (the Tx form
// the derivation pass runs beside its stamp).
func applyReplaceAliveCounts(tx *sql.Tx, p replaceRowsPayload[[]models.AliveCount]) error {
	return ReplaceAliveCountsTx(tx, p.matchID, p.rows)
}

// ReplaceAliveCountsTx writes a match's round_alive_counts rows (analytics.AliveCounts)
// inside the caller's transaction (WriteDerivation runs it beside the stamp).
func ReplaceAliveCountsTx(tx *sql.Tx, matchID int64, rows []models.AliveCount) error {
	const op = "couldn't save the alive counts"
	return replaceMatchRowsTx(tx, op, "round_alive_counts", "match_id, "+aliveCountCols, matchID, len(rows),
		func(stmt *sql.Stmt, i int) error {
			r := rows[i]
			if _, err := stmt.Exec(matchID, r.Round, r.Tick, r.Seq, scrub(r.Side), r.Alive); err != nil {
				return fmt.Errorf("%s: %w", op, err)
			}
			return nil
		})
}

// ListAliveCounts reads a match's round_alive_counts rows (the AliveCounts
// derivation's stored output) in (round, tick, side) order — the read the
// replay analysis producer copies into the stream's alive block.
func (s *Store) ListAliveCounts(matchID int64) ([]models.AliveCount, error) {
	const op = "couldn't read the alive counts"
	rows, err := s.query(`SELECT round, tick, seq, side, alive FROM round_alive_counts WHERE match_id = ? ORDER BY round, tick, side`, matchID)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", op, err)
	}
	defer func() { _ = rows.Close() }()
	var out []models.AliveCount
	for rows.Next() {
		var r models.AliveCount
		if err := rows.Scan(&r.Round, &r.Tick, &r.Seq, &r.Side, &r.Alive); err != nil {
			return nil, fmt.Errorf("%s: %w", op, err)
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("%s: %w", op, err)
	}
	return out, nil
}

// ReplaceDamageCredit swaps a match's damage_credit rows in one transaction. The
// seq is the damage event's events.seq, and the rows are the one-per-live-damage
// output of analytics.DamageCredit.
func (s *Store) ReplaceDamageCredit(matchID int64, rows []models.DamageCredit) error {
	const op = "couldn't save the damage credit"
	return s.replaceRows(op, "damage_credit", matchID, rows, applyReplaceDamageCredit)
}

// applyReplaceDamageCredit runs the table's replacement writer through its op (the Tx form
// the derivation pass runs beside its stamp).
func applyReplaceDamageCredit(tx *sql.Tx, p replaceRowsPayload[[]models.DamageCredit]) error {
	return ReplaceDamageCreditTx(tx, p.matchID, p.rows)
}

// ReplaceDamageCreditTx is ReplaceDamageCredit inside the caller's transaction (WriteDerivation runs it beside the stamp).
func ReplaceDamageCreditTx(tx *sql.Tx, matchID int64, rows []models.DamageCredit) error {
	const op = "couldn't save the damage credit"
	return replaceMatchRowsTx(tx, op, "damage_credit", "match_id, "+damageCreditCols, matchID, len(rows),
		func(stmt *sql.Stmt, i int) error {
			r := rows[i]
			if _, err := stmt.Exec(
				matchID, r.Seq, b2i(r.Counts), b2i(r.TeamDamage), b2i(r.SelfDamage), b2i(r.Converted), r.Capped,
			); err != nil {
				return fmt.Errorf("%s: %w", op, err)
			}
			return nil
		})
}

// ReplaceClutches swaps a match's clutches rows in one transaction (the rows of
// analytics.Clutches; the key is match_id, round, steam_id, side).
func (s *Store) ReplaceClutches(matchID int64, rows []models.ClutchRecord) error {
	const op = "couldn't save the clutches"
	return s.replaceRows(op, "clutches", matchID, rows, applyReplaceClutches)
}

// applyReplaceClutches runs the table's replacement writer through its op (the Tx form
// the derivation pass runs beside its stamp).
func applyReplaceClutches(tx *sql.Tx, p replaceRowsPayload[[]models.ClutchRecord]) error {
	return ReplaceClutchesTx(tx, p.matchID, p.rows)
}

// ReplaceClutchesTx is ReplaceClutches inside the caller's transaction (WriteDerivation runs it beside the stamp).
func ReplaceClutchesTx(tx *sql.Tx, matchID int64, rows []models.ClutchRecord) error {
	const op = "couldn't save the clutches"
	return replaceMatchRowsTx(tx, op, "clutches", "match_id, "+clutchCols, matchID, len(rows),
		func(stmt *sql.Stmt, i int) error {
			r := rows[i]
			if _, err := stmt.Exec(
				matchID, r.Round, r.SteamID, r.Side, r.Size, r.StartTick, r.EndTick, scrub(r.How),
				b2i(r.Won), r.Equip, scrub(r.BombState), scrub(r.KillTicks), scrub(r.Name),
			); err != nil {
				return fmt.Errorf("%s: %w", op, err)
			}
			return nil
		})
}

// ReplaceUtility swaps a match's utility_events rows in one transaction
// (seq rewritten 0..n-1 in slice order).
func (s *Store) ReplaceUtility(matchID int64, rows []models.UtilityEvent) error {
	const op = "couldn't save the utility events"
	return s.replaceRows(op, "utility_events", matchID, rows, applyReplaceUtility)
}

// applyReplaceUtility runs the table's replacement writer through its op (the Tx form
// the derivation pass runs beside its stamp).
func applyReplaceUtility(tx *sql.Tx, p replaceRowsPayload[[]models.UtilityEvent]) error {
	return ReplaceUtilityTx(tx, p.matchID, p.rows)
}

// ReplaceUtilityTx is ReplaceUtility inside the caller's transaction (WriteDerivation runs it beside the stamp).
func ReplaceUtilityTx(tx *sql.Tx, matchID int64, rows []models.UtilityEvent) error {
	const op = "couldn't save the utility events"
	return replaceMatchRowsTx(tx, op, "utility_events", "match_id, "+utilityCols, matchID, len(rows),
		func(stmt *sql.Stmt, i int) error {
			r := rows[i]
			if _, err := stmt.Exec(
				matchID, i, r.Tick, r.ThrowTick, r.Round, scrub(r.Thrower), scrub(r.ThrowerName), scrub(r.Kind),
				nvl(r.ThrowX), nvl(r.ThrowY), nvl(r.DetX), nvl(r.DetY), r.Damage, r.FlashMs,
				scrub(r.Affected), scrub(r.Site), scrub(r.TrajectoryRef),
			); err != nil {
				return fmt.Errorf("%s: %w", op, err)
			}
			return nil
		})
}

// TradeCounts is one player's match_trade_opps row (schema.sql documents
// each count): opportunities, attempts, traded deaths and the deaths with a
// teammate alive. Forced is the PROVENANCE subset of Opps: the opportunities
// synthesized for a window success the radius model did not credit (owner,
// 2026-12-06) — Opps already includes it, so every denominator reads
// match_trade_opps unchanged and the forced subset is stored beside it in
// match_trade_forced_opps.
type TradeCounts struct {
	Opps       int
	Attempts   int
	Traded     int
	MateDeaths int
	Forced     int
}

// ReplaceTradeOpps swaps a match's match_trade_opps rows, beside them the
// match's match_trade_forced_opps rows (the forced subset of opps — see
// TradeCounts.Forced), and the match's trade_kill_tags rows (the trade kill
// rows of the same pass, trades — sorted by the caller), ALL in ONE
// transaction: delete-then-insert per table, so a recompute under a smaller
// distance leaves no stale count and no table can disagree with the others.
// Rows are SPARSE: a steam ID whose
// counts are all ≤ 0 writes no row (reads treat absence as 0 — the same
// rule as a missing player_stats row), and a match with nothing to count
// ends up with no rows at all; the forced table is sparser still (only a
// forced opportunity writes a row).
//
// CONTRACT: the counts and trades arrive pre-derived from analytics.ComputeContextProgress
// — the ONE writer (tradeOppCounts), which applies cfg.TradeOppDistance, the
// trade window and the forced-opportunity rule at analyze time (see AGENTS.md
// "Analysis-rule derived values": every rules-derived value is stored at
// analyze time; read-time thresholding is forbidden). This writer applies no
// rule of its own; all three tables derive from the SAME pass, so one run
// cannot disagree with itself. The single transaction means a failed pass
// commits none of them; the pass never stamps (compute.go's RULE STAMP
// note), so the match stays behind and the next run rewrites them.
//
// The forced count lives in its own TABLE on purpose: a new column on
// match_trade_opps would not reach an existing database (the baseline
// schema only CREATEs — pre-release policy: wipe + re-import), while a new
// table reaches every database through CREATE IF NOT EXISTS.
// tradeOppsPayload is ReplaceTradeOpps's op payload: the per-player
// counts and the credited trade rows the writer replaces together.
type tradeOppsPayload struct {
	matchID int64
	counts  map[string]TradeCounts
	trades  []models.KillTag
}

// applyReplaceTradeOpps runs the trade-opportunity writer through its op.
func applyReplaceTradeOpps(tx *sql.Tx, p *tradeOppsPayload) error {
	return ReplaceTradeOppsTx(tx, p.matchID, p.counts, p.trades)
}

// tradeOppsWrites is ReplaceTradeOpps's table set: the three tables the
// writer replaces (the counts, their forced provenance and the trade
// tags) plus the freshness marks it makes beside them.
var tradeOppsWrites = append([]string{
	"match_trade_opps", "match_trade_forced_opps", "trade_kill_tags",
}, metricMarkTables...)

func (s *Store) ReplaceTradeOpps(matchID int64, counts map[string]TradeCounts, trades []models.KillTag) error {
	const op = "couldn't save the trade opportunities"
	p := &tradeOppsPayload{matchID: matchID, counts: counts, trades: trades}
	// Keyed by (match, writer): the writer replaces all three tables for
	// the match wholesale, so the newest pending write supersedes.
	return s.runOp(writeback.Derived(op, fmt.Sprintf("%d:trade-opps", matchID), tradeOppsWrites, p, applyReplaceTradeOpps))
}

// ReplaceTradeOppsTx is ReplaceTradeOpps inside the caller's transaction
// (WriteDerivation runs it beside the derivation stamp).
func ReplaceTradeOppsTx(tx *sql.Tx, matchID int64, counts map[string]TradeCounts, trades []models.KillTag) error {
	const op = "couldn't save the trade opportunities"
	keys := make([]string, 0, len(counts))
	for sid, c := range counts {
		if c.Opps > 0 || c.Attempts > 0 || c.Traded > 0 || c.MateDeaths > 0 {
			keys = append(keys, sid)
		}
	}
	sort.Strings(keys) // deterministic insert order (row errors name no index, but reproducibility is free)
	if err := replaceMatchRowsIn(tx, op, "match_trade_opps", "match_id, "+matchTradeOppsCols, matchID, len(keys),
		func(stmt *sql.Stmt, i int) error {
			sid := keys[i]
			c := counts[sid]
			if _, err := stmt.Exec(matchID, scrub(sid), c.Opps, c.Attempts, c.Traded, c.MateDeaths); err != nil {
				return fmt.Errorf("%s: %w", op, err)
			}
			return nil
		}); err != nil {
		return err
	}
	forcedKeys := make([]string, 0, len(counts))
	for sid, c := range counts {
		if c.Forced > 0 {
			forcedKeys = append(forcedKeys, sid)
		}
	}
	sort.Strings(forcedKeys)
	if err := replaceMatchRowsIn(tx, op, "match_trade_forced_opps", "match_id, "+matchTradeForcedOppsCols, matchID, len(forcedKeys),
		func(stmt *sql.Stmt, i int) error {
			sid := forcedKeys[i]
			if _, err := stmt.Exec(matchID, scrub(sid), counts[sid].Forced); err != nil {
				return fmt.Errorf("%s: %w", op, err)
			}
			return nil
		}); err != nil {
		return err
	}
	if err := replaceMatchRowsIn(tx, op, "trade_kill_tags", "match_id, "+tradeKillTagCols, matchID, len(trades),
		func(stmt *sql.Stmt, i int) error {
			r := trades[i]
			if _, err := stmt.Exec(
				matchID, i, r.Tick, r.Round, scrub(r.ASteam), scrub(r.AName),
				scrub(r.BSteam), scrub(r.BName), r.Distance, scrub(r.WonBy),
			); err != nil {
				return fmt.Errorf("%s: %w", op, err)
			}
			return nil
		}); err != nil {
		return err
	}
	players, err := playerIDsOf(tx, []int64{matchID})
	if err != nil {
		return fmt.Errorf("%s: %w", op, err)
	}
	if err := markMatchWritesBehind(tx, matchID, []string{"match_trade_opps", "match_trade_forced_opps", "trade_kill_tags"}, players); err != nil {
		return fmt.Errorf("%s: %w", op, err)
	}
	return nil
}

// ReplaceRoundSideClasses swaps a match's round_side_classes rows in one
// transaction (canonical replaceMatchRows — delete-then-insert, so a
// recompute under new thresholds leaves no stale class behind). Rows are
// the per-(round, side) eco classes; a match with no counted rounds
// ends up with no rows at all.
//
// CONTRACT: the classes arrive pre-derived from analytics.ComputeContextProgress — the
// ONE writer, which applies cfg.Buy — the four side-specific team
// thresholds, selected by the round's side — at analyze time
// (see AGENTS.md "Analysis-rule derived values": every rules-derived
// value is stored at analyze time; read-time thresholding is forbidden).
// This writer applies no rule of its own. Like the neighboring Replace*
// functions, each table's transaction commits INDEPENDENTLY: a failed
// pass may have already committed this table, or failed here while
// earlier replaces committed — no cross-table rollback is attempted; the
// pass never stamps (compute.go's RULE STAMP note), so the match stays
// behind and the next run rewrites every table.
func (s *Store) ReplaceRoundSideClasses(matchID int64, rows []models.RoundSideClass) error {
	const op = "couldn't save the round eco classes"
	return s.replaceRows(op, "round_side_classes", matchID, rows, applyReplaceRoundSideClasses)
}

// applyReplaceRoundSideClasses runs the table's replacement writer through its op (the Tx form
// the derivation pass runs beside its stamp).
func applyReplaceRoundSideClasses(tx *sql.Tx, p replaceRowsPayload[[]models.RoundSideClass]) error {
	return ReplaceRoundSideClassesTx(tx, p.matchID, p.rows)
}

// ReplaceRoundSideClassesTx is ReplaceRoundSideClasses inside the caller's transaction (WriteDerivation runs it beside the stamp).
func ReplaceRoundSideClassesTx(tx *sql.Tx, matchID int64, rows []models.RoundSideClass) error {
	const op = "couldn't save the round eco classes"
	return replaceMatchRowsTx(tx, op, "round_side_classes", "match_id, "+roundSideClassCols, matchID, len(rows),
		func(stmt *sql.Stmt, i int) error {
			r := rows[i]
			// verdict is stored NULL when unknown ('' in the model).
			var verdict any
			if r.Verdict != "" {
				verdict = r.Verdict
			}
			if _, err := stmt.Exec(matchID, r.Round, scrub(r.Side), scrub(r.Class), scrub(r.Why), scrub(r.Team), verdict, scrub(r.BuyGroup)); err != nil {
				return fmt.Errorf("%s: %w", op, err)
			}
			return nil
		})
}

// ReplaceRoundLossBonus swaps a match's round_loss_bonus rows in one
// transaction (canonical replaceMatchRows). The rows are derived by
// analytics.LossBonus at analyze time; this writer applies no rule.
func (s *Store) ReplaceRoundLossBonus(matchID int64, rows []models.RoundLossBonus) error {
	const op = "couldn't save the loss bonus"
	return s.replaceRows(op, "round_loss_bonus", matchID, rows, applyReplaceRoundLossBonus)
}

// applyReplaceRoundLossBonus runs the table's replacement writer through its op (the Tx form
// the derivation pass runs beside its stamp).
func applyReplaceRoundLossBonus(tx *sql.Tx, p replaceRowsPayload[[]models.RoundLossBonus]) error {
	return ReplaceRoundLossBonusTx(tx, p.matchID, p.rows)
}

// ReplaceRoundLossBonusTx is ReplaceRoundLossBonus inside the caller's
// transaction (WriteDerivation runs it beside the LossBonus stamp).
func ReplaceRoundLossBonusTx(tx *sql.Tx, matchID int64, rows []models.RoundLossBonus) error {
	const op = "couldn't save the loss bonus"
	return replaceMatchRowsTx(tx, op, "round_loss_bonus", "match_id, "+roundLossBonusCols, matchID, len(rows),
		func(stmt *sql.Stmt, i int) error {
			r := rows[i]
			if _, err := stmt.Exec(matchID, r.Round, scrub(r.Side), r.LossCount, r.LossBonus); err != nil {
				return fmt.Errorf("%s: %w", op, err)
			}
			return nil
		})
}

// ReplaceRoundFreePistols swaps a match's round_free_pistols rows in one
// transaction (canonical replaceMatchRows). The rows are derived by
// analytics.FreePistols at analyze time; this writer applies no rule.
func (s *Store) ReplaceRoundFreePistols(matchID int64, rows []models.RoundFreePistols) error {
	const op = "couldn't save the free pistols"
	return s.replaceRows(op, "round_free_pistols", matchID, rows, applyReplaceRoundFreePistols)
}

// applyReplaceRoundFreePistols runs the table's replacement writer through its op (the Tx form
// the derivation pass runs beside its stamp).
func applyReplaceRoundFreePistols(tx *sql.Tx, p replaceRowsPayload[[]models.RoundFreePistols]) error {
	return ReplaceRoundFreePistolsTx(tx, p.matchID, p.rows)
}

// ReplaceRoundFreePistolsTx is ReplaceRoundFreePistols inside the caller's
// transaction (WriteDerivation runs it beside the FreePistols stamp).
func ReplaceRoundFreePistolsTx(tx *sql.Tx, matchID int64, rows []models.RoundFreePistols) error {
	const op = "couldn't save the free pistols"
	return replaceMatchRowsTx(tx, op, "round_free_pistols", "match_id, "+roundFreePistolsCols, matchID, len(rows),
		func(stmt *sql.Stmt, i int) error {
			r := rows[i]
			if _, err := stmt.Exec(matchID, r.Round, scrub(r.Side), r.Value); err != nil {
				return fmt.Errorf("%s: %w", op, err)
			}
			return nil
		})
}

// GetRoundFreezeGear returns one match's freeze-end loadouts, one row per
// item type per player per round (round_player_freeze_gear), in round, steam
// id, item order. OriginalOwner is ” where the demo recorded none.
func (s *Store) GetRoundFreezeGear(matchID int64) ([]models.FreezeGearItem, error) {
	rows, err := s.query(
		`SELECT round, steam_id, item, qty, original_owner FROM round_player_freeze_gear
		 WHERE match_id = ? ORDER BY round ASC, steam_id ASC, item ASC`, matchID,
	)
	if err != nil {
		return nil, fmt.Errorf("couldn't load the freeze-end gear: %w", err)
	}
	defer rows.Close()
	var out []models.FreezeGearItem
	for rows.Next() {
		var g models.FreezeGearItem
		if err := rows.Scan(&g.Round, &g.SteamID, &g.Item, &g.Qty, &g.OriginalOwner); err != nil {
			return nil, fmt.Errorf("couldn't load the freeze-end gear: %w", err)
		}
		out = append(out, g)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("couldn't load the freeze-end gear: %w", err)
	}
	return out, nil
}

// GetRoundClasses returns a match's stored classifications by round ASC,
// with the behind flag: true while this read's analysis tables
// (round_classifications) are not current for the match, so its rows may
// lag the current rules. The flag is INFORMATIONAL — a read never refuses
// on it (report refusal is the render path's job); it reaches the frontend
// as the second tuple element ([rows, behind]).
func (s *Store) GetRoundClasses(matchID int64) ([]models.RoundClassification, bool, error) {
	behind, err := s.AnalysisPending([]string{"round_classifications"}, RawScope{MatchID: matchID})
	if err != nil {
		return nil, false, err
	}
	rows, err := s.query(
		`SELECT `+roundClassCols+`
		 FROM round_classifications WHERE match_id = ? ORDER BY round ASC`, matchID,
	)
	if err != nil {
		return nil, false, fmt.Errorf("couldn't load the round classes: %w", err)
	}
	defer rows.Close()
	var out []models.RoundClassification
	for rows.Next() {
		var r models.RoundClassification
		r.MatchID = matchID
		if err := rows.Scan(&r.Round, &r.Label, &r.Confidence, &r.Explanation); err != nil {
			return nil, false, fmt.Errorf("couldn't load the round classes: %w", err)
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, false, fmt.Errorf("couldn't load the round classes: %w", err)
	}
	return out, behind, nil
}

// GetKillTags returns a match's kill tags (kind "" = all kinds),
// ordered by seq. Each tag carries the zones of its killer and
// victim: the kill's event row (the join the seeded opening-weapon metric
// uses) with one LEFT JOIN per zone role over that event's seq. A kill
// whose event row is missing reads NULL → the empty zone, and MAX folds a
// multiply-matched event back to ONE row per tag ((match_id, seq) is the
// tag's key).
//
// The statement reads the stored linkages only (event_zones). A zone-set write
// deletes the map's ZoneLinks stamps (zoneSetChanged), so a stale linkage
// reads behind through the metric gate and the recompute batch re-links it;
// this read never writes. The statement itself resolves no position; the
// linkage is data and analytics owns the resolution.
//
// The behind flag covers this read's two analysis tables (kill_tags and
// trade_kill_tags): true while they are not current for the match, so the
// tags may lag the current rules. INFORMATIONAL only — the read never
// refuses on it; it reaches the frontend as the second tuple element.
func (s *Store) GetKillTags(matchID int64, kind string) ([]models.KillTag, bool, error) {
	behind, err := s.AnalysisPending([]string{"kill_tags", "trade_kill_tags"}, RawScope{MatchID: matchID})
	if err != nil {
		return nil, false, err
	}
	// The pinned killTagCols list, qualified for the joins (the const itself
	// stays the one column-list spelling; "match_id", "tick", "kind" and
	// "seq" exist on every joined table).
	// The kill tags are two tables with ONE producer each: kill_tags (KillTags'
	// opening / traded / untraded rows) and trade_kill_tags (TradeOpps' trade
	// rows, read here as kind 'trade'). The union is ordered as the one pass
	// always ordered them: round, tick, kind rank (opening, trade, traded,
	// untraded), then each table's own seq (its insert order).
	cols := "k." + strings.ReplaceAll(killTagCols, ", ", ", k.")
	var branches []string
	var args []any
	k := scrub(kind)
	if k == "" || k != "trade" {
		b := `SELECT match_id, ` + killTagCols + ` FROM kill_tags WHERE match_id = ?`
		args = append(args, matchID)
		if k != "" {
			b += ` AND kind = ?`
			args = append(args, k)
		}
		branches = append(branches, b)
	}
	if k == "" || k == "trade" {
		branches = append(branches, `SELECT match_id, seq, tick, round, 'trade' AS kind, a_steam, a_name, b_steam, b_name, distance, won_by FROM trade_kill_tags WHERE match_id = ?`)
		args = append(args, matchID)
	}
	q := `SELECT ` + cols + `,
		COALESCE(MAX(az.zone), '') AS killer_zone,
		COALESCE(MAX(vz.zone), '') AS victim_zone
		FROM (` + strings.Join(branches, ` UNION ALL `) + `) k
		LEFT JOIN events e ON e.match_id = k.match_id AND e.tick = k.tick
			AND e.attacker = k.a_steam AND e.victim = k.b_steam AND e.kind = 'kill'
		LEFT JOIN event_zones az ON az.match_id = e.match_id AND az.src = 'event'
			AND az.seq = e.seq AND az.role = 'attacker'
		LEFT JOIN event_zones vz ON vz.match_id = e.match_id AND vz.src = 'event'
			AND vz.seq = e.seq AND vz.role = 'victim'
		GROUP BY k.kind, k.seq
		ORDER BY k.round ASC, k.tick ASC,
			CASE k.kind WHEN 'opening' THEN 0 WHEN 'trade' THEN 1 WHEN 'traded' THEN 2 WHEN 'untraded' THEN 3 ELSE 0 END ASC,
			k.seq ASC`
	rows, err := s.query(q, args...)
	if err != nil {
		return nil, false, fmt.Errorf("couldn't load the kill tags: %w", err)
	}
	defer rows.Close()
	var out []models.KillTag
	for rows.Next() {
		var r models.KillTag
		r.MatchID = matchID
		if err := rows.Scan(&r.Seq, &r.Tick, &r.Round, &r.Kind, &r.ASteam, &r.AName, &r.BSteam, &r.BName, &r.Distance, &r.WonBy, &r.KillerZone, &r.VictimZone); err != nil {
			return nil, false, fmt.Errorf("couldn't load the kill tags: %w", err)
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, false, fmt.Errorf("couldn't load the kill tags: %w", err)
	}
	return out, behind, nil
}

// GetUtility returns a match's per-grenade rows, ordered by seq, with the
// behind flag: true while this read's analysis table (utility_events) is not
// current for the match, so the rows may lag the current rules.
// INFORMATIONAL only — the read never refuses on it; it reaches the frontend
// as the second tuple element.
func (s *Store) GetUtility(matchID int64) ([]models.UtilityEvent, bool, error) {
	behind, err := s.AnalysisPending([]string{"utility_events"}, RawScope{MatchID: matchID})
	if err != nil {
		return nil, false, err
	}
	rows, err := s.query(
		`SELECT `+utilityCols+`
		 FROM utility_events WHERE match_id = ? ORDER BY seq ASC`, matchID,
	)
	if err != nil {
		return nil, false, fmt.Errorf("couldn't load the utility: %w", err)
	}
	defer rows.Close()
	var out []models.UtilityEvent
	for rows.Next() {
		var r models.UtilityEvent
		r.MatchID = matchID
		var throwX, throwY, detX, detY sql.NullFloat64
		if err := rows.Scan(
			&r.Seq, &r.Tick, &r.ThrowTick, &r.Round, &r.Thrower, &r.ThrowerName, &r.Kind,
			&throwX, &throwY, &detX, &detY,
			&r.Damage, &r.FlashMs, &r.Affected, &r.Site, &r.TrajectoryRef,
		); err != nil {
			return nil, false, fmt.Errorf("couldn't load the utility: %w", err)
		}
		r.ThrowX, r.ThrowY = nullFloat(throwX), nullFloat(throwY)
		r.DetX, r.DetY = nullFloat(detX), nullFloat(detY)
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, false, fmt.Errorf("couldn't load the utility: %w", err)
	}
	return out, behind, nil
}

// GetEconomy returns the per-round economy view: rounds ⋈ round_economy ⋈
// round_classifications ⋈ round_side_classes, LEFT JOINed to the stored
// round_free_pistols and round_loss_bonus rows — the loss bonus in
// particular is a STORED value (the LossBonus derivation's rows), not a
// read-time reconstruction. Every stored round is counted play — the
// extractor discards knife/warmup rounds at ingest (extract.agg.roundStart),
// so the counted-rounds predicate that used to sit in this query's WHERE
// (`warmup = 0 AND pregame = 0`) is dead and went away with the columns
// (the Go twin is analytics.CountedRounds, now a documented identity).
//
// READ CONTRACT (AGENTS.md "Analysis-rule derived values"): the per-side
// ClassCT/ClassT/ClassWhy* fields are the STORED round_side_classes rows,
// fetched verbatim — a match with no stored rows (never analyzed, or
// analyzed before this table existed) reads ""/"" for both sides, which
// the UI renders as its honest "unknown" chip; this function never
// re-classifies (the retired read-time fill lived in analytics.EconomyRows
// and survives only as the reference oracle in internal/analytics' eco
// equivalence test). PistolRound derives from the STORED round label
// (round_classifications.label = "pistol") — the same label the round
// chips render, so the two can never disagree; it is a stored fact, not a
// rule re-derivation. LossBonusCT/T are round_loss_bonus.loss_bonus (the
// LossBonus derivation's stored level, analytics.LossBonus); nil when the
// side has no stored row. SpentCT/
// SpentT carry round_economy.spent — the side's real per-round buy spend
// (sum of the players' cumulative money-spent deltas between freeze-time
// ends, see extract.agg.freezeEnd). FreePistolCT/FreePistolT carry
// round_free_pistols.value — the side's held free spawn-issued
// default-pistol value at the same freeze end (CS2.md "Free spawn-issued
// default pistol"). It is stored, NOT subtracted anywhere: the chart's
// net worth is Equip* + Money* (frontend lib/econ.js, pinned by
// lib/econ.test.js) and can therefore never fall below the equipment
// value — subtracting the granted pistols dropped it below equipment
// value on every side holding less cash than the pistols it still had.
//
// The behind flag covers this read's two ANALYSIS tables
// (round_classifications and round_side_classes — rounds and round_economy
// are ingest facts, which never gate): true while they are not current for
// the match, so the classes may lag the current rules. INFORMATIONAL only —
// the read never refuses on it; it reaches the frontend as the second tuple
// element.
func (s *Store) GetEconomy(matchID int64) ([]models.EconomyRow, bool, error) {
	behind, err := s.AnalysisPending([]string{"round_classifications", "round_side_classes", "round_loss_bonus", "round_free_pistols"}, RawScope{MatchID: matchID})
	if err != nil {
		return nil, false, err
	}
	rows, err := s.query(
		`SELECT r.number, r.winner, r.equip_ct, r.equip_t,
			COALESCE(ct.money_sampled_sum, 0), COALESCE(t.money_sampled_sum, 0),
			COALESCE(ct.spent, 0), COALESCE(t.spent, 0),
			COALESCE(fpct.value, 0), COALESCE(fpt.value, 0),
			COALESCE(rc.label, ''), COALESCE(rc.explanation, ''),
			COALESCE(rsct.class, ''), COALESCE(rsct.why, ''),
			COALESCE(rst.class, ''), COALESCE(rst.why, ''),
			lbct.loss_bonus, lbt.loss_bonus,
			CASE WHEN ct.match_id IS NULL THEN NULL ELSE ct.equip_value + ct.money_sampled_sum END,
			CASE WHEN t.match_id IS NULL THEN NULL ELSE t.equip_value + t.money_sampled_sum END,
			r.money_reset
		 FROM rounds r
		 LEFT JOIN round_economy ct ON ct.match_id = r.match_id AND ct.round = r.number AND ct.side = 'ct'
		 LEFT JOIN round_economy t ON t.match_id = r.match_id AND t.round = r.number AND t.side = 't'
		 LEFT JOIN round_free_pistols fpct ON fpct.match_id = r.match_id AND fpct.round = r.number AND fpct.side = 'ct'
		 LEFT JOIN round_free_pistols fpt ON fpt.match_id = r.match_id AND fpt.round = r.number AND fpt.side = 't'
		 LEFT JOIN round_loss_bonus lbct ON lbct.match_id = r.match_id AND lbct.round = r.number AND lbct.side = 'ct'
		 LEFT JOIN round_loss_bonus lbt ON lbt.match_id = r.match_id AND lbt.round = r.number AND lbt.side = 't'
		 LEFT JOIN round_classifications rc ON rc.match_id = r.match_id AND rc.round = r.number
		 LEFT JOIN round_side_classes rsct ON rsct.match_id = r.match_id AND rsct.round = r.number AND rsct.side = 'ct'
		 LEFT JOIN round_side_classes rst ON rst.match_id = r.match_id AND rst.round = r.number AND rst.side = 't'
		 WHERE r.match_id = ?
		 ORDER BY r.number ASC`, matchID,
	)
	if err != nil {
		return nil, false, fmt.Errorf("couldn't load the economy: %w", err)
	}
	defer rows.Close()
	var out []models.EconomyRow
	for rows.Next() {
		var r models.EconomyRow
		if err := rows.Scan(&r.Round, &r.Winner, &r.EquipCT, &r.EquipT,
			&r.MoneyCT, &r.MoneyT, &r.SpentCT, &r.SpentT, &r.FreePistolCT, &r.FreePistolT,
			&r.Label, &r.Explanation,
			&r.ClassCT, &r.ClassWhyCT, &r.ClassT, &r.ClassWhyT,
			&r.LossBonusCT, &r.LossBonusT,
			&r.NetWorthCT, &r.NetWorthT, &r.MoneyReset); err != nil {
			return nil, false, fmt.Errorf("couldn't load the economy: %w", err)
		}
		r.PistolRound = r.Label == "pistol"
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, false, fmt.Errorf("couldn't load the economy: %w", err)
	}
	// Outcome flags. The loss bonus, the net worth and the money-era flag are stored
	// (round_loss_bonus, round_economy, rounds.money_reset); nothing is re-derived here.
	for i := range out {
		r := &out[i]
		r.WonCT = r.Winner == "ct"
		r.WonT = r.Winner == "t"
	}
	return out, behind, nil
}

// GetPlayerRefs returns one match's participants (identity + final side +
// the bot flag). Deliberately UNFILTERED: the analytics pass needs every
// participant's rows and the replay roster needs bots WITH IsBot — the
// exclusion rule applies to roster/aggregate listings (humanOnly in
// queries.go), never to this identity read.
func (s *Store) GetPlayerRefs(matchID int64) ([]models.PlayerRef, error) {
	rows, err := s.query(
		`SELECT steam_id, name, side, is_bot FROM players WHERE match_id = ? ORDER BY name ASC`, matchID,
	)
	if err != nil {
		return nil, fmt.Errorf("couldn't load the players: %w", err)
	}
	defer rows.Close()
	var out []models.PlayerRef
	for rows.Next() {
		var r models.PlayerRef
		if err := rows.Scan(&r.SteamID, &r.Name, &r.Side, &r.IsBot); err != nil {
			return nil, fmt.Errorf("couldn't load the players: %w", err)
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("couldn't load the players: %w", err)
	}
	return out, nil
}

// GetMatchRoster returns one match's human roster in the frontend's
// SQL_ROSTER order: the players with a player_stats row, by NAME — identity,
// never a statistic. The roster's default display order (kills, then name) is
// drawn by the consumer that lists it from the stored match_kills metric (the
// Match dump's buildMatchSections, the same rule MatchRosters.svelte applies
// over SQL_ROSTER): a count computed at read time is a statistic, and counts
// are metrics (owner ruling, 2026-12-14). Bots are excluded, as the views
// exclude them. Side is the final side (” unknown).
func (s *Store) GetMatchRoster(matchID int64) ([]models.PlayerRef, error) {
	rows, err := s.query(
		`SELECT ps.steam_id, p.name, p.side, p.is_bot FROM player_stats ps
		 JOIN players p ON p.match_id = ps.match_id AND p.steam_id = ps.steam_id
		 WHERE ps.match_id = ? AND p.is_bot = 0
		 ORDER BY p.name ASC`,
		matchID,
	)
	if err != nil {
		return nil, fmt.Errorf("couldn't load the roster: %w", err)
	}
	defer rows.Close()
	var out []models.PlayerRef
	for rows.Next() {
		var r models.PlayerRef
		if err := rows.Scan(&r.SteamID, &r.Name, &r.Side, &r.IsBot); err != nil {
			return nil, fmt.Errorf("couldn't load the roster: %w", err)
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("couldn't load the roster: %w", err)
	}
	return out, nil
}

// GetRoundEconomyViews returns the raw per-side economy samples for one
// match (round ASC, side). The SELECT is hand-listed rather than
// roundEconomyCols on purpose: the analytics view stops at the v1 fields
// (models.RoundEconomyView) while the table also carries `spent` and
// the free pistol value lives in round_free_pistols (roundEconomyCols is the writer's list) — widen the
// view type first if the classification pass ever needs them.
func (s *Store) GetRoundEconomyViews(matchID int64) ([]models.RoundEconomyView, error) {
	rows, err := s.query(
		`SELECT round, side, equip_value, money_sampled_sum, money_samples
		 FROM round_economy WHERE match_id = ? ORDER BY round ASC, side ASC`, matchID,
	)
	if err != nil {
		return nil, fmt.Errorf("couldn't load the economy: %w", err)
	}
	defer rows.Close()
	var out []models.RoundEconomyView
	for rows.Next() {
		var r models.RoundEconomyView
		if err := rows.Scan(&r.Round, &r.Side, &r.EquipValue, &r.MoneySampledSum, &r.MoneySamples); err != nil {
			return nil, fmt.Errorf("couldn't load the economy: %w", err)
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("couldn't load the economy: %w", err)
	}
	return out, nil
}

// GetRoundInfos returns one match's rounds as analytics RoundInfos.
// Every stored round is counted play (knife/warmup rounds are discarded
// at ingest), so callers no longer filter — the read is the whole set in
// number order.
func (s *Store) GetRoundInfos(matchID int64) ([]models.RoundInfo, error) {
	rows, err := s.query(
		`SELECT number, winner, start_tick, end_tick, freeze_end_tick, equip_ct, equip_t
		 FROM rounds WHERE match_id = ? ORDER BY number ASC`, matchID,
	)
	if err != nil {
		return nil, fmt.Errorf("couldn't load the rounds: %w", err)
	}
	defer rows.Close()
	var out []models.RoundInfo
	for rows.Next() {
		var r models.RoundInfo
		if err := rows.Scan(&r.Number, &r.Winner, &r.StartTick, &r.EndTick, &r.FreezeEndTick, &r.EquipCT, &r.EquipT); err != nil {
			return nil, fmt.Errorf("couldn't load the rounds: %w", err)
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("couldn't load the rounds: %w", err)
	}
	return out, nil
}

// GetRoundFreezeEquip returns one match's freeze-end per-player equipment
// values, keyed round → side → the players' values (the Hero
// classification input: how many players on a side reached the per-player
// full-buy threshold). A round or side with no rows is absent — the
// caller then counts zero qualifying players there and never invents a
// value (a match imported before the table existed simply has no rows).
func (s *Store) GetRoundFreezeEquip(matchID int64) (map[int]map[string][]int, error) {
	rows, err := s.query(
		`SELECT round, side, equip FROM round_player_freeze_equip
		 WHERE match_id = ? ORDER BY round ASC, side ASC, equip ASC`, matchID,
	)
	if err != nil {
		return nil, fmt.Errorf("couldn't load the freeze-end equipment: %w", err)
	}
	defer rows.Close()
	out := map[int]map[string][]int{}
	for rows.Next() {
		var (
			round int
			side  string
			equip int
		)
		if err := rows.Scan(&round, &side, &equip); err != nil {
			return nil, fmt.Errorf("couldn't load the freeze-end equipment: %w", err)
		}
		m := out[round]
		if m == nil {
			m = map[string][]int{}
			out[round] = m
		}
		m[side] = append(m[side], equip)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("couldn't load the freeze-end equipment: %w", err)
	}
	return out, nil
}

// GetRoundPlayerSides returns the extractor's per-round side samples as
// round → steamID → side (round ASC). Empty map when the match has no
// stored samples (e.g. an import that failed before they were written) —
// callers treat a missing sample as an unknown side (no guess).
func (s *Store) GetRoundPlayerSides(matchID int64) (map[int]map[string]string, error) {
	rows, err := s.query(
		`SELECT round, steam_id, side FROM round_player_sides
		 WHERE match_id = ? ORDER BY round ASC, steam_id ASC`, matchID,
	)
	if err != nil {
		return nil, fmt.Errorf("couldn't load the round sides: %w", err)
	}
	defer rows.Close()
	out := map[int]map[string]string{}
	for rows.Next() {
		var (
			round int
			sid   string
			side  string
		)
		if err := rows.Scan(&round, &sid, &side); err != nil {
			return nil, fmt.Errorf("couldn't load the round sides: %w", err)
		}
		m := out[round]
		if m == nil {
			m = map[string]string{}
			out[round] = m
		}
		m[sid] = side
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("couldn't load the round sides: %w", err)
	}
	return out, nil
}

// GetRoundPlayerMoney returns the extractor's round-end per-player
// economy samples as round → steamID → row (round ASC). Empty map when
// the match has no stored samples — callers treat a missing sample as
// absence (player_round_stats' money columns keep their zero default,
// the same absence-as-zero convention as kills for rounds not played).
func (s *Store) GetRoundPlayerMoney(matchID int64) (map[int]map[string]models.RoundPlayerMoney, error) {
	rows, err := s.query(
		`SELECT round, steam_id, money_start, equip, spent FROM round_player_money
		 WHERE match_id = ? ORDER BY round ASC, steam_id ASC`, matchID,
	)
	if err != nil {
		return nil, fmt.Errorf("couldn't load the round money: %w", err)
	}
	defer rows.Close()
	out := map[int]map[string]models.RoundPlayerMoney{}
	for rows.Next() {
		var (
			round int
			sid   string
			rm    models.RoundPlayerMoney
		)
		if err := rows.Scan(&round, &sid, &rm.MoneyStart, &rm.Equip, &rm.Spent); err != nil {
			return nil, fmt.Errorf("couldn't load the round money: %w", err)
		}
		m := out[round]
		if m == nil {
			m = map[string]models.RoundPlayerMoney{}
			out[round] = m
		}
		rm.Round = round
		rm.SteamID = sid
		m[sid] = rm
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("couldn't load the round money: %w", err)
	}
	return out, nil
}

// ---- career rollup ----

// RebuildCareerFor rebuilds the career rollup for a change that touched only
// the given players (their matches were analyzed or deleted). The career
// values of every other player stay fresh; a player whose career row
// disappears in the rebuild is invalidated too. Within those players, only the
// career values of metrics whose touched set holds a match-data table are
// cleared (invalidateCareerValues).
func (s *Store) RebuildCareerFor(steamIDs []string) error {
	return s.rebuildCareer(steamIDs)
}

// rebuildCareerPayload is rebuildCareer's op payload: the players whose
// career values the rebuild clears (their matches were analyzed or
// deleted).
type rebuildCareerPayload struct {
	steamIDs []string
}

// applyRebuildCareer recomputes the whole player_career table — identity, name,
// match and win counts, all from player_stats ⋈ matches, plus the stored
// longest win streak (the ONE cross-match fold a metric cannot build from
// per-match components; owner ruling 2026-12-14, see the streak statement
// below). Full rebuild in one transaction — at the practice scale (100
// matches) this is well under the 5 s budget and it is the only writer of
// the table, so it cannot drift. Every other DERIVED career number (ADR,
// K/D, HS%, KAST%, openings, trades, clutches) is a stored metric row,
// never a column here: clearing the career metric bucket below (the same
// transaction) is what makes the sweep re-derive them from the rows this
// rebuild just refreshed.
//
// HUMANS ONLY (HumanOnly): the rollup also joins players, so a rebuild
// purges bot rows — including rows a pre-rule rebuild already wrote into
// an existing table (ListPlayers hides them in the meantime; see
// TestCareerRebuildDropsBotRowsFromExistingData). Every player_stats row
// has a players row — extract builds both from the same accumulator map
// (extract/build.go) — so the inner join drops nothing else.
//
// Layer notes — per-match rows (player_stats) vs the cross-match rollup,
// justified and deliberate, not duplication:
//
//   - wins: the SUM(CASE WHEN …) below is the SQL twin of models.WinFor
//     (the Go helper GetPlayerHistory uses for its per-match Win flag).
//   - name: the correlated subquery takes the player's LATEST name
//     (latest match by extracted_at, then id), so a rename lands on the
//     newest import — the name ListPlayers shows for the same id.
//
// Only the changed players' career values are cleared (invalidateCareerValues),
// in the same transaction as the rollup, so no crash leaves fresh-looking
// values built on the pre-rebuild rollup.
func applyRebuildCareer(tx *sql.Tx, p *rebuildCareerPayload) error {
	steamIDs := p.steamIDs
	oldIDs, err := careerSteamIDs(tx)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM player_career`); err != nil {
		return fmt.Errorf("couldn't rebuild the career: %w", err)
	}
	// Source-data axis for the stored metrics (design §4): the career
	// rollup regenerating means every PROFILE-grain metric value (the
	// match_id = 0 career bucket, all metrics) was computed over inputs
	// that just changed — clear them in the SAME transaction, so a crash
	// can never leave fresh-looking career values built from pre-rebuild
	// data. The sweep (which runs right after analyze) re-derives them:
	// absent → behind. This is input regeneration, NOT the version axis —
	// no metric's version moves here, and per-match metric rows are
	// untouched (their inputs are this match's rows, cleared through
	// childTables on reprocess instead).
	_, err = tx.Exec(
		`INSERT INTO player_career (`+playerCareerCols+`)
		SELECT ps.steam_id,
			COALESCE((SELECT p2.name FROM player_stats p2
				JOIN matches m2 ON m2.id = p2.match_id
				WHERE p2.steam_id = ps.steam_id
				ORDER BY m2.extracted_at DESC, m2.id DESC LIMIT 1), ''),
			COUNT(*),
			SUM(CASE WHEN (ps.side = 'ct' AND m.score_ct > m.score_t)
				OR (ps.side = 't' AND m.score_t > m.score_ct) THEN 1 ELSE 0 END),
			?
		FROM player_stats ps
		JOIN matches m ON m.id = ps.match_id
		JOIN players p ON p.match_id = ps.match_id AND p.steam_id = ps.steam_id
			AND `+HumanOnly("p")+`
		GROUP BY ps.steam_id`,
		time.Now(),
	)
	if err != nil {
		return fmt.Errorf("couldn't rebuild the career: %w", err)
	}
	// The streak is the rollup's ONE cross-match fold a metric cannot build
	// from per-match components (a run's boundaries live in the sequence, not
	// in any single match), so it is STORED here and the record metric reads
	// this column instead of re-running the run-length walk at read time
	// (owner ruling, 2026-12-14). It is computed with the rule
	// career_record_longest_win_streak's statement used, over the whole
	// library at once: ready matches only (readyMatchCond), the record order
	// ((patch_version = 0) ASC → patch ASC → COALESCE(extracted_at,
	// imported_at) ASC → id ASC), the stored player_stats.won flag, and NULL
	// with no wins (MAX over no rows). The players join is the rollup's own
	// (rebuildCareer inserts humans only), and a subject with no row here is
	// a subject the metric reads as NULL — the old statement's "no wins" case.
	_, err = tx.Exec(
		`WITH ord AS (
			SELECT ps.steam_id AS steam_id, ps.won AS won,
				ROW_NUMBER() OVER (PARTITION BY ps.steam_id
					ORDER BY (m.patch_version = 0), m.patch_version,
						COALESCE(m.extracted_at, m.imported_at), m.id) AS rn
			FROM player_stats ps
			JOIN matches m ON m.id = ps.match_id AND m.` + readyMatchCond + `
		), grp AS (
			SELECT steam_id, won,
				rn - ROW_NUMBER() OVER (PARTITION BY steam_id, won ORDER BY rn) AS g
			FROM ord
		), st AS (
			SELECT steam_id, COUNT(*) AS n
			FROM grp WHERE won = 1
			GROUP BY steam_id, g
		)
		UPDATE player_career
		SET longest_win_streak = (SELECT MAX(st.n) FROM st WHERE st.steam_id = player_career.steam_id)`,
	)
	if err != nil {
		return fmt.Errorf("couldn't rebuild the career: %w", err)
	}
	// Source-data axis for the stored metrics (design §4): the career values
	// of the changed players were computed over inputs that just changed.
	// They are cleared in the SAME transaction, so a crash can never leave
	// fresh-looking career values built from pre-rebuild data. The sweep
	// re-derives them: absent → behind. No metric version moves here.
	scope := steamIDs
	newIDs, err := careerSteamIDs(tx)
	if err != nil {
		return err
	}
	have := map[string]bool{}
	for _, id := range newIDs {
		have[id] = true
	}
	for _, id := range oldIDs {
		if !have[id] {
			scope = append(scope, id) // its career row is gone
		}
	}
	if err := invalidateCareerValues(tx, scope); err != nil {
		return err
	}
	return nil
}

// careerWrites is rebuildCareer's table set: the rollup it recomputes and
// the career-grain metric rows and marks it clears beside it
// (invalidateCareerValues — it moves no metric's version, only the unit
// stores and the mark axis).
var careerWrites = []string{"player_career", "metric_values", "metric_runs", "metric_mark_seq"}

// rebuildCareer runs the rollup rebuild as one Derived op: the rollup is
// recomputable from the stored rows at any time, so a pending rebuild is
// safe to lose, and it is unkeyed — each rebuild clears ITS OWN set of
// players' career values, so a newer one must never supersede an older
// one's scope.
func (s *Store) rebuildCareer(steamIDs []string) error {
	p := &rebuildCareerPayload{steamIDs: steamIDs}
	return s.runOp(writeback.Derived("rebuild career", "", careerWrites, p, applyRebuildCareer))
}

// careerSteamIDs lists the players that have a career row.
func careerSteamIDs(tx *sql.Tx) ([]string, error) {
	rows, err := tx.Query(`SELECT steam_id FROM player_career`)
	if err != nil {
		return nil, fmt.Errorf("couldn't rebuild the career: %w", err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("couldn't rebuild the career: %w", err)
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// invalidateCareerValues clears the career-grain (match_id = 0) values and run
// records a rollup change reaches. Only metrics whose touched set holds a match-data table (matchDataTables: the
// tables a match write or delete changes, the matches header included) or the
// rollup's own table (tablesProducedBy("CareerRebuild") — player_career: a
// metric that reads it directly is reached by THIS rebuild and by nothing
// else, since a rollup takes no derivation stamp and no fingerprint publish
// and player_career is no match table) are
// reached. A metric bound to
// steam_id loses only the rows and runs of the changed players (its units are
// per player, so the others stay fresh), and any other career metric (a
// library-wide raw metric, a profile sugar metric) loses its whole career
// bucket. A metric that reads none of those tables stays fresh. A metric with
// an unknown touched set (”) is reached conservatively.
func invalidateCareerValues(tx *sql.Tx, steamIDs []string) error {
	rows, err := tx.Query(`SELECT id, run_expr, touched FROM metrics WHERE id IN (
		SELECT metric_id FROM metric_values WHERE match_id = 0
		UNION SELECT metric_id FROM metric_runs WHERE match_id = 0)`)
	if err != nil {
		return fmt.Errorf("couldn't rebuild the career: %w", err)
	}
	type career struct {
		id      int64
		expr    string
		touched string
	}
	var list []career
	for rows.Next() {
		var c career
		if err := rows.Scan(&c.id, &c.expr, &c.touched); err != nil {
			rows.Close()
			return fmt.Errorf("couldn't rebuild the career: %w", err)
		}
		list = append(list, c)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return fmt.Errorf("couldn't rebuild the career: %w", err)
	}
	rows.Close()
	ph := make([]string, len(steamIDs))
	args := make([]any, len(steamIDs))
	for i, id := range steamIDs {
		ph[i] = "?"
		args[i] = scrub(id)
	}
	in := strings.Join(ph, ",")
	// The rollup's own table: reaching the metrics that read it is this
	// rebuild's job alone (see the doc comment).
	rollup := tablesProducedBy("CareerRebuild")
	for _, c := range list {
		if c.touched != "" && !touchesAnyOf(c.touched, matchDataTables()) && !touchesAnyOf(c.touched, rollup) {
			continue // reads none of the tables this rebuild moves: this metric's units stay fresh
		}
		if perPlayer(c.expr) {
			if len(steamIDs) == 0 {
				continue // no player's career changed: this metric's units stay fresh
			}
			ids := append([]any{c.id}, args...)
			if _, err := tx.Exec(`DELETE FROM metric_values WHERE metric_id = ? AND match_id = 0
				AND (subject_key IN (`+in+`) OR scope_steam_id IN (`+in+`))`, append(ids, args...)...); err != nil {
				return fmt.Errorf("couldn't rebuild the career: %w", err)
			}
			if _, err := tx.Exec(`DELETE FROM metric_runs WHERE metric_id = ? AND match_id = 0
				AND scope_steam_id IN (`+in+`)`, ids...); err != nil {
				return fmt.Errorf("couldn't rebuild the career: %w", err)
			}
			// Deleting the career's rows and runs is a mark like any other:
			// a compute of one of these units in flight must see it before
			// it stores (the mark axis, metric_mark_seq).
			if err := bumpMarkSeq(tx, c.id); err != nil {
				return err
			}
			continue
		}
		if _, err := tx.Exec(`DELETE FROM metric_values WHERE metric_id = ? AND match_id = 0`, c.id); err != nil {
			return fmt.Errorf("couldn't rebuild the career: %w", err)
		}
		if _, err := tx.Exec(`DELETE FROM metric_runs WHERE metric_id = ? AND match_id = 0`, c.id); err != nil {
			return fmt.Errorf("couldn't rebuild the career: %w", err)
		}
		if err := bumpMarkSeq(tx, c.id); err != nil {
			return err
		}
	}
	return nil
}

// perPlayer reports whether a metric's career values are units of one player:
// a raw statement bound to :steam_id and no match or round (the raw bind shapes
// rawBehind accepts for a per-player unit).
func perPlayer(expr string) bool {
	st, gerr := AnalyzeMetricSQL(expr, nil)
	if gerr != nil {
		return false
	}
	steam := false
	for _, b := range st.Binds {
		switch b {
		case ":steam_id":
			steam = true
		case ":match_id", ":round":
			return false
		}
	}
	return steam
}

// GetCareer returns one player's career rollup (ErrNotFound when absent).
// A bot's id yields ErrNotFound (HumanOnlyBySteamID): the career rollup
// is an aggregate surface, so a bot never resolves to a profile.
func (s *Store) GetCareer(steamID string) (*models.CareerRow, error) {
	var (
		c       models.CareerRow
		updated time.Time
	)
	err := s.queryRow(
		`SELECT `+playerCareerCols+`
		 FROM player_career pc WHERE pc.steam_id = ? AND `+HumanOnlyBySteamID("pc.steam_id"),
		scrub(steamID),
	).Scan(&c.SteamID, &c.Name, &c.Matches, &c.Wins, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("couldn't load the career: %w", err)
	}
	c.UpdatedAt = updated
	return &c, nil
}

// ListPlayers returns career summaries ("" = all), optionally filtered by a
// case-insensitive name/steam-id LIKE, ordered by most-recent match first.
// HUMANS ONLY (HumanOnlyBySteamID): a steam_id that is a bot in any match
// never lists — this is the Profiles list, the player picker's search
// and Library's player facet, so a bot is unselectable even on a database
// whose player_career still carries pre-rule bot rows.
//
// This read selects raw counts only: the picker's ADR
// cell reads the stored `career_adr` metric rows through the frontend's
// canonical career read, and player_career carries no derived columns
// at all (RebuildCareer's dual-write removal).
func (s *Store) ListPlayers(query string) ([]models.CareerSummary, error) {
	// MAX(extracted_at) is formatted via strftime: the scalar subquery's
	// result loses the DATETIME declared type (the driver would hand back
	// TEXT, which does not convert to time.Time on Scan).
	q := `SELECT c.steam_id, c.name, c.matches,
		strftime('%Y-%m-%dT%H:%M:%fZ', (SELECT MAX(m.extracted_at) FROM player_stats ps
			JOIN matches m ON m.id = ps.match_id
			WHERE ps.steam_id = c.steam_id)),
		c.updated_at
		FROM player_career c
		WHERE ` + HumanOnlyBySteamID("c.steam_id")
	var args []any
	if qq := scrub(query); qq != "" {
		q += ` AND (c.name LIKE ? OR c.steam_id LIKE ?)`
		like := "%" + qq + "%"
		args = append(args, like, like)
	}
	q += ` ORDER BY 4 DESC, c.steam_id ASC`
	rows, err := s.query(q, args...)
	if err != nil {
		return nil, fmt.Errorf("couldn't load the players: %w", err)
	}
	defer rows.Close()
	var out []models.CareerSummary
	for rows.Next() {
		var (
			r       models.CareerSummary
			last    sql.NullString
			updated time.Time
		)
		if err := rows.Scan(&r.SteamID, &r.Name, &r.Matches, &last, &updated); err != nil {
			return nil, fmt.Errorf("couldn't load the players: %w", err)
		}
		r.LastSeen = updated
		if last.Valid {
			if t, err := time.Parse("2006-01-02T15:04:05.000Z", last.String); err == nil {
				r.LastSeen = t
			}
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("couldn't load the players: %w", err)
	}
	return out, nil
}

// GetTrend returns a per-match metric series for one player, ordered by
// CS2 patch number — the authoritative "when this match was played" (a
// demo carries no played-at date; see CS2.md's played-at entry) — with
// import time (m.extracted_at) as the tiebreaker inside a patch.
//
// metric IS the metric NAME: any match-scope definition resolves to its
// stored rows, user and plugin metrics included. Two honest edges — a
// name the catalog does not carry is still the unknown-metric ERROR (the
// API contract the service layer and the tests pin), and a PROFILE-scope
// name resolves but serves an EMPTY series, because the series read only
// ever returns match-grain rows (match_id > 0) — never a Go
// recomputation either way.
//
// The VALUES are the stored match-scope metric rows (design §3.5's
// gated D13 conversion — one series read, GetPlayerMetricSeries): a
// match with no FRESH row for the metric is SKIPPED, so an uncomputed or
// behind metric shows an honest gap in the sparkline (which already
// needs ≥2 points) instead of a number the store never produced — Q3's
// ruling, and §3.7's "never a fallback-to-Go".
//
// The row order IS the trend's x axis: known patches ascending first,
// unknowns (m.patch_version = 0 — the column default and the demo
// header's absent optional field, never "patch 0") TRAILING so an
// unpatched match never anchors the head of the line, then
// m.extracted_at ASC (import time — the within-patch tiebreaker) and
// m.id ASC as the final deterministic tiebreak. Ordering on the RAW
// flattened int (1.40.8.9 → 14089) is deliberate: CS2-era values are
// fixed-width (x = 1 digit, y = 2, z/w = 1), so int order equals
// (x,y,z,w) tuple order — the tuple caveat (a component growing past
// its fixed width, e.g. z/w rolling past 9, would flip raw order) is
// recorded in CS2.md instead of extra columns or a mapping table. Seq
// below is computed from that row order and the renderer is ordinal, so
// the ordering flows through as the x position.
//
// HUMANS ONLY (HumanOnlyBySteamID, applied inside the series read): this
// is the one profile read the frontend fires for a bare /player/<id>
// URL without going through GetProfile's GetCareer guard, so a bot id
// yields an empty series — no bot aggregate ever reaches the profile's
// trend card.
func (s *Store) GetTrend(steamID, metric string) ([]models.ProfileTrendPoint, error) {
	// seriesMetricFor resolves the NAME (it is the one name→definition
	// lookup behind the trend and history series reads); !found means the
	// catalog carries no such name — the unknown-metric error below, kept
	// byte for byte for the API contract the callers pin.
	m, found, err := s.seriesMetricFor(metric)
	if err != nil {
		return nil, fmt.Errorf("couldn't load the trend: %w", err)
	}
	if !found {
		return nil, fmt.Errorf("unknown trend metric %q", metric)
	}
	series, err := s.GetPlayerMetricSeries(steamID, []int64{m.id})
	if err != nil {
		return nil, fmt.Errorf("couldn't load the trend: %w", err)
	}
	var out []models.ProfileTrendPoint
	for _, p := range series {
		out = append(out, models.ProfileTrendPoint{
			MatchID:     p.MatchID,
			Seq:         len(out), // position in the series row order (oldest = 0)
			Value:       p.Value * m.scale,
			Patch:       p.Patch,
			ExtractedAt: p.ExtractedAt,
		})
	}
	return out, nil
}

// playerHistoryJoin / playerHistoryTail are the FROM and the WHERE/ORDER/LIMIT
// of the match set every per-match profile fold reads: the player's extracted
// matches (one player_stats row each), most recent first, capped at 100 — the
// history table's window (ONE spelling of that window, never two that can
// drift apart). The teams join (store.matchTeamsJoin) and, when a read needs
// display names, the captains join (captainsJoin) go between them
// (GetPlayerHistory).
const playerHistoryJoin = `FROM player_stats ps
	 JOIN matches m ON m.id = ps.match_id`

const playerHistoryTail = `
	 WHERE ps.steam_id = ? AND m.extracted_at IS NOT NULL
	 ORDER BY m.extracted_at DESC, m.id DESC
	 LIMIT 100`

// GetPlayerHistory returns one player's per-match history (most recent
// first, ≤100): every raw/inferred column the history table shows plus
// StartSide — the freeze-end
// side sample of the player's FIRST round (lowest number; every stored
// round is counted — knife/warmup rounds are discarded at ingest, so no
// counted-round predicate is needed here); a match with no stored sample
// yields "" rather than a guess). Side stays player_stats.side (final
// side). Win reads the STORED `match_won` metric row through the same series
// read as the cells below (never a re-derivation of the winner from the score);
// a match with no fresh row leaves Win nil.
//
// The Assists, ADR and KAST% cells read the STORED match-scope metric
// rows (the `match_assists`/`match_adr`/`match_kast` seeds — design §3.5's gated D13
// conversion for ADR/KAST, the inferred-conversion W3a swap for the
// triple's A half, all through the same series read GetTrend uses),
// never the ps.adr / ps.assists query-time arithmetic
// and raw select they replaced: a match with no FRESH row leaves that
// cell ABSENT (nil → the profile's honest "—"), never a fabricated 0
// and never a fallback-to-Go recomputation. The display scale follows
// the definition's format tag (see seriesMetric) so the cells keep the
// 0..100 percent they have always rendered; Kills and Deaths read the
// STORED match_kills/match_deaths rows (Q2 — a value triple composes per
// half), nil when the match has no fresh row.
func (s *Store) GetPlayerHistory(steamID string) ([]models.ProfileHistoryRow, error) {
	// The name columns resolve in ONE query: the canonical teams join
	// (matchTeamsJoin) for the clan names — the same read GetMatchSummary
	// and GetTeamNames do — plus the captains join (team_captains ⋈
	// players) for the `team_<player>` fallback, applied per side by
	// teamDisplayName (clan → `team_<captain>` → "" the frontend's neutral
	// Team 1/Team 2; never a guess).
	rows, err := s.query(
		`SELECT m.id, m.extracted_at, m.map, m.score_ct, m.score_t,
			COALESCE(ct.name, ''), COALESCE(t.name, ''),
			COALESCE(capa.name, ''), COALESCE(capb.name, ''), ps.side,
			(SELECT rps.side FROM round_player_sides rps
			 JOIN rounds r ON r.match_id = rps.match_id AND r.number = rps.round
			 WHERE rps.match_id = ps.match_id AND rps.steam_id = ps.steam_id
			   AND rps.side IN ('ct','t')
			 ORDER BY r.number ASC LIMIT 1),
			NULL, NULL
		 `+playerHistoryJoin+matchTeamsJoin+captainsJoin+playerHistoryTail, scrub(steamID),
	)
	if err != nil {
		return nil, fmt.Errorf("couldn't load the player history: %w", err)
	}
	defer rows.Close()
	var out []models.ProfileHistoryRow
	for rows.Next() {
		var r models.ProfileHistoryRow
		var extracted sql.NullTime
		var startSide sql.NullString
		var clanCT, clanT, capA, capB string
		if err := rows.Scan(
			&r.MatchID, &extracted, &r.Map, &r.ScoreCT, &r.ScoreT,
			&clanCT, &clanT, &capA, &capB, &r.Side, &startSide,
			&r.Kills, &r.Deaths,
		); err != nil {
			return nil, fmt.Errorf("couldn't load the player history: %w", err)
		}
		r.CTName = teamDisplayName(clanCT, capA)
		r.TName = teamDisplayName(clanT, capB)
		r.ExtractedAt = nullTime(extracted)
		r.StartSide = startSide.String
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("couldn't load the player history: %w", err)
	}
	if len(out) == 0 {
		return out, nil
	}

	// The metric-backed cells (K, D, A, ADR, KAST%, KD), filled from ONE series
	// read (the history rows are keyed by match id, so the read's trend order
	// does not matter here). A metric definition absent from the catalog (or
	// a match with no fresh row) leaves that cell nil.
	assists, assistsFound, err := s.seriesMetricFor("match_assists")
	if err != nil {
		return nil, fmt.Errorf("couldn't load the player history: %w", err)
	}
	adr, adrFound, err := s.seriesMetricFor("match_adr")
	if err != nil {
		return nil, fmt.Errorf("couldn't load the player history: %w", err)
	}
	kast, kastFound, err := s.seriesMetricFor("match_kast")
	if err != nil {
		return nil, fmt.Errorf("couldn't load the player history: %w", err)
	}
	won, wonFound, err := s.seriesMetricFor("match_won")
	if err != nil {
		return nil, fmt.Errorf("couldn't load the player history: %w", err)
	}
	kd, kdFound, err := s.seriesMetricFor("match_kd")
	if err != nil {
		return nil, fmt.Errorf("couldn't load the player history: %w", err)
	}
	kills, killsFound, err := s.seriesMetricFor("match_kills")
	if err != nil {
		return nil, fmt.Errorf("couldn't load the player history: %w", err)
	}
	deaths, deathsFound, err := s.seriesMetricFor("match_deaths")
	if err != nil {
		return nil, fmt.Errorf("couldn't load the player history: %w", err)
	}
	ids := make([]int64, 0, 7)
	if wonFound {
		ids = append(ids, won.id)
	}
	if killsFound {
		ids = append(ids, kills.id)
	}
	if deathsFound {
		ids = append(ids, deaths.id)
	}
	if assistsFound {
		ids = append(ids, assists.id)
	}
	if adrFound {
		ids = append(ids, adr.id)
	}
	if kastFound {
		ids = append(ids, kast.id)
	}
	if kdFound {
		ids = append(ids, kd.id)
	}
	if len(ids) == 0 {
		return out, nil
	}
	series, err := s.GetPlayerMetricSeries(steamID, ids)
	if err != nil {
		return nil, fmt.Errorf("couldn't load the player history: %w", err)
	}
	byMatch := make(map[int64]map[int64]float64, len(series))
	for _, p := range series {
		m := byMatch[p.MatchID]
		if m == nil {
			m = make(map[int64]float64, 3)
			byMatch[p.MatchID] = m
		}
		m[p.MetricID] = p.Value
	}
	for i := range out {
		m := byMatch[out[i].MatchID]
		if m == nil {
			continue
		}
		if killsFound {
			if v, ok := m[kills.id]; ok {
				k := int(v)
				out[i].Kills = &k
			}
		}
		if deathsFound {
			if v, ok := m[deaths.id]; ok {
				d := int(v)
				out[i].Deaths = &d
			}
		}
		if assistsFound {
			if v, ok := m[assists.id]; ok {
				scaled := v * assists.scale
				out[i].Assists = &scaled
			}
		}
		if adrFound {
			if v, ok := m[adr.id]; ok {
				scaled := v * adr.scale
				out[i].ADR = &scaled
			}
		}
		if kastFound {
			if v, ok := m[kast.id]; ok {
				scaled := v * kast.scale
				out[i].KASTPct = &scaled
			}
		}
		if kdFound {
			if v, ok := m[kd.id]; ok {
				scaled := v * kd.scale
				out[i].KD = &scaled
			}
		}
		if wonFound {
			if v, ok := m[won.id]; ok {
				w := v != 0
				out[i].Win = &w
			}
		}
	}
	return out, nil
}

// ---- profile read models (side splits, trade opportunities) ----

// GetRoundTeamSides returns the TeamSides rows of round_player_sides as round →
// side → team key ('ct' | 't' for the team's final side). A side whose players
// name more than one team (no single answer) or no team is left out: a guessed team
// is never stored, and the caller shows the round's side as unknown.
func (s *Store) GetRoundTeamSides(matchID int64) (map[int]map[string]string, error) {
	rows, err := s.query(
		`SELECT round, side, team, COUNT(*) FROM round_player_sides
		 WHERE match_id = ? AND side IN ('ct', 't') AND team <> ''
		 GROUP BY round, side, team`, matchID,
	)
	if err != nil {
		return nil, fmt.Errorf("couldn't load the round teams: %w", err)
	}
	defer rows.Close()
	type pair struct {
		round int
		side  string
	}
	out := map[int]map[string]string{}
	ambiguous := map[pair]bool{}
	for rows.Next() {
		var (
			round int
			side  string
			team  string
			n     int
		)
		if err := rows.Scan(&round, &side, &team, &n); err != nil {
			return nil, fmt.Errorf("couldn't load the round teams: %w", err)
		}
		p := pair{round, side}
		if ambiguous[p] {
			continue
		}
		if _, ok := out[round][side]; ok {
			delete(out[round], side)
			ambiguous[p] = true
			continue
		}
		m := out[round]
		if m == nil {
			m = map[string]string{}
			out[round] = m
		}
		m[side] = team
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("couldn't load the round teams: %w", err)
	}
	return out, nil
}
