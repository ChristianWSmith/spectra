// loadoutdefs.js — the Analysis rules' side-specific buy thresholds: pure
// helpers over the equipment catalog. Settings' four loadout controls and
// the loadout editor (LoadoutEditor.svelte) both read from here, so the
// arithmetic and the validation live in ONE place instead of being
// re-spelled in markup.
//
// The backend stays the validation authority: SetAnalysisConfig rejects a
// config whose Full value falls below its Force value on a side, computed
// from the CURRENT extracted prices. These helpers are the editor's
// pre-flight block (stop an obviously inconsistent save before it goes)
// and the client-side display arithmetic — never a second authority.
//
// Equipment ids are the canonical demoinfocs equipment strings (the same
// space as the icon manifest's keys, see iconservice.go), and prices come
// ONLY from GetEquipmentCatalog — there is no second price table in the
// frontend (a price we do not know is unknown, never guessed).

// The catalog's five categories, in the editor's display order.
export const LOADOUT_CATEGORIES = ['primary', 'secondary', 'armor', 'utility', 'kit'];

// The team threshold is five players' worth of one loadout (the analysis
// classifies a SIDE, whose buy is what its five players hold).
export const TEAM_SIZE = 5;

// CS2 carry limits (CS2.md "grenade purchase limits"): a player holds at
// most FOUR grenades in a round, at most TWO of them flashbangs, and at
// most ONE of every other kind. Every non-utility item (weapons, armor,
// the defuse kit) is carried one at a max. The flashbang is matched
// case-insensitively on its canonical id so a catalog spelling difference
// can never quietly raise the cap.
const FLASHBANG_ID = 'flashbang';

// maxQty is the most of `item` one player may hold in the minimum
// loadout this definition describes.
export function maxQty(item) {
  if (!item || item.category !== 'utility') return 1;
  return String(item.id || '').toLowerCase() === FLASHBANG_ID ? 2 : 1;
}

// The whole-utility ceiling: four grenades, however they are split.
export const MAX_UTILITY = 4;

// utilityCount is the total number of grenades in a loadout (each item's
// qty counted; non-utility items do not count toward the ceiling).
export function utilityCount(items) {
  let n = 0;
  for (const it of items || []) {
    if (it && it.category === 'utility') n += Number(it.qty) || 0;
  }
  return n;
}

// catalogMap indexes the catalog array by id for price lookups.
export function catalogMap(catalog) {
  const m = new Map();
  for (const c of catalog || []) if (c && c.id != null) m.set(c.id, c);
  return m;
}

// loadoutValue is the per-player dollar value of one loadout: every
// selected item's price × its quantity. Returns null when ANY selected
// id has no price in the catalog — an unknown price is unknown (never a
// fabricated 0), so the caller shows a dash instead of a number.
export function loadoutValue(items, byId) {
  const map = byId || new Map();
  let total = 0;
  for (const it of items || []) {
    const c = map.get(it.id);
    if (!c || typeof c.price !== 'number') return null;
    total += c.price * (Number(it.qty) || 0);
  }
  return total;
}

// qtyIssue reports the FIRST quantity rule a candidate loadout breaks:
//   { kind: 'item', id, max }   — more of one item than one player may carry
//   { kind: 'utility', max }    — more grenades in total than one player may carry
// null = the quantities are all legal.
export function qtyIssue(items) {
  for (const it of items || []) {
    const max = maxQty(it);
    const qty = Number(it.qty) || 0;
    if (qty > max) return { kind: 'item', id: it.id, max };
    if (qty < 0) return { kind: 'item', id: it.id, max: 0 };
  }
  const total = utilityCount(items);
  if (total > MAX_UTILITY) return { kind: 'utility', max: MAX_UTILITY };
  return null;
}

// orderIssue is the §9 threshold rule, side-independent: on ONE side,
// Full must not fall below Force, compared on the CALCULATED values.
//   side:  't' | 'ct'
//   tier:  'force' | 'full'   — which definition is being edited
//   items: the CANDIDATE items for that definition
// Returns null when the candidate keeps the side consistent, otherwise
// { code: 'force-above-full' | 'full-below-force', side, tier } — the
// caller renders it through the strings catalog.
//
// Raising Force can invalidate an existing Full and lowering Full can
// invalidate an existing Force; both directions land here, because the
// comparison is always candidate-vs-the-other-definition's STORED value.
export function orderIssue({ side, tier, items, loadouts, byId }) {
  if (!loadouts || !byId) return null;
  const other = tier === 'force' ? 'full' : 'force';
  const candidate = loadoutValue(items, byId);
  const stored = loadoutValue((loadouts[other] || {})[side], byId);
  // An un-priceable side on either half cannot be compared — the backend
  // owns that case, so the editor does not pre-judge it.
  if (candidate == null || stored == null) return null;
  if (tier === 'force' && candidate > stored) return { code: 'force-above-full', side, tier };
  if (tier === 'full' && candidate < stored) return { code: 'full-below-force', side, tier };
  return null;
}
