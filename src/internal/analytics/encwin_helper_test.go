package analytics

import (
	"database/sql"

	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// testGeometryHash is the map geometry hash the helper publishes and folds
// into the stamp, as encbuild does for a match's map.
const testGeometryHash = "geo"

// saveEncounterWindowsForTest writes a match's encounter rows the way the
// EncounterBuild step does (encbuild.EncounterBuildRun): the map's geometry
// hash is published first, then rows and the "<fp>:<geometry hash>" stamp are
// written in one transaction. A bare fingerprint stamp would read behind, since
// the stamp check joins the published geometry hash.
func saveEncounterWindowsForTest(s *store.Store, matchID int64, wins []models.EncounterWindow, fp string) error {
	m, err := s.GetMatch(matchID)
	if err != nil {
		return err
	}
	if err := s.PublishMapGeometryHash(m.Map, testGeometryHash); err != nil {
		return err
	}
	return s.WriteDerivation(matchID, store.EncounterBuildDerivation, fp+":"+testGeometryHash, func(tx *sql.Tx) error {
		return store.ReplaceEncounterWindowsTx(tx, matchID, wins)
	})
}
