package cs2data

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"

	"github.com/ChristianWSmith/spectra/internal/mappack"
	"github.com/ChristianWSmith/spectra/internal/models"
)

// Database is database.json: the rows a read writes to the database, nothing else. Zones are the
// extracted set a read creates for the map (the game's zones as extracted, never a user's edit or
// a user's own zone set).
type Database struct {
	Packs   []PackRow         `json:"packs"`
	Weapons []WeaponRow       `json:"weapons"`
	Prices  map[string]int    `json:"prices"`
	Sides   map[string]string `json:"sides"`
	// GameSettings are the extracted game values (game_settings), keyed by name (models.GameSettingKeys).
	// A value the install did not give is absent, so an archive may lack any of them.
	GameSettings map[string]int `json:"gameSettings"`
}

// PackRow is one map's pack record: its map_packs row and its extracted zones.
type PackRow struct {
	Pack  models.MapPack `json:"pack"`
	Zones []models.Zone  `json:"zones"`
}

// WeaponRow is one weapon's stats row.
type WeaponRow struct {
	Key            string  `json:"key"`
	MaxRunSpeed    float64 `json:"maxRunSpeed"`
	MoveInaccuracy float64 `json:"moveInaccuracy"`
}

// EncodeDatabase is the database.json bytes of d.
func EncodeDatabase(d Database) ([]byte, error) {
	raw, err := json.MarshalIndent(d, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("export: database rows: %w", err)
	}
	return raw, nil
}

// DecodeDatabase parses and checks database.json before anything live changes. maps is the
// archive's manifest map list: every pack row names one of them, and the weapon data and prices
// must be present (a read always writes them). An unknown field, a wrong value or a missing part
// is an error, and nothing is returned.
func DecodeDatabase(raw []byte, maps []string) (Database, error) {
	var d Database
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&d); err != nil {
		return Database{}, fmt.Errorf("the database rows are damaged: %w", err)
	}
	if err := d.validate(maps); err != nil {
		return Database{}, fmt.Errorf("the database rows are not valid: %w", err)
	}
	return d, nil
}

func (d Database) validate(maps []string) error {
	inArchive := map[string]bool{}
	for _, m := range maps {
		inArchive[m] = true
	}
	seen := map[string]bool{}
	for _, p := range d.Packs {
		if !mappack.IsMapName(p.Pack.Map) || !inArchive[p.Pack.Map] {
			return fmt.Errorf("pack row for %q, which the archive does not carry", p.Pack.Map)
		}
		if seen[p.Pack.Map] {
			return fmt.Errorf("two pack rows for %q", p.Pack.Map)
		}
		seen[p.Pack.Map] = true
		if p.Pack.ExtractorVersion != mappack.ExtractorVersion {
			return fmt.Errorf("the pack row for %q was made by extractor version %d", p.Pack.Map, p.Pack.ExtractorVersion)
		}
		for _, z := range p.Zones {
			if z.Label == "" && z.Name == "" {
				return fmt.Errorf("a zone of %q has no name", p.Pack.Map)
			}
		}
	}
	if len(d.Weapons) == 0 {
		return errors.New("the weapon data is missing")
	}
	keys := map[string]bool{}
	for _, w := range d.Weapons {
		if w.Key == "" || keys[w.Key] {
			return fmt.Errorf("weapon row %q is empty or repeated", w.Key)
		}
		keys[w.Key] = true
		if !finite(w.MaxRunSpeed) || !finite(w.MoveInaccuracy) || w.MaxRunSpeed < 0 || w.MoveInaccuracy < 0 {
			return fmt.Errorf("weapon %q has a bad stat", w.Key)
		}
	}
	if len(d.Prices) == 0 {
		return errors.New("the equipment prices are missing")
	}
	known := make(map[string]bool, len(models.GameSettingKeys))
	for _, name := range models.GameSettingKeys {
		known[name] = true
	}
	for name, v := range d.GameSettings {
		if !known[name] || v < 0 {
			return fmt.Errorf("game setting %q (%d) is not valid", name, v)
		}
	}
	for k, v := range d.Prices {
		if k == "" || v < 0 {
			return fmt.Errorf("price %q is not valid", k)
		}
	}
	return nil
}

func finite(f float64) bool { return !math.IsNaN(f) && !math.IsInf(f, 0) }
