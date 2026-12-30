package store

import (
	"database/sql"
	"errors"
	"fmt"
	"slices"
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
	Sides map[string]string
	// GameSettings are the extracted CS2 game values (game_settings: the loss bonus amounts and the
	// HE blast reach), delivered with the prices. The set is the whole read: a value it lacks is
	// removed, and a changed set is a rule-input change like a changed price.
	GameSettings map[string]int
	PricesSet    bool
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
	// AssetVersion is the extractor version that made the icons and sounds this run delivered
	// (mappack.ExtractorVersion), written per family into asset_extractor_versions. Zero means the run
	// delivered no asset record and writes none.
	AssetVersion int
}

// assetFamilies are the asset families whose extractor version a read records (AssetVersion).
var assetFamilies = []string{"icons", "sounds"}

// AssetFamilies lists the asset families whose extractor version is recorded, in a fixed order.
func AssetFamilies() []string { return slices.Clone(assetFamilies) }

// extractionPayload is ApplyExtraction's op payload: the run's database
// payload plus the change flags the validate step's reads established
// (which family moved — prices, sides, weapons), so the apply runs
// exactly the branches the comparison chose, and the zone-set ids the
// allocator reserved for the packs' creates (plan 4.5 item 2 — one per
// pack, aligned with Write.Packs; a pack whose set already exists skips
// its id). Every field is exported because the record carries the
// payload: a Durable op is journaled and replayed from the JSON alone
// (kinds.go), so nothing the apply needs may stay unexported. The flags
// are set inside the admission, before the enqueue, so the caller's
// rulesChanged answer never depends on the apply (admit.go: the call
// ends at the acknowledgement).
type extractionPayload struct {
	Write           ExtractionWrite
	PricesChanged   bool
	SidesChanged    bool
	SettingsChanged bool
	WeaponsChanged  bool
	ZoneSetIDs      []int64
}

// applyExtraction writes the payload in one transaction (the body of
// ApplyExtraction; the class note and the two rule-input families are in
// the method's doc below).
func applyExtraction(tx *sql.Tx, p *extractionPayload) error {
	w := &p.Write
	if w.WeaponsSet {
		if err := replaceWeaponFactsTx(tx, w.Weapons); err != nil {
			return err
		}
	}
	if p.PricesChanged || p.SidesChanged {
		if err := writePricesTx(tx, w.Prices, w.Sides); err != nil {
			return err
		}
	}
	if p.SettingsChanged {
		if err := writeGameSettingsTx(tx, w.GameSettings); err != nil {
			return err
		}
	}
	if w.AssetVersion != 0 {
		for _, family := range assetFamilies {
			if _, err := tx.Exec(`INSERT INTO asset_extractor_versions (family, extractor_version) VALUES (?, ?)
				ON CONFLICT(family) DO UPDATE SET extractor_version = excluded.extractor_version`, family, w.AssetVersion); err != nil {
				return fmt.Errorf("couldn't save the %s extractor version: %w", family, err)
			}
		}
	}
	if p.PricesChanged {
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
	if p.WeaponsChanged {
		// Weapon-only marking: metrics behind, nothing published.
		if err := bumpRuleAffectedMetrics(tx, weaponRuleTables); err != nil {
			return err
		}
	}
	// The pack writes come LAST inside the transaction: their failure is
	// an I/O failure now (the pack-name gate ran in the admission, see
	// ApplyExtraction), and it must roll back the price rows AND their
	// fingerprint publish together (the atomicity the Fingerprints field
	// exists to guarantee).
	for i, pack := range w.Packs {
		if err := upsertMapPackTx(tx, pack.Pack); err != nil {
			return err
		}
		if _, err := upsertExtractedZoneSetTx(tx, pack.Pack.Map, pack.Zones, p.ZoneSetIDs[i]); err != nil {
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
	"weapons", "equipment_prices", "game_settings", "analysis_config", "analysis_fingerprints",
	"map_packs", "zone_sets", "zone_set_zones",
	"match_derivation_stamps", "extraction_pending", "asset_extractor_versions",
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
// tables affected (markRuleInputsChangedTx — the price write's own
// marking), and it is the ONLY thing that sets rulesChanged. A changed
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
// CLASS (plan 7 Phase 7): Durable, admitted through admit. The class note
// that used to sit here is discharged: this transaction carried a
// DELIBERATELY REACHABLE failure (the invalid-pack refusal, which the
// pack writes raised on purpose and a test drove to pin the rollback),
// so it stayed Derived — a Durable apply failure halts the whole writer
// (writeback's TestDurableRetryFailureHalts), turning an expected
// refusal into a dead store. The pack gate now runs in the admission
// (packMapGate, inside build — one function and one wording with the
// apply's backstop), so nothing expected can fail inside the
// transaction and only I/O or a bug can stop it. What reaches the
// caller is therefore exactly what the admission answered: the pack
// gate, the missing-fingerprints refusal, and the merge reads' I/O
// errors — all inside build, on the fenced surface, before the enqueue.
// The apply's own failure has no caller to reach: for a
// Durable op it halts the writer instead, the fail-stop every converted
// tenant accepts. The caller's rulesChanged answer is set inside the
// admission (p.PricesChanged), so it never depends on the apply.
func (s *Store) ApplyExtraction(w ExtractionWrite) (rulesChanged bool, err error) {
	if len(w.Packs) == 0 && !w.WeaponsSet && !w.PricesSet && w.AssetVersion == 0 {
		return false, nil
	}
	p := &extractionPayload{Write: w}
	// One reserved zone-set id per pack (plan 4.5 item 2): a pack whose
	// extracted set already exists skips its id, so the range may leave
	// gaps — never a collision.
	p.ZoneSetIDs = s.ids.nextN(fencedReads{s}, "zone_sets", len(w.Packs))
	if err := s.admit(admitLocks(extractionWrites, extractionReads...), func() (writeback.Op, error) {
		// Every read happens inside the admission now: the fence has
		// drained every op admitted before this one on the tables below,
		// so the "it differs" decision and the enqueue are one critical
		// section (a price or weapon write landing in between can no
		// longer be undone by a comparison made before it).
		if w.PricesSet && len(w.Prices) > 0 {
			old, err := s.EquipmentPrices()
			if err != nil {
				return writeback.Op{}, err
			}
			oldSides, err := s.EquipmentSides()
			if err != nil {
				return writeback.Op{}, err
			}
			p.SidesChanged = !sameSides(oldSides, w.Sides)
			// A read is the whole set: an amount the install no longer gives is removed, so an
			// empty set is a real change here, not a wipe to skip.
			oldSettings, err := s.GameSettings()
			if err != nil {
				return writeback.Op{}, err
			}
			p.SettingsChanged = !sameGameSettings(oldSettings, w.GameSettings)
			p.PricesChanged = !samePrices(old, w.Prices) || p.SettingsChanged
		}
		if p.PricesChanged && w.Fingerprints == nil {
			// The crash window this parameter exists for: price rows without
			// their publish would leave the old fingerprints looking current.
			return writeback.Op{}, errors.New("a price-changing extraction must carry the fingerprints to publish with it")
		}
		if w.WeaponsSet {
			old, err := s.WeaponFacts()
			if err != nil {
				return writeback.Op{}, err
			}
			p.WeaponsChanged = !sameWeaponFacts(old, w.Weapons)
		}
		// The pack gate, on the payload, before anything is queued: the
		// refusal the old apply raised (and the test that pins the
		// whole-payload rollback) now returns with no op in the queue,
		// and the apply keeps the same gate as its race backstop.
		for _, pack := range w.Packs {
			if err := packMapGate(pack.Pack.Map); err != nil {
				return writeback.Op{}, err
			}
		}
		// Unkeyed: every run's payload is a distinct set of rows and the
		// caller's rulesChanged answer is its own, so nothing here may
		// coalesce away.
		return writeback.Durable("apply-extraction", "apply extraction", "", extractionWrites, p, applyExtraction), nil
	}); err != nil {
		return false, err
	}
	return p.PricesChanged, nil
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
//
// The call ends at the acknowledgement (admit.go): the marker's only
// refusals are I/O, and its caller (the failed-apply path in
// cs2extract.go) reads nothing back — the
// status probe that follows fences on extraction_pending, exactly as it
// would have waited for this op's commit.
func (s *Store) MarkExtractionPending(reason string) error {
	p := &markExtractionPendingPayload{Reason: reason}
	return admitOp(s, "mark-extraction-pending", "couldn't record the pending extraction", "",
		[]string{"extraction_pending"}, p, applyMarkExtractionPending)
}

// AssetExtractorVersion reports the extractor version recorded for an asset family ("icons" or
// "sounds"); ok is false when no record exists (the caller reads that as the first extractor's version).
func (s *Store) AssetExtractorVersion(family string) (version int, ok bool, err error) {
	err = s.queryRow(`SELECT extractor_version FROM asset_extractor_versions WHERE family = ?`, family).Scan(&version)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, fmt.Errorf("couldn't read the %s extractor version: %w", family, err)
	}
	return version, true, nil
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
