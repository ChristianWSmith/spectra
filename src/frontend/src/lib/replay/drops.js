// Canonical dropped-gun / dropped-utility evidence module — THE one
// place the replay-time ground-item reconstruction lives for
// weapon_drop / weapon_pickup rows (the map's optional drop layer).
//
//   dropEvidenceAt(ev, tick) — THE drop reconstruction rule, the
//     structural sibling of bomb.js bombEvidenceAt (the DROPPED-C4
//     reconstruction) but its OWN module: bomb.js is the C4
//     lifecycle's home, this one is the death-drop layer's.
//   dropWindow(d, ev) / buildDropWindows(ev) — the SAME rule as a
//     precomputed visibility window per row. THE PRODUCER RUNS IT:
//     analytics.DropWindows (the port) stores each window on the
//     analysis stream's drops row (winFrom/winTo) and the renderer reads
//     the stored window (setLandmarks) — these functions are the pinned
//     reference the equivalence runs against (src/lib/drops.test.js and
//     test/fixtures/stream-rule-inputs.json via streamrules.test.js;
//     see the notes on dropWindow for the equivalence proof).
//
// Rule, over an evidence bundle of pre-bucketed landmark rows
// { drops, pickups, roundStarts } (landmarks.js
// normalizeEvent output — kind / round / tick / weapon plus x/y/z
// aliased from the stored posX/posY/posZ):
//
//   For tick T, with d = the LAST weapon_drop at/before T:
//     1. no d → null (nothing dropped yet at T);
//     2. d's ROUND TERMINATOR reached T → null — delegated to the
//        canonical composition roundcut.js roundCutTick (the next
//        round_start after d, else nothing for the match's last round),
//        so a previous round's drop can never anchor the current frame;
//     3. a weapon_pickup of the SAME weapon name in the SAME round with
//        d.tick < pickup ≤ T → null (somebody took it off the ground);
//        only a drop-layer pickup counts (pickupInLayer — its stored
//        cat is gun/util/kit, never "other");
//     4. d carries a stored position → visible AT that position
//        ({state: 'dropped'}); no position → null (draw nothing, never
//        extrapolate).
//
// Duplicate-name matching is deliberately BEST-EVIDENCE, one rule: the
// query answers for the LATEST drop at/before T, and any later same-name
// pickup in that round (up to T) hides it. The RENDERER queries ONE row
// at a time — every dropped item on the map is its own marker (unlike
// the single C4), so it passes each weapon_drop as the bundle's only
// drops entry (see drawDrops): the selection then reads "this row at/before
// T", each live drop draws at its stored position, and a same-name pickup
// hides exactly the drops it postdates (two same-name drops both before
// one pickup may both hide — best-effort: the game's item_pickup carries
// no provenance for which ground gun was taken, and buy-restock rows look
// identical — CS2.md "item_pickup"). The whole-bundle form stays the
// single-answer contract for any caller holding many rows: no position
// guessing, no cross-round matching.
//
// The position on a drop row is the VICTIM's position at the kill tick
// (extract stores it exactly like bomb_drop stores the C4 carrier's
// position at release — the item's physics slide is unrecorded, same
// accepted semantics; CS2.md "bomb_dropped"). A pickup TERMINATES
// visibility rather than back-propagating its own position: once the
// item is carried, its world marker is gone (the carrier's dot is not
// a dropped item).
//
// The gun|util split (drawDrops' layer gate) is the STORED
// detail_json.cat the view reads from each drop row's detail (world.js —
// never re-derived here; models.IsUtilityWeapon owns that rule) and
// the dropped gun's mag/reserve ammo rides the same join
// (row.dropAmmo). Pure, seek-safe — unit-tested by src/lib/drops.test.js.
//
// The ROUND half of every window is NOT scanned here: roundcut.js
// (roundCutTick) is THE round-boundary home (AGENTS one-canonical-way —
// no module may scan roundStarts itself), this module keeps
// only its own item terminators (the same-name pickup) and MINs the two.
import { roundCutTick } from './roundcut.js';

// DROP_PICKUP_CATS — the item_pickup categories that BELONG to the drop
// layer and the drops feed: the classification extract stamps on every
// stored pickup row (extract dropCat: "gun"|"util"|"kit"|"other"). A
// row classified "other" — knife, C4, armour, every unknown name — is
// the import's fact that an item changed hands and nothing more: it
// never draws, never terminates a drop window and never enters the feed
// (its membership follows its stored cat, never a re-derivation).
export const DROP_PICKUP_CATS = ['gun', 'util', 'kit'];

// pickupInLayer — THE membership test for a weapon_pickup row: its
// stored cat decides. Non-pickup rows pass untouched (the gate is about
// pickups only), and an absent cat fails: an unknown category is never
// guessed into the layer. Pure — the three consumers (landmarks.js
// rowCategory/normalizeWorld, rowfilter.js's matcher, this module's
// window rule) share it, so the layer and the filter can never disagree.
export function pickupInLayer(row) {
  if (!row || row.kind !== 'weapon_pickup') return true;
  return DROP_PICKUP_CATS.includes(row.cat);
}

// hasDropPos reports whether a row carries a usable world position
// (normalizeEvent aliases posX/posY → x/y; missing evidence stays
// null — the zero-vector convention of extract's posPtrs). Same rule
// as bomb.js hasBombPos, scoped-named here so the C4 module stays the
// C4 lifecycle's only content.
export function hasDropPos(row) {
  return !!row && Number.isFinite(row.x) && Number.isFinite(row.y);
}

// dropEvidenceAt — THE drop reconstruction rule (see the module header).
// Returns { state: 'dropped', row, x, y, z } while the item sits on the
// ground, null once picked up / the round boundary passed (roundcut.js
// roundCutTick) / no evidence — a pure function of (evidence, tick), so
// a scrub re-derives everything.
export function dropEvidenceAt(ev, tick) {
  const e = ev || {};
  let d = null;
  for (const row of e.drops || []) {
    if (row && Number.isFinite(row.tick) && row.tick <= tick && (!d || row.tick > d.tick)) {
      d = row;
    }
  }
  if (!d) return null; // nothing dropped at/before T

  // Round scoping — the canonical composition (roundcut.js roundCutTick:
  // the next round_start, else null for the match's last round): a
  // previous round's drop must never anchor the current frame, and a drop
  // clears when the next freeze time begins. Null = no later round →
  // keep the item's own lifetime.
  const cut = roundCutTick(d, e.roundStarts);
  if (cut !== null && tick >= cut) return null;

  // Pickup termination: a same-name pickup in the drop's round after
  // the drop and at/before T means the item is carried — not ground.
  // Membership follows the pickup's stored cat (pickupInLayer): an
  // "other" acquisition never terminates a drop (it cannot share a
  // drop's name anyway — the classification is name-derived — so this
  // gate pins the rule, it does not change an answer).
  for (const p of e.pickups || []) {
    if (!pickupInLayer(p)) continue;
    if (!p || !Number.isFinite(p.tick)) continue;
    if (p.round !== d.round || p.weapon !== d.weapon) continue;
    if (p.tick <= d.tick || p.tick > tick) continue;
    return null;
  }

  if (!hasDropPos(d)) return null;
  return { state: 'dropped', row: d, x: d.x, y: d.y, z: d.z ?? null };
}

// dropWindow — the SAME rule as a half-open VISIBILITY WINDOW
// [from, to) for ONE drop row, evaluated once over the match-static
// inputs (the rows never change after setLandmarks, so the renderer
// precomputes this beside dropEvidenceAt instead of rescanning the
// pickups/boundary lists for every row on every frame —
// drawDrops' per-frame cost is then an O(1) window test).
//
// Equivalence (pinned by src/lib/replay/streamrules.test.js against the
// producer's stored windows, and by the sweep in src/lib/renderer.test.js
// for the pair): for a
// bundle whose drops entry is exactly this row — the renderer's ONE-row
// query shape, see the module header —
//     dropEvidenceAt({drops:[d], …}, tick) !== null
//       ⇔  window !== null && tick >= window.from && tick < window.to
// because the three gates are independent thresholds on the same row:
//   1. selection     d.tick <= tick                    → from = d.tick
//   2. round cut     tick < roundCutTick(d, roundStarts) — the next
//                    round_start after d.tick (the end of the post-round
//                    extra time); none for the match's last round
//   3. pickup        tick < the earliest same-name pickup in the round
//                    after d.tick
//   4. position      hasDropPos(d) — a position-less row is never
//                    visible → null window (never drawn, never guessed)
// `to` = MIN(round cut, earliest same-name pickup) — Infinity when
// neither terminator exists (the row then lives until the demo ends —
// exactly what dropEvidenceAt answers with no boundary rows loaded).
// Windows are half-open: from === to (a drop stamped on its own cut)
// is degenerate and never draws; the query side agrees (null AT the
// tick). Pure — unit-tested by src/lib/drops.test.js.
export function dropWindow(d, ev) {
  const e = ev || {};
  if (!d || !Number.isFinite(d.tick) || !hasDropPos(d)) return null;
  const cut = roundCutTick(d, e.roundStarts);
  let to = cut !== null ? cut : Infinity;
  for (const p of e.pickups || []) {
    if (!pickupInLayer(p)) continue; // membership follows the stored cat
    if (!p || !Number.isFinite(p.tick)) continue;
    if (p.round !== d.round || p.weapon !== d.weapon) continue;
    if (p.tick <= d.tick) continue;
    if (p.tick < to) to = p.tick;
  }
  return { from: d.tick, to };
}

// buildDropWindows — the derived index: every drop row of an evidence
// bundle → its window (a Map keyed by the ROW OBJECT — the rows are the
// same objects the renderer holds, so a lookup is identity-exact).
export function buildDropWindows(ev) {
  const out = new Map();
  const e = ev || {};
  for (const d of e.drops || []) {
    if (!d) continue;
    const w = dropWindow(d, e);
    if (w) out.set(d, w);
  }
  return out;
}
