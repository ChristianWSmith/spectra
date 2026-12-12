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

import { gearCompare, splitGearLines } from './econ.js';

// The catalog's five categories, in the editor's display order. The last
// one is the editor's "Miscellaneous" heading (defuse kit + Zeus x27 —
// the category id stays `kit`, the label is the strings catalog's).
export const LOADOUT_CATEGORIES = ['primary', 'secondary', 'armor', 'utility', 'kit'];

// The mutually exclusive categories: one primary, one sidearm and one
// armor set is a legal set of gear, so the picker behaves like a radio
// group there (picking one clears the others; clicking the picked one
// clears it — an empty slot is legal). Grenades, and the Miscellaneous
// pair (a player may hold a defuse kit AND a zeus), stay multi-select.
export const RADIO_CATEGORIES = ['primary', 'secondary', 'armor'];

export function isRadioCategory(cat) {
  return RADIO_CATEGORIES.includes(cat);
}

// --- Side purchase restrictions -------------------------------------------
// Which side may BUY each item (CS2 facts, cited): scripts/weapons.vdata_c
// carries NO team field (a full KV3 key dump of weapon_ak47/item_defuser
// shows only price/gear-slot/weapon-type/taxonomy — local probe 2026-12-07),
// so the restriction lives here as a cited constant set, recorded in
// CS2.md "Team purchase restrictions (which side may BUY which item)"
// (counterstrike.fandom.com/wiki/Buy_menu, cs2.gs/weapons,
// pickorban.com/games/cs2/weapons, csdb.gg/weapons — retrieved 2026-12-07).
// Ids are the canonical catalog ids (models.EquipmentKeys spellings).
// Everything not named below is purchasable by BOTH sides — including the
// Zeus x27, both armor sets and the flashbang / HE / smoke / decoy. Only
// PURCHASE is side-restricted: a picked-up weapon may be used by either side.

const T_ONLY = new Set([
  'Glock-18',
  'Tec-9',
  'Galil AR',
  'AK-47',
  'SG 553',
  'G3SG1',
  'MAC-10',
  'Sawed-Off',
  'Molotov',
]);

const CT_ONLY = new Set([
  'P2000',
  'USP-S',
  'Five-SeveN',
  'FAMAS',
  'M4A4',
  'M4A1',
  'AUG',
  'SCAR-20',
  'MP9',
  'MAG-7',
  'Incendiary Grenade',
  'Defuse Kit',
]);

// sideAllowed reports whether `side` ('t' | 'ct') may PURCHASE `id`. An id
// outside both sets is a both-sides item; an unknown id is treated as
// allowed (the picker offers what the catalog holds — no silent hiding of
// something we have no restriction record for).
export function sideAllowed(id, side) {
  if (side === 'ct') return !T_ONLY.has(id);
  return !CT_ONLY.has(id);
}

// pickerRows is THE picker's offer list for one category: items the edited
// side cannot buy are dropped, EXCEPT an item the draft already selects
// (saved user data is shown, never silently stripped — it just cannot be
// picked again once removed), then sorted price high → low. Prices come
// only from the catalog; an unpriced row keeps its relative place (the
// sort is stable), never a fabricated value.
export function pickerRows(rows, side, draft) {
  const out = (rows || []).filter(
    (r) => r && (sideAllowed(r.id, side) || qtyOf(draft, r.id) > 0),
  );
  return out.sort((a, b) => (Number(b.price) || 0) - (Number(a.price) || 0));
}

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
// loadout this definition describes. The flashbang is matched on its id
// ALONE (case-insensitively, so a catalog spelling difference can never
// quietly raise the cap): the two-flash rule needs no category check, and
// matching on the id alone keeps the cap correct for the draft items too
// (a stored {id, qty} row carries no category — deriving it here is why
// flashbangs correctly report 2, not 1).
export function maxQty(item) {
  if (!item) return 1;
  return String(item.id || '').toLowerCase() === FLASHBANG_ID ? 2 : 1;
}

// qtyOf is how many of `id` the draft carries (0 for an unselected id).
export function qtyOf(draft, id) {
  const hit = (draft || []).find((d) => d && d.id === id);
  return hit ? Number(hit.qty) || 0 : 0;
}

// The whole-utility ceiling: four grenades, however they are split.
export const MAX_UTILITY = 4;

// utilityCount is the total number of grenades in a loadout (each item's
// qty counted; non-utility items do not count toward the ceiling). The
// item's category comes from the item itself when it carries one, else
// from `byId` (the catalog) — a draft {id, qty} row carries no category.
export function utilityCount(items, byId) {
  let n = 0;
  for (const it of items || []) {
    if (it && categoryOf(it, byId) === 'utility') n += Number(it.qty) || 0;
  }
  return n;
}

// categoryOf is the ONE category resolver for the helpers below: the
// item's own category (a catalog row), else the catalog row `byId` says
// its id is. Nothing else may re-derive an id's category.
function categoryOf(item, byId) {
  if (item.category) return item.category;
  const row = byId && typeof byId.get === 'function' ? byId.get(item.id) : null;
  return row ? row.category : undefined;
}

// loadoutOrder — a card's items in the economy gear table's order (econ.js gearCompare: primary,
// secondary, armor, kit, Zeus, utility, grenades in GRENADE_ORDER). Display only: it returns a new
// array of the same {id, qty} rows (nothing dropped, quantities kept, the input not mutated), and
// within a category the stored order holds. The stored loadout keeps its own order.
export function loadoutOrder(items) {
  return (items || [])
    .map((it, i) => ({ it, i }))
    .sort((a, b) => gearCompare(a.it.id, b.it.id) || a.i - b.i)
    .map((x) => x.it);
}

// loadoutLines — a card's items in the economy gear table's TWO lines (econ.js splitGearLines:
// guns and armour on `top`, kit/Zeus/grenades on `rest`), in loadoutOrder's order. Display only:
// the same {id, qty} rows, split — nothing dropped, quantities kept. A card is a definition, not
// a table half, so it is NEVER mirrored (the CT gear column's right-to-left read is the Economy
// table's own convention); the caller draws a line only when it has items.
export function loadoutLines(items) {
  return splitGearLines(loadoutOrder(items), (it) => it.id);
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
// fabricated 0), so the caller shows a dash instead of a number. A missing
// or non-positive quantity counts as 1, the rule models/buyloadouts.go applies.
export function loadoutValue(items, byId) {
  const map = byId || new Map();
  let total = 0;
  for (const it of items || []) {
    const c = map.get(it.id);
    if (!c || typeof c.price !== 'number') return null;
    const q = Number(it.qty);
    const qty = Number.isFinite(q) && q > 0 ? q : 1;
    total += c.price * qty;
  }
  return total;
}

// qtyIssue reports the FIRST quantity rule a candidate loadout breaks:
//   { kind: 'item', id, max }   — more of one item than one player may carry
//   { kind: 'utility', max }    — more grenades in total than one player may carry
// null = the quantities are all legal.
// The picker enforces both rules while selecting (pickBlocked + the
// stepper caps), so a loadout built in the editor cannot reach these —
// this stays as the defensive block for a pre-existing saved definition
// that somehow exceeds a cap (it blocks Save and names the rule).
export function qtyIssue(items, byId) {
  for (const it of items || []) {
    const max = maxQty(it);
    const qty = Number(it.qty) || 0;
    if (qty > max) return { kind: 'item', id: it.id, max };
    if (qty < 0) return { kind: 'item', id: it.id, max: 0 };
  }
  const total = utilityCount(items, byId);
  if (total > MAX_UTILITY) return { kind: 'utility', max: MAX_UTILITY };
  return null;
}

// pickBlocked is why a row cannot be NEWLY selected with `draft`, or null
// when it can. This is the picker's in-selection enforcement (the 4-grenade
// ceiling reached through the picker, not surfaced as an error after the
// fact): once the draft carries MAX_UTILITY grenades, every unselected
// grenade row is disabled. An already-selected row is never blocked —
// clicking it REMOVES it, which is always legal. Per-item caps are enforced
// by the quantity stepper's own disabled state (a fresh selection is
// always within the per-item cap).
export function pickBlocked(row, draft, byId) {
  if (!row || row.category !== 'utility') return null;
  if (qtyOf(draft, row.id) > 0) return null;
  if (utilityCount(draft, byId) >= MAX_UTILITY)
    return { kind: 'utility', max: MAX_UTILITY };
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
