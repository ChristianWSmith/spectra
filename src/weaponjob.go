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

// equipmentPricesFor returns the library's EquipmentPrices option: the
// extracted equipment prices (data.EquipmentPricesPath) keyed by canonical
// equipment id. A missing file yields the typed
// *data.MissingWeaponDataError, which the import logs and treats as "keep
// the stored prices".
func equipmentPricesFor() func() (map[string]int, error) {
	return func() (map[string]int, error) {
		return data.LoadEquipmentPrices(data.EquipmentPricesPath())
	}
}
