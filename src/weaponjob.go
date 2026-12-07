package main

import (
	"github.com/ChristianWSmith/spectra/internal/data"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// weaponFactsFor returns the library's WeaponFacts option: the weapons.json rows
// (data.WeaponDataPath), one per concrete weapon. A missing file yields the typed
// *data.MissingWeaponDataError, which the import logs and treats as "keep the table".
func weaponFactsFor() func() ([]store.WeaponFact, error) {
	return func() ([]store.WeaponFact, error) {
		stats, err := data.LoadWeaponData(data.WeaponDataPath())
		if err != nil {
			return nil, err
		}
		out := make([]store.WeaponFact, 0, len(stats))
		for key, s := range stats {
			out = append(out, store.WeaponFact{Key: key, MaxRunSpeed: float64(s.MaxRunSpeed), MoveInaccuracy: float64(s.MoveInaccuracy)})
		}
		return out, nil
	}
}

// equipmentPriceSink returns the extraction-side price delivery: the
// weapon job's freshly decoded equipment prices handed straight to
// store.SetEquipmentPrices. That write is the ONE price-change
// invalidation — bump-on-diff bumps rule_version in the same transaction,
// pushing the affected metrics behind so a recompute re-classifies under
// the new prices. Extraction is the sole price path now (owner ruling
// 2026-12-07): there is no price file and the import pipeline never
// touches prices.
func equipmentPriceSink(st *store.Store) func(map[string]int) error {
	return func(prices map[string]int) error {
		_, err := st.SetEquipmentPrices(prices)
		return err
	}
}
