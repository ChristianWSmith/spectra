package data

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// WeaponDataFile is the weapon-data file name inside RootDir. It is written
// by the in-app CS2 extractor (mappack.ExtractWeaponData) and read by
// analytics; it is never committed (Valve IP stays local).
const WeaponDataFile = "weapons.json"

// WeaponStats is one concrete weapon's movement numbers as read from the CS2
// install. Both values are the unscoped (index 0) entries of the weapon's
// m_flMaxSpeed and m_flInaccuracyMove arrays, after _base inheritance.
type WeaponStats struct {
	MaxRunSpeed    float32 `json:"max_run_speed"`
	MoveInaccuracy float32 `json:"move_inaccuracy"`
}

// MissingWeaponDataError reports that the weapon-data file has not been
// extracted yet. Analytics treats it as "metric unavailable", never as a
// reason to estimate values.
type MissingWeaponDataError struct {
	Path string
}

func (e *MissingWeaponDataError) Error() string {
	return fmt.Sprintf("weapon data not found at %s (run the CS2 data extraction)", e.Path)
}

// WeaponDataPath returns the weapons.json path under RootDir. It does not
// create the directory.
func WeaponDataPath() string {
	return filepath.Join(RootDir(), WeaponDataFile)
}

// LoadWeaponData reads the weapon-data file at path and returns the stats
// keyed by weapon name (for example "weapon_ak47"). A missing file returns a
// *MissingWeaponDataError that names the file.
func LoadWeaponData(path string) (map[string]WeaponStats, error) {
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, &MissingWeaponDataError{Path: path}
	}
	if err != nil {
		return nil, fmt.Errorf("weapon data: read %s: %w", path, err)
	}
	var out map[string]WeaponStats
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("weapon data: parse %s: %w", path, err)
	}
	return out, nil
}
