package store

import (
	"database/sql"
	"fmt"

	"github.com/ChristianWSmith/spectra/internal/models"
)

// This file is the zone-event linkage surface (schema.sql event_zones). ZoneLinks
// is an ordinary stamped derivation: its rows are written by analyze
// (analytics.ComputeContextProgress) through ReplaceEventZonesTx in the same transaction as its
// stamp. Reads only read the stored rows. A zone-set write deletes the map's
// ZoneLinks stamps (zoneSetChanged), which marks those matches behind until the
// next recompute batch re-links them.

// eventZoneCols are event_zones' own columns (match_id is the Replace* argument),
// pinned to the DDL by TestColumnListConstsMatchSchema.
const eventZoneCols = "src, seq, role, zone, zone_key"

// ReplaceEventZones is the non-transactional writer of the ZoneLinks derivation:
// it swaps a match's zone-event linkages and stamps (match, 'ZoneLinks') with
// fingerprint, in one transaction (WriteDerivation). An unknown zone is stored as NULL in BOTH columns (zone_key
// < 0 is the model's spelling of it). The write marks zone-touching metrics
// behind like every other analysis write (markTableWriteBehind).
func (s *Store) ReplaceEventZones(matchID int64, rows []models.EventZone, fingerprint string) error {
	return s.WriteDerivation(matchID, ZoneLinksDerivation, fingerprint, func(tx *sql.Tx) error {
		return ReplaceEventZonesTx(tx, matchID, rows)
	})
}

// ZoneLinksDerivation is the registry name of the zone-linkage derivation (the
// stamp key in match_derivation_stamps).
const ZoneLinksDerivation = "ZoneLinks"

// ReplaceEventZonesTx swaps a match's zone-event linkages inside the caller's
// transaction (the ZoneLinks writer; WriteDerivation runs it beside the stamp).
func ReplaceEventZonesTx(tx *sql.Tx, matchID int64, rows []models.EventZone) error {
	const op = "couldn't save the zone linkages"
	if _, err := tx.Exec(`DELETE FROM event_zones WHERE match_id = ?`, matchID); err != nil {
		return fmt.Errorf("%s: %w", op, err)
	}
	stmt, err := tx.Prepare(`INSERT INTO event_zones (match_id, ` + eventZoneCols + `)
		VALUES (?, ?, ?, ?, ?, ?)`)
	if err != nil {
		return fmt.Errorf("%s: %w", op, err)
	}
	defer stmt.Close()
	for _, r := range rows {
		var zone any
		var key any
		if r.ZoneKey >= 0 {
			zone, key = r.Zone, r.ZoneKey
		}
		if _, err := stmt.Exec(matchID, r.Src, r.Seq, r.Role, zone, key); err != nil {
			return fmt.Errorf("%s: %w", op, err)
		}
	}
	if err := markTableWriteBehind(tx, matchID, "event_zones"); err != nil {
		return fmt.Errorf("%s: %w", op, err)
	}
	return nil
}
