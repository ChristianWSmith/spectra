package main

import (
	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// UtilityService is the Utility library view's surface: the owner's pinned grenade throws
// (store/utility_store.go). Pins are written through the store's Durable ops.
type UtilityService struct {
	st *store.Store
}

// ListUtilityPins returns the pins of one kind tab ("" = every kind, "fire" = molotov and incendiary).
func (u *UtilityService) ListUtilityPins(kind string) ([]models.UtilityPinRow, error) {
	return u.st.ListUtilityPins(kind)
}

// PinUtility pins one grenade throw, named by the triple the view listed it with.
func (u *UtilityService) PinUtility(matchID int64, throwTick int, thrower, kind string) error {
	return u.st.PinUtility(matchID, throwTick, thrower, kind)
}

// UnpinUtility removes the pin of one throw, named by the same triple.
func (u *UtilityService) UnpinUtility(matchID int64, throwTick int, thrower, kind string) error {
	return u.st.UnpinUtility(matchID, throwTick, thrower, kind)
}
