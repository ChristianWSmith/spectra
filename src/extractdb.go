package main

import (
	"errors"

	"github.com/ChristianWSmith/spectra/internal/analytics"
	"github.com/ChristianWSmith/spectra/internal/data"
	"github.com/ChristianWSmith/spectra/internal/mappack"
	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// extractBatch is the database payload of one extraction run. The steps fill it
// while they read the install (map pack records, the weapon data); the run applies
// it once, after promote (applyExtraction). It is never written by a step itself,
// so a run that fails before promote writes no database rows.
type extractBatch struct {
	packs   []mappack.PackRecord
	weapons *mappack.WeaponData
	// assetVersion is the extractor version that made the icons and sounds the run delivers (zero: no
	// asset record). A read and an import set it to mappack.ExtractorVersion.
	assetVersion int
}

// applyExtraction writes the batch into st in one store transaction (store.ApplyExtraction) and
// reports whether the run MOVED the published analysis fingerprints
// (rulesChanged — a changed equipment-price set, the
// only fingerprint move an extraction makes; see store.ApplyExtraction). An equipment price change
// publishes the new fingerprints there, the same publish-on-diff the prices always made, now
// applied with the rest of the run; the frontend reads the flag to kick one background recompute
// for the matches that now read behind. The prospective fingerprints under the NEW price state are computed
// BEFORE the write and handed to ApplyExtraction, so the price rows and the fingerprint publish
// commit in ONE transaction (a separate publish after the commit left a crash window in which
// results computed under the old prices read as current). An empty batch is nothing to write. A
// non-empty batch with no store is an error, never a silent drop.
//
// File side-effect audit (write-back plan §4.7, case 2's shape — file state
// first, then the acknowledged write): this is the write half of the
// extraction's file pairing. The run's file side effects (the staged output
// cleanup in dropPartialPoolOutput and the promote in runCS2Extraction) all
// precede this call, so nothing here waits on a DB commit and no fence is
// taken; a crash between promote and this write is settled by the write's
// durability (Durable, §4.5) on the next run, and an in-process failure is
// reported by the caller as the pending run.
func applyExtraction(st *store.Store, b *extractBatch) (rulesChanged bool, err error) {
	if b == nil || (len(b.packs) == 0 && b.weapons == nil && b.assetVersion == 0) {
		return false, nil
	}
	if st == nil {
		return false, errors.New("no database to apply the extraction to")
	}
	w := store.ExtractionWrite{AssetVersion: b.assetVersion}
	for _, rec := range b.packs {
		w.Packs = append(w.Packs, store.MapPackWrite{Pack: rec.Pack, Zones: rec.Zones})
	}
	if b.weapons != nil {
		w.WeaponsSet = true
		w.Weapons = weaponFacts(b.weapons.Stats)
		w.PricesSet = true
		w.Prices = b.weapons.Prices
		w.Sides = b.weapons.Sides
		w.GameSettings = b.weapons.GameSettings
		// The buy thresholds derive from the prices, so the fingerprints the
		// publish must carry are the ones under the NEW price state: rebuild
		// the analysis input's Buy from this run's prices (the config and
		// loadouts are not touched by an extraction).
		in, err := st.GetAnalysisInput()
		if err != nil {
			return false, err
		}
		in.Buy = models.DeriveBuyThresholds(in.Loadouts, b.weapons.Prices)
		// The weapon rows this run writes (w.Weapons) carry the max run speeds AimFacts reads.
		in.Buy.WeaponSpeeds = store.WeaponSpeedsOf(w.Weapons)
		in.Buy.FreePistolPrices = models.FreeSpawnPistolPrices(b.weapons.Prices)
		in.Buy.GameSettings = b.weapons.GameSettings
		if w.Fingerprints, err = analytics.LiveFingerprintsByRate(st, in); err != nil {
			return false, err
		}
	}
	return st.ApplyExtraction(w)
}

// weaponFacts converts the extracted weapon stats into the weapons table's rows.
func weaponFacts(stats map[string]data.WeaponStats) []store.WeaponFact {
	facts := make([]store.WeaponFact, 0, len(stats))
	for key, s := range stats {
		facts = append(facts, store.WeaponFact{Key: key, MaxRunSpeed: float64(s.MaxRunSpeed), MoveInaccuracy: float64(s.MoveInaccuracy)})
	}
	return facts
}
