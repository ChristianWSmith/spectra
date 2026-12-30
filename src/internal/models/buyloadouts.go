package models

import "sort"

// Side-specific, loadout-derived buy thresholds (owner brief 2026-12-06).
//
// The analysis rule no longer takes two GLOBAL monetary thresholds from
// analysis_config. Instead the user defines FOUR one-player loadouts (the
// item list a player on that side buys to force / to full-buy), and each
// team threshold is DERIVED at read time:
//
//	team threshold = (sum of one player's loadout prices) × 5
//
// Only the item lists persist (buy_loadouts, store). The derived dollar
// values are never stored: the one authoritative representation is the item
// lists, re-valued against the CURRENT extracted prices (equipment_prices,
// written by the CS2 extractor from the game's own m_nPrice keys) on every
// read. A price change therefore shifts every threshold.

// LoadoutItem is one item in a loadout definition: the canonical equipment
// id (the icon-manifest / demoinfocs equipment name — "AK-47",
// "Kevlar + Helmet", "Defuse Kit") and how many the player buys (1 for
// armor and weapons; utilities may stack).
type LoadoutItem struct {
	ID  string `json:"id"`
	Qty int    `json:"qty"`
}

// SideLoadouts is one loadout definition's two sides. Side keys are the
// stored side spellings ("t" / "ct").
type SideLoadouts struct {
	T  []LoadoutItem `json:"t"`
	CT []LoadoutItem `json:"ct"`
}

// BuyLoadouts is the persisted definition set: which items a player on each
// side buys to force-buy and to full-buy. This IS the rule definition — the
// thresholds it derives are computed from it, never persisted.
type BuyLoadouts struct {
	Force SideLoadouts `json:"force"`
	Full  SideLoadouts `json:"full"`
}

// SideValues carries one derived value per side.
type SideValues struct {
	T  int `json:"t"`
	CT int `json:"ct"`
}

// BuyValues are the derived dollar values for one loadout pair: the
// per-player loadout value and the team threshold it produces (× 5, a CS2
// team of five). Computed live from current prices, never stored.
type BuyValues struct {
	Force     SideValues `json:"force"`
	Full      SideValues `json:"full"`
	TeamForce SideValues `json:"teamForce"`
	TeamFull  SideValues `json:"teamFull"`
}

// BuyThresholds is what the classification rule consumes: the TEAM
// equipment threshold per side, per class (each already multiplied by
// five), plus the PER-PLAYER full-buy values the Hero rule compares each
// individual player against.
type BuyThresholds struct {
	ForceT  int
	ForceCT int
	FullT   int
	FullCT  int
	// PlayerFullT / PlayerFullCT are the full loadout's own per-player
	// value — the Hero buy's threshold (owner brief 2026-12-06): exactly
	// one player at or above it, with the side's team total under the
	// force threshold, is a Hero. NOT ×5, never independently
	// configurable (it IS FullT/FullCT ÷ 5's source — both derive from
	// the same one-player loadout in DeriveBuyValues), and never scaled
	// by connected players.
	PlayerFullT  int
	PlayerFullCT int
}

// BuyRules is the analysis input bundle: the derived thresholds plus
// whether the current prices covered every loadout item. Ready = false
// means no threshold could be derived (prices not extracted yet), and the
// classification pass stores no round classes rather than guessing one.
//
// UtilityPrices are the utility grenades' extracted prices (UtilityPrices): the
// death-utility derivation reads them, so they travel with the rules bundle.
// They are excluded from the Buy fingerprint (json:"-"); the derivation that
// reads them declares its own input (analytics InUtilPrices). Absent = not priced.
type BuyRules struct {
	Thresholds    BuyThresholds
	Ready         bool
	UtilityPrices map[string]int `json:"-"`
	// WeaponSpeeds are the weapons' max run speeds (weapon_key -> units/s, the weapons
	// table's max_run_speed): the AimFacts counter-strafe threshold reads them. Excluded
	// from the Buy fingerprint (json:"-"); AimFacts declares its own input (InWeaponSpeeds).
	WeaponSpeeds map[string]float64 `json:"-"`
	// FreePistolPrices are the extracted prices of the free spawn-issued default
	// sidearms (FreeSpawnPistolPrices: canonical name -> $). Absent = unpriced. Excluded
	// from the Buy fingerprint (json:"-"); FreePistols declares its own input
	// (InFreePistolPrices).
	FreePistolPrices map[string]int `json:"-"`
	// GameSettings are the extracted CS2 game values (GameSettingKeys: name -> integer; the loss
	// bonus amounts from gamemode_competitive.cfg and the HE blast reach from the weapon data). Excluded
	// from the Buy fingerprint (json:"-"); LossBonus declares its own input (InGameSettings).
	GameSettings map[string]int `json:"-"`
}

// loadoutSides is the deterministic iteration order of a side pair.
var loadoutSides = []struct {
	key string
	get func(SideLoadouts) []LoadoutItem
}{
	{"t", func(s SideLoadouts) []LoadoutItem { return s.T }},
	{"ct", func(s SideLoadouts) []LoadoutItem { return s.CT }},
}

// loadoutValue prices one side's loadout: the sum of every item's unit
// price × quantity. ok is false when any item's price is unknown — a
// partial sum would fabricate a threshold, so the caller derives nothing.
func loadoutValue(items []LoadoutItem, prices map[string]int) (int, bool) {
	total := 0
	for _, it := range items {
		price, ok := prices[it.ID]
		if !ok {
			return 0, false
		}
		qty := it.Qty
		if qty <= 0 {
			qty = 1
		}
		total += price * qty
	}
	return total, true
}

// DeriveBuyValues values all four loadouts against the current prices. ok is
// false when ANY of the four cannot be valued (an unknown item, or no
// prices at all) — the caller then reports "prices unavailable" and shows
// nothing rather than a half-derived answer.
// DATA-BOUNDARY-EXCEPTION-4 — A configuration surface's draft is valued against stored prices at read and never persisted — configuration is not data; declared in PRODUCT.md §classes (configuration is not data).
func DeriveBuyValues(l BuyLoadouts, prices map[string]int) (BuyValues, bool) {
	var v BuyValues
	for _, side := range loadoutSides {
		force, ok := loadoutValue(side.get(l.Force), prices)
		if !ok {
			return BuyValues{}, false
		}
		full, ok := loadoutValue(side.get(l.Full), prices)
		if !ok {
			return BuyValues{}, false
		}
		switch side.key {
		case "t":
			v.Force.T, v.Full.T = force, full
			v.TeamForce.T, v.TeamFull.T = force*5, full*5
		case "ct":
			v.Force.CT, v.Full.CT = force, full
			v.TeamForce.CT, v.TeamFull.CT = force*5, full*5
		}
	}
	return v, true
}

// DeriveBuyThresholds turns loadouts into the team thresholds the
// classification rule compares a side's freeze-end equip against. Ready is
// false when any loadout item's price is unknown (see DeriveBuyValues).
// DATA-BOUNDARY-EXCEPTION-4 — A configuration surface's draft is valued against stored prices at read and never persisted — configuration is not data; declared in PRODUCT.md §classes (configuration is not data).
func DeriveBuyThresholds(l BuyLoadouts, prices map[string]int) BuyRules {
	utils := UtilityPrices(prices)
	v, ok := DeriveBuyValues(l, prices)
	if !ok {
		return BuyRules{UtilityPrices: utils}
	}
	return BuyRules{
		Thresholds: BuyThresholds{
			ForceT: v.TeamForce.T, ForceCT: v.TeamForce.CT,
			FullT: v.TeamFull.T, FullCT: v.TeamFull.CT,
			PlayerFullT: v.Full.T, PlayerFullCT: v.Full.CT,
		},
		Ready:         true,
		UtilityPrices: utils,
	}
}

// DefaultBuyLoadouts is THE seed of buy_loadouts (store.GetLoadouts' miss
// path). One player's items, quantity 1 each:
//
//	T  force = Glock-18 + Kevlar + Helmet + MAC-10     CT force = USP-S + Kevlar Vest + MP9
//	T  full  = Glock-18 + Kevlar + Helmet + AK-47      CT full  = USP-S + Kevlar Vest + M4A1
//
// Names are the canonical equipment names (the icon-manifest keys): the
// owner's "vest + helmet" is "Kevlar + Helmet" (item_assaultsuit), "vest
// without helmet" is "Kevlar Vest" (item_kevlar), and the silenced M4A1-S
// is "M4A1" (demoinfocs' EquipmentType spelling for weapon_m4a1_silencer).
//
// SPAWN PISTOL PRICE SEMANTICS (owner brief 2026-12-07): every player is
// ISSUED their sidearm at round start (Glock-18 on T, USP-S on CT — the
// side sets in loadoutdefs.js), so both defaults carry it — omitting it
// "subtly throws off the numbers". It is listed at its FULL BUY PRICE, not
// at $0, and that is the reading the model already uses: a loadout is a
// list of the EQUIPMENT one player HOLDS, valued like the equipment value
// it is compared against (the freeze-end / round-start equipment value the
// classification reads counts the granted pistol at $200 although nobody
// spent it — CS2.md "Free spawn-issued default pistol inside equipment
// value"). A $0-priced row would therefore make the threshold and the
// measured equip disagree by exactly the granted pistols on both sides.
// The loadout is an equipment-value model, never a spend model: nothing
// here records what a player SPENT. The granted pistol also vanishes from
// equipment value the moment the player upgrades their sidearm, so a
// player who bought a real sidearm does not carry this $200 any more —
// which is precisely why the item belongs on the default list.
func DefaultBuyLoadouts() BuyLoadouts {
	return BuyLoadouts{
		Force: SideLoadouts{
			T:  []LoadoutItem{{ID: "Glock-18", Qty: 1}, {ID: "Kevlar + Helmet", Qty: 1}, {ID: "MAC-10", Qty: 1}},
			CT: []LoadoutItem{{ID: "USP-S", Qty: 1}, {ID: "Kevlar Vest", Qty: 1}, {ID: "MP9", Qty: 1}},
		},
		Full: SideLoadouts{
			T:  []LoadoutItem{{ID: "Glock-18", Qty: 1}, {ID: "Kevlar + Helmet", Qty: 1}, {ID: "AK-47", Qty: 1}},
			CT: []LoadoutItem{{ID: "USP-S", Qty: 1}, {ID: "Kevlar Vest", Qty: 1}, {ID: "M4A1", Qty: 1}},
		},
	}
}

// Equipment categories (the GetEquipmentCatalog contract's vocabulary).
const (
	CategoryPrimary   = "primary"
	CategorySecondary = "secondary"
	CategoryArmor     = "armor"
	CategoryUtility   = "utility"
	CategoryKit       = "kit"
)

// equipmentExtras maps the catalog items WeaponDataKeys does not carry
// (it holds firearms only): the armor, the defuse kit and the Zeus, plus
// the six utility grenades. Values are the game-file entry keys of
// scripts/weapons.vdata_c, whose m_nPrice is the item's buy price.
var equipmentExtras = map[string]string{
	"Zeus x27":           "weapon_taser",
	"Kevlar Vest":        "item_kevlar",
	"Kevlar + Helmet":    "item_assaultsuit",
	"Defuse Kit":         "item_defuser",
	"HE Grenade":         "weapon_hegrenade",
	"Flashbang":          "weapon_flashbang",
	"Smoke Grenade":      "weapon_smokegrenade",
	"Molotov":            "weapon_molotov",
	"Incendiary Grenade": "weapon_incgrenade",
	"Decoy Grenade":      "weapon_decoy",
}

// EquipmentKeys is EVERY item a loadout may name, mapped to its game-file
// entry key: the firearms (WeaponDataKeys) plus the armor/kit/Zeus and the
// six grenades (equipmentExtras). It is THE id space of LoadoutItem.ID, of
// GetEquipmentCatalog and of the extracted equipment price table — one
// canonical map, never re-spelled at a call site.
var EquipmentKeys = func() map[string]string {
	out := make(map[string]string, len(WeaponDataKeys)+len(equipmentExtras))
	for k, v := range WeaponDataKeys {
		out[k] = v
	}
	for k, v := range equipmentExtras {
		out[k] = v
	}
	return out
}()

// CatalogItem is one entry of GetEquipmentCatalog: the canonical id, its
// category and the extracted buy price.
type CatalogItem struct {
	ID       string `json:"id"`
	Category string `json:"category"`
	Price    int    `json:"price"`
	// Side is the side that may BUY the item: "t" or "ct" (one side only), "" for both sides
	// (items_game.txt used_by_classes, see mappack).
	Side string `json:"side"`
}

// catalogCategories lists each id in a stable order, grouped by category
// (the contract's group order: primary, secondary, armor, utility, kit —
// `kit` is the editor's "Miscellaneous" heading: the defuse kit and the
// Zeus x27, since a player may hold both and "Defuse kit" would no longer
// name the category).
func catalogCategories() []CatalogItem {
	out := make([]CatalogItem, 0, len(EquipmentKeys))
	add := func(ids map[string]struct{}, cat string) {
		keys := make([]string, 0, len(ids))
		for id := range ids {
			if _, ok := EquipmentKeys[id]; ok {
				keys = append(keys, id)
			}
		}
		sort.Strings(keys)
		for _, id := range keys {
			out = append(out, CatalogItem{ID: id, Category: cat})
		}
	}
	add(primaryWeapons, CategoryPrimary)
	// secondaryWeapons keeps the Zeus (it rides with the pistols for the
	// state stream's classification — see weapons.go), but the CATALOG
	// puts the Zeus in the Miscellaneous category below.
	secondary := make(map[string]struct{}, len(secondaryWeapons))
	for id := range secondaryWeapons {
		if id == "Zeus x27" {
			continue
		}
		secondary[id] = struct{}{}
	}
	add(secondary, CategorySecondary)
	add(map[string]struct{}{"Kevlar Vest": {}, "Kevlar + Helmet": {}}, CategoryArmor)
	util := make(map[string]struct{}, len(utilityWeaponKinds))
	for name := range utilityWeaponKinds {
		util[name] = struct{}{}
	}
	add(util, CategoryUtility)
	add(map[string]struct{}{DefuseKitName: {}, "Zeus x27": {}}, CategoryKit)
	return out
}

// EquipmentCatalog returns every loadout-able item with its CURRENT price and purchase side,
// grouped primary → secondary → armor → utility → kit. An item whose price
// the extraction has not produced is OMITTED (never a fabricated "$0"):
// with no extracted prices the catalog is empty, which is the honest
// "prices unavailable" signal beside AnalysisConfigView.PricesAvailable.
func EquipmentCatalog(prices map[string]int, sides map[string]string) []CatalogItem {
	out := catalogCategories()
	kept := out[:0]
	for _, c := range out {
		if price, ok := prices[c.ID]; ok && price > 0 {
			c.Price = price
			c.Side = sides[c.ID]
			kept = append(kept, c)
		}
	}
	return kept
}

// ItemSideAllowed reports whether side ("t" or "ct") may BUY an item whose extracted purchase side
// is itemSide ("" for both sides). This is the one rule both the server check and the editor's
// pre-flight apply; the editor reads the same extracted side.
func ItemSideAllowed(itemSide, side string) bool {
	return itemSide == "" || itemSide == side
}
