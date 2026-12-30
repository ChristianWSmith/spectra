import { fmtMetric } from './fmt.js';
import { isPrimaryWeapon, isSecondaryWeapon } from './replay/loadout.js';
import { GRENADE_ORDER, isGrenade } from './weapontypes.js';
// Canonical economy math for the Economy view: the two per-team series
// the chart plots (EconCurve), the two columns its hover tooltip shows,
// and the loss-bonus pip count the buy-types table's Loss cells render
// (lossPips). One spelling of the formulas, unit-tested in econ.test.js —
// views must not re-derive them.
//
//   equipment value — the game's freeze-time-end value of the gear the
//     side actually holds (EconomyRow.EquipCT/EquipT, sampled with the
//     money below in the same freeze-end handler, so both always refer to
//     the same instant of the same round).
//   net worth        — equipment value + that side's unspent money at
//     that same freeze end (EconomyRow.MoneyCT/MoneyT, the sampled
//     money_sampled_sum): the total value the team holds, gear plus the
//     cash it can still spend.
//
// Because unspent money is never negative, net worth can never fall
// below equipment value. (An earlier version also subtracted the free
// spawn-issued default pistols held — round_free_pistols.value —
// which made net worth dip BELOW equipment value whenever a side's cash
// was smaller than the value of those granted pistols; pinned here so it
// cannot come back. See CS2.md "Free spawn-issued default pistol".)

// BUY_CLASSES — the buy classes in display order (pistol, eco, hero, force, full). Semi-eco is not a buy class.
export const BUY_CLASSES = ['pistol', 'eco', 'hero', 'force', 'full'];

// bySide picks a side's value from a pair: ct for the CT side, t for the T side.
// barRow is one team's bar in a card: a 0..1 fraction as its percent text, with the bar's width
// clamped to the track. A missing fraction is no data (the bar's Slot reads it) and an empty bar.
export function barRow(v) {
  if (v == null) return { text: null, width: '0%' };
  return { text: fmtMetric(v, 'percent'), width: `${Math.min(100, Math.max(0, v * 100))}%` };
}

export function bySide(side, ct, t) {
  return side === 'ct' ? ct : t;
}

// econSample is one stored economy sample as a number, or null when missing or not finite.
function econSample(x) {
  if (x == null || x === '') return null;
  const n = Number(x);
  return Number.isFinite(n) ? n : null;
}

// econColumns returns both series values for one economy row and one side. Both are STORED: equip is the
// round's freeze-end equipment value, net is the economy read's netWorthCT/netWorthT (round_economy
// equip_value + money_sampled_sum, the raw_round_econ_series 'networth' dim). Missing data is null, never 0;
// a real 0 stays 0; the view renders null as a dash. Nothing is summed here.
export function econColumns(r, key) {
  return {
    equip: econSample(key === 'ct' ? r.equipCT : r.equipT),
    net: econSample(key === 'ct' ? r.netWorthCT : r.netWorthT),
  };
}

// econValue is the chart's plotted value for a row/side under the active
// metric ('equip' | 'networth'); anything other than 'equip' reads net
// worth, the chart's only other metric.
export function econValue(r, key, metric) {
  const c = econColumns(r, key);
  return metric === 'equip' ? c.equip : c.net;
}

// lossPips — THE loss-bonus pip count for one side's stored loss LEVEL (round_loss_bonus.loss_count:
// the side's team loss count before the round, analytics.LossBonus). The bonus is the extracted base
// (cash_team_loser_bonus) + the extracted step (cash_team_loser_bonus_consecutive_rounds) x level, so the
// level is the rung: level 0 is the base, $1400 in the game (one pip) and each loss adds one,
// up to the five pips. The Economy table's Loss cells render it as a five-slot stack; never re-derived
// from the amount at a call site. A missing level (null, undefined, '' or unparseable) is null: not
// stored, rendered as a dash, never a guessed 0. A stored level below 0 reads zero pips (the floor).
export function lossPips(level) {
  if (level == null || level === '') return null;
  const n = Number(level);
  if (!Number.isFinite(n)) return null;
  return Math.min(5, Math.max(0, Math.trunc(n) + 1));
}

// gearLoadout — one player's freeze-end items as the economy gear table shows them.
// Display only: the C4 and every knife leave the list (the value and totals are the
// stored equip figures, never this list). The canonical order is primary, secondary,
// armor, kit, Zeus, utility (grenades in GRENADE_ORDER); within a category the input
// order holds (the query sorts by item name, so it is deterministic); an unknown item
// goes last, never dropped. side 'ct' returns the exact reverse, so the CT loadout
// reads right to left from the midline. Returns [] for no items.
const ARMOR = new Set(['Kevlar Vest', 'Kevlar + Helmet']); // models/buyloadouts.go CategoryArmor
const KIT = 'Defuse Kit'; // models.DefuseKitName
const ZEUS = 'Zeus x27'; // the Zeus rides with the pistols in the weapon sets but is its own category here
const RANK = { primary: 0, secondary: 1, armor: 2, kit: 3, zeus: 4, utility: 5, unknown: 6 };

// isKnifeOrC4 — the C4 and any knife, by the demoinfocs names a freeze gear row can carry:
// "Knife" (EqKnife's String), the raw class names (weapon_knife_*, weapon_bayonet, weapon_c4)
// and the display names of the skinned knives. demoinfocs' MapEquipment matches the same
// 'knife' / 'bayonet' substrings.
export function isKnifeOrC4(name) {
  const n = String(name || '').toLowerCase().replace(/^weapon_/, '');
  return n === 'c4' || n === 'planted_c4' || isKnife(n);
}

export function isKnife(name) {
  const n = String(name || '').toLowerCase();
  return ['knife', 'bayonet', 'karambit', 'daggers'].some((w) => n.includes(w));
}

export function gearCategory(name) {
  if (name === ZEUS) return 'zeus';
  if (isPrimaryWeapon(name)) return 'primary';
  if (isSecondaryWeapon(name)) return 'secondary';
  if (ARMOR.has(name)) return 'armor';
  if (name === KIT) return 'kit';
  if (isGrenade(name)) return 'utility';
  return 'unknown';
}

// splitGearLines — THE two-line split, over items already in display order: the guns and armour
// (primary, secondary, armor) on `top`, everything else (kit, Zeus, grenades) on `rest`. `nameOf`
// names an item's canonical equipment string — the gear table's rows carry `name`, the Analysis
// rules' loadout cards carry `id` — so both surfaces share ONE split and neither re-spells the
// line rule. Each line keeps the input's order (and the caller's mirroring, if any). A line with
// nothing on it is empty; the caller draws no line for it.
const TOP_LINE = new Set(['primary', 'secondary', 'armor']);
export function splitGearLines(ordered, nameOf = (it) => it.name) {
  const top = [];
  const rest = [];
  for (const it of ordered) (TOP_LINE.has(gearCategory(nameOf(it))) ? top : rest).push(it);
  return { top, rest };
}

// gearLoadoutLines — gearLoadout split into the two lines the economy gear table draws (the
// split itself is splitGearLines). Each line keeps gearLoadout's order, so the CT side still
// reads right to left in both. A line with nothing on it is empty; the table draws no line for it.
export function gearLoadoutLines(items, side = 't') {
  return splitGearLines(gearLoadout(items, side));
}

// gearCompare — the economy gear order between two catalog names: category rank first, then the
// grenade's GRENADE_ORDER slot. It returns 0 for two items in the same slot, so a caller sorting with
// it keeps the input order (Array sort is stable). Shared by gearLoadout and the Analysis rules'
// loadout cards (loadoutdefs.js loadoutOrder), so the two cannot drift apart.
export function gearCompare(a, b) {
  const key = (name) => {
    const cat = gearCategory(name);
    return [RANK[cat], cat === 'utility' ? GRENADE_ORDER.indexOf(name) : 0];
  };
  const ka = key(a);
  const kb = key(b);
  return ka[0] - kb[0] || ka[1] - kb[1];
}

export function gearLoadout(items, side = 't') {
  const kept = (items || []).filter((it) => it && !isKnifeOrC4(it.name));
  // Array.prototype.sort is stable: equal keys keep the input order.
  const ordered = kept
    .map((it, i) => ({ it, i }))
    .sort((a, b) => gearCompare(a.it.name, b.it.name) || a.i - b.i)
    .map((x) => x.it);
  return side === 'ct' ? ordered.reverse() : ordered;
}

// verdictOutcome is a decided round's buy verdict for its winner, read from the STORED per-side verdict
// (round_side_classes.verdict, analytics.buyVerdict at analyze time): 'favorite' (the winner's class ranked
// above the loser's), 'upset' (below), 'even' (equal), 'unknown' (the winner's verdict is not stored) or
// 'noWinner'. Each row carries verdictCT and verdictT as stored.
export function verdictOutcome(r) {
  if (!r.winner) return 'noWinner';
  const v = bySide(r.winner, r.verdictCT, r.verdictT);
  if (v === 'favorite') return 'favorite';
  if (v === 'underdog') return 'upset';
  if (v === 'even') return 'even';
  return 'unknown';
}

