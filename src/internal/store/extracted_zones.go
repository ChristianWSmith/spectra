package store

import (
	"database/sql"
	"errors"
	"fmt"

	"github.com/ChristianWSmith/spectra/internal/models"
)

// ExtractedZones returns the zones of the map's extracted set as the read wrote them: the base rows
// (zone_set_zones), never a user's override (zone_set_override_zones) or a user's own set. ok is false
// when the map has no extracted set. It is what a CS2 data export carries for the map.
func (s *Store) ExtractedZones(mapName string) ([]models.Zone, bool, error) {
	var id int64
	err := s.queryRow(`SELECT id FROM zone_sets WHERE map = ? AND origin = 'extracted' ORDER BY id LIMIT 1`, mapName).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("couldn't find the extracted zone set: %w", err)
	}
	zones, err := loadZoneRows(fencedQuerier{s}, "zone_set_zones", id)
	if err != nil {
		return nil, false, err
	}
	return zones, true, nil
}
