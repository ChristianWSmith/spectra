package mappack

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/ChristianWSmith/spectra/internal/data"
	"github.com/ChristianWSmith/spectra/internal/source2"
)

// weaponsEntry is the weapon definition file inside pak01_dir.vpk.
const weaponsEntry = "scripts/weapons.vdata_c"

// Keys in each weapon's KV3 block. The arrays are [unscoped, scoped]; index 0
// is the run speed and the movement inaccuracy used by counter-strafing.
const (
	weaponKeyMaxSpeed  = "m_flMaxSpeed"
	weaponKeyMoveInacc = "m_flInaccuracyMove"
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
	return weaponStatsFromTree(root)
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

// ExtractWeaponData reads the weapon stats from the CS2 install and writes them
// to outPath as JSON, keyed by weapon name. It returns the number of weapons
// written. The file holds only the two fields analytics reads. opts.WithBudget
// takes the shared "weapons" work token for the run, the same pool the icon
// and sound jobs draw from (acquireSharedToken).
func ExtractWeaponData(cs2Dir, outPath string, opts ...ExtractOption) (int, error) {
	extractMu.Lock()
	defer extractMu.Unlock()
	var cfg extractConfig
	for _, opt := range opts {
		opt(&cfg)
	}
	release := cfg.acquireSharedToken("weapons")
	defer release()
	stats, err := ReadWeaponStats(cs2Dir)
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
	return len(stats), nil
}
