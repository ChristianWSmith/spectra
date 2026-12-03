// roundcut.js — THE one round-boundary cleanup rule for replay entities
// (the render-side twin of the game's own cleanup: CS2 clears leftover
// projectiles and infernos when a round is over — demoinfocs models it as
// clearGrenadeProjectiles — so a smoke/fire/pop that outlived its round
// is an artifact of OUR drawing, not of the demo).
//
// THE RULE (AGENTS one-canonical-way, "Round-boundary terminators"):
// no module may scan roundEnds/roundStarts itself. Every transient
// entity's round-scoped visibility ends at the canonical composition in
// this file — roundCutTick (the next round_start after the row: the end
// of the post-round extra time; the same-round round_end only when the
// match has no later round; nothing for a live/truncated round) — MIN'd
// with the entity's own terminators (pickup / detonation / own
// lifetime / action completion). P2 buckets keep the ratified
// nextRoundStartTick-only rule in ROUND_POLICY. Two compositions are
// sanctioned and BOTH are pinned — deliberately NOT unified:
//   roundCutTick — the EVIDENCE WINDOWS (drops.js dropEvidenceAt /
//       dropWindow, kits.js kitWindow, bomb.js bombEvidenceAt): the
//       round half is this composition, the item terminators (pickup /
//       plant) MIN after it;
//   min(end, next) — killEndTick (renderer.js death X) and bombEndTick
//       (planted C4): their OWN terminator list first, then the
//       round_end half (sameRoundEndTick) and the next round_start
//       (nextRoundStartTick) only ever shortening — behavior pins win
//       over consolidation, so the two shapes are never folded into
//       one.
//
// The strategy was already solved twice, for the planted C4 (bomb.js
// bombEndTick) and the death marker (renderer.js killEndTick); this module
// is the ONE home for its scans, so the third, fourth… implementations
// cannot drift:
//
//   sameRoundEndTick    — the FIRST same-round round_end at/after the
//                         row's tick, else null (a round_end from another
//                         round, or one stamped BEFORE the row, can never
//                         terminate it);
//   nextRoundStartTick  — the FIRST round_start strictly AFTER the row's
//                         tick, else null (the round that CONTAINS the row
//                         started before it — that start cannot kill it);
//   roundCutTick        — start ?? end ?? null. Never a fabricated
//                         boundary: a live or truncated round (no rows
//                         loaded) returns null and the caller keeps its
//                         own lifetime;
//   entityEndTick       — min(own end, cut) with the fallback semantics:
//                         an own end bounds the entity when there is no
//                         cut, and the cut bounds it when the own end
//                         would outlive the round. The own end arrives in
//                         two forms — opts.endTick, an ABSOLUTE tick the
//                         caller already knows (the demo-recorded
//                         smokegrenade_expired / inferno_expire end that
//                         world.js stamps as `areaEndTick`, or a
//                         tick-domain natural-lifetime fallback the
//                         renderer computes), preferred when finite; else
//                         opts.lifetimeS, seconds × tickRate counted from
//                         the row's tick. opts
//                         { policy, endTick?, lifetimeS?, tickRate? };
//                         a non-finite row tick ends at 0 — the draw
//                         loops' boundary spelling then skips it forever
//                         (the killEndTick → 0 convention).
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
//   P1 'area' — the LINGERING smoke/fire area dies at the next round_start
//       (the end of the post-round extra time), capped by its OWN end (renderer.js areaOwnEndTick: the
//       demo-recorded `areaEndTick` when world.js paired one, else the
//       measured natural-lifetime fallback — smoke 1412 ticks, fire 352/450
//       by weapon). Evidence motivating the round half: smoke leaked in
//       7/80 detections on the dev pool, worst +16.4 s past the end — into
//       the NEXT round's freezetime; a fire leaked +57 ticks.
//   P2 'pop' — detonation pops, the bomb explode/defuse pops, grenade
//       flight arcs and the decoy rest/noise window survive round_end and
//       are cut only at the NEXT round_start. Why: bomb_explode sits
//       EXACTLY on its round's end_tick, so a round_end cut would kill
//       the 3 s explosion ring on its own tick (one-frame flash). A bucket
//       drawn BOTH ways (smoke/fire: the lingering area AND its
//       detonation bloom) carries both rules.
//   P3 keep — the entity's OWN terminators stay with their canonical
//       homes: the death X (killEnds / killEndTick), the planted C4
//       (bombEndTick), the dropped C4 and guns (bombEvidenceAt /
//       drops.js windows), the defuse kits (kits.js kitWindow), the
//       plant/defuse action rings (actionIntervals), the kill feed and
//       the chat (round-scoped by their own overlays). Their ROUND half
//       is not hand-rolled: the EVIDENCE windows (bombEvidenceAt,
//       drops.js, kits.js) delegate it to roundCutTick and keep only
//       their own item terminators (pickup / plant) — see THE RULE
//       above; killEndTick/bombEndTick keep their pinned min(end, next)
//       composition instead.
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

// sameRoundEndTick — the P1 round_end scan: the earliest SAME-ROUND
// round_end at/after the row, else null. Round-scoped on purpose: a later
// round's round_end (or an earlier one) must never terminate this row.
// A non-finite row tick never matches (mirrors killEndTick/bombEndTick —
// NaN comparisons fail, so the result is null, never a fabricated cut).
export function sameRoundEndTick(row, roundEnds) {
  if (!row || !Number.isFinite(row.tick)) return null;
  let end = null;
  for (const e of roundEnds || []) {
    if (
      e &&
      Number.isFinite(e.tick) &&
      e.round === row.round &&
      e.tick >= row.tick &&
      (end === null || e.tick < end)
    ) {
      end = e.tick;
    }
  }
  return end;
}

// nextRoundStartTick — the P2 rule (and the P1 rule's second half): the
// first round_start strictly AFTER the given tick, else null. Deliberately
// NOT round-scoped — rows are chronological, so the earliest start after
// the row IS the round that follows it. A non-finite tick never matches.
export function nextRoundStartTick(tick, roundStarts) {
  if (!Number.isFinite(tick)) return null;
  let next = null;
  for (const s of roundStarts || []) {
    if (s && Number.isFinite(s.tick) && s.tick > tick && (next === null || s.tick < next)) {
      next = s.tick;
    }
  }
  return next;
}

// roundCutTick — THE round-boundary cut for every round-scoped entity
// (death X, dropped guns/util/kits, dropped C4, lingering smoke/fire):
// the next round_start strictly after the row, i.e. the end of the
// post-round extra time, when the freeze time of the next round begins.
// Only the LAST round of a match has no following round_start; there the
// cut falls back to the row's same-round round_end, and with neither
// boundary loaded it is null (a live/truncated round is never cut).
export function roundCutTick(row, roundEnds, roundStarts) {
  const next = nextRoundStartTick(row && row.tick, roundStarts);
  return next !== null ? next : sameRoundEndTick(row, roundEnds);
}

// entityEndTick — min(own end, cut) with the fallback semantics (the
// unified per-row end every gated draw loop reads):
//   policy 'area' → roundCutTick (next round_start, else round_end);
//   policy 'pop'  → nextRoundStartTick only (round_end is NOT a
//                   terminator — see ROUND_POLICY P2);
//   any other     → no round rule at all (P3/P4 buckets are never routed
//                   here; the own end, when given, still applies).
// The OWN end: opts.endTick (an absolute tick — the demo-recorded
// smokegrenade_expired / inferno_expire end world.js stamps as
// `areaEndTick`, or the renderer's tick-domain natural-lifetime
// fallback) wins whenever it is finite; otherwise opts.lifetimeS
// (seconds × tickRate from the row's tick) is the own end. With an own
// end the result is min(own, cut) — the own end alone when nothing cuts
// (truncated round), the cut alone when neither form is given (a pop),
// null when neither applies (nothing to bound). An invalid tickRate
// defaults to 64 exactly like killEndTick, and a non-finite row tick
// ends at 0 (never draws — the killEndTick convention).
export function entityEndTick(row, opts, roundEnds, roundStarts) {
  if (!row || !Number.isFinite(row.tick)) return 0;
  const policy = opts && opts.policy;
  let cut = null;
  if (policy === 'area') cut = roundCutTick(row, roundEnds, roundStarts);
  else if (policy === 'pop') cut = nextRoundStartTick(row.tick, roundStarts);
  let own = null;
  if (opts && Number.isFinite(opts.endTick)) {
    own = opts.endTick;
  } else if (opts && Number.isFinite(opts.lifetimeS)) {
    const tr = opts.tickRate > 0 ? opts.tickRate : 64;
    own = row.tick + opts.lifetimeS * tr;
  }
  if (own === null) return cut;
  if (cut === null) return own;
  return Math.min(own, cut);
}
