package mappack

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/ChristianWSmith/spectra/internal/data"
	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/source2"
)

// weaponsEntry is the weapon definition file inside pak01_dir.vpk.
const weaponsEntry = "scripts/weapons.vdata_c"

// Keys in each weapon's KV3 block. The arrays are [unscoped, scoped]; index 0
// is the run speed and the movement inaccuracy used by counter-strafing.
const (
	weaponKeyMaxSpeed  = "m_flMaxSpeed"
	weaponKeyMoveInacc = "m_flInaccuracyMove"
	weaponKeyPrice     = "m_nPrice"
	weaponKeyBase      = "_base"
	weaponKeyClass     = "_class"
	weaponNamePrefix   = "weapon_"
	weaponBaseMaxDepth = 16
)

// weaponAbstractClass is the _class of the abstract CS base entry.
const weaponAbstractClass = "weapon_cs_base"

// weaponsRoot reads and decodes scripts/weapons.vdata_c from the CS2
// install (cs2 is the csgo directory) into its root KV3 map.
func weaponsRoot(cs2 string) (map[string]any, error) {
	v, err := openVPK(filepath.Join(cs2, "pak01_dir.vpk"))
	if err != nil {
		return nil, err
	}
	defer v.close()
	raw, found, err := v.read(weaponsEntry)
	if err != nil {
		return nil, fmt.Errorf("weapons: read %s: %w", weaponsEntry, err)
	}
	if !found {
		return nil, fmt.Errorf("weapons: %s not in pak01_dir.vpk", weaponsEntry)
	}
	blocks, err := source2.ParseResource(raw)
	if err != nil {
		return nil, fmt.Errorf("weapons: %w", err)
	}
	block, ok := source2.FindBlock(blocks, "DATA")
	if !ok {
		return nil, fmt.Errorf("weapons: %s has no DATA block", weaponsEntry)
	}
	kv, err := source2.Decode(block)
	if err != nil {
		return nil, fmt.Errorf("weapons: decode %s: %w", weaponsEntry, err)
	}
	root, _ := kv.Root.(map[string]any)
	return root, nil
}

// equipmentPricesFromTree prices the canonical equipment set out of the
// decoded root: canonical id → game entry key (models.EquipmentKeys) →
// m_nPrice, walking the entry's _base chain. Firearms, gear (item_kevlar /
// item_assaultsuit / item_defuser) and the six grenades all carry m_nPrice
// in this one file (verified against a real install 2026-12-06).
func equipmentPricesFromTree(root map[string]any) (map[string]int, error) {
	out := make(map[string]int, len(models.EquipmentKeys))
	for name, key := range models.EquipmentKeys {
		price, ok := resolveWeaponNumber(root, key, weaponKeyPrice)
		if !ok || price <= 0 {
			continue // unpriced (or free, e.g. a knife) — omitted, never estimated
		}
		out[name] = int(price)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("weapons: no %s on any loadout item", weaponKeyPrice)
	}
	return out, nil
}

// weaponStatsFromTree picks the concrete weapon entries out of the decoded
// root and resolves their two stats. A concrete weapon missing either stat is
// left out rather than estimated. An empty result is an error, since it means
// the file layout changed.
func weaponStatsFromTree(root map[string]any) (map[string]data.WeaponStats, error) {
	out := make(map[string]data.WeaponStats)
	for name, val := range root {
		if !strings.HasPrefix(name, weaponNamePrefix) {
			continue
		}
		entry, ok := val.(map[string]any)
		if !ok {
			continue
		}
		// weapon_base (class weapon_cs_base) is the abstract root every
		// concrete weapon inherits from; knives and skins carry their own
		// weapon_ classes and are concrete.
		if class, _ := entry[weaponKeyClass].(string); !strings.HasPrefix(class, weaponNamePrefix) || class == weaponAbstractClass {
			continue
		}
		speed, okSpeed := resolveWeaponNumber(root, name, weaponKeyMaxSpeed)
		inacc, okInacc := resolveWeaponNumber(root, name, weaponKeyMoveInacc)
		if !okSpeed || !okInacc {
			continue
		}
		out[name] = data.WeaponStats{MaxRunSpeed: float32(speed), MoveInaccuracy: float32(inacc)}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("weapons: no concrete weapon_ entries with %s and %s", weaponKeyMaxSpeed, weaponKeyMoveInacc)
	}
	return out, nil
}

// resolveWeaponNumber returns the unscoped (index 0) value of key for the
// named weapon, walking the _base chain when the entry does not set it.
func resolveWeaponNumber(root map[string]any, name, key string) (float64, bool) {
	cur := name
	for depth := 0; depth < weaponBaseMaxDepth; depth++ {
		entry, ok := root[cur].(map[string]any)
		if !ok {
			return 0, false
		}
		if v, ok := entry[key]; ok {
			return firstNumber(v)
		}
		base, _ := entry[weaponKeyBase].(string)
		if base == "" {
			return 0, false
		}
		cur = base
	}
	return 0, false
}

// firstNumber returns a KV3 scalar or the first element of a KV3 array as a
// float64.
func firstNumber(v any) (float64, bool) {
	if arr, ok := v.([]any); ok {
		if len(arr) == 0 {
			return 0, false
		}
		v = arr[0]
	}
	switch n := v.(type) {
	case float64:
		return n, true
	case int64:
		return float64(n), true
	case uint64:
		return float64(n), true
	}
	return 0, false
}

// WeaponData is one weapon extraction's result: the weapon stats (weapons table) and the
// equipment prices (equipment_prices). The extraction does not write them; the caller
// delivers them into the database after the run's files are promoted (the extraction's
// batch apply in package main).
type WeaponData struct {
	Stats  map[string]data.WeaponStats
	Prices map[string]int
	// Sides is each priced loadout item's purchase side from items_game.txt: "t", "ct", or ""
	// for both sides (equipmentSidesFromText).
	Sides map[string]string
	// GameSettings are the extracted game values (models.GameSettingKeys): the two loss bonus amounts
	// from gamemode_competitive.cfg and the HE blast reach from the weapon data. A value the install
	// does not give usably is absent from the map, never estimated (gamesettings.go).
	GameSettings map[string]int
	// Notes are the non-failing findings of the read: each absent game value, named.
	Notes []string
}

// ExtractWeaponData reads the weapon stats AND the equipment prices from the CS2 install:
// ONE VPK read and ONE KV3 decode feed both, so this is one extraction step, never a second
// decoder. A decode failure (the game's layout changed, or no entry carries the value) fails
// the step; nothing is returned for the caller to deliver in that case. opts.WithBudget takes
// the shared "weapons" work token for the run, the same pool the icon and sound jobs draw
// from (acquireSharedToken).
func ExtractWeaponData(cs2Dir string, opts ...ExtractOption) (WeaponData, error) {
	extractMu.Lock()
	defer extractMu.Unlock()
	var cfg extractConfig
	for _, opt := range opts {
		opt(&cfg)
	}
	release, ok := cfg.acquireSharedToken("weapons")
	if !ok {
		return WeaponData{}, context.Canceled
	}
	defer release()
	root, err := weaponsRoot(cs2Dir)
	if err != nil {
		return WeaponData{}, err
	}
	stats, err := weaponStatsFromTree(root)
	if err != nil {
		return WeaponData{}, err
	}
	prices, err := equipmentPricesFromTree(root)
	if err != nil {
		return WeaponData{}, err
	}
	sides, err := equipmentSidesFromItems(cs2Dir)
	if err != nil {
		return WeaponData{}, err
	}
	settings, notes := ExtractGameSettings(cs2Dir)
	if reach, ok := heBlastReachFromTree(root); ok {
		settings[models.GameSettingHEBlastReach] = reach
	} else {
		notes = append(notes, "game settings: weapon_hegrenade m_flRange is not a positive number; the HE blast circle stays off")
	}
	return WeaponData{Stats: stats, Prices: prices, Sides: sides, GameSettings: settings, Notes: notes}, nil
}

// equipmentSidesFromItems reads scripts/items/items_game.txt from the CS2 install (cs2 is the
// csgo directory) and returns each loadout item's purchase side.
func equipmentSidesFromItems(cs2 string) (map[string]string, error) {
	v, err := openVPK(filepath.Join(cs2, "pak01_dir.vpk"))
	if err != nil {
		return nil, err
	}
	defer v.close()
	raw, found, err := v.read(itemsGameEntry)
	if err != nil {
		return nil, fmt.Errorf("items_game: read %s: %w", itemsGameEntry, err)
	}
	if !found {
		return nil, fmt.Errorf("items_game: %s not in pak01_dir.vpk", itemsGameEntry)
	}
	return equipmentSidesFromText(raw, models.EquipmentKeys)
}
