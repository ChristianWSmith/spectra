package mappack

import (
	"fmt"
	"path/filepath"
	"strings"
	"sync"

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

// priceSink receives ONE weapon job's freshly decoded equipment price set
// (canonical id → m_nPrice) at job completion. It is registered ONCE from
// the composition root (equipmentPriceSink in weaponjob.go, wired by
// main.go for the GUI and cli_extract.go for `spectra -extract`) and
// delivers into the store's equipment_prices table — THE single source of
// truth for every price reader (GetAnalysisInput, PricesAvailable,
// GetEquipmentCatalog). There is deliberately no price FILE: extraction is
// the only path prices ever arrive on, and the store's bump-on-diff
// write (SetEquipmentPrices) is the price-change invalidation.
//
// A nil sink means prices can never land, so delivery fails loudly — the
// old file writer swallowed every error (`if …; err == nil`), which is how
// an extraction could "succeed" while the loadout editor stayed blocked.
var (
	priceSinkMu sync.Mutex
	priceSink   func(map[string]int) error
)

// SetEquipmentPriceSink registers the price sink and returns the previous
// one (nil when none) so a caller or a test can restore it.
func SetEquipmentPriceSink(fn func(map[string]int) error) func(map[string]int) error {
	priceSinkMu.Lock()
	defer priceSinkMu.Unlock()
	prev := priceSink
	priceSink = fn
	return prev
}

// deliverEquipmentPrices hands one extracted price set to the registered
// sink. No registered sink is an error, never a silent skip.
func deliverEquipmentPrices(prices map[string]int) error {
	priceSinkMu.Lock()
	sink := priceSink
	priceSinkMu.Unlock()
	if sink == nil {
		return fmt.Errorf("equipment prices: no price sink registered (wire SetEquipmentPriceSink where the store is opened)")
	}
	return sink(prices)
}

// extractEquipmentPrices decodes the price set from the already-decoded
// weapons tree and delivers it through the sink. Both failures surface:
// a decode miss (no m_nPrice anywhere — the game's layout changed) and a
// delivery failure (the store write) each return an error, so the weapon
// step reports them instead of continuing without prices.
func extractEquipmentPrices(root map[string]any) error {
	prices, err := equipmentPricesFromTree(root)
	if err != nil {
		return err
	}
	if err := deliverEquipmentPrices(prices); err != nil {
		return fmt.Errorf("equipment prices: %w", err)
	}
	return nil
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

// weaponStatsSinkMu and weaponStatsSink hold the registered weapon stats sink (the
// composition root wires the store writer, like the price sink). A nil sink is an
// error: the stats must land, never be silently dropped.
var (
	weaponStatsSinkMu sync.Mutex
	weaponStatsSink   func(map[string]data.WeaponStats) error
)

// SetWeaponStatsSink registers the weapon stats sink and returns the previous one
// (nil when none) so a caller or a test can restore it.
func SetWeaponStatsSink(fn func(map[string]data.WeaponStats) error) func(map[string]data.WeaponStats) error {
	weaponStatsSinkMu.Lock()
	defer weaponStatsSinkMu.Unlock()
	prev := weaponStatsSink
	weaponStatsSink = fn
	return prev
}

// deliverWeaponStats hands one extracted stats set to the registered sink.
func deliverWeaponStats(stats map[string]data.WeaponStats) error {
	weaponStatsSinkMu.Lock()
	sink := weaponStatsSink
	weaponStatsSinkMu.Unlock()
	if sink == nil {
		return fmt.Errorf("weapons: no weapon stats sink registered (wire SetWeaponStatsSink where the store is opened)")
	}
	return sink(stats)
}

// ExtractWeaponData reads the weapon stats AND the equipment prices from
// the CS2 install: ONE VPK read and ONE KV3 decode feed both, so this is
// one extraction step, never a second decoder. The stats are DELIVERED to
// the registered weapon stats sink (SetWeaponStatsSink), which writes the
// store's weapons table directly — there is no weapons.json. The prices are
// DELIVERED to the registered price sink (SetEquipmentPriceSink) the same way.
// Both a decode failure and a delivery failure fail the step (returned,
// reported in the extraction output): an extraction that cannot make its data
// land must be visible, never a silent skip. opts.WithBudget takes the shared
// "weapons" work token for the run, the same pool the icon and sound jobs draw
// from (acquireSharedToken). It returns the number of weapons delivered.
func ExtractWeaponData(cs2Dir string, opts ...ExtractOption) (int, error) {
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
	// The price set rides the same decode and crosses into the store HERE,
	// before any file is touched: a price failure fails the step (and thus
	// the whole staged run) instead of promoting an extraction that left
	// the thresholds unvalued.
	if err := extractEquipmentPrices(root); err != nil {
		return 0, err
	}
	if err := deliverWeaponStats(stats); err != nil {
		return 0, fmt.Errorf("weapons: save: %w", err)
	}
	return len(stats), nil
}
