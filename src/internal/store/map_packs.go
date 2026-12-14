package store

import (
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/ChristianWSmith/spectra/internal/mappack"
	"github.com/ChristianWSmith/spectra/internal/models"
)

// This file is the map pack persistence surface (schema.sql map_packs). One row per official map;
// re-extraction replaces the row in place (rolling release).

// UpsertMapPack stores a map's extracted pack record, replacing the map's previous row.
func (s *Store) UpsertMapPack(p models.MapPack) error {
	return upsertMapPackTx(s.db, p)
}

// upsertMapPackTx is UpsertMapPack on a given handle (the store or a transaction), so an
// extraction batch writes its packs in the batch's transaction.
func upsertMapPackTx(q queryExec, p models.MapPack) error {
	if !mappack.IsMapName(p.Map) {
		return fmt.Errorf("map packs are for official maps only; %q is not one", p.Map)
	}
	if p.ExtractedAt.IsZero() {
		p.ExtractedAt = time.Now()
	}
	_, err := q.Exec(`INSERT INTO map_packs (map, radar, transform, sites, spawns, layers, source, extracted_at, extractor_version)
		VALUES (?, ?, NULLIF(?, ''), ?, ?, NULLIF(?, ''), ?, ?, ?)
		ON CONFLICT(map) DO UPDATE SET radar = excluded.radar, transform = excluded.transform,
			sites = excluded.sites, spawns = excluded.spawns, layers = excluded.layers,
			source = excluded.source, extracted_at = excluded.extracted_at,
			extractor_version = excluded.extractor_version`,
		p.Map, p.Radar, p.Transform, p.Sites, p.Spawns, p.Layers, p.Source, p.ExtractedAt, p.ExtractorVersion)
	if err != nil {
		return fmt.Errorf("couldn't save the map pack: %w", err)
	}
	return nil
}

// MapPack returns a map's extracted pack record. ok is false when the map has none.
func (s *Store) MapPack(mapName string) (models.MapPack, bool, error) {
	var p models.MapPack
	var transform, layers sql.NullString
	err := s.db.QueryRow(`SELECT map, radar, transform, sites, spawns, layers, source, extracted_at, extractor_version
		FROM map_packs WHERE map = ?`, mapName).
		Scan(&p.Map, &p.Radar, &transform, &p.Sites, &p.Spawns, &layers, &p.Source, &p.ExtractedAt, &p.ExtractorVersion)
	if errors.Is(err, sql.ErrNoRows) {
		return models.MapPack{}, false, nil
	}
	if err != nil {
		return models.MapPack{}, false, fmt.Errorf("couldn't read the map pack: %w", err)
	}
	p.Transform = transform.String
	p.Layers = layers.String
	return p, true, nil
}

// HasMapPack reports whether the map has an extracted pack record.
func (s *Store) HasMapPack(mapName string) (bool, error) {
	var n int
	err := s.db.QueryRow(`SELECT COUNT(*) FROM map_packs WHERE map = ?`, mapName).Scan(&n)
	if err != nil {
		return false, fmt.Errorf("couldn't read the map packs: %w", err)
	}
	return n > 0, nil
}

// MapPackNames lists the maps that have an extracted pack record, sorted by name.
func (s *Store) MapPackNames() ([]string, error) {
	rows, err := s.db.Query(`SELECT map FROM map_packs ORDER BY map`)
	if err != nil {
		return nil, fmt.Errorf("couldn't read the map packs: %w", err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, fmt.Errorf("couldn't read the map packs: %w", err)
		}
		out = append(out, name)
	}
	return out, rows.Err()
}
