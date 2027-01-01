// roundcut.js — THE one round-boundary cleanup rule for replay entities
// (the render-side twin of the game's own cleanup: CS2 clears leftover
// projectiles and infernos when a round is over — demoinfocs models it as
// clearGrenadeProjectiles — so a smoke/fire/pop that outlived its round
// is an artifact of OUR drawing, not of the demo).
//
// THE RULE (AGENTS one-canonical-way, "Round-boundary terminators"):
// a round owns every tick from its first tick n to the tick before the
// next round's first tick m (the owner's ruling: winning is an event
// inside the round, never its end). So no module scans the round rows
// itself, and no module cuts an entity at round_end. The round's stop is
// the STORED roundEndTick (the cut is the tick after it). A round-scoped
// entity's visibility ends at the next round_start (the end of the
// post-round extra time, when the next freeze time begins) —
// roundCutTick. A match's LAST round has no following start, so it has
// no cut: its entities run to the last tick, bounded only by their own
// terminators. Two compositions are sanctioned, both pinned:
//   roundCutTick — the EVIDENCE WINDOWS (drops.js dropEvidenceAt /
//       dropWindow, kits.js kitWindow, bomb.js bombEvidenceAt): the
//       round half is this cut, the item terminators (pickup / plant)
//       MIN after it;
//   min(end, next) — killEndTick (renderer.js death X) and bombEndTick
//       (planted C4): their OWN terminator first, then the next round_start
//       only ever shortening it (bombEndTick keeps the 40 s C4 timer as
//       its no-terminator fallback).
//
// Boundary spelling, used verbatim by every gated draw loop (cf.
// drawBomb / drawDeaths): `tick >= end && tick !== row.tick` — the entity
// is gone AT its cutoff (a paused ribbon seek to the next round's
// startTick must clear it), while its OWN tick always draws (a row stamped
// on the boundary still marks that one tick).
//
// ROUND_POLICY — which rule each pre-bucketed landmark bucket obeys.
// Rows arrive bucketed (lib/replay/landmarks.js drawBucket), so this
// table IS the classification: no runtime classification ever happens in
// the render path. Buckets absent from the table are NEVER round-cut:
//
//   P1 'area' — the LINGERING smoke/fire area dies at the next round_start,
//       capped by its OWN end (renderer.js areaOwnEndTick: the
//       demo-recorded `areaEndTick` when world.js paired one, else the
//       measured natural-lifetime fallback — smoke 1412 ticks, fire 352/450
//       by weapon). Evidence motivating the round half: smoke leaked in
//       7/80 detections on the dev pool, worst +16.4 s past the end — into
//       the NEXT round's freezetime; a fire leaked +57 ticks.
//   P2 'pop' — detonation pops, the bomb explode/defuse pops, grenade
//       flight arcs and the decoy rest/noise window are cut only at the
//       NEXT round_start, never at round_end (the win is not the end of
//       the round). Why: bomb_explode can land after the round is won,
//       and a cut there would kill its ring early. A bucket drawn BOTH
//       ways (smoke/fire: the lingering area AND its detonation bloom)
//       carries both rules.
//   P3 keep — the entity's OWN terminators stay with their canonical
//       homes: the death X (killEnds / killEndTick), the planted C4
//       (bombEndTick), the dropped C4 and guns (the STORED windows the
//       producer computes — drops.js is the pinned reference), the
//       defuse kits (kits.js kitWindow), the plant/defuse action rings
//       (the producer's stored pairing, analytics.ActionIntervals), the
//       kill feed and the chat (round-scoped by their own overlays).
//       Their ROUND half is not hand-rolled: the EVIDENCE windows
//       (bombEvidenceAt, kits.js) delegate it to roundCutTick and keep
//       only their own item terminators (pickup / plant) — see THE RULE
//       above; killEndTick/bombEndTick keep their own min(end, next)
//       composition instead, and the stored windows/pairings carry their
//       round fallback already baked in.
//   P4 deliberate non-consolidations — also ABSENT: players/trails (player
//       state — freezetime movement is legitimate) and the tracers /
//       blinds / voice+shot blooms (sub-second crossings), plus the
//       sub-second damage flash. Distinct questions, left as variants.
//
// Pure functions over pre-bucketed rows — unit-tested by
// src/lib/roundcut.test.js; consumed by renderer.js setLandmarks (the
// precomputed roundCuts Maps), by the evidence windows that delegate
// their round half here (drops.js, kits.js, bomb.js bombEvidenceAt —
// pinned by replay-world-contract.test.js) and, for the two boundary
// scans, delegated to by killEndTick (renderer.js) and bombEndTick
// (bomb.js).

import { UTIL_DEFAULT_TICK_RATE } from '../thresholds.generated.js';

// ROUND_POLICY — bucket → the round rules that bucket's drawings obey
// (see the P1/P2/P3/P4 notes in the header).
export const ROUND_POLICY = {
  // P1 areas — the lingering area plus its detonation bloom (a pop):
  smoke: ['area', 'pop'],
  fire: ['area', 'pop'],
  // P2 pops/arcs — grace to the next round_start only:
  detonation: ['pop'],
  flash: ['pop'],
  he: ['pop'],
  throw: ['pop'], // the flight arc (gated on its throw row)
  land: ['pop'], // the decoy REST/noise window — drawn from the PLAN, so
  //              the renderer computes this cut per plan entry from
  //              landTick (same rule, same helper)
  explode: ['pop'], // the C4 blast ring
  defuse: ['pop'], // the defuse completion pop
};

// prevRoundStartTick — the latest round_start event at or before the given
// tick, else null. The START of the round that owns the tick (the round-start
// cleanup of per-round state, e.g. the question marks). Starts come from the
// round_start events; where a round STOPS is roundCutTick's stored end.
export function prevRoundStartTick(tick, roundStarts) {
  if (!Number.isFinite(tick)) return null;
  let prev = null;
  for (const s of roundStarts || []) {
    if (s && Number.isFinite(s.tick) && s.tick <= tick && (prev === null || s.tick > prev)) {
      prev = s.tick;
    }
  }
  return prev;
}

// roundCutTick — THE round-boundary cut for every round-scoped entity
// (death X, dropped guns/util/kits, dropped C4, lingering smoke/fire, the
// planted C4's next-round terminator): the tick the round that OWNS the row
// stops at, read from the stored round (rounds.round_end_tick, carried as
// roundEndTick): the owner is the round whose start is the last at or
// before the row, and its cut is roundEndTick + 1 — the tick the next round
// starts, when the post-round extra time ends. A row before the first round
// is cut at the first round's start. The match's LAST round has no cut: null,
// and the caller keeps its own terminators only. rounds are the stored rows
// ({ startTick, roundEndTick }, any order); absent rounds → null.
export function roundCutTick(row, rounds) {
  const tick = row && row.tick;
  if (!Number.isFinite(tick) || !Array.isArray(rounds)) return null;
  let owner = null;
  let last = null;
  let first = null;
  for (const r of rounds) {
    if (!r || !Number.isFinite(r.startTick)) continue;
    if (last === null || r.startTick > last.startTick) last = r;
    if (r.startTick <= tick && (owner === null || r.startTick > owner.startTick)) owner = r;
    if (r.startTick > tick && (first === null || r.startTick < first.startTick)) first = r;
  }
  if (owner === null) return first === null ? null : first.startTick;
  if (owner === last || !Number.isFinite(owner.roundEndTick)) return null;
  return owner.roundEndTick + 1;
}

// entityEndTick — min(own end, cut) with the fallback semantics (the
// unified per-row end every gated draw loop reads):
//   policy 'area' and 'pop' → roundCutTick (the next round_start);
//   any other               → no round rule at all (P3/P4 buckets are never
//                             routed here; the own end, when given, still applies).
// The OWN end: opts.endTick (an absolute tick — the demo-recorded
// smokegrenade_expired / inferno_expire end world.js stamps as
// `areaEndTick`, or the renderer's tick-domain natural-lifetime
// fallback) wins whenever it is finite; otherwise opts.lifetimeS
// (seconds × tickRate from the row's tick) is the own end. With an own
// end the result is min(own, cut) — the own end alone when nothing cuts
// (the last round), the cut alone when neither form is given (a pop),
// null when neither applies (nothing to bound). An invalid tickRate
// defaults to 64 exactly like killEndTick, and a non-finite row tick
// ends at 0 (never draws — the killEndTick convention).
export function entityEndTick(row, opts, rounds) {
  if (!row || !Number.isFinite(row.tick)) return 0;
  const policy = opts && opts.policy;
  let cut = null;
  if (policy === 'area' || policy === 'pop') cut = roundCutTick(row, rounds);
  let own = null;
  if (opts && Number.isFinite(opts.endTick)) {
    own = opts.endTick;
  } else if (opts && Number.isFinite(opts.lifetimeS)) {
    const tr = opts.tickRate > 0 ? opts.tickRate : UTIL_DEFAULT_TICK_RATE;
    own = row.tick + opts.lifetimeS * tr;
  }
  if (own === null) return cut;
  if (cut === null) return own;
  return Math.min(own, cut);
}
