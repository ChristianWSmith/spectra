package store

import (
	"database/sql"

	"github.com/ChristianWSmith/spectra/internal/models"
)

// testGeometryHash is the map geometry hash the test helper publishes and folds
// into the stamp, as the EncounterBuild step does for a match's map.
const testGeometryHash = "geo"

// saveEncounterWindowsForTest writes a match's encounter rows the way the
// EncounterBuild derivation does: rows and stamp in one transaction. The stamp
// is "<fp>:<map geometry hash>" (analytics.EncounterBuildStamp) and the map's
// hash is published first, as encbuild does.
func saveEncounterWindowsForTest(s *Store, matchID int64, wins []models.EncounterWindow, fp string) error {
	m, err := s.GetMatch(matchID)
	if err != nil {
		return err
	}
	if err := s.PublishMapGeometryHash(m.Map, testGeometryHash); err != nil {
		return err
	}
	return s.WriteDerivation(matchID, EncounterBuildDerivation, fp+":"+testGeometryHash, func(tx *sql.Tx) error {
		return ReplaceEncounterWindowsTx(tx, matchID, wins)
	})
}
