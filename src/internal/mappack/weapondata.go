package mappack

import (
	"encoding/json"
	"fmt"
	"os"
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

// ReadWeaponStats decodes scripts/weapons.vdata_c from the CS2 install (cs2 is
// the csgo directory) and returns max run speed and movement inaccuracy for
// every concrete weapon, keyed by weapon name. Concrete means a top-level
// weapon_ entry whose _class is a weapon class other than the abstract base.
// Values not set on the weapon are looked up through its _base chain.
func ReadWeaponStats(cs2 string) (map[string]data.WeaponStats, error) {
	root, err := weaponsRoot(cs2)
	if err != nil {
		return nil, err
	}
	return weaponStatsFromTree(root)
}

// ReadEquipmentPrices decodes the SAME scripts/weapons.vdata_c entry
// (one VPK read + one KV3 decode — no second decoder) and returns the buy
// price of every loadout-able item, keyed by the canonical equipment id
// (models.EquipmentKeys). The prices are the game's own m_nPrice values,
// resolved through each entry's _base chain like the movement stats. An
// item the file does not price is left out — never estimated.
func ReadEquipmentPrices(cs2 string) (map[string]int, error) {
	root, err := weaponsRoot(cs2)
	if err != nil {
		return nil, err
	}
	return equipmentPricesFromTree(root)
}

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

// ExtractWeaponData reads the weapon stats AND the equipment prices from
// the CS2 install and writes them next to each other (outPath is the
// weapons.json path; the prices land beside it as equipment_prices.json):
// ONE VPK read and ONE KV3 decode feed both files, so this is one
// extraction step, never a second decoder. It returns the number of weapons
// written. The stats file holds only the fields analytics reads. Prices
// failing to resolve does not fail the step (the stats are still usable);
// a missing prices file is reported by the asset gate, which asks for a
// re-extraction. opts.WithBudget takes the shared "weapons" work token for
// the run, the same pool the icon and sound jobs draw from
// (acquireSharedToken).
func ExtractWeaponData(cs2Dir, outPath string, opts ...ExtractOption) (int, error) {
	extractMu.Lock()
	defer extractMu.Unlock()
	var cfg extractConfig
	for _, opt := range opts {
		opt(&cfg)
	}
	release := cfg.acquireSharedToken("weapons")
	defer release()
	root, err := weaponsRoot(cs2Dir)
	if err != nil {
		return 0, err
	}
	stats, err := weaponStatsFromTree(root)
	if err != nil {
		return 0, err
	}
	raw, err := json.Marshal(stats)
	if err != nil {
		return 0, fmt.Errorf("weapons: encode: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(outPath), 0o755); err != nil {
		return 0, err
	}
	// Temp file + rename (writeFileAtomic): a crash mid-write must not leave
	// a truncated weapons.json that the completeness gate would accept.
	if err := writeFileAtomic(outPath, raw); err != nil {
		return 0, fmt.Errorf("weapons: write %s: %w", outPath, err)
	}
	// The equipment price table (canonical id → m_nPrice) sits BESIDE
	// weapons.json in the data dir; writing it in the same step is what
	// makes a game price change reach the derived buy thresholds on the
	// next extraction.
	if prices, err := equipmentPricesFromTree(root); err == nil {
		if enc, err := json.Marshal(prices); err == nil {
			pricePath := filepath.Join(filepath.Dir(outPath), data.EquipmentPriceFile)
			if err := writeFileAtomic(pricePath, enc); err != nil {
				return len(stats), fmt.Errorf("weapons: write %s: %w", pricePath, err)
			}
		}
	}
	return len(stats), nil
}
