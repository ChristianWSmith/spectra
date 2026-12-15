package store

import (
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/writeback"
)

// This file is the extraction's database write. A run collects its database payload (map
// packs with their zones, weapon stats, equipment prices) while its steps run, and the
// payload is applied ONCE, after the run's files are promoted, in one transaction
// (ApplyExtraction). A run that fails before promote writes nothing here.

// MapPackWrite is one map's pack record as the store keeps it: the map_packs row and the
// map's extracted zone set.
type MapPackWrite struct {
	Pack  models.MapPack
	Zones []models.Zone
}

// ExtractionWrite is the database payload of one extraction run. WeaponsSet and PricesSet say
// whether the run delivered that data (a run without a weapons step delivers neither); an
// empty Prices set is never a wipe.
type ExtractionWrite struct {
	Packs      []MapPackWrite
	Weapons    []WeaponFact
	WeaponsSet bool
	Prices     map[string]int
	// Sides is each priced item's purchase side (equipment_prices.sides), delivered with the
	// prices: a side change alone is written too, with no fingerprint (it feeds no analysis).
	Sides     map[string]string
	PricesSet bool
	// Fingerprints are the prospective analysis fingerprints for every tick
	// rate a publish covers (analytics.LiveFingerprintsByRate), computed by
	// the caller from the NEW price state BEFORE the write: they commit in
	// the SAME transaction as the price rows, so a crash between the two can
	// never leave results computed under the old prices reading as current.
	// Required whenever PricesSet moves the prices (ApplyExtraction refuses
	// a price-changing write that carries none); optional otherwise — a
	// supplied map publishes even when the prices turned out unchanged (the
	// publish is a no-op then, the fps are the same).
	Fingerprints map[float64]map[string]string
}

// extractionPayload is ApplyExtraction's op payload: the run's database
// payload plus the change flags the caller's pre-transaction reads
// established (which family moved — prices, sides, weapons), so the apply
// runs exactly the branches the comparison chose, and the zone-set ids
// the allocator reserved for the packs' creates (plan 4.5 item 2 — one
// per pack, aligned with write.Packs; a pack whose set already exists
// skips its id).
type extractionPayload struct {
	write          ExtractionWrite
	pricesChanged  bool
	sidesChanged   bool
	weaponsChanged bool
	ZoneSetIDs     []int64
}

// applyExtraction writes the payload in one transaction (the body of
// ApplyExtraction; the class note and the two rule-input families are in
// the method's doc below).
func applyExtraction(tx *sql.Tx, p *extractionPayload) error {
	w := &p.write
	if w.WeaponsSet {
		if err := replaceWeaponFactsTx(tx, w.Weapons); err != nil {
			return err
		}
	}
	if p.pricesChanged || p.sidesChanged {
		if err := writePricesTx(tx, w.Prices, w.Sides); err != nil {
			return err
		}
	}
	if p.pricesChanged {
		// The rule-input marking: prices move the round classes (see the method doc).
		if err := markRuleInputsChangedTx(tx, priceRuleTables); err != nil {
			return err
		}
	}
	// The prospective fingerprints commit HERE, beside the price rows they
	// were computed from — one transaction, no window in which the prices
	// are new and the published "current" fingerprints are not.
	if w.Fingerprints != nil {
		if err := publishFingerprintsTx(tx, w.Fingerprints); err != nil {
			return err
		}
	}
	if p.weaponsChanged {
		// Weapon-only marking: metrics behind, nothing published.
		if err := bumpRuleAffectedMetrics(tx, weaponRuleTables); err != nil {
			return err
		}
	}
	// The pack writes come LAST inside the transaction: their failure is the
	// one forced mid-apply error a test can reach, and it must roll back the
	// price rows AND their fingerprint publish together (the atomicity the
	// Fingerprints field exists to guarantee).
	for i, pack := range w.Packs {
		if err := upsertMapPackTx(tx, pack.Pack); err != nil {
			return err
		}
		if _, err := upsertExtractedZoneSetTx(tx, pack.Pack.Map, pack.Zones, idAt(p.ZoneSetIDs, i)); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(`DELETE FROM extraction_pending WHERE id = 1`); err != nil {
		return fmt.Errorf("couldn't save the extraction: %w", err)
	}
	return nil
}

// extractionWrites is ApplyExtraction's table set: the two rule-input
// families it writes (prices and weapons), the config row the rule-input
// marking seeds, the fingerprint publish and the metrics that publish
// bumps, the pack and zone-set rows, the ZoneLinks stamps a changed zone
// set deletes, and the pending marker the apply clears.
var extractionWrites = append([]string{
	"weapons", "equipment_prices", "analysis_config", "analysis_fingerprints",
	"map_packs", "zone_sets", "zone_set_zones",
	"match_derivation_stamps", "extraction_pending",
}, metricBumpTables...)

// ApplyExtraction writes the run's payload in ONE transaction and reports
// whether the run MOVED the published analysis fingerprints (rulesChanged —
// the flag the frontend's extractAll wrapper reads to kick exactly one
// background recompute: a moved fingerprint row leaves analyzed matches
// reading behind until they re-run).
//
// The two rule-input families are deliberately split (the audit's
// over-invalidation fix): a changed price set is a rule-input change — the
// four team thresholds derive from the prices — so it marks the round-class
// tables affected (markRuleInputsChangedTx, the same marking SetEquipmentPrices
// makes), and it is the ONLY thing that sets rulesChanged. A changed
// weapon-stat set marks only the weapons-touching metrics behind
// (bumpRuleAffectedMetrics over weaponRuleTables) and never sets
// rulesChanged, but it is not fingerprint-free: the analysis pass reads the
// weapon speeds (AimFacts declares InWeaponSpeeds), so a caller that
// carries prospective fingerprints (extractdb.go computes them from the NEW
// weapon speeds) publishes them here too — a speed change sends matches
// behind on AimFacts without the rulesChanged kick. The marked metrics
// recompute on their next read. A weapon set that equals the stored
// one is not a change. The prospective analysis fingerprints the caller
// computed from the NEW prices (ExtractionWrite.Fingerprints) publish in
// this SAME transaction — beside the price rows, never in a second one a
// crash could separate them from — and a price-moving write that carries
// none is refused before anything is written. The pending marker
// (MarkExtractionPending) is cleared in the same transaction, so a complete
// apply never leaves a stale marker behind. Any error rolls the whole
// payload back and reports rulesChanged false.
//
// CLASS (step 2.8): the plan's §2.2 inventory lists this write as
// Durable, and it is classified Derived here for one reason — this
// transaction carries a DELIBERATELY REACHABLE failure (the invalid-pack
// refusal, which the pack writes raise on purpose and a test drives to
// pin the rollback), and a Durable op that fails its retry halts the
// whole writer (writeback's TestDurableRetryFailureHalts), turning an
// expected refusal into a dead store. Derived keeps today's behavior:
// the caller gets the apply's error, the writer runs on. Reclassify to
// Durable when Phase 3.6's pre-validation moves the pack gate out of the
// apply, so nothing expected can fail inside it.
func (s *Store) ApplyExtraction(w ExtractionWrite) (rulesChanged bool, err error) {
	if len(w.Packs) == 0 && !w.WeaponsSet && !w.PricesSet {
		return false, nil
	}
	// Every read happens before the transaction opens: the write path is one
	// connection.
	pricesChanged, sidesChanged := false, false
	if w.PricesSet && len(w.Prices) > 0 {
		old, err := s.EquipmentPrices()
		if err != nil {
			return false, err
		}
		pricesChanged = !samePrices(old, w.Prices)
		oldSides, err := s.EquipmentSides()
		if err != nil {
			return false, err
		}
		sidesChanged = !sameSides(oldSides, w.Sides)
	}
	if pricesChanged && w.Fingerprints == nil {
		// The crash window this parameter exists for: price rows without
		// their publish would leave the old fingerprints looking current.
		return false, errors.New("a price-changing extraction must carry the fingerprints to publish with it")
	}
	weaponsChanged := false
	if w.WeaponsSet {
		old, err := s.WeaponFacts()
		if err != nil {
			return false, err
		}
		weaponsChanged = !sameWeaponFacts(old, w.Weapons)
	}
	p := &extractionPayload{write: w, pricesChanged: pricesChanged, sidesChanged: sidesChanged, weaponsChanged: weaponsChanged}
	// One reserved zone-set id per pack (plan 4.5 item 2): a pack whose
	// extracted set already exists skips its id, so the range may leave
	// gaps — never a collision.
	p.ZoneSetIDs = s.ids.nextN("zone_sets", len(w.Packs))
	// Unkeyed: every run's payload is a distinct set of rows and the
	// caller's rulesChanged answer is its own, so nothing here may
	// coalesce away.
	if err := s.runOp(writeback.Derived("apply extraction", "apply-extraction", extractionWrites, p, applyExtraction)); err != nil {
		return false, err
	}
	return pricesChanged, nil
}

// weaponRuleTables are the tables a changed weapon-stat set marks stale: a
// metric whose touched set holds "weapons" goes behind (a statement reading
// the weapon rows directly — the shipped counter-strafe metrics read
// aim_shots and go stale through the AimFacts fingerprint instead, see
// ApplyExtraction). The marking itself publishes nothing; the run's carried
// fingerprints publish in the same transaction (ExtractionWrite.Fingerprints,
// computed by the caller from the new speeds because AimFacts declares
// InWeaponSpeeds).
var weaponRuleTables = []string{"weapons"}

// sameWeaponFacts reports whether the stored rows and the new facts hold the same keys and values.
func sameWeaponFacts(old []WeaponFact, next []WeaponFact) bool {
	if len(old) != len(next) {
		return false
	}
	byKey := make(map[string]WeaponFact, len(old))
	for _, f := range old {
		byKey[f.Key] = f
	}
	for _, f := range next {
		if byKey[f.Key] != f {
			return false
		}
	}
	return true
}

// markExtractionPendingPayload is MarkExtractionPending's op payload.
type markExtractionPendingPayload struct {
	Reason string
}

// applyMarkExtractionPending records the pending marker through its own
// transaction (it survives a restart because the marker is written even
// when the extraction's own transaction rolled back).
func applyMarkExtractionPending(tx *sql.Tx, p *markExtractionPendingPayload) error {
	if _, err := tx.Exec(`INSERT INTO extraction_pending (id, reason, marked_at) VALUES (1, ?, ?)
		ON CONFLICT(id) DO UPDATE SET reason = excluded.reason, marked_at = excluded.marked_at`,
		p.Reason, time.Now()); err != nil {
		return fmt.Errorf("couldn't record the pending extraction: %w", err)
	}
	return nil
}

// MarkExtractionPending records that the files of a run were promoted but its database payload
// was not applied: the asset check reports the extraction incomplete until a run applies. It is
// written outside the failed transaction, so it survives a restart. Cleared by ApplyExtraction.
//
// Durable: losing the marker would let a half-applied extraction read as
// complete. It never coalesces — each marker carries its own reason and
// timestamp, and a run's marker must land whatever else is queued.
func (s *Store) MarkExtractionPending(reason string) error {
	p := &markExtractionPendingPayload{Reason: reason}
	return s.runOp(writeback.Durable("mark-extraction-pending", "couldn't record the pending extraction", "",
		[]string{"extraction_pending"}, p, applyMarkExtractionPending))
}

// ExtractionPending reports whether a promoted run's database payload is still unapplied, and the
// reason it was recorded with.
func (s *Store) ExtractionPending() (string, bool, error) {
	var reason string
	err := s.queryRow(`SELECT reason FROM extraction_pending WHERE id = 1`).Scan(&reason)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("couldn't read the pending extraction: %w", err)
	}
	return reason, true, nil
}
