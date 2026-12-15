package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"sort"

	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/writeback"
)

// This file is the buy-loadout persistence surface (owner brief
// 2026-12-06): buy_loadouts holds the FOUR one-player loadout definitions
// (force/full × T/CT) as item lists — THE persisted representation — and
// equipment_prices holds the extracted game prices they are valued
// against. Neither the derived per-player values nor the derived team
// thresholds are ever stored: every read re-derives them from these two
// rows, so an extraction that changes a price shifts the thresholds with
// no migration (a price change moves the published fingerprints below → the affected
// matches go behind → RecomputeAll re-analyzes under the new prices).

// loadoutCols is the buy_loadouts row WITHOUT id (the INSERT names id
// verbatim; the getter selects the list verbatim). Order is the
// scan/insert order and mirrors models.BuyLoadouts' field order.
const loadoutCols = `force_t, force_ct, full_t, full_ct`

// equipmentPriceCols is the equipment_prices row (canonical equipment id →
// extracted buy price).
const equipmentPriceCols = `name, price`

// equipmentSideCols is the equipment_prices side column (canonical equipment id → the side that
// may buy it: 't', 'ct', or ” for both).
const equipmentSideCols = `name, sides`

// GetLoadouts returns the buy-loadout definitions, seeding the defaults on
// first use (single-row table: id = 1). The seed is an UPSERT MISS with the
// same shape as GetConfig's — concurrent first reads can all miss the
// SELECT, so the INSERT loses gracefully (ON CONFLICT DO NOTHING) and every
// caller re-reads the row that actually landed.
func (s *Store) GetLoadouts() (models.BuyLoadouts, error) {
	read := func() (models.BuyLoadouts, error) {
		var ft, fc, xt, xc string
		err := s.queryRow(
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

// applySeedLoadouts inserts the default definitions through the op's own
// transaction (a miss — concurrent first readers may all reach here, and
// the ON CONFLICT clause lets the one that loses the race ignore its
// insert).
func applySeedLoadouts(tx *sql.Tx, _ struct{}) error {
	if err := insertLoadouts(tx, models.DefaultBuyLoadouts()); err != nil {
		return fmt.Errorf("couldn't load the buy loadouts: %w", err)
	}
	return nil
}

// seedLoadouts runs the first-use seed of the default definitions as an
// op. CLASS (step 2.8): Derived — the defaults are code
// (models.DefaultBuyLoadouts), so a pending seed is safe to lose: the
// next read misses again and re-seeds. Unkeyed: the insert is idempotent
// and its callers each re-read the row that landed.
func (s *Store) seedLoadouts() error {
	return s.runOp(writeback.Derived("couldn't load the buy loadouts", "",
		[]string{"buy_loadouts"}, struct{}{}, applySeedLoadouts))
}

// insertLoadouts writes one loadouts row (id = 1), ignoring a conflict.
func insertLoadouts(q queryExec, l models.BuyLoadouts) error {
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

// setEquipmentPricesPayload is SetEquipmentPrices's op payload: the
// delivered prices. The apply re-reads the stored ones through its own
// transaction — the "it differs" decision is the read-modify-write half
// of this write, so it belongs to the transaction that performs it (a
// price write landing in between can no longer be undone by a comparison
// made before it).
// delivered prices. The apply re-reads the stored ones through its own
// transaction — the "it differs" decision is the read-modify-write half
// of this write, so it belongs to the transaction that performs it (a
// price write landing in between can no longer be undone by a comparison
// made before it).
type setEquipmentPricesPayload struct {
	Prices  map[string]int
	changed bool
}

// applySetEquipmentPrices replaces the extracted price table when it
// DIFFERS from the stored one (p.changed = false when it is already
// current; an empty input never reaches here — an empty set is never a
// wipe, so a failed extraction must not erase the prices).
//
// A changed price set is a rule-input change: the four team thresholds are
// DERIVED from these prices, so the apply marks the round-classification
// tables affected in the SAME transaction (round_classifications +
// round_side_classes, their metrics pushed behind) — exactly what a loadout
// save does. The marking happens inside that transaction
// (markRuleInputsChangedTx), never from state read before it, so a rule
// save landing in between cannot be undone. Every analyzed match then
// reads behind → RecomputeAll re-classifies under the current prices,
// which is how a game price change reaches stored round classes without a
// migration.
func applySetEquipmentPrices(tx *sql.Tx, p *setEquipmentPricesPayload) error {
	old, err := equipmentPricesOf(tx)
	if err != nil {
		return err
	}
	if samePrices(old, p.Prices) {
		return nil
	}
	// The sides are read inside this transaction (the write path is one
	// transaction), so they are the sides that go with these prices.
	sides, err := equipmentSidesOf(tx)
	if err != nil {
		return err
	}
	if err := writePricesTx(tx, p.Prices, sides); err != nil {
		return err
	}
	if err := markRuleInputsChangedTx(tx, priceRuleTables); err != nil {
		return err
	}
	p.changed = true
	return nil
}

// equipmentPriceWrites is SetEquipmentPrices's table set: the price rows,
// the config row the rule-input marking seeds, and the metrics that
// marking bumps.
var equipmentPriceWrites = append([]string{"equipment_prices", "analysis_config"}, metricBumpTables...)

// SetEquipmentPrices replaces the extracted price table when it DIFFERS
// from the stored one (false = already current; an empty input is never a
// wipe — a failed extraction must not erase the prices).
//
// CLASS (step 2.8): Durable (plan 2.2 lists it): the comparison and the
// marking both run inside the apply, and nothing expected can fail there —
// a refusal would be I/O or a bug.
func (s *Store) SetEquipmentPrices(prices map[string]int) (bool, error) {
	if len(prices) == 0 {
		return false, nil
	}
	p := &setEquipmentPricesPayload{Prices: prices}
	if err := s.runOp(writeback.Durable("set-equipment-prices", "couldn't save the equipment prices", "",
		equipmentPriceWrites, p, applySetEquipmentPrices)); err != nil {
		return false, err
	}
	return p.changed, nil
}

// priceRuleTables are the derived tables a changed price set makes stale: the round classes
// (the four team thresholds are derived from the prices).
var priceRuleTables = ruleFieldTables(rulePrices)

// writePricesTx replaces the equipment_prices rows with prices and their sides, in the caller's
// transaction. An empty price set is the caller's to skip (it is never a wipe). An item with no
// entry in sides keeps the empty side (both sides).
func writePricesTx(tx *sql.Tx, prices map[string]int, sides map[string]string) error {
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
			`INSERT INTO equipment_prices (name, price, sides) VALUES (?, ?, ?)`, scrub(name), price, sides[name],
		); err != nil {
			return fmt.Errorf("couldn't save the equipment prices: %w", err)
		}
	}
	return nil
}

// markRuleInputsChangedTx applies a rule-input change's marking, in the
// caller's transaction: the metrics that read one of tables
// (bumpRuleAffectedMetrics) are pushed behind, with their dependents through
// metric_deps. The marking shares the caller's transaction (the single write
// connection), so it commits with the input rows it belongs to. Price changes
// mark through here (they move the round classes); a weapon-stat change does
// NOT — it marks only its own metrics (see ApplyExtraction: nothing in the
// analysis pass reads weapons). What invalidates a match's stored rows is the
// fingerprint publish that rides beside this (publishFingerprintsTx): a
// published derivation whose stamp no longer matches reads behind.
func markRuleInputsChangedTx(tx *sql.Tx, tables []string) error {
	// Seed on miss (the same insert-on-miss GetConfig makes): a library whose
	// config was never read has no row yet.
	if _, err := tx.Exec(
		`INSERT INTO analysis_config (id, `+analysisConfigCols+`)
		 VALUES (1, ?, ?)
		 ON CONFLICT(id) DO NOTHING`,
		DefaultConfig.TradeWindowS,
		DefaultConfig.TradeOppDistance,
	); err != nil {
		return fmt.Errorf("couldn't save the parameters: %w", err)
	}
	if err := bumpRuleAffectedMetrics(tx, tables); err != nil {
		return err
	}
	return nil
}

// SameLoadouts reports whether two definitions are byte-identical (same
// items, same order, same quantities) — THE no-op compare for the buy
// loadouts: the save gate a rules edit runs before it publishes anything
// (AnalyticsService.SetAnalysisConfig). One canonical helper, so the two
// layers can never disagree (a save that no-ops in one layer while
// writing in the other).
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
// sameSides reports whether two side maps hold the same purchase side for every item (an absent
// item and an empty side are the same: both sides).
func sameSides(a, b map[string]string) bool {
	for k, v := range a {
		if b[k] != v {
			return false
		}
	}
	for k, v := range b {
		if a[k] != v {
			return false
		}
	}
	return true
}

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

// EquipmentSides returns the stored purchase side of each priced equipment item, keyed by
// canonical id: "t" or "ct" for a one-side item, "" for both sides. Empty map before any
// extraction (no side is known, and the caller treats an unknown side as allowed).
func (s *Store) EquipmentSides() (map[string]string, error) {
	return equipmentSidesOf(fencedQuerier{s})
}

// equipmentSidesOf is EquipmentSides over the caller's connection: the
// store's fenced read outside a transaction, SetEquipmentPrices's own
// transaction inside its apply.
func equipmentSidesOf(q queryer) (map[string]string, error) {
	rows, err := q.Query(`SELECT ` + equipmentSideCols + ` FROM equipment_prices`)
	if err != nil {
		return nil, fmt.Errorf("couldn't load the equipment sides: %w", err)
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var name, side string
		if err := rows.Scan(&name, &side); err != nil {
			return nil, fmt.Errorf("couldn't load the equipment sides: %w", err)
		}
		out[name] = side
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("couldn't load the equipment sides: %w", err)
	}
	return out, nil
}

// EquipmentPrices returns the stored extracted prices, keyed by canonical
// equipment id. Empty map when nothing has been extracted yet (never an
// estimate — callers report "prices unavailable").
func (s *Store) EquipmentPrices() (map[string]int, error) {
	return equipmentPricesOf(fencedQuerier{s})
}

// equipmentPricesOf is EquipmentPrices over the caller's connection (see
// equipmentSidesOf).
func equipmentPricesOf(q queryer) (map[string]int, error) {
	rows, err := q.Query(`SELECT ` + equipmentPriceCols + ` FROM equipment_prices`)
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
// RecomputeAll) classifies under the same rules.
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
// honest "unknown" chip), and a later price write moves the published fingerprints so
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
	weapons, err := s.WeaponFacts()
	if err != nil {
		return AnalysisInput{}, err
	}
	buy := models.DeriveBuyThresholds(loadouts, prices)
	buy.WeaponSpeeds = WeaponSpeedsOf(weapons)
	return AnalysisInput{
		Config:   cfg,
		Loadouts: loadouts,
		Buy:      buy,
	}, nil
}
