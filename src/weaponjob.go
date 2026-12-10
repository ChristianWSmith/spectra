package main

import (
	"github.com/ChristianWSmith/spectra/internal/store"
)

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
