package main

import (
	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// saveEncounterWindowsForTest writes a match's encounter rows the way the
// EncounterBuild derivation does: rows and stamp in one transaction.
func saveEncounterWindowsForTest(s *store.Store, matchID int64, wins []models.EncounterWindow, fp string) error {
	return s.WriteDerivation(matchID, store.EncounterBuildDerivation, fp, wins, store.Stamped(store.ReplaceEncounterWindowsTx))
}
