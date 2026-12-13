package store

import (
	"database/sql"

	"github.com/ChristianWSmith/spectra/internal/models"
)

// saveEncounterWindowsForTest writes a match's encounter rows the way the
// EncounterBuild derivation does: rows and stamp in one transaction.
func saveEncounterWindowsForTest(s *Store, matchID int64, wins []models.EncounterWindow, fp string) error {
	return s.WriteDerivation(matchID, EncounterBuildDerivation, fp, func(tx *sql.Tx) error {
		return ReplaceEncounterWindowsTx(tx, matchID, wins)
	})
}
