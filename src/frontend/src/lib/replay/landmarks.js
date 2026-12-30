// Landmark world vocabulary: the draw buckets the replay world layers
// (renderer, sfx, kits, bomb, decoy, live stats) read, the detonation
// visual decision, and the normalizer that turns a typed event row into a
// world row. Unit-tested by src/lib/landmarks.test.js.

import { pickupInLayer } from './drops.js';

// detonationStyle — THE weapon → detonation-visual decision (pure; the
// renderer's world layer and drawBucket both read it, so a grenade's
// bucket and its on-map detonation visual can never disagree). Input is
// the canonical demoinfocs EquipmentType.String() spelling every
// events.weapon writer emits (internal/models/weapons.go
// utilityWeaponKinds pins the same set on the Go side; Molotov ≡
// Incendiary). Unknown/absent weapon → 'detonation' (the generic
// expanding ring — never guessed, never thrown).
// Decoy Grenade → 'he': the domain fact (spec research 2026-11-07,
// verified 5/5 demos) is that an exploding decoy plays BaseGrenade.Explode
// — the SAME sound as an HE grenade (CS2.md "Sound assets": the decoy has
// no detonation sound of its own) — so its detonation renders and sounds
// through the HE path (sfx.js remaps the cue to "HE Grenade"). The old
// 'decoy' pulse bucket is gone with it.
export function detonationStyle(weapon) {
  switch (String(weapon || '')) {
    case 'Smoke Grenade':
      return 'smoke';
    case 'Molotov':
    case 'Incendiary Grenade':
      return 'fire';
    case 'Flashbang':
      return 'flash';
    case 'HE Grenade':
    case 'Decoy Grenade': // BaseGrenade.Explode — the HE files (see above)
      return 'he';
    default:
      return 'detonation';
  }
}

// DETONATION_BUCKETS — every drawable grenade bucket drawBucket can
// produce (the generic 'detonation' plus the typed ones). The
// renderer's setLandmarks routes all of them through its detonation
// loop; 'smoke'/'fire' rows additionally feed the lingering-area arrays.
// 'decoy' is deliberately ABSENT: a decoy detonation buckets 'he'
// (detonationStyle — BaseGrenade.Explode), and its ACTIVATION buckets
// 'land' (drawBucket), which is not a detonation at all.
export const DETONATION_BUCKETS = ['detonation', 'smoke', 'fire', 'flash', 'he'];

// detonationStyleOf — the style of one PRE-BUCKETED row: the bucket
// already carries it (drawBucket routed the row through detonationStyle),
// so prefer the bucket and fall back to the weapon decision for a row
// whose bucket is the generic 'detonation' (or a defensive kind spelling
// with no weapon). Pure — unit-tested by src/lib/landmarks.test.js.
export function detonationStyleOf(row) {
  const b = String((row && row.bucket) || '');
  if (b !== 'detonation' && DETONATION_BUCKETS.includes(b)) return b;
  return detonationStyle(row && row.weapon);
}

// sameUtilityWeapon — throw→detonate weapon equality for the renderer's
// pairing (JS twin of the Molotov ≡ Incendiary rule in
// internal/models/weapons.go utilityWeaponKinds): a burn row and its
// flight may carry different spellings of the same fire nade — the row
// used to ship "Incendiary Grenade" for BOTH teams' flames (the demo
// event's hardcoded label; extract now reads m_nInfernoType, so new
// parses label each burn true, but rows imported earlier keep the old
// label) — so exact matching would never pair such a molotov and its
// flight never animates. Exact match otherwise; an unknown side on
// either row never blocks a pair (the pairing's own rule — absent data
// must not veto a pair). Pure — unit-tested by
// src/lib/landmarks.test.js.
export function sameUtilityWeapon(a, b) {
  if (!a || !b) return true;
  if (a === b) return true;
  const molotov = (w) => w === 'Molotov' || w === 'Incendiary Grenade';
  return molotov(a) && molotov(b);
}

// drawBucket maps a typed kind onto the drawable bucket the renderer and
// world layers consume ('' = not drawn). Precomputed at
// normalization time — the renderer classifies nothing at runtime (PRD §5.5). `grenade` rows route by WEAPON
// (detonationStyle) so the renderer's lingering smoke/fire arrays and
// per-type detonation visuals reach it — the substring branches below
// keep the extended kind spellings bucketing the same way. `decoy_activated`
// buckets 'land' — the REST position marker (a grenade coming to rest is
// NOT a detonation: no detonation visual; the
// renderer pairs the throw arc to it and its decoy plan draws the rest
// icon from there). damage → 'damage' (the victim-hit flash).
// bomb_drop/bomb_pickup bucket into 'drop'/'pickup' — the DROPPED-C4
// evidence rows the renderer's reconstruction (lib/replay/bomb.js)
// consumes.
// round_start buckets to 'start' — the death-X cutoff row the renderer
// STORES as a round start (killEndTick's next-round terminator); it is
// never drawn as a world marker.
// round_end buckets to 'round' — an event row only, never a cut.
// The plant/defuse ATTEMPT lifecycle buckets into its OWN four buckets
// (plant_begin/plant_abort/defuse_start/defuse_abort): they are neither
// 'plant'/'defuse' (those feed the planted-C4 beep scheduler and the
// world markers) nor drawable-world rows. The renderer's progress rings read the
// PRODUCER'S stored pairs (the analysis stream `bomb` block, delivered
// through setBombActions), not these buckets' geometry.
function drawBucket(kind, weapon) {
  const k = String(kind || '').toLowerCase();
  if (k === 'kill') return 'kill';
  // The kill feed's disconnect line (renderer.js's disconnect branch) —
  // its OWN bucket, NEVER 'kill': that bucket also feeds the death-X
  // world markers, and a leaver never had a body to mark. Explicit-first
  // like every named kind above the substring branches.
  if (k === 'player_disconnect') return 'disconnect';
  if (k === 'grenade_throw') return 'throw';
  if (k === 'decoy_activated') return 'land';
  // A projectile BOUNCE: a vertex of the renderer's flight path (not a
  // detonation, not a rest) — its own bucket so the renderer can collect
  // the rows without touching the det/land pairing pools, marker-less on
  // the scrubber and feed-visible only through the opt-in 'grenade_bounces' category.
  if (k === 'grenade_bounce') return 'bounce';
  if (k === 'grenade') return detonationStyle(weapon);
  if (k === 'damage') return 'damage';
  if (k.includes('smoke')) return 'smoke';
  if (k.includes('fire') || k.includes('molotov')) return 'fire';
  if (k === 'bomb_plant') return 'plant';
  if (k === 'bomb_explode') return 'explode';
  if (k === 'bomb_defuse') return 'defuse';
  if (k === 'bomb_drop') return 'drop';
  if (k === 'bomb_pickup') return 'pickup';
  // The death-drop evidence buckets — DISTINCT from 'drop'/'pickup'
  // (the dropped-C4 reconstruction's lists): drawDrops consumes these,
  // bombEvidenceAt must never see a weapon row or the C4 marker would
  // vanish when a gun is picked up.
  if (k === 'weapon_drop') return 'wdrop';
  if (k === 'weapon_pickup') return 'wpickup';
  if (k === 'bomb_plant_begin') return 'plant_begin';
  if (k === 'bomb_plant_abort') return 'plant_abort';
  if (k === 'bomb_defuse_start') return 'defuse_start';
  if (k === 'bomb_defuse_abort') return 'defuse_abort';
  if (k === 'round_end') return 'round';
  if (k === 'round_start') return 'start';
  return '';
}

// roundsByNumber lives in rounds.js (the one home); re-exported so the
// helper surface keeps its import path.
export { roundsByNumber } from '../rounds.js';

// normalizeWorld — the world-path normalizer: a typed event row becomes the
// world row the renderer, sfx, kit evidence, decoy plan and live stats read.
// Every row the draw fetch returns normalizes to a row, bucket '' = not drawn
// (never a null), and the world shows the full spatial context with no round
// policy applied here. `key`, `bucket`, the position/attribution aliases and
// `source` are the row's landmark representation.
// Unit-tested by src/lib/landmarks.test.js.
export function normalizeWorld(ev) {
  if (!ev) return null; // defensive: a null row yields null, never a throw
  return {
    ...ev,
    key: 'e:' + ev.seq,
    source: 'event',
    // A weapon_pickup's LAYER membership follows its stored cat too
    // (drops.js pickupInLayer): an "other" acquisition buckets '' — it
    // never joins the drop layer's pickup list (and so never terminates
    // a drop window either).
    bucket: pickupInLayer(ev) ? drawBucket(ev.kind, ev.weapon) : '',
    // Landmark position/attribution aliases the renderer's world layers
    // consume (the shared landmark representation — EventRow keeps its
    // posX/posY/posZ for everything else). Bomb events attribute to the
    // bomb entity, not a player.
    x: ev.posX ?? null,
    y: ev.posY ?? null,
    z: ev.posZ ?? null,
    steamId:
      ev.kind === 'bomb_plant' || ev.kind === 'bomb_defuse' || ev.kind === 'bomb_explode'
        ? ''
        : ev.attacker || '',
    who: '',
    label: '',
  };
}
