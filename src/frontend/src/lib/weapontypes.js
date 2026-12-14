// The weapon types a player's weapons group by (the Match Weapons and Aim tabs, CR-081). A firearm is
// listed by its canonical events.weapon spelling, the same names as lib/replay/bullets.js GUN_WEAPONS and
// lib/components/FilterBar.svelte COMMON_WEAPONS. A name not listed (a knife, the C4, the Zeus) is 'other'.
// The types, in display order (CR3-071): rifle first, pistol second to last, other last; SMG, heavy (shotguns
// and machine guns) and sniper keep their place between them.

const WEAPON_TYPE_OF = Object.freeze({
  'P2000': 'pistol', 'Glock-18': 'pistol', 'P250': 'pistol', 'Desert Eagle': 'pistol', 'Five-SeveN': 'pistol',
  'Dual Berettas': 'pistol', 'Tec-9': 'pistol', 'CZ75 Auto': 'pistol', 'USP-S': 'pistol', 'R8 Revolver': 'pistol',
  'MP7': 'smg', 'MP9': 'smg', 'PP-Bizon': 'smg', 'MAC-10': 'smg', 'UMP-45': 'smg', 'P90': 'smg', 'MP5-SD': 'smg',
  'Sawed-Off': 'heavy', 'Nova': 'heavy', 'MAG-7': 'heavy', 'XM1014': 'heavy', 'M249': 'heavy', 'Negev': 'heavy',
  'Galil AR': 'rifle', 'FAMAS': 'rifle', 'AK-47': 'rifle', 'M4A4': 'rifle', 'M4A1': 'rifle', 'SG 553': 'rifle', 'AUG': 'rifle',
  'SSG 08': 'sniper', 'AWP': 'sniper', 'SCAR-20': 'sniper', 'G3SG1': 'sniper',
});
// The grenades: thrown utility, never a weapon of a player's expansion.
// The grenades in the app's canonical order (the Go utilityWeaponKinds order, models/weapons.go).
export const GRENADE_ORDER = Object.freeze(['HE Grenade', 'Flashbang', 'Smoke Grenade', 'Molotov', 'Incendiary Grenade', 'Decoy Grenade']);
const GRENADES = new Set(GRENADE_ORDER);

export const WEAPON_TYPE_ORDER = Object.freeze(['rifle', 'smg', 'heavy', 'sniper', 'pistol', 'other']);

// WORLD_WEAPON / isWorldWeapon — the frontend TWIN of Go's
// internal/models WorldWeapon: CS2's pseudo-weapon for world/self deaths
// (fall damage, environmental deaths, the disconnect self-kill). THE
// boundary rule: a STATISTIC partitioned by weapon never surfaces World
// (the metric seeds' NOT_WORLD exclusion filters it at the read), while
// every EVENT surface keeps its World rows — they record what happened.
export const WORLD_WEAPON = 'World';
export const isWorldWeapon = (name) => name === WORLD_WEAPON;

// KNIFE_WEAPON / isKnifeWeapon — the frontend TWIN of Go's internal/models
// KnifeWeapon (content.go contentKnife): THE stored weapon name of every knife
// model, and the name the metric seeds' {{KNIFE_WEAPON:…}} macro expands to.
// Exact-match on the canonical name, the way isWorldWeapon matches the stored
// spelling above: a statistic partitioned by weapon names the knife exactly.
export const KNIFE_WEAPON = 'Knife';
export const isKnifeWeapon = (name) => name === KNIFE_WEAPON;

export const isGrenade = (name) => GRENADES.has(name);

// groupWeapons: a player's weapons grouped by type, in WEAPON_TYPE_ORDER, as [{type, weapons}]. Grenades are
// left out. Each group is sorted by kills, highest first (killsOf(weapon) is the stored kills; a missing one
// sorts last), then by name. A type with no weapon is not returned.
export function groupWeapons(weapons, killsOf) {
  const kills = (w) => {
    const k = killsOf(w);
    return Number.isFinite(k) ? k : -1;
  };
  const groups = new Map(WEAPON_TYPE_ORDER.map((t) => [t, []]));
  for (const w of weapons) {
    if (isGrenade(w)) continue;
    groups.get(WEAPON_TYPE_OF[w] ?? 'other').push(w);
  }
  return WEAPON_TYPE_ORDER.map((type) => ({
    type,
    weapons: groups.get(type).sort((a, b) => kills(b) - kills(a) || (a < b ? -1 : a > b ? 1 : 0)),
  })).filter((g) => g.weapons.length > 0);
}
