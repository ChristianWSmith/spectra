package models

// utilityWeaponKinds maps the canonical utility weapon names — exactly the
// strings demoinfocs' common.EquipmentType.String() emits for EqHE, EqFlash,
// EqSmoke, EqMolotov, EqIncendiary and EqDecoy, which is what extract's
// wepName/blastFor write into events.weapon — to the stored utility kind
// (utility_events.kind). Molotov ≡ Incendiary: both spellings denote the
// same fire nade, so they pair as one kind — a burn row may carry either
// (extract labels it from the inferno entity's m_nInfernoType, falling
// back to the demo event's hardcoded label when that is absent), and a
// throw always carries the projectile's own name.
//
// This map is the ONE definition of the utility set, read by:
//
//	analytics.rounds  DMG/UtilDmg aggregation → models.IsUtilityWeapon
//	analytics.utility utilKind                → models.UtilityWeaponKind
//	extract.handlers  common.Eq* enum gate    (the parser cannot see
//	                                           names before demoinfocs
//	                                           resolves them; pinned to
//	                                           this map by
//	                                           extract.TestUtilityWeaponSetsIdentical)
//
// Every producer of events.weapon emits EquipmentType.String(), so the
// exact-match lookup sees the same inputs in every layer.
var utilityWeaponKinds = map[string]string{
	"HE Grenade":         "he",
	"Flashbang":          "flash",
	"Smoke Grenade":      "smoke",
	"Molotov":            "molotov",
	"Incendiary Grenade": "molotov",
	"Decoy Grenade":      "decoy",
}

// UtilityPrices returns the utility grenades' buy prices ($) out of an
// extracted price table (equipment_prices — the game files' cost, the one
// price source), keyed by canonical weapon name. A grenade the table does not
// price, or prices at $0 or less, is ABSENT from the result: absence is
// "not extracted yet", never a $0 grenade, and no hardcoded table stands in
// for it. Non-utility names are never copied.
func UtilityPrices(prices map[string]int) map[string]int {
	out := make(map[string]int, len(utilityWeaponKinds))
	for name := range utilityWeaponKinds {
		if p, ok := prices[name]; ok && p > 0 {
			out[name] = p
		}
	}
	return out
}

// FreeSpawnPistolPrices is the extracted price of each free spawn-issued default
// sidearm (FreeSpawnPistolItems) the price set carries. A sidearm with no positive
// price is absent, never estimated.
func FreeSpawnPistolPrices(prices map[string]int) map[string]int {
	out := make(map[string]int, len(FreeSpawnPistolItems))
	for _, name := range FreeSpawnPistolItems {
		if p, ok := prices[name]; ok && p > 0 {
			out[name] = p
		}
	}
	return out
}

// The extracted game values (game_settings). The two loss bonus amounts are CS2 convars read
// from gamemode_competitive.cfg; the HE blast reach is the weapon_hegrenade m_flRange of the
// weapon data (weapons.vdata_c), a whole number of world units.
const (
	GameSettingLossBonus     = "cash_team_loser_bonus"
	GameSettingLossBonusStep = "cash_team_loser_bonus_consecutive_rounds"
	GameSettingHEBlastReach  = "weapon_hegrenade.m_flRange"
)

// CfgSettingKeys are the convars read from gamemode_competitive.cfg.
var CfgSettingKeys = []string{GameSettingLossBonus, GameSettingLossBonusStep}

// GameSettingKeys is every extracted game value, in the order the extraction delivers them.
var GameSettingKeys = []string{GameSettingLossBonus, GameSettingLossBonusStep, GameSettingHEBlastReach}

// IsUtilityWeapon reports whether weapon is one of CS2's six utility
// grenades. Matching is exact on the canonical names (every writer of
// events.weapon emits EquipmentType.String(); case variants never occur).
func IsUtilityWeapon(weapon string) bool {
	_, ok := utilityWeaponKinds[weapon]
	return ok
}

// UtilityWeaponKind returns the stored utility kind for a canonical utility
// weapon name ("" when the weapon is not utility). It is the set membership
// test of IsUtilityWeapon plus the name→kind projection the grenade pairing
// and utility_events rows store.
func UtilityWeaponKind(weapon string) string {
	return utilityWeaponKinds[weapon]
}

// WorldWeapon is the stored weapon name of a world kill — CS2's
// pseudo-weapon for world/self deaths (fall damage, environmental
// deaths, and the disconnect/kick-time self-kill: killer == victim,
// weapon World). The value is demoinfocs' EquipmentType.String() for the
// game event's `world` weapon (observed on every disconnect self-kill and
// on the golden demo's trailing suicides), so every writer of
// events.weapon emits exactly this string.
//
// It is THE one spelling every layer gates on: extract's agg.kill defers
// a World self-kill to flushWorldSelf, analytics.rounds' leaver-self-kill
// rule, the metric seeds' {{NOT_WORLD:…}} exclusion (internal/store — a
// statistic partitioned by weapon never yields World), and the frontend
// twin lib/weapontypes.js WORLD_WEAPON. Event surfaces deliberately keep
// World rows (they record what happened).
const WorldWeapon = "World"

// primaryWeapons/secondaryWeapons are THE source of the
// primary/secondary split: the frontend's sets are GENERATED from them
// (frontend/src/lib/replay/loadoutsets.generated.js, go generate in this
// package — pinned by TestGeneratedLoadoutJSIsCurrent; canonical
// EquipmentType.String() spellings, the same names the state stream's
// weapon/inventory fields carry). extract computes the state stream's
// stowed main-weapon ammo with these (internal/extract's scanWeapons),
// the card resolves the displayed main weapon with loadout.js's
// mainWeaponOf over the generated copy — one source, no twin to keep in
// step.
var primaryWeapons = map[string]struct{}{
	"Galil AR": {}, "FAMAS": {}, "AK-47": {}, "M4A4": {}, "M4A1": {}, "SG 553": {},
	"AUG": {}, "SSG 08": {}, "AWP": {}, "SCAR-20": {}, "G3SG1": {},
	"MP7": {}, "MP9": {}, "PP-Bizon": {}, "MAC-10": {}, "UMP-45": {},
	"P90": {}, "MP5-SD": {},
	"Sawed-Off": {}, "Nova": {}, "MAG-7": {}, "XM1014": {}, "M249": {}, "Negev": {},
}

// secondaryWeapons — sidearms (the Zeus rides with the pistols), the
// generated copy's other set (see primaryWeapons).
var secondaryWeapons = map[string]struct{}{
	"P2000": {}, "Glock-18": {}, "P250": {}, "Desert Eagle": {}, "Five-SeveN": {},
	"Dual Berettas": {}, "Tec-9": {}, "CZ75 Auto": {}, "USP-S": {}, "R8 Revolver": {},
	"Zeus x27": {},
}

// DefuseKitName is THE canonical defuse-kit spelling: exactly what
// demoinfocs' common.EquipmentType.String() emits for EqDefuseKit
// (equipment.go eqElementToName), which is what extract's wepName
// writes into events.weapon when item_pickup's `item` field reads
// "defuser" (eqNameToWeapon maps that classname onto EqDefuseKit). The
// mappack icon table (internal/mappack icons.go) and the frontend's
// icon lookup key on the same string.
const DefuseKitName = "Defuse Kit"

// IsKit reports whether weapon is a defuse kit — the CT gear whose
// possession is NOT carried by any demo stream as inventory (it lives
// in the pawn's m_pItemServices.m_bHasDefuser, demoinfocs'
// Player.HasDefuseKit) and which never appears in Weapons(). It exists
// so one layer decides "this name is the kit": extract's drop-row
// classification (dropCat → cat "kit") and the death-drop inference.
// Exact-match on the canonical name, like every classifier here.
func IsKit(weapon string) bool {
	return weapon == DefuseKitName
}

// KnifeWeapon is the stored weapon name of every knife model. The parser maps
// each knife's EquipmentType to this one name (content.go contentKnife), so
// events.weapon carries it for a knife kill or swing. It is THE spelling the
// metric seeds' {{KNIFE_WEAPON:…}} macro expands to.
const KnifeWeapon = contentKnife

// IsPrimaryWeapon reports whether weapon is a CS2 long gun (rifle, SMG,
// shotgun, LMG, sniper) — the FIRST choice for a player's main weapon.
// Exact-match on the canonical name (twin: loadout.js isPrimaryWeapon).
func IsPrimaryWeapon(weapon string) bool {
	_, ok := primaryWeapons[weapon]
	return ok
}

// IsSecondaryWeapon reports whether weapon is a sidearm — the fallback
// main weapon when no primary is carried (twin: loadout.js
// isSecondaryWeapon). NO starter-pistol fallback lives here: a caller that
// needs one opts in explicitly (loadout.js mainWeaponOf's `starter`).
func IsSecondaryWeapon(weapon string) bool {
	_, ok := secondaryWeapons[weapon]
	return ok
}

// WeaponDataKeys maps the canonical firearm names (the events.weapon spellings,
// demoinfocs' EquipmentType.String()) to the weapon data key of the same
// weapon (the CS2 weapon_ class name, what mappack.ExtractWeaponData keys its
// stats by). It is the ONE place the two spellings
// meet; analytics reads weapon max run speed through it. "M4A4" is weapon_m4a1
// and "M4A1" (the silenced M4A1-S) is weapon_m4a1_silencer. Knives and grenades
// are absent: they never fire a weapon_fire shot.
var WeaponDataKeys = map[string]string{
	"AK-47": "weapon_ak47", "M4A4": "weapon_m4a1", "M4A1": "weapon_m4a1_silencer",
	"Galil AR": "weapon_galilar", "FAMAS": "weapon_famas", "SG 553": "weapon_sg556",
	"AUG": "weapon_aug", "SSG 08": "weapon_ssg08", "AWP": "weapon_awp",
	"SCAR-20": "weapon_scar20", "G3SG1": "weapon_g3sg1",
	"MP7": "weapon_mp7", "MP9": "weapon_mp9", "PP-Bizon": "weapon_bizon",
	"MAC-10": "weapon_mac10", "UMP-45": "weapon_ump45", "P90": "weapon_p90",
	"MP5-SD":    "weapon_mp5sd",
	"Sawed-Off": "weapon_sawedoff", "Nova": "weapon_nova", "MAG-7": "weapon_mag7",
	"XM1014": "weapon_xm1014", "M249": "weapon_m249", "Negev": "weapon_negev",
	"P2000": "weapon_hkp2000", "Glock-18": "weapon_glock", "P250": "weapon_p250",
	"Desert Eagle": "weapon_deagle", "Five-SeveN": "weapon_fiveseven",
	"Dual Berettas": "weapon_elite", "Tec-9": "weapon_tec9", "CZ75 Auto": "weapon_cz75a",
	"USP-S": "weapon_usp_silencer", "R8 Revolver": "weapon_revolver",
}
