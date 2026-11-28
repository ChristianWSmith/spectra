package store

import "fmt"

// MapZone is one named zone of a map (a row of map_zones). X, Y, Z is the
// zone's origin, the label point. CX, CY, CZ is its hull centre in world
// space, used to pick between overlapping hulls. Planes is the convex hull in
// world space (see map_zone_planes); empty when the zone has no hull, in
// which case the centroid is the origin.
type MapZone struct {
	Map        string
	Place      string
	Label      string
	X, Y, Z    float64
	CX, CY, CZ float64
	Planes     [][4]float64
}

// ReplaceMapZones replaces every zone row and plane row of mapName with zones,
// in one transaction. A zone's zone_id is its index in zones, so zones that
// share a place name stay distinct. An empty zones list clears the map.
func (s *Store) ReplaceMapZones(mapName string, zones []MapZone) error {
	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("couldn't save the map zones: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	for _, q := range []string{
		`DELETE FROM map_zones WHERE map = ?`,
		`DELETE FROM map_zone_planes WHERE map = ?`,
	} {
		if _, err := tx.Exec(q, mapName); err != nil {
			return fmt.Errorf("couldn't save the map zones: %w", err)
		}
	}
	zstmt, err := tx.Prepare(`INSERT INTO map_zones (map, zone_id, place, label, x, y, z, cx, cy, cz) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`)
	if err != nil {
		return fmt.Errorf("couldn't save the map zones: %w", err)
	}
	defer zstmt.Close()
	pstmt, err := tx.Prepare(`INSERT INTO map_zone_planes (map, zone_id, plane, nx, ny, nz, d) VALUES (?, ?, ?, ?, ?, ?, ?)`)
	if err != nil {
		return fmt.Errorf("couldn't save the map zones: %w", err)
	}
	defer pstmt.Close()
	for i, z := range zones {
		if _, err := zstmt.Exec(mapName, i, z.Place, z.Label, z.X, z.Y, z.Z, z.CX, z.CY, z.CZ); err != nil {
			return fmt.Errorf("couldn't save the map zones: %w", err)
		}
		for j, p := range z.Planes {
			if _, err := pstmt.Exec(mapName, i, j, p[0], p[1], p[2], p[3]); err != nil {
				return fmt.Errorf("couldn't save the map zones: %w", err)
			}
		}
	}
	return tx.Commit()
}
