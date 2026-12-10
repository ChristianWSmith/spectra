package store

import (
	"database/sql"
	"errors"
	"fmt"

	"github.com/ChristianWSmith/spectra/internal/models"
)

// This file is the zone-event linkage surface (schema.sql event_zones and its
// fingerprint table zone_scans). The rows are written by analyze
// (analytics.Compute) and by the lazy ensure path that updates a stale linkage
// on read; the fingerprint says which effective zone set they were resolved
// against, so a zone-set write can mark them stale and the next read can tell.

// eventZoneCols are event_zones' own columns (match_id is the Replace* argument),
// pinned to the DDL by TestColumnListConstsMatchSchema.
const eventZoneCols = "src, seq, role, zone, zone_key"

// ReplaceEventZones swaps a match's zone-event linkages in one transaction and
// records zoneHash — the content hash of the effective zone set they were just
// resolved against — beside them, so the rows and their freshness record land
// together (a read that finds no matching record recomputes). An unknown zone is
// stored as NULL in BOTH columns (zone_key < 0 is the model's spelling of it).
// The write marks zone-touching metrics behind like every other analysis write
// (markTableWriteBehind → markMatchWritesBehind).
func (s *Store) ReplaceEventZones(matchID int64, rows []models.EventZone, zoneHash string) error {
	const op = "couldn't save the zone linkages"
	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("%s: %w", op, err)
	}
	defer func() { _ = tx.Rollback() }()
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
	if _, err := tx.Exec(`INSERT INTO zone_scans (match_id, zone_hash) VALUES (?, ?)
		ON CONFLICT(match_id) DO UPDATE SET zone_hash = excluded.zone_hash`, matchID, zoneHash); err != nil {
		return fmt.Errorf("%s: %w", op, err)
	}
	if err := markTableWriteBehind(tx, matchID, "event_zones"); err != nil {
		return fmt.Errorf("%s: %w", op, err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("%s: %w", op, err)
	}
	return nil
}

// EventZoneRows returns a match's stored zone-event linkages, ordered by source,
// seq and role (the deterministic read a caller caches by name).
func (s *Store) EventZoneRows(matchID int64) ([]models.EventZone, error) {
	rows, err := s.db.Query(
		`SELECT src, seq, role, zone, zone_key FROM event_zones
		 WHERE match_id = ? ORDER BY src, seq, role`, matchID)
	if err != nil {
		return nil, fmt.Errorf("couldn't read the zone linkages: %w", err)
	}
	defer rows.Close()
	var out []models.EventZone
	for rows.Next() {
		var r models.EventZone
		var zone sql.NullString
		var key sql.NullInt64
		if err := rows.Scan(&r.Src, &r.Seq, &r.Role, &zone, &key); err != nil {
			return nil, fmt.Errorf("couldn't read the zone linkages: %w", err)
		}
		r.MatchID = matchID
		// The unknown spelling is NULL in both columns; zone_key is the
		// flag (a position is never negative).
		r.ZoneKey = -1
		if key.Valid {
			r.ZoneKey = int(key.Int64)
			r.Zone = zone.String
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("couldn't read the zone linkages: %w", err)
	}
	return out, nil
}

// ZoneScanHash returns the effective-zone-set hash a match's linkages were last
// computed against. ok is false when the match has no record (never linked, or
// invalidated by a zone-set write) — the caller recomputes.
func (s *Store) ZoneScanHash(matchID int64) (string, bool, error) {
	var h string
	err := s.db.QueryRow(`SELECT zone_hash FROM zone_scans WHERE match_id = ?`, matchID).Scan(&h)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("couldn't read the zone scan record: %w", err)
	}
	return h, true, nil
}

// SetZoneLinkRefresh installs the linkage updater a read runs: main wires
// analytics.EnsureZoneLinks here, so internal/metrics can ask for a fresh
// linkage without importing the analytics package (the seam the metric read
// path shares with every other reader). nil (nothing installed) = a read takes
// the linkages as stored.
func (s *Store) SetZoneLinkRefresh(f func(matchID int64) error) {
	s.zoneLinkRefresh = f
}

// RefreshZoneLinks updates one match's zone-event linkages when the installed
// updater says they are missing or stale, and reports an update failure. A
// store with no updater, or a match that is gone, is not an error: the read
// goes on and sees the linkages as stored (an absent match yields no rows
// anyway).
func (s *Store) RefreshZoneLinks(matchID int64) error {
	if s.zoneLinkRefresh == nil || matchID <= 0 {
		return nil
	}
	if err := s.zoneLinkRefresh(matchID); err != nil && !errors.Is(err, ErrNotFound) {
		return err
	}
	return nil
}
