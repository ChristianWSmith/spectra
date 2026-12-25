// cardmodel.js — the pure card-list model behind the replay's player cards.
//
// Shared by two consumers so they can never disagree about a card:
//   - Replay.svelte (cardColumns) builds the DOM PlayerCard props from it and
//     adds its own handlers and the per-card cache;
//   - exportCards.js builds the canvas cards for an exported frame from the
//     same rows at the same tick.
//
// Every function here is pure: the caller passes the rows and the playhead,
// never a store or a component. The per-card value rules (alive/dead/unknown,
// the tri-state kit, the colour rank order, the reload ring) live here once.

import { colorHexOf, colorRankOf } from './playercolor.js';
import { slotStateAt } from './state.js';
import { reloadProgress } from './playercard.js';

// CARD_GROUP_BACKDROP — the team group (.tc-col) backdrop, shared by both paints.
// The DOM reads it through CSS custom properties that Replay.svelte sets on
// .replay-body from these values (style.css .replay-view.theater .tc-col); the
// canvas (exportCards.js) reads them directly. alpha: the --stage-bg fill's
// opacity. radius: the rounded corner in CSS px (--radius-md).
export const CARD_GROUP_BACKDROP = Object.freeze({ alpha: 0.5, radius: 4 });

// DEAD_SKULL_RATIO — the dead-card skull overlay's side as a share of the card's
// height. The DOM sets it as a CSS height percentage (PlayerCard .pc-dead-skull,
// square via aspect-ratio); the canvas takes it through deadOverlayRect.
export const DEAD_SKULL_RATIO = 0.45;

// deadOverlayRect(card) — the square skull overlay centred on a card rect.
//   card: {x, y, w, h} in CSS px (the canvas card rect).
// → {x, y, size}: the top-left corner and the side, both in the same px.
export function deadOverlayRect(card) {
  const size = card.h * DEAD_SKULL_RATIO;
  return { x: card.x + (card.w - size) / 2, y: card.y + (card.h - size) / 2, size };
}

// deadOverlayIcon(resolve) — the dead-card overlay's icon: the skull when it
// resolves, else the suicide icon (icon_skull.svg is optional; the extraction
// fails soft on it). resolve(name) returns the caller's drawable for a canonical
// name (a src URL for the DOM, a decoded image for the canvas), or null. Both
// draw sites call this so they cannot drift.
export function deadOverlayIcon(resolve) {
  return resolve('skull') || resolve('suicide') || null;
}

// aliveAtFrame(masks, frame, slot) — the engine's lerpAt rule: the position
// store's per-frame mask is the canonical aliveness. An unloaded mask (no
// position store) → alive: DEAD is never shown without evidence.
export function aliveAtFrame(masks, frame, slot) {
  if (!masks || frame < 0 || frame >= masks.length) return true;
  return !!(masks[frame] & (1 << slot));
}

// firstPayloadFrames(masks, slotCount) — the first frame each slot EVER carries
// a payload for (-1 = never). The line between "no data yet" and "the stream is
// sampling this player". One pass per load.
export function firstPayloadFrames(masks, slotCount) {
  const n = slotCount || 0;
  const first = new Array(n).fill(-1);
  if (!masks) return first;
  let left = n;
  for (let f = 0; f < masks.length && left > 0; f++) {
    const m = masks[f];
    if (!m) continue;
    for (let s = 0; s < n; s++) {
      if (first[s] < 0 && m & (1 << s)) {
        first[s] = f;
        left--;
      }
    }
  }
  return first;
}

// cardSlotsFor(slots, ctx) — the connected slots of one column at the playhead,
// in CARD ORDER: colour rank (yellow → purple → green → blue → orange), an
// unknown colour sorts last, and Array#sort is stable so ties keep roster order.
//   ctx.players      roster rows (by slot)
//   ctx.connected    (slot, tick) => boolean (the card presence rule)
//   ctx.tick         playhead tick
export function cardSlotsFor(slots, ctx) {
  const { players, connected, tick } = ctx;
  return slots
    .filter((slot) => connected(slot, tick))
    .sort((a, b) => {
      const ra = colorRankOf(players[a] ? players[a].color : null);
      const rb = colorRankOf(players[b] ? players[b].color : null);
      return (ra ?? Infinity) - (rb ?? Infinity);
    });
}

// cardPropsFor(slot, col, ctx) — PlayerCard's data props for one slot (no
// handlers, no cache identity; the caller adds those).
//   ctx.players          roster rows
//   ctx.frame, ctx.tick  playhead frame index and tick
//   ctx.masks            data.masks (aliveness)
//   ctx.firstPayload     firstPayloadFrames(...) array
//   ctx.stateIndex       buildStateIndex output or null
//   ctx.kitAt            (steamId, tick) => true|false|null, or null (no kit evidence)
//   ctx.statsOf          steamId => {k,d,a,adr,pending} | null
//   ctx.speakingOf       steamId => boolean
//   ctx.voiceMutedAll    boolean; ctx.teamMuted {left,right}; ctx.voiceMute {sid: bool}
//   ctx.volumes          {sid: 0..100}
//   ctx.followSlot       slot the camera follows, or null
export function cardPropsFor(slot, col, ctx) {
  const p = ctx.players[slot] || {};
  const frame = ctx.frame;
  const alive = aliveAtFrame(ctx.masks, frame, slot);
  // Status is only CLAIMED once the stream has sampled this slot; before that it
  // is unknown: `alive: null` is PlayerCard's "no data" state.
  const first = ctx.firstPayload ? ctx.firstPayload[slot] ?? -1 : -1;
  const sampled = first >= 0 && frame >= first;
  const sid = p.steamId != null ? String(p.steamId) : '';
  const stateIndex = ctx.stateIndex;
  return {
    player: ctx.players[slot] || {},
    playerColor: colorHexOf(p.color),
    speaking: sid ? !!ctx.speakingOf?.(sid) : false,
    muted: !!(ctx.voiceMutedAll || (ctx.teamMuted && ctx.teamMuted[col]) || (sid && ctx.voiceMute && ctx.voiceMute[sid])),
    alive: sampled ? alive : null,
    dead: sampled && !alive,
    follow: ctx.followSlot === slot,
    state: stateIndex ? slotStateAt(stateIndex, slot, frame) : null,
    reloadProgress: stateIndex ? reloadProgress(stateIndex.slots[slot]?.reloading, frame) : null,
    stats: sid && ctx.statsOf ? ctx.statsOf(sid) ?? null : null,
    // TRI-STATE defuse kit: true/false from the analysis block, null while the
    // analysis is pending. An unknown is never drawn as a fact.
    kit: ctx.kitAt ? ctx.kitAt(sid, ctx.tick) : null,
    volume: (ctx.volumes && sid ? ctx.volumes[sid] : undefined) ?? 100,
  };
}

// cardListFor(slots, col, ctx) — the ordered PlayerCard props for one column.
export function cardListFor(slots, col, ctx) {
  return cardSlotsFor(slots, ctx).map((slot) => ({ slot, ...cardPropsFor(slot, col, ctx) }));
}
