package main

import (
	"errors"

	"github.com/ChristianWSmith/spectra/internal/analytics"
	"github.com/ChristianWSmith/spectra/internal/data"
	"github.com/ChristianWSmith/spectra/internal/mappack"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// extractBatch is the database payload of one extraction run. The steps fill it
// while they read the install (map pack records, the weapon data); the run applies
// it once, after promote (applyExtraction). It is never written by a step itself,
// so a run that fails before promote writes no database rows.
type extractBatch struct {
	packs   []mappack.PackRecord
	weapons *mappack.WeaponData
}

// applyExtraction writes the batch into st in one store transaction (store.ApplyExtraction) and
// reports whether the run MOVED rule_version (rulesChanged — a changed equipment-price set, the
// only rule bump an extraction makes; see store.ApplyExtraction). An equipment price change
// bumps rule_version there, the same bump-on-diff the prices always made, now applied with the
// rest of the run; the frontend reads the flag to kick one background recompute for the matches
// that now read behind. An empty batch is nothing to write. A non-empty batch with no store is
// an error, never a silent drop.
func applyExtraction(st *store.Store, b *extractBatch) (rulesChanged bool, err error) {
	if b == nil || (len(b.packs) == 0 && b.weapons == nil) {
		return false, nil
	}
	if st == nil {
		return false, errors.New("no database to apply the extraction to")
	}
	w := store.ExtractionWrite{}
	for _, rec := range b.packs {
		w.Packs = append(w.Packs, store.MapPackWrite{Pack: rec.Pack, Zones: rec.Zones})
	}
	if b.weapons != nil {
		w.WeaponsSet = true
		w.Weapons = weaponFacts(b.weapons.Stats)
		w.PricesSet = true
		w.Prices = b.weapons.Prices
	}
	rulesChanged, err = st.ApplyExtraction(w)
	if err != nil || !rulesChanged {
		return rulesChanged, err
	}
	// A moved price set moves the buy thresholds, so the live fingerprints
	// move with it (the classify derivation reads them).
	return true, analytics.PublishLiveFingerprints(st)
}

// weaponFacts converts the extracted weapon stats into the weapons table's rows.
func weaponFacts(stats map[string]data.WeaponStats) []store.WeaponFact {
	facts := make([]store.WeaponFact, 0, len(stats))
	for key, s := range stats {
		facts = append(facts, store.WeaponFact{Key: key, MaxRunSpeed: float64(s.MaxRunSpeed), MoveInaccuracy: float64(s.MoveInaccuracy)})
	}
	return facts
}
