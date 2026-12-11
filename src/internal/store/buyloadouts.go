package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"sort"

	"github.com/ChristianWSmith/spectra/internal/models"
)

// This file is the buy-loadout persistence surface (owner brief
// 2026-12-06): buy_loadouts holds the FOUR one-player loadout definitions
// (force/full × T/CT) as item lists — THE persisted representation — and
// equipment_prices holds the extracted game prices they are valued
// against. Neither the derived per-player values nor the derived team
// thresholds are ever stored: every read re-derives them from these two
// rows, so an extraction that changes a price shifts the thresholds with
// no migration (a price change bumps rule_version below → the affected
// matches go behind → RecomputeAll re-analyzes under the new prices).

// loadoutCols is the buy_loadouts row WITHOUT id (the INSERT names id
// verbatim; the getter selects the list verbatim). Order is the
// scan/insert order and mirrors models.BuyLoadouts' field order.
const loadoutCols = `force_t, force_ct, full_t, full_ct`

// equipmentPriceCols is the equipment_prices row (canonical equipment id →
// extracted buy price).
const equipmentPriceCols = `name, price`

// GetLoadouts returns the buy-loadout definitions, seeding the defaults on
// first use (single-row table: id = 1). The seed is an UPSERT MISS with the
// same shape as GetConfig's — concurrent first reads can all miss the
// SELECT, so the INSERT loses gracefully (ON CONFLICT DO NOTHING) and every
// caller re-reads the row that actually landed.
func (s *Store) GetLoadouts() (models.BuyLoadouts, error) {
	read := func() (models.BuyLoadouts, error) {
		var ft, fc, xt, xc string
		err := s.db.QueryRow(
			`SELECT `+loadoutCols+` FROM buy_loadouts WHERE id = 1`,
		).Scan(&ft, &fc, &xt, &xc)
		return decodeLoadouts(ft, fc, xt, xc, err)
	}
	l, err := read()
	if errors.Is(err, sql.ErrNoRows) {
		if err := s.seedLoadouts(); err != nil {
			return models.BuyLoadouts{}, err
		}
		return read()
	}
	if err != nil {
		return models.BuyLoadouts{}, err
	}
	return l, nil
}

// seedLoadouts inserts the default definitions (a miss — concurrent first
// readers may all reach here) and ignores the one that loses the race.
func (s *Store) seedLoadouts() error {
	d := models.DefaultBuyLoadouts()
	if err := s.insertLoadouts(s.db, d); err != nil {
		return fmt.Errorf("couldn't load the buy loadouts: %w", err)
	}
	return nil
}

// insertLoadouts writes one loadouts row (id = 1), ignoring a conflict.
func (s *Store) insertLoadouts(q queryExec, l models.BuyLoadouts) error {
	ft, fc, xt, xc, err := encodeLoadouts(l)
	if err != nil {
		return err
	}
	_, err = q.Exec(
		`INSERT INTO buy_loadouts (id, `+loadoutCols+`)
		 VALUES (1, ?, ?, ?, ?)
		 ON CONFLICT(id) DO NOTHING`,
		ft, fc, xt, xc,
	)
	return err
}

// queryExec is the insert seam (the store handle, or a transaction).
type queryExec interface {
	Exec(query string, args ...any) (sql.Result, error)
}

// encodeLoadouts renders the four item lists as JSON column values.
func encodeLoadouts(l models.BuyLoadouts) (ft, fc, xt, xc string, err error) {
	enc := func(items []models.LoadoutItem) (string, error) {
		if items == nil {
			items = []models.LoadoutItem{}
		}
		raw, err := json.Marshal(items)
		return string(raw), err
	}
	if ft, err = enc(l.Force.T); err != nil {
		return
	}
	if fc, err = enc(l.Force.CT); err != nil {
		return
	}
	if xt, err = enc(l.Full.T); err != nil {
		return
	}
	xc, err = enc(l.Full.CT)
	return
}

// decodeLoadouts parses the four JSON columns into a BuyLoadouts.
func decodeLoadouts(ft, fc, xt, xc string, scanErr error) (models.BuyLoadouts, error) {
	if errors.Is(scanErr, sql.ErrNoRows) {
		return models.BuyLoadouts{}, scanErr
	}
	if scanErr != nil {
		return models.BuyLoadouts{}, fmt.Errorf("couldn't load the buy loadouts: %w", scanErr)
	}
	var l models.BuyLoadouts
	dec := func(raw string, dst *[]models.LoadoutItem) error {
		if raw == "" {
			*dst = []models.LoadoutItem{}
			return nil
		}
		return json.Unmarshal([]byte(raw), dst)
	}
	if err := dec(ft, &l.Force.T); err != nil {
		return models.BuyLoadouts{}, fmt.Errorf("couldn't load the buy loadouts: %w", err)
	}
	if err := dec(fc, &l.Force.CT); err != nil {
		return models.BuyLoadouts{}, fmt.Errorf("couldn't load the buy loadouts: %w", err)
	}
	if err := dec(xt, &l.Full.T); err != nil {
		return models.BuyLoadouts{}, fmt.Errorf("couldn't load the buy loadouts: %w", err)
	}
	if err := dec(xc, &l.Full.CT); err != nil {
		return models.BuyLoadouts{}, fmt.Errorf("couldn't load the buy loadouts: %w", err)
	}
	return l, nil
}

// SetEquipmentPrices replaces the extracted price table when it DIFFERS
// from the stored one (false = already current; an empty input is never a
// wipe — a failed extraction must not erase the prices).
//
// A changed price set is a rule-input change: the four team thresholds are
// DERIVED from these prices, so this method bumps rule_version in the SAME
// transaction (round_classifications + round_side_classes marked affected,
// their metrics pushed behind and restamped onto the new generation) —
// exactly what a loadout save does. The increment is made inside that
// transaction (bumpRuleTx), never from a version read before it, so a rule
// save landing in between cannot be overwritten. Every analyzed match then
// reads behind → RecomputeAll re-classifies under the current prices, which
// is how a game price change reaches stored round classes without a
// migration.
func (s *Store) SetEquipmentPrices(prices map[string]int) (bool, error) {
	if len(prices) == 0 {
		return false, nil
	}
	old, err := s.EquipmentPrices()
	if err != nil {
		return false, err
	}
	if samePrices(old, prices) {
		return false, nil
	}
	tx, err := s.db.Begin()
	if err != nil {
		return false, fmt.Errorf("couldn't save the equipment prices: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := writePricesTx(tx, prices); err != nil {
		return false, err
	}
	if err := bumpRuleTx(tx, priceRuleTables); err != nil {
		return false, err
	}
	if err := tx.Commit(); err != nil {
		return false, fmt.Errorf("couldn't save the equipment prices: %w", err)
	}
	return true, nil
}

// priceRuleTables are the derived tables a changed price set makes stale: the round classes
// (the four team thresholds are derived from the prices).
var priceRuleTables = []string{"round_classifications", "round_side_classes"}

// writePricesTx replaces the equipment_prices rows with prices, in the caller's transaction. An
// empty set is the caller's to skip (it is never a wipe).
func writePricesTx(tx *sql.Tx, prices map[string]int) error {
	if _, err := tx.Exec(`DELETE FROM equipment_prices`); err != nil {
		return fmt.Errorf("couldn't save the equipment prices: %w", err)
	}
	// Sorted insert order: reproducible writes, and a row error names nothing
	// volatile.
	names := make([]string, 0, len(prices))
	for name := range prices {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		price := prices[name]
		if price <= 0 {
			continue // no price is absence, never "$0"
		}
		if _, err := tx.Exec(
			`INSERT INTO equipment_prices (name, price) VALUES (?, ?)`, scrub(name), price,
		); err != nil {
			return fmt.Errorf("couldn't save the equipment prices: %w", err)
		}
	}
	return nil
}

// bumpRuleTx is the rule_version bump a rule-input change makes, in the caller's transaction:
// analysis_config moves up ONE through the increment in the UPDATE itself, the metrics that read
// one of tables (bumpRuleAffectedMetrics) are pushed behind, and every other metric row is
// restamped onto the new generation so it stays fresh. The increment reads nothing the caller
// captured before Begin: a rule save landing in that gap would otherwise be overwritten, and
// rule_version could land BELOW a generation matches were already stamped at — the freshness
// predicate's `>=` then serves those rows as current while the stored rules have moved on. The
// read, the increment and the restamp share the caller's transaction (the single write
// connection), so nothing can interleave between them. Price changes bump through here (they
// move the round classes); a weapon-stat change does NOT — it marks only its own metrics
// behind, without moving the version (see ApplyExtraction: nothing in the analysis pass reads
// weapons).
func bumpRuleTx(tx *sql.Tx, tables []string) error {
	// Seed on miss (the same insert-on-miss GetConfig makes): a library whose
	// config was never read has no row yet, and the increment needs one.
	if _, err := tx.Exec(
		`INSERT INTO analysis_config (id, `+analysisConfigCols+`)
		 VALUES (1, ?, ?, ?)
		 ON CONFLICT(id) DO NOTHING`,
		DefaultConfig.TradeWindowS,
		DefaultConfig.TradeOppDistance, DefaultConfig.RuleVersion,
	); err != nil {
		return fmt.Errorf("couldn't save the rule version: %w", err)
	}
	if _, err := tx.Exec(`UPDATE analysis_config SET rule_version = rule_version + 1 WHERE id = 1`); err != nil {
		return fmt.Errorf("couldn't save the rule version: %w", err)
	}
	var next int
	if err := tx.QueryRow(`SELECT rule_version FROM analysis_config WHERE id = 1`).Scan(&next); err != nil {
		return fmt.Errorf("couldn't save the rule version: %w", err)
	}
	if err := bumpRuleAffectedMetrics(tx, tables); err != nil {
		return err
	}
	for _, table := range []string{"metric_values", "metric_runs"} {
		if _, err := tx.Exec(`UPDATE `+table+` SET rule_version = ? WHERE rule_version = ?`,
			next, next-1); err != nil {
			return fmt.Errorf("couldn't save the rule version: %w", err)
		}
	}
	return nil
}

// SameLoadouts reports whether two definitions are byte-identical (same
// items, same order, same quantities) — THE no-op compare for the buy
// loadouts: the save gate a rules edit runs before bumping rule_version
// (AnalyticsService.SetAnalysisConfig), and the diff input to
// affectedRuleTables. One canonical helper, so the two layers can never
// disagree (a save that no-ops in one layer while bumping in the other).
func SameLoadouts(a, b models.BuyLoadouts) bool {
	return sameItems(a.Force.T, b.Force.T) &&
		sameItems(a.Force.CT, b.Force.CT) &&
		sameItems(a.Full.T, b.Full.T) &&
		sameItems(a.Full.CT, b.Full.CT)
}

// sameItems reports whether two item lists hold the same sequence.
func sameItems(a, b []models.LoadoutItem) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// samePrices reports whether two price tables hold the same priced set.
func samePrices(a, b map[string]int) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if b[k] != v {
			return false
		}
	}
	return true
}

// EquipmentPrices returns the stored extracted prices, keyed by canonical
// equipment id. Empty map when nothing has been extracted yet (never an
// estimate — callers report "prices unavailable").
func (s *Store) EquipmentPrices() (map[string]int, error) {
	rows, err := s.db.Query(`SELECT ` + equipmentPriceCols + ` FROM equipment_prices`)
	if err != nil {
		return nil, fmt.Errorf("couldn't load the equipment prices: %w", err)
	}
	defer rows.Close()
	out := map[string]int{}
	for rows.Next() {
		var name string
		var price int
		if err := rows.Scan(&name, &price); err != nil {
			return nil, fmt.Errorf("couldn't load the equipment prices: %w", err)
		}
		out[name] = price
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("couldn't load the equipment prices: %w", err)
	}
	return out, nil
}

// AnalysisInput is everything the analysis pass reads from the store: the
// trade-rule row, the loadout definitions, and the buy thresholds DERIVED
// from the two of them plus the current extracted prices. The ONE read
// ConfigFrom's callers use, so every analysis path (import pipeline,
// RecomputeAnalysis, RecomputeAll) classifies under the same rules.
type AnalysisInput struct {
	Config   models.AnalysisConfig
	Loadouts models.BuyLoadouts
	Buy      models.BuyRules
}

// GetAnalysisInput reads the config and the loadouts and derives the
// team thresholds against the current prices. Buy.Ready is false when any
// loadout item's price is unknown (prices not extracted, or an item the
// game no longer prices): the classification pass then stores no round
// classes rather than guessing a threshold (the Economy view shows its
// honest "unknown" chip), and a later price write bumps rule_version so
// the match re-analyzes.
func (s *Store) GetAnalysisInput() (AnalysisInput, error) {
	cfg, err := s.GetConfig()
	if err != nil {
		return AnalysisInput{}, err
	}
	loadouts, err := s.GetLoadouts()
	if err != nil {
		return AnalysisInput{}, err
	}
	prices, err := s.EquipmentPrices()
	if err != nil {
		return AnalysisInput{}, err
	}
	return AnalysisInput{
		Config:   cfg,
		Loadouts: loadouts,
		Buy:      models.DeriveBuyThresholds(loadouts, prices),
	}, nil
}
