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

// upsertMapPackTx writes a map's extracted pack record, replacing the map's previous row,
// on a given handle — the store or a transaction, so an extraction batch writes its packs
// in the batch's transaction. It is the store's only pack-row write (ApplyExtraction).
// packMapGate is the map-pack write's ONE name refusal — a pack row is
// for an official defuse map and nothing else (mappack.IsMapName) —
// over an arbitrary surface: the extraction's validate step runs it on
// the payload before the enqueue (ApplyExtraction), the pack write runs
// it on its transaction as the race backstop (upsertMapPackTx). One
// function, one wording, so the pre-check and the apply can never
// disagree about what they refuse.
func packMapGate(mapName string) error {
	if !mappack.IsMapName(mapName) {
		return fmt.Errorf("map packs are for official maps only; %q is not one", mapName)
	}
	return nil
}

func upsertMapPackTx(q queryExec, p models.MapPack) error {
	if err := packMapGate(p.Map); err != nil {
		return err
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
	// The pack's layers are the floor bands the talk anchors resolve their zones through.
	return markCommAnchorsBehind(q, p.Map)
}

// MapPack returns a map's extracted pack record. ok is false when the map has none.
func (s *Store) MapPack(mapName string) (models.MapPack, bool, error) {
	var p models.MapPack
	var transform, layers sql.NullString
	err := s.queryRow(`SELECT map, radar, transform, sites, spawns, layers, source, extracted_at, extractor_version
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

// MapPackNames lists the maps that have an extracted pack record, sorted by name.
func (s *Store) MapPackNames() ([]string, error) {
	rows, err := s.query(`SELECT map FROM map_packs ORDER BY map`)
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
