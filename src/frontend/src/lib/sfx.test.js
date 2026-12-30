// Sound-effect cue math tests (lib/replay/sfx.js): the utility-cue
// derivation (flashbang double-dispatch dedupe, the decoy→HE detonation
// remap, C4 on its own bus, the equip skip, the freeze gate), the throw
// cues (`<weapon> throw` manifest keys), the grenade BOUNCE cues
// (`<weapon> bounce` on the utility channel — the decoy has no bounce
// group), the player-sound cues (footstepCues — kind/material → manifest
// group, gated by the extracted keys, silence for Silent/unmapped), the knife damage cues, the
// lethal-headshot cues (slotAliveHelmetAt's victimHelmet stamp read +
// headshotKillCues' helmet dink / bare-head pair — knife kills and
// unknown helmet state silent), the
// plant/defuse lifecycle cues (bombActionCues — THREE manifest groups
// played, the plant-complete device cue's PLAYBACK removed by owner
// instruction 2026-11-09; silent cancels, the shared bomb.js
// ACTION_KINDS taxonomy), the
// ANNOUNCER lines (roundEndCues winner/draw/counted gating,
// bombAnnouncerCues, the bombdef→win ordering rule incl. the A3
// duration+gap sequencing and its two fallbacks) and the match-POINT
// freeze cue (the teams rows' clinch flags (MR12/MR3, rules.MatchPoint),
// matchPointCues' freeze-start placement, silence on unresolvable
// scorelines, matchPointJumpCues' once-per-tick jump guard), the
// bullet cue window, the decoy fake-gunshot plan window, the C4 beep
// synthesis (bomb rows → schedule → deterministic site group),
// the bomb-countdown song window and offset (bombSongWindow /
// bombSongOffset) and its one-source engine playback (pause, seek, redraw,
// defuse), the range/seek guards, the random variant pick, the internal gain
// scales (five buses — footsteps: 1/3 scale, 80 % fader, muted by
// default) and the weapon-name-less manifest boundary.
// Run: node --test src/lib/sfx.test.js
// (from frontend/; the lib test glob src/lib/*.test.js picks it up too).
import test from 'node:test';
import assert from 'node:assert/strict';

import { registerHooks } from 'node:module';
import { installEsmDirHook } from '../../test/esm-dir-hook.mjs';
// bomb.js is pure (no services/bindings imports), so it loads fine
// before the hook install below — ACTION_KINDS is the taxonomy
// bombActionCues keys its cue names from.
import { ACTION_KINDS } from './replay/bomb.js';
// rounds.js is pure too — inFreezeTime pins that the match-point cue
// sits INSIDE the round's freeze window (the one cue list that must not
// carry a freeze gate of its own).
import { inFreezeTime } from './rounds.js';
// state.js is pure as well — buildStateIndex/STATE_FIELDS assemble the
// per-slot series slotAliveHelmetAt walks (the victimHelmet stamp's
// raw input, exactly as Replay pushes it).
import { buildStateIndex, STATE_FIELDS } from './replay/state.js';

installEsmDirHook();

// sfx.js imports services.js (errText) for its error strings — the real
// bindings talk to a live Wails backend, so redirect them to the test
// stubs before the module graph loads (same hooks as
// services-cache.test.js; hooks are per-process, this file runs alone).
const stub = (name) => new URL(`../../test/stubs/${name}`, import.meta.url).href;
registerHooks({
  resolve(specifier, context, nextResolve) {
    if (specifier === '@wailsio/runtime') return { url: stub('wails-runtime.mjs'), shortCircuit: true };
    if (specifier.includes('bindings/github.com')) return { url: stub('bindings.mjs'), shortCircuit: true };
    return nextResolve(specifier, context);
  },
});

const {
  AUDIO_VOL_DEFAULT,
  FOOTSTEPS_VOL_DEFAULT,
  GUNS_GAIN_SCALE,
  UTILITY_GAIN_SCALE,
  C4_GAIN_SCALE,
  ANNOUNCER_GAIN_SCALE,
  STEP_GAIN_SCALE,
  SOUND_DETONATION_BUCKETS,
  ANNOUNCER_ORDER_DELAY_S,
  ANNOUNCER_SEQUENCE_GAP_S,
  grenadeCues,
  throwCues,
  bounceCues,
  fireCues,
  footstepCues,
  footstepGroup,
  knifeCues,
  headshotKillCues,
  slotAliveHelmetAt,
  bombActionCues,
  roundEndCues,
  bombAnnouncerCues,
  matchPointCues,
  matchPointJumpCues,
  announcerOrder,
  utilCuesInRange,
  bulletCuesInRange,
  decoyCues,
  decoyCuesInRange,
  cueGapJump,
  pickVariant,
  prefVolume,
  normalizeSoundManifest,
  c4BeepRows,
  c4BombAt,
  c4BeepRate,
  c4BeepTicks,
  c4BeepGroup,
  bombSongWindow,
  bombSongOffset,
  BOMB_SONG_FALLBACK_S,
  c4EndingWindow,
  makerCues,
  C4_ENDING_SLOTS,
  C4_WHINE_LEAD_S,
  C4_WARN_LEAD_S,
  C4_WHINE_GROUP,
  C4_WARN_GROUP,
  createSfxEngine,
  resetSoundManifest,
  cueGroupOrder,
  CUE_PRIORITY_S,
  footstepCuePos,
  prefSpatial,
  SPATIAL_PREF,
  itemLandCues,
  DROP_GROUPS,
  DROPS_GAIN_SCALE,
  MUTE_DEFAULTS,
  MUTE_PREFS,
  prefMute,
} = await import('./replay/sfx.js');
const { resetSoundBank, soundBank } = await import('./replay/soundbank.js');

// --- utility cues ----------------------------------------------------------

const row = (over) => ({ kind: 'grenade', bucket: 'he', weapon: 'HE Grenade', tick: 100, ...over });

// The freeze window the gate tests use (rounds.js inFreezeTime's shape):
// round 1 freezes ticks [0, 64), round 2 [500, 560).
const FREEZE_ROUNDS = [
  { number: 1, startTick: 0, freezeEndTick: 64 },
  { number: 2, startTick: 500, freezeEndTick: 560 },
];

test('grenadeCues keeps only detonation buckets (equips and throws skipped)', () => {
  const cues = grenadeCues([
    row({ tick: 10, bucket: 'he' }),
    row({ tick: 20, bucket: 'flash', weapon: 'Flashbang' }),
    // The DECOY detonation buckets 'he' now (landmarks.detonationStyle —
    // BaseGrenade.Explode) and cues the HE GROUP via the remap: the
    // manifest has no "Decoy Grenade" key (CS2.md: the decoy has no
    // detonation sound of its own), so without it the cue would be silent.
    row({ tick: 30, bucket: 'he', weapon: 'Decoy Grenade' }),
    row({ tick: 40, bucket: 'smoke', weapon: 'Smoke Grenade' }),
    row({ tick: 50, bucket: 'fire', weapon: 'Molotov' }),
    row({ tick: 60, bucket: 'detonation', weapon: 'Weird Nade' }),
    { kind: 'grenade_throw', bucket: 'throw', weapon: 'HE Grenade', tick: 70 }, // a throw, not a detonation
    { kind: 'kill', bucket: 'kill', weapon: 'AK-47', tick: 80 },
  ]);
  assert.deepEqual(
    cues.map((c) => `${c.tick}:${c.name}`),
    ['10:HE Grenade', '20:Flashbang', '30:HE Grenade', '40:Smoke Grenade', '50:Molotov', '60:Weird Nade'],
  );
  // Every grenade detonation rides the UTILITY bus (only the C4
  // explosion leaves it — see the bomb_explode test below).
  assert.ok(cues.every((c) => c.bucket === 'utility'), JSON.stringify(cues));
  // Every drawable detonation bucket has a sound path: the old 'decoy'
  // exclusion died with the bucket (there is no 'decoy' bucket anymore).
  assert.deepEqual([...SOUND_DETONATION_BUCKETS], ['detonation', 'smoke', 'fire', 'flash', 'he']);
});

test('grenadeCues: the decoy→HE remap keys off the WEAPON (two grenades, two sounds)', () => {
  const cues = grenadeCues([
    row({ tick: 100, bucket: 'he', weapon: 'Decoy Grenade' }),
    row({ tick: 100, bucket: 'he', weapon: 'Decoy Grenade' }), // duplicate dispatch → one cue
    row({ tick: 100, bucket: 'he', weapon: 'HE Grenade' }), // same tick, OTHER grenade → kept
    row({ tick: 120, bucket: 'he', weapon: 'Decoy Grenade' }),
  ]);
  // The dedupe runs on the row's WEAPON (before the remap), so an HE and
  // a decoy exploding on the same tick still make TWO sounds — they are
  // two grenades; the remap only picks the manifest key.
  assert.deepEqual(
    cues.map((c) => `${c.tick}:${c.name}`),
    ['100:HE Grenade', '100:HE Grenade', '120:HE Grenade'],
  );
});

test('grenadeCues: equip/throw-shaped landmarks make NO cue (detonation only)', () => {
  // The util-sound bug this pins: the old attack-edge gun path played
  // the manifest's DETONATION sample on every grenade equip and throw.
  // The cue list must come from detonation rows alone — a throw or
  // equip-shaped landmark is silence HERE (the throw's own sound is the
  // separate throwCues list below).
  const cues = grenadeCues([
    { kind: 'grenade', bucket: 'throw', weapon: 'HE Grenade', tick: 10 }, // the throw event
    { kind: 'grenade', bucket: 'equip', weapon: 'HE Grenade', tick: 20 }, // equipping it
    { kind: 'grenade_throw', bucket: 'throw', weapon: 'Flashbang', tick: 30 },
    row({ tick: 40, bucket: 'he' }),
  ]);
  assert.deepEqual(
    cues.map((c) => `${c.tick}:${c.name}`),
    ['40:HE Grenade'],
  );
});

test('grenadeCues dedupes the doubled flashbang dispatch (CS2.md: FlashExplode fires twice)', () => {
  // demoinfocs v6 dispatches events.FlashExplode from BOTH the game event
  // and the projectile's entity on-destroy — 182 rows at 91 distinct
  // ticks in the golden demo. Without the (tick, weapon) dedupe every
  // flashbang would play twice.
  const cues = grenadeCues([
    row({ tick: 500, bucket: 'flash', weapon: 'Flashbang' }),
    row({ tick: 500, bucket: 'flash', weapon: 'Flashbang' }),
    row({ tick: 500, bucket: 'flash', weapon: 'Flashbang' }), // triple is still one
    row({ tick: 500, bucket: 'he', weapon: 'HE Grenade' }), // same tick, OTHER weapon: kept
  ]);
  assert.deepEqual(
    cues.map((c) => `${c.tick}:${c.name}`),
    ['500:Flashbang', '500:HE Grenade'],
  );
});

test('grenadeCues includes the C4 explosion via bomb_explode and sorts by tick', () => {
  const cues = grenadeCues([
    { kind: 'bomb_explode', bucket: 'explode', weapon: '', tick: 900 }, // the import stores no weapon for the boom
    row({ tick: 100, bucket: 'he' }),
    { kind: 'bomb_explode', bucket: 'explode', tick: 50 }, // the C4 boom keys on the kind, whatever the weapon column holds
    { kind: 'grenade', bucket: 'he', weapon: '', tick: 60 }, // a grenade with no weapon → dropped, never invented
    { kind: 'bomb_plant', bucket: 'plant', weapon: 'C4', tick: 10 }, // not an explosion
    { kind: 'grenade', bucket: 'he', weapon: 'HE Grenade' }, // no tick → dropped
    null, // hostile input never throws
  ]);
  assert.deepEqual(
    cues.map((c) => `${c.tick}:${c.name}`),
    ['50:C4', '100:HE Grenade', '900:C4'],
  );
  // Bus migration: the explosion left the UTILITY bus for the C4 bus
  // (its own fader/mute — prefs.go c4_volume), the grenade stays.
  assert.deepEqual(
    cues.map((c) => `${c.tick}:${c.bucket}`),
    ['50:c4', '100:utility', '900:c4'],
  );
});

test('grenadeCues: utility and bomb cues inside FREEZE time are dropped', () => {
  // Freeze gate (rounds.js inFreezeTime — the ONE predicate): the game
  // forbids utility during freeze, so no detonation sound may play there.
  const cues = grenadeCues(
    [
      row({ tick: 32, bucket: 'he' }), // round-1 freeze → dropped
      row({ tick: 100, bucket: 'he' }), // live → kept
      { kind: 'bomb_explode', bucket: 'explode', weapon: 'C4', tick: 520 }, // round-2 freeze → dropped
      row({ tick: 600, bucket: 'flash', weapon: 'Flashbang' }), // live → kept
    ],
    FREEZE_ROUNDS,
  );
  assert.deepEqual(
    cues.map((c) => `${c.tick}:${c.name}`),
    ['100:HE Grenade', '600:Flashbang'],
  );
  // No rounds pushed → nothing is gated (the gate fails open, it never
  // invents a freeze window).
  assert.equal(grenadeCues([row({ tick: 32 })]).length, 1);
});

// --- throw cues (Feature A) -------------------------------------------------

test('throwCues: grenade_throw rows cue `<weapon> throw` — one group per grenade', () => {
  const cues = throwCues([
    { kind: 'grenade_throw', bucket: 'throw', weapon: 'HE Grenade', tick: 10 },
    { kind: 'grenade_throw', bucket: 'throw', weapon: 'Flashbang', tick: 20 },
    { kind: 'grenade_throw', bucket: 'throw', weapon: 'Smoke Grenade', tick: 30 },
    { kind: 'grenade_throw', bucket: 'throw', weapon: 'Molotov', tick: 40 },
    { kind: 'grenade_throw', bucket: 'throw', weapon: 'Incendiary Grenade', tick: 50 },
    { kind: 'grenade_throw', bucket: 'throw', weapon: 'Decoy Grenade', tick: 60 },
    // NOT a grenade_throw row → no throw cue (equip-shaped and
    // detonation-shaped landmarks stay silent here):
    { kind: 'grenade', bucket: 'equip', weapon: 'HE Grenade', tick: 70 },
    { kind: 'grenade', bucket: 'he', weapon: 'HE Grenade', tick: 80 },
    // No weapon → no cue (the manifest key is never invented).
    { kind: 'grenade_throw', bucket: 'throw', weapon: '', tick: 90 },
    null, // hostile input never throws
  ]);
  assert.deepEqual(
    cues.map((c) => `${c.tick}:${c.name}`),
    [
      '10:HE Grenade throw',
      '20:Flashbang throw',
      '30:Smoke Grenade throw',
      '40:Molotov throw',
      '50:Incendiary Grenade throw',
      '60:Decoy Grenade throw',
    ],
  );
  // Sorted by tick (the engine's range window relies on it).
  assert.ok(cues.every((c, i) => i === 0 || cues[i - 1].tick <= c.tick));
});

test('throwCues: FREEZE time gates the throw, (tick|name) dedupes', () => {
  const cues = throwCues(
    [
      { kind: 'grenade_throw', weapon: 'HE Grenade', tick: 32 }, // round-1 freeze → dropped
      { kind: 'grenade_throw', weapon: 'HE Grenade', tick: 100 }, // live → kept
      { kind: 'grenade_throw', weapon: 'HE Grenade', tick: 100 }, // duplicate → one cue
      { kind: 'grenade_throw', weapon: 'Flashbang', tick: 100 }, // same tick, OTHER grenade → kept
    ],
    FREEZE_ROUNDS,
  );
  assert.deepEqual(
    cues.map((c) => `${c.tick}:${c.name}`),
    ['100:HE Grenade throw', '100:Flashbang throw'],
  );
  // No rounds pushed → nothing gated (the gate fails open, it never
  // invents a freeze window).
  assert.equal(throwCues([{ kind: 'grenade_throw', weapon: 'HE Grenade', tick: 32 }]).length, 1);
});

// --- grenade bounce cues ----------------------------------------------------

test('bounceCues: grenade_bounce rows cue `<weapon> bounce` on the UTIL channel', () => {
  const cues = bounceCues([
    { kind: 'grenade_bounce', bucket: 'bounce', weapon: 'HE Grenade', tick: 10 },
    { kind: 'grenade_bounce', bucket: 'bounce', weapon: 'Flashbang', tick: 20 },
    { kind: 'grenade_bounce', bucket: 'bounce', weapon: 'Smoke Grenade', tick: 30 },
    { kind: 'grenade_bounce', bucket: 'bounce', weapon: 'Molotov', tick: 40 },
    { kind: 'grenade_bounce', bucket: 'bounce', weapon: 'Incendiary Grenade', tick: 50 },
    // The DECOY has no bounce soundevent by design (extract/sos.go — there
    // is no decoy bounce), so its row is silence, never a substitute …
    { kind: 'grenade_bounce', bucket: 'bounce', weapon: 'Decoy Grenade', tick: 60 },
    // … and neither an unknown weapon nor a missing one invents a group …
    { kind: 'grenade_bounce', bucket: 'bounce', weapon: 'AK-47', tick: 70 },
    { kind: 'grenade_bounce', bucket: 'bounce', weapon: '', tick: 80 },
    // … while throws/detonations keep their OWN cue lists (not this one).
    { kind: 'grenade_throw', bucket: 'throw', weapon: 'HE Grenade', tick: 90 },
    { kind: 'grenade', bucket: 'he', weapon: 'HE Grenade', tick: 100 },
    null, // hostile input never throws
  ]);
  assert.deepEqual(
    cues.map((c) => `${c.tick}:${c.name}:${c.bucket}`),
    [
      '10:HE Grenade bounce:utility',
      '20:Flashbang bounce:utility',
      '30:Smoke Grenade bounce:utility',
      '40:Molotov bounce:utility',
      '50:Incendiary Grenade bounce:utility',
    ],
  );
  // Sorted by tick (the engine's range window relies on it).
  assert.ok(cues.every((c, i) => i === 0 || cues[i - 1].tick <= c.tick));
});

test('bounceCues: FREEZE time gates the bounce, (tick|name) dedupes', () => {
  const cues = bounceCues(
    [
      { kind: 'grenade_bounce', weapon: 'HE Grenade', tick: 32 }, // round-1 freeze → dropped
      { kind: 'grenade_bounce', weapon: 'HE Grenade', tick: 100 }, // live → kept
      { kind: 'grenade_bounce', weapon: 'HE Grenade', tick: 100 }, // duplicate → one cue
      { kind: 'grenade_bounce', weapon: 'Flashbang', tick: 100 }, // same tick, OTHER grenade → kept
    ],
    FREEZE_ROUNDS,
  );
  assert.deepEqual(
    cues.map((c) => `${c.tick}:${c.name}`),
    ['100:HE Grenade bounce', '100:Flashbang bounce'],
  );
  // No rounds pushed → nothing gated (the same fail-open rule as throwCues).
  assert.equal(bounceCues([{ kind: 'grenade_bounce', weapon: 'HE Grenade', tick: 32 }]).length, 1);
});

// --- fire cues (smoke ⇄ fire / detonation / fade) ----------------------------

test('fireCues: fire-cue rows cue their manifest groups on the UTIL channel', () => {
  const cues = fireCues([
    { kind: 'extinguish', tick: 10 }, // nade-neutral: fixed group
    { kind: 'start_failed', weapon: 'Molotov', tick: 20 }, // per-nade via the soundevent-spelled weapon
    { kind: 'start_failed', weapon: 'Incendiary Grenade', tick: 30 },
    { kind: 'fade_out', tick: 60 },
    // …and the silences: an unknown nade, a missing weapon, other kinds,
    // hostile input — never a substitute (the BOUNCE_GROUPS rule).
    { kind: 'start_failed', weapon: 'AK-47', tick: 70 },
    { kind: 'start_failed', tick: 80 },
    { kind: 'grenade', bucket: 'fire', weapon: 'Molotov', tick: 90 }, // the fire DETONATION is grenadeCues' row
    { kind: 'grenade_bounce', weapon: 'Molotov', tick: 100 }, // bounceCues' row
    null,
  ]);
  assert.deepEqual(
    cues.map((c) => `${c.tick}:${c.name}:${c.bucket}`),
    [
      '10:Fire extinguish:utility',
      '20:Molotov start failed:utility',
      '30:Incendiary Grenade start failed:utility',
      '60:Fire fade out:utility',
    ],
  );
  // Sorted by tick (the engine's range window relies on it).
  assert.ok(cues.every((c, i) => i === 0 || cues[i - 1].tick <= c.tick));
});

test('fireCues: FREEZE time gates the cue, (tick|name) dedupes, the pair survives', () => {
  const cues = fireCues(
    [
      { kind: 'extinguish', tick: 32 }, // round-1 freeze → dropped
      { kind: 'extinguish', tick: 100 }, // live → kept
      { kind: 'extinguish', tick: 100 }, // duplicate → one cue
      // Same tick, DIFFERENT cue names stay separate — the REAL
      // extinguish + fade pair (co-fires from one source at 59/66 pool
      // extinguish cues) must play BOTH sounds:
      { kind: 'fade_out', tick: 100 },
      { kind: 'start_failed', weapon: 'Molotov', tick: 100 },
    ],
    FREEZE_ROUNDS,
  );
  assert.deepEqual(
    cues.map((c) => `${c.tick}:${c.name}`),
    ['100:Fire extinguish', '100:Fire fade out', '100:Molotov start failed'],
  );
  // No rounds pushed → nothing gated (the same fail-open rule as bounceCues).
  assert.equal(fireCues([{ kind: 'extinguish', tick: 32 }]).length, 1);
});

test('fireCues: absent rows make NO cue (empty, null, foreign kinds)', () => {
  assert.deepEqual(fireCues([], FREEZE_ROUNDS), []);
  assert.deepEqual(fireCues(null), []);
  // Foreign-shaped rows are silently ignored — the cue exists only when
  // the demo recorded it (no cue when absent).
  assert.deepEqual(fireCues([{ kind: 'kill', tick: 10 }, { kind: 'round_end', tick: 20 }]), []);
});

// --- player sounds (footsteps / lands / jumps / fall damage) ----------------

// The extracted manifest's PLAYER-SOUND keys (internal/mappack/sounds.go
// soundTable — the 38 groups the Go side extracted; a fixture of the REAL
// key set, so "unmapped → silence" is asserted against the truth, not a
// convenient subset).
const PLAYER_KEYS = new Set([
  'land concrete',
  'jump',
  'gear CT',
  'gear T',
  'falldamage',
  'step bass',
  'step carpet',
  'step concrete_ct',
  'step dirt',
  'step glass',
  'step grass',
  'step gravel',
  'step ladder',
  'step ladder_wood',
  'step metal_auto',
  'step metal_chainlink',
  'step metal_grate',
  'step metal_railing_a',
  'step metal_solid',
  'step metal_vent',
  'step mud',
  'step plastic_barrel',
  'step puddle',
  'step puddle_small',
  'step rubber',
  'step sand',
  'step snow',
  'step tile',
  'step water_entry',
  'step water_exit',
  'step water_wade',
  'step wet',
  'step wood',
]);

const snd = (over) => ({ tick: 100, kind: 'step', material: 'Gravel', teamPrefix: '', ...over });

test('footstepCues: kind → manifest group, gated by the extracted keys', () => {
  const cues = footstepCues(
    [
      snd({ tick: 10, material: 'Gravel' }),
      snd({ tick: 20, material: 'Concrete' }), // → the concrete_ct family
      snd({ tick: 30, material: 'MetalGrate' }), // camelCase → the file family
      snd({ tick: 40, kind: 'land', material: '' }), // material-less landing
      snd({ tick: 50, kind: 'land', material: 'Gravel' }), // no per-material land key → the one family
      snd({ tick: 60, kind: 'jump', teamPrefix: 'ct' }),
      snd({ tick: 70, kind: 'jump', teamPrefix: 't' }),
      snd({ tick: 80, kind: 'jump', teamPrefix: '' }),
      snd({ tick: 90, kind: 'fall' }),
      // SILENT materials and unextracted families are SILENCE, never a
      // substitution for another surface's sample …
      snd({ tick: 110, material: 'Silent' }),
      snd({ tick: 120, material: 'Cardboard' }), // no `step cardboard` family exists
      snd({ tick: 130, material: 'Water' }), // three water families, none unambiguous
      // … and an unmodelled kind makes nothing either.
      snd({ tick: 140, kind: 'grenade', material: 'Gravel' }),
      snd({ tick: 150, kind: '' }),
      null, // hostile input never throws
    ],
    PLAYER_KEYS,
  );
  assert.deepEqual(
    cues.map((c) => `${c.tick}:${c.name}:${c.bucket}`),
    [
      '10:step gravel:footsteps',
      '20:step concrete_ct:footsteps',
      '30:step metal_grate:footsteps',
      '40:land concrete:footsteps',
      '50:land concrete:footsteps',
      '60:gear CT:footsteps',
      '70:gear T:footsteps',
      '80:jump:footsteps',
      '90:falldamage:footsteps',
    ],
  );
  assert.ok(cues.every((c, i) => i === 0 || cues[i - 1].tick <= c.tick));
});

test('footstepCues: presence-zero → no cues, and the key gate is the silence rule', () => {
  // A match with no sound_events rows (GetSoundEventPresence total 0 —
  // the Replay never fetches/pushes any) is silence by construction.
  assert.deepEqual(footstepCues([], PLAYER_KEYS), []);
  assert.deepEqual(footstepCues(null, PLAYER_KEYS), []);
  // The gate is checked against the REAL manifest keys: a resolved group
  // the manifest does not carry makes no cue (an empty key set silences
  // everything — the strictest form of "never substitute").
  assert.deepEqual(footstepCues([snd({ material: 'Cardboard' })], PLAYER_KEYS), []);
  assert.deepEqual(footstepCues([snd({ material: 'Cardboard' })], new Set()), []);
  // Without a key set (the manifest has not loaded yet) the resolution
  // stands on its own — playback's exact-name lookup still refuses an
  // unknown group, so nothing is ever substituted.
  assert.deepEqual(footstepCues([snd({ material: 'Gravel' })]).map((c) => c.name), ['step gravel']);
  // Deduped by (tick|name): two players on one surface in one tick = ONE cue.
  assert.equal(
    footstepCues([snd({ tick: 5 }), snd({ tick: 5 })], PLAYER_KEYS).length,
    1,
  );
});

test('footstepGroup: the one kind → group rule (pure, per-row)', () => {
  assert.equal(footstepGroup(snd({ kind: 'fall' }), PLAYER_KEYS), 'falldamage');
  assert.equal(footstepGroup(snd({ kind: 'jump', teamPrefix: 'ct' }), PLAYER_KEYS), 'gear CT');
  assert.equal(footstepGroup(snd({ kind: 'jump', teamPrefix: 't' }), PLAYER_KEYS), 'gear T');
  assert.equal(footstepGroup(snd({ kind: 'jump' }), PLAYER_KEYS), 'jump');
  assert.equal(footstepGroup(snd({ kind: 'land', material: 'Concrete' }), PLAYER_KEYS), 'land concrete');
  assert.equal(footstepGroup(snd({ kind: 'step', material: 'wade' }), PLAYER_KEYS), 'step water_wade');
  // A `Silent` material resolves to NO family at all (no group on
  // purpose — internal/mappack/sounds.go) and an unknown kind is silence.
  assert.equal(footstepGroup(snd({ material: 'Silent' }), PLAYER_KEYS), null);
  assert.equal(footstepGroup(snd({ kind: 'kill' }), PLAYER_KEYS), null);
  assert.equal(footstepGroup(null, PLAYER_KEYS), null);
});

// --- knife cues ------------------------------------------------------------

test('knifeCues: damage rows are the knife\u2019s ONLY sound source', () => {
  const cues = knifeCues([
    { kind: 'damage', weapon: 'Knife', tick: 100 },
    { kind: 'kill', weapon: 'Knife', tick: 200 }, // a knife KILL without a damage row → no cue
    { kind: 'damage', weapon: 'AK-47', tick: 300 }, // bullet damage is not a knife hit
    { kind: 'grenade', bucket: 'he', weapon: 'HE Grenade', tick: 400 },
    null, // hostile input never throws
  ]);
  assert.deepEqual(cues, [{ tick: 100, name: 'Knife' }]);
  // Swings are client-local foley — they are not damage rows at all, so
  // they can never reach this list (a swing plays NOTHING).
  assert.equal(knifeCues([{ kind: 'kill', weapon: 'Knife', tick: 50 }]).length, 0);
});

test('knifeCues: freeze time gates the hit sound (rounds.js)', () => {
  const cues = knifeCues(
    [
      { kind: 'damage', weapon: 'Knife', tick: 32 }, // round-1 freeze → dropped
      { kind: 'damage', weapon: 'Knife', tick: 100 }, // live → kept
    ],
    FREEZE_ROUNDS,
  );
  assert.deepEqual(cues, [{ tick: 100, name: 'Knife' }]);
});

test('utilCuesInRange is open at the left and closed at the right', () => {
  const cues = [
    { tick: 100, name: 'A' },
    { tick: 200, name: 'B' },
    { tick: 300, name: 'C' },
  ];
  assert.deepEqual(utilCuesInRange(cues, 100, 300).map((c) => c.name), ['B', 'C']); // 100 already played
  assert.deepEqual(utilCuesInRange(cues, 99, 100).map((c) => c.name), ['A']);
  assert.deepEqual(utilCuesInRange(cues, 300, 400), []); // past the end
  assert.deepEqual(utilCuesInRange(cues, 0, 50).map((c) => c.name), []); // before the start
  assert.deepEqual(utilCuesInRange([], 0, 50), []);
  assert.deepEqual(utilCuesInRange(cues, NaN, 500), []);
});

// --- headshot kill cues -----------------------------------------------------
// sfx.js headshotKillCues — the lethal-headshot pair, keyed off the
// victimHelmet stamp the Replay reads from the sidecar state stream
// (Replay.svelte drawRows join → slotAliveHelmetAt).

// A kill row the way normalizeEvent hands it to the cue builder
// (`...ev` spread): headshot flag from player_death, victimHelmet from
// the state-stream stamp, round 1 inside FREEZE_ROUNDS' counted range.
const hsKill = (over) => ({
  kind: 'kill',
  headshot: true,
  weapon: 'AK-47',
  round: 1,
  tick: 100,
  victimHelmet: true,
  ...over,
});

test('headshotKillCues: helmet → dink, no helmet → bare, unknown → silence', () => {
  const cues = headshotKillCues(
    [
      hsKill({ tick: 100, victimHelmet: true }),
      hsKill({ tick: 110, victimHelmet: false }),
      hsKill({ tick: 120, victimHelmet: null }), // no alive sample / no stream → silence
      hsKill({ tick: 130, victimHelmet: undefined }), // stamp absent entirely → silence
      hsKill({ tick: 140, victimHelmet: 'true' }), // hostile non-boolean → silence
      hsKill({ tick: 150, victimHelmet: 1 }), // … never coerced to true
      null, // hostile input never throws
    ],
    FREEZE_ROUNDS,
  );
  assert.deepEqual(
    cues.map((c) => `${c.tick}:${c.name}:${c.bucket}`),
    ['100:Headshot dink:guns', '110:Headshot bare:guns'],
  );
});

test('headshotKillCues: non-headshot kills, non-kill rows and knife kills make NOTHING', () => {
  assert.deepEqual(
    headshotKillCues(
      [
        hsKill({ tick: 100, headshot: false, victimHelmet: true }), // body-shot kill
        hsKill({ tick: 110, headshot: undefined, victimHelmet: true }), // flag absent
        hsKill({ tick: 120, headshot: 1, victimHelmet: true }), // hostile non-boolean
        // A non-LETHAL headshot is a damage row — the pair only ever
        // keys off kill rows, so it is silence by construction …
        { kind: 'damage', headshot: true, weapon: 'AK-47', tick: 130, round: 1, victimHelmet: true },
        // … and so is any other row shape carrying the flag.
        { kind: 'grenade', bucket: 'he', headshot: true, weapon: 'HE Grenade', tick: 140, round: 1, victimHelmet: true },
        // Knife kills: knifeCues' flesh hit already fires (the game's
        // knife-vs-helmet behaviour is unestablished — never double-cue).
        hsKill({ tick: 150, weapon: 'Knife', victimHelmet: true }),
      ],
      FREEZE_ROUNDS,
    ),
    [],
  );
  // Hostile top-level inputs: no rows, no list at all.
  assert.deepEqual(headshotKillCues([], FREEZE_ROUNDS), []);
  assert.deepEqual(headshotKillCues(null, FREEZE_ROUNDS), []);
  assert.deepEqual(headshotKillCues(undefined), []);
});

test('headshotKillCues: freeze time and the counted gate (knife/warmup/unknown rounds)', () => {
  const rounds = [...FREEZE_ROUNDS, { number: -2, startTick: 2000, freezeEndTick: 2060 }];
  const cues = headshotKillCues(
    [
      hsKill({ tick: 32, victimHelmet: true }), // round-1 freeze → dropped
      hsKill({ tick: 100, victimHelmet: true }), // live counted round → kept
      hsKill({ tick: 2100, round: -2, victimHelmet: true }), // knife round (isCounted) → dropped
      hsKill({ tick: 2110, round: 99, victimHelmet: true }), // unknown round → dropped
    ],
    rounds,
  );
  assert.deepEqual(cues.map((c) => c.tick), [100]);
  // No rounds list → no round is KNOWN as counted → silence (the
  // roundEndCues shape — only a round the lookup knows as counted cues).
  assert.deepEqual(headshotKillCues([hsKill({ tick: 100 })], null), []);
});

test('headshotKillCues: (tick|name) dedupe, a dink+bare trade at one tick stays two cues, tick-sorted', () => {
  const cues = headshotKillCues(
    [
      hsKill({ tick: 300, victimHelmet: true }),
      hsKill({ tick: 100, victimHelmet: false }),
      hsKill({ tick: 100, victimHelmet: true }), // a trade kill on the same tick
      hsKill({ tick: 100, victimHelmet: true }), // duplicated dispatch → collapses
      hsKill({ tick: 200, victimHelmet: false }),
      hsKill({ tick: 200, victimHelmet: false }), // same tick + same name → one cue
    ],
    FREEZE_ROUNDS,
  );
  assert.deepEqual(
    cues.map((c) => `${c.tick}:${c.name}`),
    ['100:Headshot bare', '100:Headshot dink', '200:Headshot bare', '300:Headshot dink'],
  );
});

test('slotAliveHelmetAt: the last record while hp > 0 — the death sample never zeroes the read', () => {
  // The dead-sample trap (internal/sidecar state_test.go deadSample): on
  // death the stream reports hp 0 / helmet false AS-READ in the killing
  // frame, so a naive read at the kill frame would call a helmeted victim
  // bare. The helper walks back to the victim's last ALIVE record — the
  // plain records below are exactly what buildStateIndex folds (Replay's
  // input shape).
  const index = buildStateIndex(
    [
      // Round seed: hp 100, helmet false (the fresh pawn carries no
      // helmet until the freeze-time buy).
      { frame: 10, slot: 0, mask: STATE_FIELDS.HP | STATE_FIELDS.HELMET, hp: 100, helmet: false },
      // The buy: armor + helmet, hp UNCHANGED — a helmet-only record
      // after the last hp sample, and the last record before the kill.
      // (Reading the helmet at the last hp record instead would miss it
      // and report the pre-buy false.)
      { frame: 20, slot: 0, mask: STATE_FIELDS.ARMOR | STATE_FIELDS.HELMET, armor: 100, helmet: true },
      // The killing headshot, as-read: hp 0, helmet false.
      { frame: 40, slot: 0, mask: STATE_FIELDS.HP | STATE_FIELDS.HELMET, hp: 0, helmet: false },
    ],
    2,
  );
  // At/after the death frame: STILL the alive helmet — the zeroed death
  // sample never wins (the regression the whole cue pair depends on).
  assert.equal(slotAliveHelmetAt(index, 0, 40), true);
  assert.equal(slotAliveHelmetAt(index, 0, 41), true);
  assert.equal(slotAliveHelmetAt(index, 0, 1e9), true);
  // Same fact before the kill, and the buy frame itself.
  assert.equal(slotAliveHelmetAt(index, 0, 39), true);
  assert.equal(slotAliveHelmetAt(index, 0, 20), true);
  // The seed frame: helmet still the pre-buy false (recorded truth as of
  // that frame — never a look-ahead).
  assert.equal(slotAliveHelmetAt(index, 0, 10), false);
});

test('slotAliveHelmetAt: bare heads, unknown state and hostile shapes → never a guess', () => {
  // A victim who never wore a helmet: the death sample carries no helmet
  // change (false → false), so the alive read is the seed's false.
  const index = buildStateIndex(
    [
      { frame: 5, slot: 0, mask: STATE_FIELDS.HP | STATE_FIELDS.HELMET, hp: 100, helmet: false },
      { frame: 30, slot: 0, mask: STATE_FIELDS.HP, hp: 0 },
    ],
    2,
  );
  assert.equal(slotAliveHelmetAt(index, 0, 30), false); // bare → the bare cue's raw material

  // Helmet never recorded at all → null (unknown — silence downstream).
  const noHelmet = buildStateIndex(
    [
      { frame: 5, slot: 0, mask: STATE_FIELDS.HP, hp: 100 },
      { frame: 30, slot: 0, mask: STATE_FIELDS.HP, hp: 0 },
    ],
    2,
  );
  assert.equal(slotAliveHelmetAt(noHelmet, 0, 30), null);

  // No ALIVE hp sample at/before the frame (only ever reported dead) →
  // null, never the stale helmet of an earlier life.
  const onlyDead = buildStateIndex(
    [{ frame: 5, slot: 0, mask: STATE_FIELDS.HP | STATE_FIELDS.HELMET, hp: 0, helmet: false }],
    2,
  );
  assert.equal(slotAliveHelmetAt(onlyDead, 0, 30), null);
  // Before the first record of any series: unknown, not a default.
  assert.equal(slotAliveHelmetAt(index, 0, 4), null);

  // Hostile/absent shapes: null index, out-of-range slots, bad frames.
  assert.equal(slotAliveHelmetAt(null, 0, 10), null);
  assert.equal(slotAliveHelmetAt(index, 99, 10), null);
  assert.equal(slotAliveHelmetAt(index, -1, 10), null);
  assert.equal(slotAliveHelmetAt(index, 0, NaN), null);
  assert.equal(slotAliveHelmetAt(index, 0, 'nope'), null);
});

// --- plant/defuse lifecycle cues --------------------------------------------

// The cues key the manifest groups internal/mappack/sounds.go extracts
// (one soundevent FILE each: c4.initiate / c4.plant / c4.disarmstart /
// c4.disarmfinish), and the kind → name table is keyed off bomb.js
// ACTION_KINDS — the same taxonomy the renderer's progress rings read,
// so the arc and the sound can never disagree.
// PLAYBACK covers THREE of the four: the plant-COMPLETE cue ("C4 plant
// complete" → c4_plant, the bomb itself being planted) is deliberately
// NOT built — owner instruction 2026-11-09 ("remove the bomb plant
// sound — NOT the announcer 'bomb has been planted' sound"). The asset
// stays extracted and the manifest keeps listing it; only these cue
// lists and the engine's playback of it are gone.

test('bombActionCues: three lifecycle moments key the manifest’s cue groups — plant complete is NOT one', () => {
  const cues = bombActionCues([
    { kind: 'bomb_plant', bucket: 'plant', tick: 300, round: 7 },
    { kind: 'bomb_plant_begin', bucket: 'plant_begin', tick: 100, round: 7 },
    { kind: 'bomb_defuse', bucket: 'defuse', tick: 920, round: 7 },
    { kind: 'bomb_defuse_start', bucket: 'defuse_start', tick: 600, round: 7 },
    { kind: 'kill', bucket: 'kill', tick: 50 }, // any other row: silence
    null, // hostile input never throws
  ]);
  assert.deepEqual(
    cues.map((c) => `${c.tick}:${c.name}`),
    // The bomb_plant row at 300 makes NOTHING (owner instruction
    // 2026-11-09 removed the plant-complete DEVICE cue's playback).
    ['100:C4 plant start', '600:C4 defuse start', '920:C4 defuse complete'],
  );
  // All of them ride the C4 bus (the bomb's own fader/mute, like the
  // explosion and the beeps).
  assert.ok(cues.every((c) => c.bucket === 'c4'), JSON.stringify(cues));
});

test('bombActionCues: a CANCELLED attempt is silent (abort rows make no cue)', () => {
  // The START still cues — c4.initiate sounds the moment arming begins —
  // but the game plays nothing when a plant/defuse is abandoned, and
  // spectra ships no cancel sound to extract. The plant's completion
  // row is silent too (no plant-complete device cue — owner 2026-11-09).
  const cues = bombActionCues([
    { kind: 'bomb_plant_begin', bucket: 'plant_begin', tick: 100, round: 7 },
    { kind: 'bomb_plant_abort', bucket: 'plant_abort', tick: 112, round: 7 },
    { kind: 'bomb_plant', bucket: 'plant', tick: 300, round: 7 },
    { kind: 'bomb_defuse_start', bucket: 'defuse_start', tick: 500, round: 7 },
    { kind: 'bomb_defuse_abort', bucket: 'defuse_abort', tick: 515, round: 7 },
  ]);
  assert.deepEqual(
    cues.map((c) => `${c.tick}:${c.name}`),
    ['100:C4 plant start', '500:C4 defuse start'],
  );
});

test('bombActionCues: the cue names follow bomb.js ACTION_KINDS (the one taxonomy)', () => {
  // Renaming a kind in ACTION_KINDS without updating this table would
  // silently mute the cue — this pins the mapping both sides read. Only
  // THREE of the four kinds map to a cue: plant.complete is keyed out on
  // purpose (owner instruction 2026-11-09 — no plant-complete playback).
  assert.deepEqual(ACTION_KINDS, {
    plant: { begin: 'bomb_plant_begin', complete: 'bomb_plant', abort: 'bomb_plant_abort' },
    defuse: { begin: 'bomb_defuse_start', complete: 'bomb_defuse', abort: 'bomb_defuse_abort' },
  });
  const cues = bombActionCues([
    { kind: ACTION_KINDS.plant.begin, tick: 1 },
    { kind: ACTION_KINDS.plant.complete, tick: 2 },
    { kind: ACTION_KINDS.defuse.begin, tick: 3 },
    { kind: ACTION_KINDS.defuse.complete, tick: 4 },
  ]);
  assert.deepEqual(
    cues.map((c) => c.name),
    ['C4 plant start', 'C4 defuse start', 'C4 defuse complete'],
  );
});

test('bombActionCues: freeze time gates the cue, (tick|name) dedupes', () => {
  const cues = bombActionCues(
    [
      { kind: 'bomb_plant_begin', tick: 32 }, // round-1 freeze → dropped
      { kind: 'bomb_plant_begin', tick: 100 }, // live → kept
      { kind: 'bomb_plant_begin', tick: 100 }, // duplicate dispatch → one
      // Same tick, a DIFFERENT cue name → both kept (the plant-complete
      // name no longer exists — owner 2026-11-09).
      { kind: 'bomb_defuse', tick: 100 },
    ],
    FREEZE_ROUNDS,
  );
  assert.deepEqual(
    cues.map((c) => `${c.tick}:${c.name}`),
    ['100:C4 plant start', '100:C4 defuse complete'],
  );
});

// --- announcer lines (ctwin / terwin / rounddraw / bombpl / bombdef) --------
// Owner-provided mapping 2026-11-09 (NOT verified against primary
// sources): a counted round end → ctwin (winner ct) / terwin (winner t)
// / rounddraw (winner '' + reason 'Draw'), a plant event row → bombpl,
// a defuse event row → bombdef (before the win line — announcerOrder).
// All five ride the 'announcer' bus (their own fader/mute).

// The rounds the round-end cue tests join against: round 1 CT win,
// round 2 T win, round 3 a DRAW (empty winner, Draw reason, ended),
// round -2 a knife round (non-counted — isCounted), round 4 a draw that
// never ended (endTick 0 — no evidence the round resolved).
const ANN_ROUNDS = [
  { number: 1, winner: 'ct', reason: 'Elimination', startTick: 0, freezeEndTick: 0, endTick: 1000 },
  { number: 2, winner: 't', reason: 'Bomb exploded', startTick: 1100, freezeEndTick: 1110, endTick: 2000 },
  { number: 3, winner: '', reason: 'Draw', startTick: 2100, freezeEndTick: 2110, endTick: 3000 },
  { number: -2, winner: 'ct', reason: 'Elimination', startTick: 3100, freezeEndTick: 3110, endTick: 3400 },
  { number: 4, winner: '', reason: 'Draw', startTick: 3500, freezeEndTick: 3510, endTick: 0 },
  { number: 5, winner: 'ct', reason: 'Hostages rescued', startTick: 4100, freezeEndTick: 4110, endTick: 5000 },
];

const annRoundEnd = (over) => ({
  kind: 'round_end',
  bucket: 'round',
  tick: 1000,
  round: 1,
  ...over,
});

test('roundEndCues: winner decides the line — ct → ctwin, t → terwin (reason-independent)', () => {
  const cues = roundEndCues(
    [
      annRoundEnd({ tick: 1000, round: 1 }),
      annRoundEnd({ tick: 2000, round: 2 }),
      // Any reason is a win line — the mapping never keys on it.
      annRoundEnd({ tick: 5000, round: 5 }),
      annRoundEnd({ tick: 6000, round: 99 }), // a round the lookup does not know → silence
      { kind: 'round_start', bucket: 'start', tick: 1100, round: 1 }, // not a round_end
      null, // hostile input never throws
    ],
    ANN_ROUNDS,
  );
  assert.deepEqual(
    cues.map((c) => `${c.tick}:${c.name}`),
    ['1000:ctwin', '2000:terwin', '5000:ctwin'],
  );
  // Every line rides the ANNOUNCER bus (its own fader/mute).
  assert.ok(cues.every((c) => c.bucket === 'announcer'), JSON.stringify(cues));
  // Sorted by tick (the engine's window selector relies on it).
  assert.ok(cues.every((c, i) => i === 0 || cues[i - 1].tick <= c.tick));
});

test('roundEndCues: a DRAW (winner "", reason "Draw", endTick > 0) cues rounddraw', () => {
  const cues = roundEndCues([annRoundEnd({ tick: 3000, round: 3 })], ANN_ROUNDS);
  assert.deepEqual(
    cues.map((c) => `${c.tick}:${c.name}`),
    ['3000:rounddraw'],
  );
  // The gates that make it silence instead: a draw that never ENDED
  // (endTick 0) and an empty winner that is not a Draw.
  assert.deepEqual(
    roundEndCues([annRoundEnd({ tick: 3600, round: 4 })], ANN_ROUNDS).map((c) => c.name),
    [],
  );
  const noEnd = ANN_ROUNDS.map((r) =>
    r.number === 3 ? { ...r, endTick: 0, reason: 'Draw' } : r,
  );
  assert.deepEqual(
    roundEndCues([annRoundEnd({ tick: 3000, round: 3 })], noEnd).map((c) => c.name),
    [],
  );
  const notDraw = ANN_ROUNDS.map((r) =>
    r.number === 3 ? { ...r, winner: '', reason: 'Time expired' } : r,
  );
  assert.deepEqual(
    roundEndCues([annRoundEnd({ tick: 3000, round: 3 })], notDraw).map((c) => c.name),
    [],
  );
});

test('roundEndCues: knife/warmup rounds and a missing rounds list are silence', () => {
  // The counted gate (lib/rounds.js isCounted): a negative-numbered
  // knife/warmup round never announces, even with a winner.
  assert.deepEqual(
    roundEndCues([annRoundEnd({ tick: 3400, round: -2 })], ANN_ROUNDS).map((c) => c.name),
    [],
  );
  // No rounds pushed → the winner is unknown → nothing (never a guess).
  assert.deepEqual(roundEndCues([annRoundEnd({ tick: 1000, round: 1 })], null), []);
  assert.deepEqual(roundEndCues([annRoundEnd({ tick: 1000, round: 1 })], []), []);
  // Deduped by (tick|name): a duplicated round_end row is one line.
  const dup = roundEndCues(
    [annRoundEnd({ tick: 1000, round: 1 }), annRoundEnd({ tick: 1000, round: 1 })],
    ANN_ROUNDS,
  );
  assert.equal(dup.length, 1);
});

test('bombAnnouncerCues: the canonical completion rows cue bombpl/bombdef — attempts stay silent', () => {
  const cues = bombAnnouncerCues(
    [
      { kind: 'bomb_plant', bucket: 'plant', tick: 300, round: 1 },
      { kind: 'bomb_defuse', bucket: 'defuse', tick: 920, round: 1 },
      { kind: 'bomb_plant_begin', bucket: 'plant_begin', tick: 100, round: 1 },
      { kind: 'bomb_defuse_start', bucket: 'defuse_start', tick: 600, round: 1 },
      { kind: 'bomb_plant_abort', bucket: 'plant_abort', tick: 400, round: 1 },
      { kind: 'bomb_defuse_abort', bucket: 'defuse_abort', tick: 700, round: 1 },
      { kind: 'kill', bucket: 'kill', tick: 50, round: 1 }, // any other row: silence
      null, // hostile input never throws
    ],
    ANN_ROUNDS,
  );
  assert.deepEqual(
    cues.map((c) => `${c.tick}:${c.name}`),
    ['300:bombpl', '920:bombdef'],
  );
  assert.ok(cues.every((c) => c.bucket === 'announcer'), JSON.stringify(cues));
});

test('bombAnnouncerCues: known knife/warmup rounds are silent, unknown rounds are kept, freeze gates', () => {
  // Knife/warmup round -2 (the canonical "known and not counted →
  // dropped" convention)…
  assert.deepEqual(
    bombAnnouncerCues([{ kind: 'bomb_plant', tick: 3400, round: -2 }], ANN_ROUNDS).map((c) => c.name),
    [],
  );
  // …a round the lookup does not know is kept (normalizeEvent's
  // convention) — the cue needs no winner to sound…
  assert.deepEqual(
    bombAnnouncerCues([{ kind: 'bomb_plant', tick: 5000, round: 99 }], ANN_ROUNDS).map((c) => c.name),
    ['bombpl'],
  );
  // …and no rounds at all fails OPEN (the freeze-gate convention: an
  // absent list never invents a window to gate by).
  assert.deepEqual(bombAnnouncerCues([{ kind: 'bomb_plant', tick: 5000, round: 1 }], null).map((c) => c.name), ['bombpl']);
  // Freeze time (round 2 freezes [1100, 1110)) gates the completion.
  const frozen = bombAnnouncerCues([{ kind: 'bomb_plant', tick: 1105, round: 2 }], ANN_ROUNDS);
  assert.deepEqual(frozen.map((c) => c.name), []);
  // (tick|name) dedupe.
  const dup = bombAnnouncerCues(
    [
      { kind: 'bomb_plant', tick: 300, round: 1 },
      { kind: 'bomb_plant', tick: 300, round: 1 },
    ],
    ANN_ROUNDS,
  );
  assert.equal(dup.length, 1);
});

test('announcerOrder: a defuse in the window delays ONLY the round-end line', () => {
  // No defuse → every cue starts on arrival (delay 0).
  const plain = announcerOrder([
    { tick: 100, name: 'bombpl', bucket: 'announcer' },
    { tick: 200, name: 'ctwin', bucket: 'announcer' },
  ]);
  assert.deepEqual(
    plain.map((c) => `${c.name}:${c.delay}`),
    ['bombpl:0', 'ctwin:0'],
  );
  // A window sharing a defuse: bombdef now, the win line
  // ANNOUNCER_ORDER_DELAY_S later — the owner-observed ordering made
  // deterministic (both rows usually share a tick).
  const ordered = announcerOrder([
    { tick: 920, name: 'bombdef', bucket: 'announcer' },
    { tick: 920, name: 'ctwin', bucket: 'announcer' },
  ]);
  assert.deepEqual(
    ordered.map((c) => `${c.name}:${c.delay}`),
    [`bombdef:0`, `ctwin:${ANNOUNCER_ORDER_DELAY_S}`],
  );
  // The other round-end lines follow the same rule (they cannot co-occur
  // with a defuse in practice — the rule stays general).
  assert.deepEqual(
    announcerOrder([
      { tick: 1, name: 'bombdef' },
      { tick: 2, name: 'terwin' },
      { tick: 3, name: 'rounddraw' },
      { tick: 4, name: 'bombpl' },
    ]).map((c) => c.delay),
    [0, ANNOUNCER_ORDER_DELAY_S, ANNOUNCER_ORDER_DELAY_S, 0],
  );
  // COPIES: the stored cue list is never mutated.
  const stored = [{ tick: 920, name: 'ctwin', bucket: 'announcer' }];
  const out = announcerOrder([{ tick: 900, name: 'bombdef' }, ...stored]);
  assert.equal(stored[0].delay, undefined);
  assert.notEqual(out[1], stored[0]);
  // Hostile input never throws.
  assert.deepEqual(announcerOrder(null), []);
  assert.deepEqual(announcerOrder([]), []);
});

// --- match-point freeze cue (matchPointCues) -------------
// The match-POINT stinger: soundTable "matchpoint" →
// sounds/music/cs_stinger.vsnd_c (the game's Music.Match.MatchPoint
// soundevent — cs2find-discovered + existence-verified 2026-11-09; no
// match-point line exists under sounds/vo/announcer/cs2_classic/). The
// cue joins drawNorm round_start rows to GetRounds like roundEndCues,
// but its tick is the round's FREEZE START (the round_start row shares
// the round row's startTick — extract.agg.roundStart — which is where
// rounds.js inFreezeTime's window [startTick, freezeEndTick) opens).

// The rounds behind the cue tests: winners in round order — CT sweeps
// rounds 1-12 (12-0), T takes 13-24 (12-12 → overtime), CT takes the
// first four OT rounds 25-28 (16-12, clinched). Every round freezes
// [startTick, startTick + 10) like a real GetRounds row.
const MP_WINNERS = [
  ...Array(12).fill('ct'), // rounds 1-12  → 12-0
  ...Array(12).fill('t'), // rounds 13-24 → 12-12
  ...Array(4).fill('ct'), // rounds 25-28 → 16-12 (OT block 4-0)
];
const MP_ROUNDS = MP_WINNERS.map((winner, i) => ({
  number: i + 1,
  winner,
  reason: 'Elimination',
  startTick: 1000 + i * 100,
  freezeEndTick: 1010 + i * 100,
  endTick: 1090 + i * 100,
}));
const mpStart = (n) => MP_ROUNDS[n - 1].startTick;
const mpRow = (n) => ({ kind: 'round_start', bucket: 'start', tick: mpStart(n), round: n });
// The same rounds with an extra KNIFE round claiming a CT win (number
// -2, the extract renumber convention): the scoreline walk must ignore
// it through isCounted — a knife winner is never a phantom round win.
const MP_WITH_KNIFE = [
  ...MP_ROUNDS,
  { number: -2, winner: 'ct', reason: 'Elimination', startTick: 900, freezeEndTick: 905, endTick: 950 },
];
// The match-point rounds of that scoreline: 12-0 … 12-11 (rounds 13-24)
// are all one CT win from 13, then 12-12 starts overtime (silent) and
// the OT block is silent until 15-12 (round 28) makes it a point again.
const MP_POINT_ROUNDS = Array.from({ length: 12 }, (_, i) => i + 13).concat(28);

// The teams rows the cue reads (analysisstream.js teamRows): the fixture's sides
// never switch, so the team on each side is the side itself; the clinch flags are
// the stream's (rules.MatchPoint, Go) — MP_POINT_ROUNDS, the rounds a team is one
// win from the match.
const mpTeams = (points) =>
  MP_ROUNDS.map((r) => ({
    round: r.number,
    teamOnCT: 'ct',
    teamOnT: 't',
    winner: r.winner,
    scoreBefore: null,
    matchPointCT: points.includes(r.number),
    matchPointT: false,
  }));
const MP_TEAMS = mpTeams(MP_POINT_ROUNDS);

test('matchPointCues: one cue per match-point round at the FREEZE START, literal key, announcer bus', () => {
  const cues = matchPointCues(MP_ROUNDS.map((r) => mpRow(r.number)), MP_ROUNDS, MP_TEAMS);
  assert.deepEqual(
    cues.map((c) => `${c.tick}:${c.name}`),
    MP_POINT_ROUNDS.map((n) => `${mpStart(n)}:matchpoint`),
  );
  // Every cue rides the ANNOUNCER bus (the spec's bus choice — no new
  // gain, no new pref) and the list stays tick-sorted for the ONE
  // window selector.
  assert.ok(cues.every((c) => c.bucket === 'announcer'), JSON.stringify(cues));
  assert.ok(cues.every((c, i) => i === 0 || cues[i - 1].tick <= c.tick));
  // FREEZE-START placement: each cue's tick is its round's startTick —
  // the instant the round's freeze window [startTick, freezeEndTick)
  // opens, which is exactly why this builder carries NO freeze gate
  // (inFreezeTime would drop every one of its own cues).
  for (const c of cues) {
    const rnd = MP_ROUNDS.find((r) => r.startTick === c.tick);
    assert.ok(rnd, `no round starts at ${c.tick}`);
    assert.equal(c.tick, rnd.startTick);
    assert.ok(inFreezeTime(MP_ROUNDS, c.tick), `tick ${c.tick} is not in freeze time`);
  }
});

test('matchPointCues: knife/warmup, unknown rows and a missing rounds or teams list are silence', () => {
  // The counted gate (lib/rounds.js isCounted): a knife round never
  // cues, even when its teams row carries a clinch flag.
  const knifeTeams = [...MP_TEAMS, { round: -2, teamOnCT: 'ct', teamOnT: 't', winner: 'ct', matchPointCT: true, matchPointT: false }];
  assert.deepEqual(
    matchPointCues([{ kind: 'round_start', bucket: 'start', tick: 900, round: -2 }], MP_WITH_KNIFE, knifeTeams),
    [],
  );
  // A round the lookup does not know → silence (never a guess)…
  assert.deepEqual(matchPointCues([{ kind: 'round_start', bucket: 'start', tick: 5000, round: 99 }], MP_ROUNDS, MP_TEAMS), []);
  // …and no rounds pushed at all (setRounds has not arrived) → silence.
  assert.deepEqual(matchPointCues([mpRow(23)], null, MP_TEAMS), []);
  assert.deepEqual(matchPointCues([mpRow(23)], [], MP_TEAMS), []);
  // No teams rows (the analysis is pending) → silence, even at a point.
  assert.deepEqual(matchPointCues([mpRow(23)], MP_ROUNDS, []), []);
  assert.deepEqual(matchPointCues([mpRow(23)], MP_ROUNDS, null), []);
  // Only round_start rows cue: a round_end/kill row at the same tick,
  // and hostile input, make nothing.
  assert.deepEqual(matchPointCues([{ kind: 'round_end', bucket: 'round', tick: mpStart(23), round: 23 }], MP_ROUNDS, MP_TEAMS), []);
  assert.deepEqual(matchPointCues([{ kind: 'kill', bucket: 'kill', tick: mpStart(23), round: 23 }], MP_ROUNDS, MP_TEAMS), []);
  assert.deepEqual(matchPointCues([null, { kind: 'round_start' }], MP_ROUNDS, MP_TEAMS), []);
  // (tick|name) dedupe: a duplicated round_start row is one line.
  assert.equal(matchPointCues([mpRow(23), mpRow(23)], MP_ROUNDS, MP_TEAMS).length, 1);
});

test('matchPointCues: an unresolved team scoreline is silence, never a guess', () => {
  // The analysis stream carries no clinch flag for a round whose scoreline it
  // could not resolve (scoreBefore null): no cue, whatever the round's winners say.
  const unresolved = MP_TEAMS.map((t) => (t.round === 23 ? { ...t, scoreBefore: null, matchPointCT: false } : t));
  assert.deepEqual(matchPointCues([mpRow(23)], MP_ROUNDS, unresolved), []);
  // A row that carries the flag cues; the flag is the only input.
  assert.deepEqual(matchPointCues([mpRow(23)], MP_ROUNDS, MP_TEAMS).map((c) => c.tick), [mpStart(23)]);
});

// matchPointJumpCues — the JUMP-path selector (deliberate exception #2):
// what onEngineChange plays when the playhead jumps across a
// match-point freeze, with the once-per-cue-tick guard that keeps a
// repeated scrub from machine-gunning the 4.1 s stinger.
test('matchPointJumpCues: forward-jump window + the once-per-cue-tick guard', () => {
  const cues = [
    { tick: 100, name: 'matchpoint', bucket: 'announcer' },
    { tick: 300, name: 'matchpoint', bucket: 'announcer' },
    { tick: 500, name: 'matchpoint', bucket: 'announcer' },
  ];
  const fired = new Set();
  const ticks = (from, to, set = fired) => matchPointJumpCues(cues, from, to, set).map((c) => c.tick);
  // The SAME open/closed window as every other selector: (from, to].
  assert.deepEqual(ticks(0, 100), [100]);
  assert.deepEqual(ticks(100, 300), [300]);
  // The engine records what it played: a second jump over the same cue
  // (scrub back, scrub forward again) does NOT re-fire it, while the
  // cues it has not played yet still do.
  fired.add(100);
  assert.deepEqual(ticks(0, 100), []);
  assert.deepEqual(ticks(0, 600), [300, 500]);
  fired.add(300);
  fired.add(500);
  assert.deepEqual(ticks(0, 600), [], 'every cue tick played once — later jumps stay silent');
  // No guard set → no guard (hostile/absent input never throws).
  assert.deepEqual(ticks(0, 600, null).length, 3);
  assert.deepEqual(matchPointJumpCues(null, 0, 10, fired), []);
  assert.deepEqual(matchPointJumpCues(cues, NaN, 10, fired), []);
  assert.deepEqual(matchPointJumpCues(cues, 0, NaN, fired), []);
});



// The attack-edge gun path is GONE: its rising edges played the
// manifest's DETONATION sample under the guns bucket on every grenade
// equip/throw/hold (the util-sound bug). Gun sounds now come from
// bullets.js rows — one per shot. bullets.test.js pins the row
// DERIVATION (guns-only, freeze-filtered, globally tick-sorted, `draw`
// = tracer selection); this file pins the sfx side: the (prevTick,
// curTick] window selection.
const shot = (tick, weapon = 'AK-47', over = {}) => ({
  tick,
  frame: 0,
  slot: 0,
  weapon,
  draw: true,
  ...over,
});

test('bulletCuesInRange: EVERY row in the window plays — draw is tracer-only', () => {
  const rows = [
    shot(100),
    shot(104, 'AWP', { draw: false }), // draw:false still makes a sound
    shot(110, 'MP9'),
    shot(111, 'MP9', { slot: 1 }), // two players, adjacent ticks
    shot(120, 'AWP', { draw: false }),
    shot(200),
  ];
  const ticksOf = (from, to) => bulletCuesInRange(rows, from, to).map((r) => `${r.tick}:${r.weapon}`);
  // Open at the left (100 already played), closed at the right (120
  // reached this draw) — every row in between sounds, at any cadence.
  assert.deepEqual(ticksOf(100, 120), [
    '104:AWP',
    '110:MP9',
    '111:MP9',
    '120:AWP',
  ]);
  assert.deepEqual(ticksOf(0, 100), ['100:AK-47']); // closed right: tick 100 plays once
  assert.deepEqual(ticksOf(111, 111), []); // the compare point itself never re-plays
  assert.deepEqual(ticksOf(110, 111), ['111:MP9']);
  assert.deepEqual(ticksOf(199, 1000), ['200:AK-47']);
});

test('bulletCuesInRange: empty/NaN inputs and unsorted-tolerance never throw', () => {
  assert.deepEqual(bulletCuesInRange([], 0, 10), []);
  assert.deepEqual(bulletCuesInRange(null, 0, 10), []);
  assert.deepEqual(bulletCuesInRange([shot(5)], NaN, 10), []);
  assert.deepEqual(bulletCuesInRange([shot(5)], 0, NaN), []);
  // Rows are tick-sorted by deriveBullets' contract; the engine relies
  // on it (the binary search), so no unsorted input is exercised here.
});

test('bulletCuesInRange: a seek jump never plays the crossed rows (cueGapJump re-seeds)', () => {
  const rows = [shot(100), shot(104), shot(1000)];
  // A 15 s seek is a jump: the engine does NOT call the range selector
  // across it (onEngineChange gates on !cueGapJump), so the crossed rows
  // stay silent and the compare point re-seeds.
  assert.equal(cueGapJump(1000, 100, 1, 64), true);
  // Ordinary playback steps are not jumps — the crossed rows sound.
  assert.equal(cueGapJump(108, 100, 1, 64), false);
  assert.deepEqual(
    bulletCuesInRange(rows, 100, 108).map((r) => r.tick),
    [104],
  );
});

// --- decoy fake-gunshot cues (Feature C) ------------------------------------

test('decoyCues flattens the plan: one weapon per decoy, unresolved rows contribute nothing', () => {
  const plan = [
    { landTick: 100, detTick: 500, weapon: 'AK-47', shots: [{ tick: 140 }, { tick: 300 }] },
    { landTick: 200, detTick: 600, weapon: 'AWP', shots: [{ tick: 260 }] },
    // No resolved main weapon (no state stream / no inventory / no side)
    // → its scheduled shots are DROPPED, never played with a guessed gun.
    { landTick: 300, detTick: 700, weapon: null, shots: [{ tick: 360 }] },
  ];
  const cues = decoyCues(plan);
  assert.deepEqual(
    cues.map((c) => `${c.tick}:${c.weapon}`),
    ['140:AK-47', '260:AWP', '300:AK-47'],
  );
  // The same open/closed window as every other cue list: the compare
  // point that just played its tick never replays it.
  assert.deepEqual(decoyCuesInRange(cues, 140, 300).map((c) => c.tick), [260, 300]);
  assert.deepEqual(decoyCuesInRange(cues, 0, 139).map((c) => c.tick), []); // before the first shot
  assert.deepEqual(decoyCuesInRange(cues, 139, 140).map((c) => c.tick), [140]); // closed right
  assert.deepEqual(decoyCuesInRange(cues, 300, 999).map((c) => c.tick), []); // open left: 300 already played
  // Fail-soft inputs.
  assert.deepEqual(decoyCues(null), []);
  assert.deepEqual(decoyCues([]), []);
  assert.deepEqual(decoyCuesInRange([], 0, 10), []);
  assert.deepEqual(decoyCuesInRange(cues, NaN, 10), []);
});

// --- seek / pause guard ----------------------------------------------------

test('cueGapJump: ordinary playback steps are not jumps, seeks are', () => {
  const tr = 64;
  // First draw (nothing to compare against) seeds.
  assert.equal(cueGapJump(100, null, 1, tr), true);
  // Same tick (paused redraw) is not a jump.
  assert.equal(cueGapJump(100, 100, 1, tr), false);
  // Backwards = loop wrap or reverse scrub → seed.
  assert.equal(cueGapJump(50, 100, 1, tr), true);
  // Ordinary forward steps (the engine clamps dt at 0.25 s → ≤16 ticks
  // at 1×, well inside the 0.3 s window) are not jumps…
  assert.equal(cueGapJump(110, 100, 1, tr), false);
  // …but a step past the window is (a real seek, or a throttled tab).
  assert.equal(cueGapJump(130, 100, 1, tr), true);
  // A 15 s seek (the transport buttons) is way past the window.
  assert.equal(cueGapJump(100 + 15 * tr, 100, 1, tr), true);
  // The window scales with speed: one 8× rAF step (~8 ticks) is
  // ordinary, a gap past 8×0.3 s of ticks is a seek.
  assert.equal(cueGapJump(108, 100, 8, tr), false);
  assert.equal(cueGapJump(100 + 160, 100, 8, tr), true);
});

// --- random variant pick ---------------------------------------------------

test('pickVariant picks uniformly in range and never leaves the list', () => {
  const variants = ['a', 'b', 'c'];
  assert.equal(pickVariant(variants, () => 0), 'a');
  assert.equal(pickVariant(variants, () => 0.34), 'b');
  assert.equal(pickVariant(variants, () => 0.999), 'c');
  // A rand() at the very top of its range must clamp, not read past the end.
  assert.equal(pickVariant(variants, () => 1), 'c');
  assert.equal(pickVariant(['only'], () => 0.7), 'only');
  assert.equal(pickVariant([], () => 0.5), null);
  assert.equal(pickVariant(null, () => 0.5), null);
});

// --- internal mix calibration ----------------------------------------------

test('gain scales: guns/utility at 1/12, C4 at 1/6, announcer at 1/2, footsteps at 1/3 — internal to the mixer', () => {
  // applyGains() multiplies the fader level by these — the pref default,
  // the sliders and prefs.go never move (a user-facing 80% still reads
  // 80%), so pinning the constants here pins the mix. Voice is
  // deliberately unscaled (no constant exists for it — its master gain
  // IS the fader value, see sfx.js).
  // Spec 2026-11-08: "halve internal gain on guns/util one more time
  // (should go to 1/12)" — two halvings of the previous 1/3, guns and
  // utility ONLY.
  assert.equal(GUNS_GAIN_SCALE, 1 / 12);
  assert.equal(UTILITY_GAIN_SCALE, 1 / 12);
  // OWNER INSTRUCTION 2026-11-09 (FINAL): "halve the internal gain for
  // the ANNOUNCER and C4 buses" — internal scale only; the
  // announcer_volume/c4_volume pref defaults, the fader ranges and
  // applyGains' structure are untouched. The C4 bus goes 1/3 → 1/6 (it
  // took the explosion over from the utility bus at × 1/3 and does NOT
  // track utility's 1/12 retune).
  // The ANNOUNCER bus had NO scale when the announcer work landed (its
  // gain-scale presence stayed UNSCALED — gain IS the fader value, like
  // the voice master): that unscaled state is gone, and the pin now
  // asserts the HALVED value the owner asked for.
  assert.equal(C4_GAIN_SCALE, 1 / 6);
  assert.equal(ANNOUNCER_GAIN_SCALE, 1 / 2);
  // OWNER INSTRUCTION 2026-11-10 (A1): the 5th bus (FOOTSTEPS) internal
  // gain goes to 1/3 — while its bus ships MUTED by the session mute
  // instead of by a 0 fader. OWNER INSTRUCTION 2026-11-12: its
  // user-facing default drops 100 % → 80 % ("bring it inline with the
  // others"). Both facts pinned here: the scale and the default
  // (AUDIO_VOL_DEFAULT stays 0.8 for the other five).
  assert.equal(STEP_GAIN_SCALE, 1 / 3);
  assert.equal(AUDIO_VOL_DEFAULT, 0.8); // the user-facing default is untouched
  assert.equal(FOOTSTEPS_VOL_DEFAULT, 0.8); // footsteps read 80 % by default …
  assert.equal(prefVolume(null, FOOTSTEPS_VOL_DEFAULT), 0.8); // … on an unset pref
});

// --- C4 beeps ---------------------------------------------------------------

// The landmark rows the beep scheduler consumes (the Replay pushes the
// SAME drawNorm rows the renderer gets — buckets from landmarks.js
// drawBucket, site from the stored bomb_plant row).
const bombRow = (over) => ({
  kind: 'bomb_plant',
  bucket: 'plant',
  tick: 1000,
  round: 5,
  site: 'A',
  c4TimerS: 40,
  ...over,
});

test('c4BeepRows: the ONE filter of drawNorm into the bomb lifecycle lists', () => {
  const rows = c4BeepRows([
    bombRow(),
    { kind: 'bomb_explode', bucket: 'explode', tick: 3624, round: 5 },
    { kind: 'bomb_defuse', bucket: 'defuse', tick: 5200, round: 6 },
    { kind: 'round_end', bucket: 'round', tick: 5300, round: 6 }, // the win: not a bomb cut
    { kind: 'round_start', bucket: 'start', tick: 6000, round: 7 },
    { kind: 'kill', bucket: 'kill', tick: 1500 }, // not bomb lifecycle
    { kind: 'grenade', bucket: 'he', tick: 1600 },
    bombRow({ tick: undefined }), // no tick → dropped
    null, // hostile input never throws
  ]);
  assert.deepEqual(rows.plants.map((r) => r.tick), [1000]);
  assert.deepEqual(rows.explodes.map((r) => r.tick), [3624]);
  assert.deepEqual(rows.defuses.map((r) => r.tick), [5200]);
  assert.deepEqual(rows.roundStarts.map((r) => r.tick), [6000]);
  assert.deepEqual(c4BeepRows(null).plants, []);
  assert.deepEqual(c4BeepRows(undefined).roundStarts, []);
});

test('c4BombAt: ticking-bomb state through bombEndTick (the ONE termination rule)', () => {
  const tr = 64;
  const rows = c4BeepRows([
    bombRow({ tick: 1000, site: 'A' }),
    { kind: 'bomb_explode', bucket: 'explode', tick: 1000 + 41 * tr, round: 5 },
    bombRow({ tick: 5000, round: 6, site: 'B' }),
    { kind: 'bomb_defuse', bucket: 'defuse', tick: 5200, round: 6 },
    { kind: 'round_end', bucket: 'round', tick: 5300, round: 6 },
    bombRow({ tick: 6100, round: 7, site: 'A' }),
    { kind: 'round_start', bucket: 'start', tick: 7000, round: 8 },
  ]);
  // Nothing planted yet.
  assert.equal(c4BombAt(rows, 999, tr), null);
  // Mid-fuse: stop and fuseEnd are the detonation (41 s plant → blast,
  // what the dev matches record), the site comes along.
  const mid = c4BombAt(rows, 1001, tr);
  assert.equal(mid.plant.tick, 1000);
  assert.equal(mid.stop, 1000 + 41 * tr);
  assert.equal(mid.fuseEnd, 1000 + 41 * tr);
  assert.equal(mid.site, 'A');
  // At (and after) the detonation nothing ticks — the explosion cue
  // owns that tick.
  assert.equal(c4BombAt(rows, 1000 + 41 * tr, tr), null);
  assert.equal(c4BombAt(rows, 4000, tr), null);
  // A DEFUSE stops the beeping but never shortens the FUSE: no explode
  // row in round 6, so the cadence runs against the 40 s C4 timer
  // (mp_c4timer) — a bomb defused at half its fuse beeps at the
  // half-fuse cadence, not one racing toward a blast that never happens.
  const defusing = c4BombAt(rows, 5100, tr);
  assert.equal(defusing.stop, 5200);
  assert.equal(defusing.fuseEnd, 5000 + 40 * tr);
  assert.equal(defusing.site, 'B');
  assert.equal(c4BombAt(rows, 5200, tr), null); // defused
  // The NEXT round's start cuts the window too (bomb.js' second cutoff),
  // and the last plant at/before the tick is the one that counts.
  const late = c4BombAt(rows, 6500, tr);
  assert.equal(late.plant.tick, 6100);
  assert.equal(late.stop, 7000);
  assert.equal(late.fuseEnd, 6100 + 40 * tr);
  assert.equal(c4BombAt(rows, 7000, tr), null);
  // Hostile inputs.
  assert.equal(c4BombAt(null, 1000, tr), null);
  assert.equal(c4BombAt(rows, NaN, tr), null);
  assert.equal(c4BombAt(rows, 1000, 0), null);
});

test('c4BeepRate: the CS:GO-measured fit at both ends (approximate for CS2)', () => {
  assert.equal(c4BeepRate(0), 1.04865); // ≈1 beep/s right after the plant
  assert.ok(Math.abs(c4BeepRate(1) - 7.8094) < 1e-3, String(c4BeepRate(1))); // ≈7.8/s at the blast
  assert.ok(Math.abs(c4BeepRate(0.5) - 1.8413) < 1e-3, String(c4BeepRate(0.5)));
  // Clamped — a hostile p can never produce an absurd rate.
  assert.equal(c4BeepRate(-3), c4BeepRate(0));
  assert.equal(c4BeepRate(9), c4BeepRate(1));
});

test('c4BeepTicks: one deterministic, accelerating schedule per fuse', () => {
  const tr = 64;
  const plant = 1000;
  const fuse = plant + 40 * tr;
  const ticks = c4BeepTicks(plant, fuse, tr);
  // The whole schedule pinned: 97 beeps over a 40 s fuse, the first
  // ~0.95 s after the plant (one g(0) interval — never ON the plant
  // tick), the last 8 ticks before the ending starts (the beeping stops
  // 2.0 s before the detonation, where the whine begins — the curve is
  // squeezed into plant → ending), gaps shrinking from 61 ticks to ~8
  // (≈128 ms at 64 tps — the curve's 7.8/s end).
  assert.equal(ticks.length, 97);
  assert.equal(ticks[0] - plant, 61);
  assert.equal(ticks[ticks.length - 1] - plant, 40 * tr - 2 * tr - 8);
  assert.ok(
    ticks.every((t, i) => i === 0 || t > ticks[i - 1]),
    'strictly increasing',
  );
  const gaps = ticks.slice(1).map((t, i) => t - ticks[i]);
  assert.equal(gaps[0], 61);
  assert.equal(gaps[gaps.length - 1], 9);
  assert.ok(Math.min(...gaps) >= 8, 'never tighter than the 7.8/s end');
  assert.ok(gaps[0] > gaps[gaps.length - 1], 'the cadence accelerates');
  // Deterministic: the same inputs always yield the same schedule (the
  // engine re-derives it on every re-arm).
  assert.deepEqual(c4BeepTicks(plant, fuse, tr), ticks);
  // The 41 s plant → blast the dev matches record carries a few more.
  assert.equal(c4BeepTicks(plant, plant + 41 * tr, tr).length, 100);
});

test('c4BeepTicks: the beeps stop where the ending starts, the fastest just before it', () => {
  const tr = 64;
  const plant = 1000;
  const blast = plant + 40 * tr;
  const end = blast - C4_WHINE_LEAD_S * tr; // the whine's first tick
  const ticks = c4BeepTicks(plant, blast, tr);
  assert.ok(ticks.length > 0);
  assert.ok(ticks[0] > plant, 'the first beep comes after the plant');
  assert.equal(ticks[0] - plant, 61, 'at 64 tick, the first interval is g(0)');
  // Overlap: no beep at or after the ending's first tick.
  assert.ok(ticks.every((t) => t < end), 'no beep inside the ending window');
  // The last beep sits within one fastest interval (≈8.2 ticks at 7.8/s,
  // plus a tick of rounding) of the ending: the curve ends where it should.
  const fastest = tr / c4BeepRate(1);
  assert.ok(end - ticks[ticks.length - 1] <= fastest + 1, `last beep ${end - ticks[ticks.length - 1]} ticks before the ending`);
  // The last intervals are the curve's fastest ones.
  const gaps = ticks.slice(1).map((t, i) => t - ticks[i]);
  for (const g of gaps.slice(-3)) assert.ok(Math.abs(g - fastest) <= 1.5, `late gap ${g}`);
  // Spacing never grows (1 tick of rounding allowed).
  for (let i = 1; i < gaps.length; i++) assert.ok(gaps[i] <= gaps[i - 1] + 1, `gap ${i} grew`);
});

test('c4BeepTicks: a fuse no longer than the ending lead gives no beeps', () => {
  const lead = C4_WHINE_LEAD_S * 64;
  assert.deepEqual(c4BeepTicks(0, lead, 64), []);
  assert.deepEqual(c4BeepTicks(0, lead - 10, 64), []);
  assert.ok(c4BeepTicks(0, lead + 400, 64).length > 0, 'a longer fuse still beeps');
});

test('c4BeepTicks: hostile inputs yield no schedule (never a throw)', () => {
  assert.deepEqual(c4BeepTicks(NaN, 100, 64), []);
  assert.deepEqual(c4BeepTicks(null, undefined, 64), []);
  assert.deepEqual(c4BeepTicks(0, 0, 64), []);
  assert.deepEqual(c4BeepTicks(100, 50, 64), []);
  assert.deepEqual(c4BeepTicks(0, 100, 0), []);
  assert.deepEqual(c4BeepTicks(0, 100, -64), []);
});

test('c4BeepGroup: deterministic site → tone key — an unknown site is silence', () => {
  // The plant row's site picks the tone (the game's C4.PlantSound /
  // C4.PlantSoundB sample pairs); nothing else picks a sample — the
  // whole fuse beeps this one tone at the established cadence.
  assert.equal(c4BeepGroup('A'), 'C4 beep A');
  assert.equal(c4BeepGroup('B'), 'C4 beep B');
  // A site we cannot name never guesses a tone.
  assert.equal(c4BeepGroup(''), null);
  assert.equal(c4BeepGroup('C'), null);
  assert.equal(c4BeepGroup(null), null);
  assert.equal(c4BeepGroup(undefined), null);
  assert.equal(c4BeepGroup(), null);
});

// --- C4 beep scheduler (engine-level) --------------------------------------
// The scheduler is the one part of sfx.js that is not pure math, so this
// drives createSfxEngine against a fake AudioContext + a fake replay
// engine and pins its OBSERVABLE contract: beeps queue AHEAD on the
// replay clock with the site's own deterministic sample, and a pause,
// a seek or a resolved bomb silences the queue (re-seeds drop what they
// crossed, never queue it twice).

// Scripted AudioContext (the voice harness's modes — both engines are
// scripted the same way): starts SUSPENDED and flips to 'running' on
// resume() unless the test parks it in 'blocked' (pending promise —
// the autoplay policy) or 'broken' (REJECTS — a dead audio device).
let resumeMode = 'running';
// An AudioParam stand-in: the value plus the scheduling calls sfx.js's attenuation makes.
function fakeParam() {
  return {
    value: 0,
    cancelScheduledValues() {},
    setValueAtTime(v) {
      this.value = v;
    },
    setTargetAtTime(v) {
      this.value = v;
    },
  };
}

class FakeAudioContext {
  constructor() {
    this.state = 'suspended';
    this.currentTime = 0;
    this.destination = { name: 'destination' };
    this.gains = []; // creation order in sfx.js: guns, utility, C4, announcer
    this.sources = [];
    FakeAudioContext.last = this;
  }
  createGain() {
    const g = { gain: fakeParam(), bus: null };
    g.connect = (n) => {
      g.bus = n;
    };
    this.gains.push(g);
    return g;
  }
  // The attenuation pair's lowpass (replay/sfx.js makeAtten): Attenuated mode builds one per source.
  createBiquadFilter() {
    return { type: '', Q: fakeParam(), frequency: fakeParam(), connect() {}, disconnect() {} };
  }
  createBufferSource() {
    const ctx = this;
    const src = {
      buffer: null,
      bus: null,
      playbackRate: { value: 1 },
      started: null,
      stopped: false,
      onended: null,
      connect(n) {
        src.bus = n;
      },
      disconnect() {
        src.bus = null;
      },
      start(when, offset) {
        src.started = when === undefined ? ctx.currentTime : when;
        src.offset = offset || 0;
      },
      stop() {
        src.stopped = true;
      },
    };
    this.sources.push(src);
    return src;
  }
  // The preload tags every decoded buffer with the URL it came from, so
  // the tests can tell WHICH manifest group each source plays. The two
  // announcer lines the A3 defuse SEQUENCE measures also carry their
  // real durations (bombdef.wav 1.776 s, ctwin.wav 1.877 s) — every
  // other buffer decodes duration-less, which is exactly the "no
  // duration info" fallback path in playAnnouncerInRange.
  decodeAudioData(raw) {
    const url = raw && raw.url;
    return Promise.resolve({ url, duration: SOUND_DURATIONS[url] });
  }
  resume() {
    if (resumeMode === 'running') {
      this.state = 'running';
      return Promise.resolve();
    }
    if (resumeMode === 'broken') return Promise.reject(new Error('audio device failed'));
    return new Promise(() => {}); // blocked: pending forever
  }
  close() {
    this.state = 'closed';
    return Promise.resolve();
  }
}

// The measured lengths of the two announcer lines the A3 defuse
// SEQUENCE uses (the real durations of the extracted files): the win
// line starts after bombdef ENDS plus ANNOUNCER_SEQUENCE_GAP_S. Any
// other URL decodes duration-less (SOUND_DURATIONS lookup → undefined),
// which is the "no duration info" fallback path.
const SOUND_DURATIONS = {
  '/api/sounds/bombdef.wav': 1.776,
  '/api/sounds/ctwin.wav': 1.877,
  '/api/sounds/bombtenseccount.wav': 12,
};

const BEEP_MANIFEST = {
  sounds: {
    'C4 beep A': ['/api/sounds/c4_beep2.wav'],
    'C4 beep B': ['/api/sounds/c4_beep3.wav'],
    C4: ['/api/sounds/c4_explode1.wav'],
    'HE Grenade': ['/api/sounds/hegrenade_detonate_02.wav'],
    // The four plant/defuse lifecycle cue FILES (soundTable's single-file
    // groups — one soundevent file each, see internal/mappack/sounds.go).
    // The manifest lists every extracted asset, including the
    // plant-complete one whose PLAYBACK is removed (owner 2026-11-09) —
    // a manifest key is availability, not a promise it plays.
    'C4 plant start': ['/api/sounds/c4_initiate.wav'],
    'C4 plant complete': ['/api/sounds/c4_plant.wav'],
    'C4 defuse start': ['/api/sounds/c4_disarmstart.wav'],
    'C4 defuse complete': ['/api/sounds/c4_disarmfinish.wav'],
    // The five ANNOUNCER voice lines (soundTable's single-file groups —
    // extracted from sounds/vo/announcer/cs2_classic/…, the owner-provided
    // mapping 2026-11-09).
    ctwin: ['/api/sounds/ctwin.wav'],
    terwin: ['/api/sounds/terwin.wav'],
    rounddraw: ['/api/sounds/rounddraw.wav'],
    bombpl: ['/api/sounds/bombpl.wav'],
    bombdef: ['/api/sounds/bombdef.wav'],
    // The match-POINT stinger (soundTable "matchpoint" → the game's
    // Music.Match.MatchPoint file, sounds/music/cs_stinger.vsnd_c —
    // cs2find-discovered 2026-11-09, not one of the five VO lines).
    matchpoint: ['/api/sounds/cs_stinger.wav'],
    // The bomb-countdown song (soundTable "bomb ten seconds" — the 12 s file).
    'bomb ten seconds': ['/api/sounds/bombtenseccount.wav'],
    // The grenade BOUNCE groups (soundTable's five bounce entries — the
    // bounce soundevent's own file sets) …
    'HE Grenade bounce': ['/api/sounds/he_bounce-1.wav'],
    'Flashbang bounce': ['/api/sounds/grenade_hit1.wav'],
    // … the four FIRE-CUE groups (soundTable's Wave C entries — each cue
    // soundevent's file set; internal/mappack/sounds.go. The
    // extinguish/fade groups are nade-neutral, the air-burst pair is
    // per-nade) …
    'Fire extinguish': ['/api/sounds/molotov_extinguish.wav'],
    'Molotov start failed': ['/api/sounds/molotov_detonate_air_01.wav'],
    'Incendiary Grenade start failed': ['/api/sounds/inc_grenade_detonate_air_01.wav'],
    'Fire fade out': ['/api/sounds/fire_loop_fadeout_01.wav'],
    // … the two HEADSHOT-kill cue groups (soundTable's dink/bare pair) …
    'Headshot dink': ['/api/sounds/headshot_armor_e1.wav'],
    'Headshot bare': [
      '/api/sounds/headshot_noarmor_01.wav',
      '/api/sounds/headshot_noarmor_02.wav',
      '/api/sounds/headshot_noarmor_03.wav',
      '/api/sounds/headshot_noarmor_04.wav',
      '/api/sounds/headshot_noarmor_05.wav',
    ],
    // … and the FOOTSTEPS bus's player-sound groups (soundTable's
    // `step <family>` / land / jump / gear / falldamage keys).
    'step gravel': ['/api/sounds/gravel_01.wav'],
    'land concrete': ['/api/sounds/land_concrete_01.wav'],
    falldamage: ['/api/sounds/damage1.wav'],
  },
};

// createSfxEngine builds its own context from window.AudioContext (no
// window in Node — sfx.js's constructor swallows the failure, so this
// section installs the fake first).
// The sound bank decodes through an OfflineAudioContext (soundbank.js); the
// fake counts every decode so the tests can prove a replay decodes nothing
// once the bank is warm.
class FakeOfflineAudioContext {
  constructor(channels, length, rate) {
    this.sampleRate = rate;
  }
  decodeAudioData(raw) {
    const url = raw && raw.url;
    FakeOfflineAudioContext.decodes.push(url);
    return Promise.resolve({ url, duration: SOUND_DURATIONS[url] });
  }
}
FakeOfflineAudioContext.decodes = [];

globalThis.window = { AudioContext: FakeAudioContext, OfflineAudioContext: FakeOfflineAudioContext };

const fakeEngine = () => {
  let cb = null;
  return {
    tickRate: 64,
    onChange(fn) {
      cb = fn;
      return () => {
        cb = null;
      };
    },
    emit(st) {
      if (cb) cb(st);
    },
  };
};

// makeSfx — one engine with the manifest stubbed in and its preload
// drained (state.ready), plus the fake AudioContext it was built on.
async function makeSfx() {
  resetSoundBank(); // each engine starts from an empty bank (cold decode path)
  const engine = fakeEngine();
  const errors = [];
  const sfx = createSfxEngine({ engine, matchId: 1, onError: (m) => errors.push(m) });
  for (let i = 0; i < 500 && !sfx.state.ready; i++) {
    await new Promise((r) => setTimeout(r, 1));
  }
  assert.equal(errors.length, 0, errors.join('; '));
  assert.ok(sfx.state.ready, JSON.stringify(sfx.state));
  return { sfx, engine, ctx: FakeAudioContext.last };
}

// The fixture bomb: planted at tick 1000, detonating 41 s later (what
// the dev matches record — see bombEndTick) — a 2624-tick fuse.
const C4_TR = 64;
const C4_PLANT = 1000;
const C4_EXPLODE = C4_PLANT + 41 * C4_TR;
const c4Rows = (site) => [
  { kind: 'bomb_plant', bucket: 'plant', tick: C4_PLANT, round: 5, site, c4TimerS: 40 },
  { kind: 'bomb_explode', bucket: 'explode', tick: C4_EXPLODE, round: 5, weapon: 'C4' },
];

test('engine: beeps queue ahead on the replay clock with the site’s own sample', async () => {
  resetSoundManifest();
  const restoreFetch = stubManifestFetch();
  try {
    const { sfx, engine, ctx } = await makeSfx();
    sfx.setLandmarks(c4Rows('A'));
    const speed = 8; // the lookahead holds 12 replay-seconds → dozens of beeps
    engine.emit({ playing: true, speed, tick: C4_PLANT });
    // Everything the pure schedule put inside the lookahead window was
    // queued — at its exact AudioContext time (the anchor maps replay
    // ticks onto wall seconds ÷ speed) and with site A's own sample.
    const want = c4BeepTicks(C4_PLANT, C4_EXPLODE, C4_TR).filter(
      (t) => t <= C4_PLANT + 1.5 * C4_TR * speed,
    );
    assert.ok(want.length > 3, `only ${want.length} beeps inside the lookahead`);
    assert.equal(ctx.sources.length, want.length);
    want.forEach((t, i) => {
      assert.equal(ctx.sources[i].started, (t - C4_PLANT) / (C4_TR * speed), `beep ${i}`);
      assert.equal(ctx.sources[i].buffer.url, '/api/sounds/c4_beep2.wav', `beep ${i} sample`);
      assert.equal(ctx.sources[i].stopped, false);
      assert.equal(ctx.sources[i].bus, ctx.gains[2], 'the C4 bus (3rd gain)');
    });
    sfx.destroy();
  } finally {
    restoreFetch();
  }
});

test('engine: the fuse’s tail still queues the normal beep — no phase switch', async () => {
  resetSoundManifest();
  const restoreFetch = stubManifestFetch();
  try {
    const { sfx, engine, ctx } = await makeSfx();
    sfx.setLandmarks(c4Rows('A'));
    const tick = C4_EXPLODE - 5 * C4_TR; // 5 s before the blast
    engine.emit({ playing: true, speed: 8, tick });
    const inWin = c4BeepTicks(C4_PLANT, C4_EXPLODE, C4_TR).filter(
      (t) => t > tick && t <= tick + 1.5 * C4_TR * 8,
    );
    assert.ok(inWin.length > 0, 'the fuse’s tail is inside the lookahead window');
    // Every beep of the tail — including the last one before the ending
    // — is the site’s one normal sample (c4BeepGroup has no
    // phase: the whole fuse beeps at the established cadence).
    for (const t of inWin) {
      const src = ctx.sources.find((s) => s.started === (t - tick) / (C4_TR * 8));
      assert.ok(src, `beep at ${t} was never queued`);
      assert.equal(src.buffer.url, '/api/sounds/c4_beep2.wav', `beep ${t} sample`);
    }
    sfx.destroy();
  } finally {
    restoreFetch();
  }
});

// The beeps and the ending sounds never overlap: the live scheduler queues
// no normal beep at or after the ending's first tick (the whine's start).
// Both fixtures run the scheduler over the last 12 replay-seconds of the
// fuse, the whole ending window included.
test('engine: no beep is queued inside the ending window (bomb_explode row, and the 40 s fallback)', async () => {
  resetSoundManifest();
  const restoreFetch = stubManifestFetch();
  try {
    const cases = [
      { name: 'bomb_explode row', rows: c4Rows('A'), blast: C4_EXPLODE },
      {
        name: '40 s fallback',
        rows: [{ kind: 'bomb_plant', bucket: 'plant', tick: C4_PLANT, round: 5, site: 'A', c4TimerS: 40 }],
        blast: C4_PLANT + 40 * C4_TR,
      },
    ];
    for (const { name, rows, blast } of cases) {
      const { sfx, engine, ctx } = await makeSfx();
      sfx.setLandmarks(rows);
      const from = blast - 12 * C4_TR; // the lookahead (12 replay-s at 8×) reaches the blast
      const end = blast - C4_WHINE_LEAD_S * C4_TR; // the ending's first tick
      engine.emit({ playing: true, speed: 8, tick: from });
      const beeps = ctx.sources.filter((s) => s.buffer.url === '/api/sounds/c4_beep2.wav');
      assert.ok(beeps.length > 0, `${name}: beeps were queued`);
      const ticks = beeps.map((s) => from + s.started * C4_TR * 8);
      for (const t of ticks) assert.ok(t < end, `${name}: a beep at ${t} sits inside the ending window (${end})`);
      assert.ok(Math.max(...ticks) >= end - 2 * C4_TR, `${name}: the beeps run up to the ending`);
      sfx.destroy();
    }
  } finally {
    restoreFetch();
  }
});

test('engine: pause silences the whole queue, resume re-arms from the playhead', async () => {
  resetSoundManifest();
  const restoreFetch = stubManifestFetch();
  try {
    const { sfx, engine, ctx } = await makeSfx();
    sfx.setLandmarks(c4Rows('B'));
    engine.emit({ playing: true, speed: 8, tick: C4_PLANT });
    assert.ok(ctx.sources.length > 0, 'the lookahead queued beeps first');
    assert.ok(
      ctx.sources.every((s) => s.buffer.url === '/api/sounds/c4_beep3.wav'),
      'site B plays the site B sample',
    );
    // Pause: every queued beep is in the future → dropped, none added.
    const queued = ctx.sources.length;
    engine.emit({ playing: false, speed: 8, tick: C4_PLANT + C4_TR });
    assert.equal(ctx.sources.length, queued, 'nothing is queued while paused');
    assert.ok(ctx.sources.every((s) => s.stopped), 'the queue went silent on pause');
    // Resume: re-armed past the playhead (the pause frame's tick), the
    // schedule's next beep onward — nothing skipped backwards, nothing
    // replayed at the plant.
    engine.emit({ playing: true, speed: 8, tick: C4_PLANT + C4_TR });
    const want = c4BeepTicks(C4_PLANT, C4_EXPLODE, C4_TR).filter(
      (t) => t > C4_PLANT + C4_TR && t <= C4_PLANT + C4_TR + 1.5 * C4_TR * 8,
    );
    const fresh = ctx.sources.slice(queued);
    assert.equal(fresh.length, want.length, 'the resume re-queues from the playhead');
    sfx.destroy();
  } finally {
    restoreFetch();
  }
});

test('engine: a seek re-seeds — the stale queue is dropped, crossed beeps never play', async () => {
  resetSoundManifest();
  const restoreFetch = stubManifestFetch();
  try {
    const { sfx, engine, ctx } = await makeSfx();
    sfx.setLandmarks(c4Rows('A'));
    engine.emit({ playing: true, speed: 8, tick: C4_PLANT });
    const before = ctx.sources.length;
    // A 20 s forward seek: cueGapJump says jump → re-seed.
    const tick = C4_PLANT + 20 * C4_TR;
    engine.emit({ playing: true, speed: 8, tick });
    assert.ok(
      ctx.sources.slice(0, before).every((s) => s.stopped),
      'the stale queue was dropped',
    );
    const want = c4BeepTicks(C4_PLANT, C4_EXPLODE, C4_TR).filter(
      (t) => t > tick && t <= tick + 1.5 * C4_TR * 8,
    );
    const fresh = ctx.sources.slice(before);
    assert.equal(fresh.length, want.length, 'only beeps past the playhead are re-queued');
    fresh.forEach((s, i) => {
      // The new queue starts at the new anchor — no beep from BEFORE the
      // seek got a second chance to play.
      assert.equal(s.started, (want[i] - tick) / (C4_TR * 8));
      assert.ok(s.started >= 0, 'never scheduled in the past');
    });
    sfx.destroy();
  } finally {
    restoreFetch();
  }
});

test('engine: the explosion cue rides the C4 bus and a resolved bomb never beeps again', async () => {
  resetSoundManifest();
  const restoreFetch = stubManifestFetch();
  try {
    const { sfx, engine, ctx } = await makeSfx();
    sfx.setLandmarks([
      ...c4Rows('A'),
      { kind: 'grenade', bucket: 'he', weapon: 'HE Grenade', tick: C4_EXPLODE - 10 },
    ]);
    // The first frame seeds the schedule (jump → no cues on arrival)…
    engine.emit({ playing: true, speed: 1, tick: C4_EXPLODE - 16 });
    // …and an ordinary forward step (16 ticks, inside the 0.3 s window)
    // crosses the detonation with the clock advanced alongside, so the
    // cue window plays BOTH blasts.
    ctx.currentTime = 16 / C4_TR;
    engine.emit({ playing: true, speed: 1, tick: C4_EXPLODE });
    const boom = ctx.sources.filter((s) => s.buffer && s.buffer.url === '/api/sounds/c4_explode1.wav');
    assert.equal(boom.length, 1, 'the C4 explosion cue plays exactly once');
    assert.equal(boom[0].bus, ctx.gains[2], 'the explosion rides the C4 bus');
    const he = ctx.sources.filter(
      (s) => s.buffer && s.buffer.url === '/api/sounds/hegrenade_detonate_02.wav',
    );
    assert.equal(he.length, 1, 'the HE detonation in the same window still plays');
    assert.equal(he[0].bus, ctx.gains[1], 'grenades stay on the utility bus');
    // The bomb is resolved (c4BombAt: tick ≥ stop) → nothing new is ever
    // queued again, on any frame.
    const after = ctx.sources.length;
    engine.emit({ playing: true, speed: 1, tick: C4_EXPLODE + C4_TR });
    assert.equal(ctx.sources.length, after, 'no beep outlives the detonation');
    engine.emit({ playing: false, speed: 1, tick: C4_EXPLODE + C4_TR });
    assert.equal(ctx.sources.length, after, 'and a later pause queues nothing either');
    sfx.destroy();
  } finally {
    restoreFetch();
  }
});

// The THREE played plant/defuse lifecycle cues through the REAL play
// path: rows → rebuildCues → (prevTick, curTick] → playGroup on the C4
// bus. The plant-COMPLETE device cue ('C4 plant complete' → c4_plant —
// the bomb itself being planted) is no longer built (owner instruction
// 2026-11-09), so crossing the plant's completion row plays no DEVICE
// sound — while the ANNOUNCER `bombpl` line from the SAME row keeps
// playing, on the announcer bus. The steps stay inside cueGapJump's
// ordinary-window (≤ 0.3 s at 1×) so each crossing is playback, not a
// re-seed; a jump only re-positions the compare point (which is exactly
// how a seek must behave).
test('engine: plant start plays on the C4 bus — plant complete stays silent, bombpl keeps playing', async () => {
  resetSoundManifest();
  const restoreFetch = stubManifestFetch();
  try {
    const { sfx, engine, ctx } = await makeSfx();
    const BEGIN = 1000; // arm starts
    const DONE = 1200; // plant finishes (200 ticks — the measured span)
    const ABORT = 1400; // a later, cancelled attempt
    const lifecycle = () =>
      ctx.sources.filter(
        (s) =>
          s.buffer &&
          /\/api\/sounds\/c4_(initiate|plant|disarmstart|disarmfinish)\.wav$/.test(s.buffer.url),
      );
    sfx.setLandmarks([
      { kind: 'bomb_plant_begin', bucket: 'plant_begin', tick: BEGIN, round: 5 },
      { kind: 'bomb_plant', bucket: 'plant', tick: DONE, round: 5, site: 'A' },
      { kind: 'bomb_plant_abort', bucket: 'plant_abort', tick: ABORT, round: 5 },
    ]);
    // The first frame seeds the compare point (jump → nothing on arrival)…
    engine.emit({ playing: true, speed: 1, tick: BEGIN - 16 });
    // …an ordinary step crosses the arm start.
    engine.emit({ playing: true, speed: 1, tick: BEGIN + 2 });
    const arm = ctx.sources.filter((s) => s.buffer && s.buffer.url === '/api/sounds/c4_initiate.wav');
    assert.equal(arm.length, 1, 'the plant-start cue plays exactly once');
    assert.equal(arm[0].bus, ctx.gains[2], 'it rides the C4 bus (guns=0, utility=1, C4=2)');
    // A jump re-seeds without playing (nothing was due in that window),
    // then an ordinary step crosses the plant's COMPLETION: the DEVICE
    // sound of the bomb itself being planted is GONE (owner instruction
    // 2026-11-09), so that row yields no c4 device playback at all.
    engine.emit({ playing: true, speed: 1, tick: DONE - 10 });
    engine.emit({ playing: true, speed: 1, tick: DONE + 2 });
    const done = ctx.sources.filter((s) => s.buffer && s.buffer.url === '/api/sounds/c4_plant.wav');
    assert.equal(done.length, 0, 'the plant-complete device sound never plays');
    // The ANNOUNCER `bombpl` line rides the SAME row and MUST keep
    // playing — on the 4th gain, the ANNOUNCER bus (guns=0, utility=1,
    // C4=2, announcer=3).
    const pl = ctx.sources.filter((s) => s.buffer && s.buffer.url === '/api/sounds/bombpl.wav');
    assert.equal(pl.length, 1, 'the announcer bombpl line still plays exactly once');
    assert.equal(pl[0].bus, ctx.gains[3], 'bombpl on the announcer bus');
    // …and the CANCEL is silence: bombActionCues builds no cue for an
    // abort row (there is no cancel sound in the game to extract).
    const before = lifecycle().length;
    engine.emit({ playing: true, speed: 1, tick: ABORT - 10 });
    engine.emit({ playing: true, speed: 1, tick: ABORT + 2 });
    assert.equal(lifecycle().length, before, 'an aborted plant plays nothing');
    sfx.destroy();
  } finally {
    restoreFetch();
  }
});

// The ANNOUNCER lines through the REAL play path: rows → rebuildCues →
// (prevTick, curTick] → announcerOrder → playAnnouncerInRange on the
// announcer bus. Same ordinary-window stepping as the lifecycle test
// above (the steps stay inside cueGapJump's 0.3 s window, so each
// crossing is playback rather than a re-seed).
test('engine: bombdef starts before the round-win line in a shared window, on the announcer bus', async () => {
  resetSoundManifest();
  const restoreFetch = stubManifestFetch();
  try {
    const { sfx, engine, ctx } = await makeSfx();
    const DEF = 1200; // the defuse AND its round_end share this tick
    const WIN = 2600; // a later round ends normally — no defuse in view
    sfx.setRounds([
      { number: 5, winner: 'ct', reason: 'Bomb defused', startTick: 1000, freezeEndTick: 1010, endTick: DEF },
      { number: 6, winner: 't', reason: 'Elimination', startTick: 1300, freezeEndTick: 1310, endTick: WIN },
    ]);
    sfx.setLandmarks([
      { kind: 'bomb_defuse', bucket: 'defuse', tick: DEF, round: 5 },
      { kind: 'round_end', bucket: 'round', tick: DEF, round: 5 },
      { kind: 'round_end', bucket: 'round', tick: WIN, round: 6 },
    ]);
    // The first frame seeds the compare point (jump → nothing on
    // arrival)…
    engine.emit({ playing: true, speed: 1, tick: DEF - 16 });
    // …an ordinary step crosses the defuse + round end together.
    ctx.currentTime = 0.25;
    engine.emit({ playing: true, speed: 1, tick: DEF + 2 });
    const def = ctx.sources.filter((s) => s.buffer && s.buffer.url === '/api/sounds/bombdef.wav');
    const win = ctx.sources.filter((s) => s.buffer && s.buffer.url === '/api/sounds/ctwin.wav');
    assert.equal(def.length, 1, 'the defuse line plays exactly once');
    assert.equal(win.length, 1, 'the round-win line plays exactly once');
    // THE ordering (A3): bombdef starts on arrival and the win line
    // waits for the defuse line to END plus ANNOUNCER_SEQUENCE_GAP_S —
    // the two must NOT overlap (the fixed ANNOUNCER_ORDER_DELAY_S of
    // 0.5 s would cut into a 1.776 s bombdef.wav by ~1.28 s).
    const defDur = SOUND_DURATIONS['/api/sounds/bombdef.wav'];
    assert.equal(def[0].started, 0.25, 'bombdef starts now');
    assert.ok(
      win[0].started >= def[0].started + defDur + ANNOUNCER_SEQUENCE_GAP_S,
      `win at ${win[0].started}, defuse runs to ${def[0].started + defDur} then ${ANNOUNCER_SEQUENCE_GAP_S}s of gap`,
    );
    // Exactness pin: with a decoded duration the delay IS duration+gap
    // (grouped the way playAnnouncerInRange computes it — float-exact).
    assert.equal(
      win[0].started,
      def[0].started + (defDur + ANNOUNCER_SEQUENCE_GAP_S),
      'the win line follows the defuse line’s END plus the sequence gap',
    );
    // Both ride the 4th gain — the ANNOUNCER bus (guns=0, utility=1,
    // C4=2, announcer=3) — never the C4 or utility bus.
    assert.equal(def[0].bus, ctx.gains[3], 'bombdef on the announcer bus');
    assert.equal(win[0].bus, ctx.gains[3], 'ctwin on the announcer bus');
    // A window WITHOUT a defuse plays its win line on arrival (no delay).
    engine.emit({ playing: true, speed: 1, tick: WIN - 16 });
    ctx.currentTime = 1.5;
    engine.emit({ playing: true, speed: 1, tick: WIN + 2 });
    const ter = ctx.sources.filter((s) => s.buffer && s.buffer.url === '/api/sounds/terwin.wav');
    assert.equal(ter.length, 1, 'the later round-win line plays exactly once');
    assert.equal(ter[0].started, 1.5, 'no defuse in the window → no delay');
    assert.equal(ter[0].bus, ctx.gains[3], 'terwin on the announcer bus');
    sfx.destroy();
  } finally {
    restoreFetch();
  }
});

// A3 fallbacks through the REAL play path: the defuse→win SEQUENCE is
// measured from the defuse line's decoded duration, so both of its
// fail-soft branches are pinned here — no duration info → the fixed
// ANNOUNCER_ORDER_DELAY_S; a defuse line that never plays at all → NO
// delay for the win line (a silent defuse must not push the round-win
// line back by a beat).
test('engine: a defuse window with no decoded duration falls back to the fixed delay', async () => {
  resetSoundManifest();
  // The same group, a URL the duration table does not know → the buffer
  // decodes duration-less.
  const restoreFetch = stubManifestFetch(manifestWithUrl('bombdef', '/api/sounds/bombdef_nodur.wav'));
  try {
    const { sfx, engine, ctx } = await makeSfx();
    const DEF = 1200;
    sfx.setRounds([
      { number: 5, winner: 'ct', reason: 'Bomb defused', startTick: 1000, freezeEndTick: 1010, endTick: DEF },
    ]);
    sfx.setLandmarks([
      { kind: 'bomb_defuse', bucket: 'defuse', tick: DEF, round: 5 },
      { kind: 'round_end', bucket: 'round', tick: DEF, round: 5 },
    ]);
    engine.emit({ playing: true, speed: 1, tick: DEF - 16 });
    ctx.currentTime = 0.25;
    engine.emit({ playing: true, speed: 1, tick: DEF + 2 });
    const def = ctx.sources.filter((s) => s.buffer && s.buffer.url === '/api/sounds/bombdef_nodur.wav');
    const win = ctx.sources.filter((s) => s.buffer && s.buffer.url === '/api/sounds/ctwin.wav');
    assert.equal(def.length, 1, 'the defuse line plays (its rewritten URL)');
    assert.equal(win.length, 1, 'the round-win line plays exactly once');
    assert.equal(def[0].started, 0.25, 'bombdef starts now');
    assert.equal(
      win[0].started,
      def[0].started + ANNOUNCER_ORDER_DELAY_S,
      'no duration info → the fixed 0.5 s fallback still orders them',
    );
    sfx.destroy();
  } finally {
    restoreFetch();
  }
});

test('engine: a defuse line that never plays delays the win line not at all', async () => {
  resetSoundManifest();
  // The defuse row is there, the manifest group is not (extraction never
  // produced it) → playAnnouncerInRange must not schedule a wait.
  const restoreFetch = stubManifestFetch(manifestWithout('bombdef'));
  try {
    const { sfx, engine, ctx } = await makeSfx();
    const DEF = 1200;
    sfx.setRounds([
      { number: 5, winner: 'ct', reason: 'Bomb defused', startTick: 1000, freezeEndTick: 1010, endTick: DEF },
    ]);
    sfx.setLandmarks([
      { kind: 'bomb_defuse', bucket: 'defuse', tick: DEF, round: 5 },
      { kind: 'round_end', bucket: 'round', tick: DEF, round: 5 },
    ]);
    engine.emit({ playing: true, speed: 1, tick: DEF - 16 });
    ctx.currentTime = 0.25;
    engine.emit({ playing: true, speed: 1, tick: DEF + 2 });
    const def = ctx.sources.filter((s) => s.buffer && s.buffer.url === '/api/sounds/bombdef.wav');
    const win = ctx.sources.filter((s) => s.buffer && s.buffer.url === '/api/sounds/ctwin.wav');
    assert.equal(def.length, 0, 'the defuse line is not in the manifest → silence');
    assert.equal(win.length, 1, 'the round-win line still plays');
    assert.equal(win[0].started, 0.25, 'nothing played to sequence after → no delay');
    sfx.destroy();
  } finally {
    restoreFetch();
  }
});

// The match-point stinger through the REAL play path: setRounds +
// setLandmarks → rebuildCues → (prevTick, curTick] → playAnnouncerInRange
// on the announcer bus. The steps stay inside cueGapJump's 0.3 s window,
// so each crossing is playback rather than a re-seed.
test('engine: the match-point stinger plays once at freeze start on the announcer bus', async () => {
  resetSoundManifest();
  const restoreFetch = stubManifestFetch();
  try {
    const { sfx, engine, ctx } = await makeSfx();
    sfx.setRounds(MP_ROUNDS);
    sfx.setTeams(MP_TEAMS);
    sfx.setLandmarks(MP_ROUNDS.map((r) => mpRow(r.number)));
    const POINT = mpStart(24); // round 24 starts at 12-11 → match point
    // The first frame seeds the compare point (jump → nothing on arrival)…
    engine.emit({ playing: true, speed: 1, tick: POINT - 16 });
    // …an ordinary step crosses the round's FREEZE START.
    ctx.currentTime = 0.5;
    engine.emit({ playing: true, speed: 1, tick: POINT + 2 });
    const mp = ctx.sources.filter((s) => s.buffer && s.buffer.url === '/api/sounds/cs_stinger.wav');
    assert.equal(mp.length, 1, 'the stinger plays exactly once');
    assert.equal(mp[0].started, 0.5, 'on arrival — no ordering delay (announcerOrder leaves it 0)');
    assert.equal(mp[0].bus, ctx.gains[3], 'on the ANNOUNCER bus (guns=0, utility=1, C4=2, announcer=3)');
    // The NEXT freeze start (round 25, scoreline 12-12 → overtime
    // begins) crosses the same way and must stay silent — only rounds
    // the predicate calls match point cue.
    engine.emit({ playing: true, speed: 1, tick: mpStart(25) - 16 }); // re-seed (a jump)
    ctx.currentTime = 0.9;
    engine.emit({ playing: true, speed: 1, tick: mpStart(25) + 2 }); // ordinary step
    const after = ctx.sources.filter((s) => s.buffer && s.buffer.url === '/api/sounds/cs_stinger.wav');
    assert.equal(after.length, 1, 'the 12-12 freeze start stays silent');
    sfx.destroy();
  } finally {
    restoreFetch();
  }
});

// A2 through the REAL play path — the golden inferno demo's exact
// sequence: round 24 starts at tick 173342, its freeze runs to 177634,
// and the scoreline before it is 12-11 (CT one win from 13). With
// skip_freeze ON the engine jumps 173341 → 177634 in ONE step, so no
// frame ever lands inside the freeze and the ordinary guarded window
// would never fire the stinger — the jump path (deliberate exception #2)
// must.
test('engine: the match-point stinger fires across a skip_freeze jump over the freeze', async () => {
  resetSoundManifest();
  const restoreFetch = stubManifestFetch();
  try {
    const { sfx, engine, ctx } = await makeSfx();
    // 24 rounds shaped like the golden demo: CT sweeps 1-12 (12-0), T
    // takes 13-23 (12-11 before round 24 — the match-point round).
    const rounds = [];
    for (let n = 1; n <= 23; n++) {
      rounds.push({
        number: n,
        winner: n <= 12 ? 'ct' : 't',
        reason: 'Elimination',
        startTick: 1000 + n * 100,
        freezeEndTick: 1010 + n * 100,
        endTick: 1090 + n * 100,
      });
    }
    rounds.push({
      number: 24,
      winner: 'ct',
      reason: 'Bomb defused',
      startTick: 173342, // the cue tick — the round's FREEZE START
      freezeEndTick: 177634,
      endTick: 178000,
    });
    sfx.setRounds(rounds);
    // The analysis stream's teams row for round 24: 12-11 is a clinch point for the CT team.
    sfx.setTeams([{ round: 24, teamOnCT: 'ct', teamOnT: 't', winner: 'ct', scoreBefore: [12, 11], matchPointCT: true, matchPointT: false }]);
    sfx.setLandmarks([{ kind: 'round_start', bucket: 'start', tick: 173342, round: 24 }]);
    // The first frame seeds the compare point one tick before the freeze…
    engine.emit({ playing: true, speed: 1, tick: 173341 });
    // …and skip_freeze jumps the WHOLE freeze in one step — far past
    // cueGapJump's 19.2-tick ordinary window (a re-seed for every other
    // cue list).
    ctx.currentTime = 2.5;
    engine.emit({ playing: true, speed: 1, tick: 177634 });
    const stinger = () =>
      ctx.sources.filter((s) => s.buffer && s.buffer.url === '/api/sounds/cs_stinger.wav');
    assert.equal(stinger().length, 1, 'the stinger starts across the jump');
    assert.equal(stinger()[0].started, 2.5, 'on arrival — the jump path carries no ordering delay');
    assert.equal(
      stinger()[0].bus,
      ctx.gains[3],
      'on the ANNOUNCER bus (guns=0, utility=1, C4=2, announcer=3)',
    );
    // Scrub BACK over the same freeze and forward again: the
    // once-per-cue-tick guard keeps the 4.1 s stinger from re-firing.
    engine.emit({ playing: true, speed: 1, tick: 173341 }); // backward → seed, silent
    engine.emit({ playing: true, speed: 1, tick: 177634 }); // forward jump over the same cue
    assert.equal(stinger().length, 1, 'a second jump over the same cue tick does not re-fire');
    sfx.destroy();
  } finally {
    restoreFetch();
  }
});

// The BOUNCE cue through the REAL play path: grenade_bounce rows →
// rebuildCues → (prevTick, curTick] → playGroup on the UTILITY bus — the
// same channel the throw/detonation cues ride (bounceCues' bucket).
test('engine: bounce cues play on the utility bus through the guarded window', async () => {
  resetSoundManifest();
  const restoreFetch = stubManifestFetch();
  try {
    const { sfx, engine, ctx } = await makeSfx();
    sfx.setLandmarks([
      { kind: 'grenade_bounce', bucket: 'bounce', weapon: 'HE Grenade', tick: 1000 },
      // A decoy bounce row makes NO cue (no decoy bounce group exists) —
      // the pure gate already pins it; nothing here may play for it.
      { kind: 'grenade_bounce', bucket: 'bounce', weapon: 'Decoy Grenade', tick: 1001 },
    ]);
    engine.emit({ playing: true, speed: 1, tick: 990 }); // first draw → seed (jump)
    engine.emit({ playing: true, speed: 1, tick: 1005 }); // ordinary step → crosses the bounce
    const he = ctx.sources.filter((s) => s.buffer && s.buffer.url === '/api/sounds/he_bounce-1.wav');
    assert.equal(he.length, 1, 'the HE bounce plays exactly once');
    assert.equal(he[0].bus, ctx.gains[1], 'bounces ride the utility bus (2nd gain)');
    // A scrub never replays what it crossed (cueGapJump re-seeds).
    const before = ctx.sources.length;
    engine.emit({ playing: true, speed: 1, tick: 4000 });
    assert.equal(ctx.sources.length, before, 'the forward jump replays nothing');
    sfx.destroy();
  } finally {
    restoreFetch();
  }
});

// The FIRE cue through the REAL play path: fire-cue rows → rebuildCues'
// utilCues merge → (prevTick, curTick] → playGroup on the UTILITY bus —
// the same channel the throw/detonation/bounce cues ride. The builder
// tests alone cannot catch a missing merge, so this pins the WIRING:
// every captured cue sound plays, the extinguish + fade pair plays BOTH
// halves, and an unknown-nade row stays silent.
test('engine: fire cues play on the utility bus through the guarded window', async () => {
  resetSoundManifest();
  const restoreFetch = stubManifestFetch();
  try {
    const { sfx, engine, ctx } = await makeSfx();
    sfx.setLandmarks([
      { kind: 'extinguish', bucket: '', tick: 1000 },
      // The REAL pair — both co-firing rows must play (59/66 pool
      // extinguish cues carry both from one source).
      { kind: 'fade_out', bucket: '', tick: 1000 },
      // An unknown nade → NO cue (the pure gate pins it; nothing may play).
      { kind: 'start_failed', bucket: '', weapon: 'AK-47', tick: 1001 },
    ]);
    engine.emit({ playing: true, speed: 1, tick: 990 }); // first draw → seed (jump)
    engine.emit({ playing: true, speed: 1, tick: 1005 }); // ordinary step → crosses the cue tick
    const ext = ctx.sources.filter((s) => s.buffer && s.buffer.url === '/api/sounds/molotov_extinguish.wav');
    assert.equal(ext.length, 1, 'the extinguish cue plays exactly once');
    assert.equal(ext[0].bus, ctx.gains[1], 'fire cues ride the utility bus (2nd gain)');
    assert.equal(
      ctx.sources.filter((s) => s.buffer && s.buffer.url === '/api/sounds/fire_loop_fadeout_01.wav').length,
      1,
      'the fade half of the pair plays too',
    );
    // EXACTLY those two: the unknown-nade start_failed row stayed silent.
    assert.equal(ctx.sources.length, 2, 'only the two extracted cues played');
    sfx.destroy();
  } finally {
    restoreFetch();
  }
});

// The POPUP's utility-only feed (UtilityThrowReplay → isolateWorld's soundRows): the engine gets
// ONLY the window's utility sound rows, and every cue it plays rides the utility bus (the 2nd gain).
// Nothing else is fed (no kill, bomb, footstep, round or bullet rows), so no gun, footstep,
// announcer or C4 source may start. The bounce and the fire-cue pair are in the feed.
test('engine: a utility-only feed plays the utility bus alone (throw, detonation, bounce, extinguish)', async () => {
  resetSoundManifest();
  const restoreFetch = stubManifestFetch(manifestWithUrl('HE Grenade throw', '/api/sounds/he_throw.wav'));
  try {
    const { sfx, engine, ctx } = await makeSfx();
    sfx.setLandmarks([
      { kind: 'grenade_throw', bucket: 'throw', weapon: 'HE Grenade', tick: 995 },
      { kind: 'grenade', bucket: 'he', weapon: 'HE Grenade', tick: 1000 },
      { kind: 'grenade_bounce', bucket: 'bounce', weapon: 'HE Grenade', tick: 1002 },
      { kind: 'extinguish', bucket: '', tick: 1003 },
      { kind: 'fade_out', bucket: '', tick: 1003 },
    ]);
    sfx.setRounds(null);
    engine.emit({ playing: true, speed: 1, tick: 990 }); // first draw → seed (jump)
    // Ordinary steps (under the 0.3 s gap-jump bound): the throw and detonation, then the bounce and fire pair.
    engine.emit({ playing: true, speed: 1, tick: 1000 });
    engine.emit({ playing: true, speed: 1, tick: 1008 });
    const urls = ctx.sources.map((s) => s.buffer && s.buffer.url);
    for (const want of ['/api/sounds/he_throw.wav', '/api/sounds/hegrenade_detonate_02.wav',
      '/api/sounds/he_bounce-1.wav', '/api/sounds/molotov_extinguish.wav', '/api/sounds/fire_loop_fadeout_01.wav']) {
      assert.ok(urls.includes(want), `${want} plays`);
    }
    assert.ok(ctx.sources.length > 0);
    assert.ok(ctx.sources.every((s) => s.bus === ctx.gains[1]), 'every started source rides the utility bus only');
    sfx.destroy();
  } finally {
    restoreFetch();
  }
});

// The utility volume and mute the popup and the regular replay share: setUtilityVolume and
// setMuted('utility') scale and silence the bounce and fire cues (they ride the utility bus).
test('engine: utility mute silences the bounce and fire cues; the utility fader scales them', async () => {
  resetSoundManifest();
  const restoreFetch = stubManifestFetch();
  try {
    const { sfx, engine, ctx } = await makeSfx();
    const rows = () => [
      { kind: 'grenade_bounce', bucket: 'bounce', weapon: 'HE Grenade', tick: 1000 },
      { kind: 'extinguish', bucket: '', tick: 1100 },
    ];
    sfx.setLandmarks(rows());
    sfx.setRounds(null);
    sfx.setMuted('utility', true);
    engine.emit({ playing: true, speed: 1, tick: 990 });
    engine.emit({ playing: true, speed: 1, tick: 1005 });
    assert.equal(ctx.gains[1].gain.value, 0, 'muted utility bus is silent');
    const muted = ctx.sources.length;
    sfx.setMuted('utility', false);
    sfx.setUtilityVolume(0.8);
    const loud = ctx.gains[1].gain.value;
    sfx.setUtilityVolume(0.4);
    const quiet = ctx.gains[1].gain.value;
    assert.ok(loud > 0 && Math.abs(loud / quiet - 2) < 1e-9, 'the utility fader scales the bus linearly');
    // Ordinary steps (under the 0.3 s gap-jump bound): the extinguish at 1100 is crossed in play.
    for (let t = 1020; t <= 1110; t += 15) engine.emit({ playing: true, speed: 1, tick: t });
    assert.ok(ctx.sources.length > muted, 'the unmuted extinguish cue plays');
    sfx.destroy();
  } finally {
    restoreFetch();
  }
});

// The utility fader is a plain 0..1 level behind UTILITY_GAIN_SCALE, it
// touches no other bus, and the utility mute is the only thing that zeroes
// the bus: a level moved while muted is kept and restored on unmute.
test('engine: the utility fader scales only the utility bus; the mute keeps the latest level', async () => {
  resetSoundManifest();
  const restoreFetch = stubManifestFetch();
  try {
    const { sfx, ctx } = await makeSfx();
    const gunsBefore = ctx.gains[0].gain.value;
    const c4Before = ctx.gains[2].gain.value;
    sfx.setUtilityVolume(0.6);
    assert.equal(ctx.gains[1].gain.value, 0.6 * UTILITY_GAIN_SCALE, 'utility gain = level × UTILITY_GAIN_SCALE');
    assert.equal(ctx.gains[0].gain.value, gunsBefore, 'the utility fader never moves the guns bus');
    assert.equal(ctx.gains[2].gain.value, c4Before, 'the utility fader never moves the C4 bus');
    sfx.setMuted('utility', true);
    assert.equal(ctx.gains[1].gain.value, 0, 'utility mute zeroes the utility bus');
    assert.equal(ctx.gains[0].gain.value, gunsBefore, 'utility mute leaves the guns bus alone');
    assert.equal(ctx.gains[2].gain.value, c4Before, 'utility mute leaves the C4 bus alone');
    sfx.setUtilityVolume(0.9);
    assert.equal(ctx.gains[1].gain.value, 0, 'moving the fader while muted stays silent');
    sfx.setMuted('utility', false);
    assert.equal(ctx.gains[1].gain.value, 0.9 * UTILITY_GAIN_SCALE, 'unmute restores the latest level');
    sfx.destroy();
  } finally {
    restoreFetch();
  }
});

// Utility volume input is coerced to 0..1 like the other faders: out of range
// clamps, junk reads as 0 (silence, never NaN on the bus).
test('engine: the utility fader clamps to 0..1 and treats junk as silence', async () => {
  resetSoundManifest();
  const restoreFetch = stubManifestFetch();
  try {
    const { sfx, ctx } = await makeSfx();
    sfx.setUtilityVolume(7);
    assert.equal(ctx.gains[1].gain.value, 1 * UTILITY_GAIN_SCALE, 'above 1 clamps to full');
    sfx.setUtilityVolume(-3);
    assert.equal(ctx.gains[1].gain.value, 0, 'below 0 clamps to silence');
    sfx.setUtilityVolume('not a number');
    assert.equal(ctx.gains[1].gain.value, 0, 'junk is silence, not NaN');
    assert.ok(Number.isFinite(ctx.gains[1].gain.value));
    sfx.destroy();
  } finally {
    restoreFetch();
  }
});

// The HEADSHOT kill cues through the REAL play path: kill rows with the
// victimHelmet stamp → rebuildCues → (prevTick, curTick] → playGroup on
// the GUNS bus, with the unknown-helmet row silent and a forward JUMP
// never replaying what it crossed (the guarded window has NO jump
// exception — cueGapJump re-seeds).
test('engine: headshot kill cues play on the guns bus through the guarded window', async () => {
  resetSoundManifest();
  const restoreFetch = stubManifestFetch();
  try {
    const { sfx, engine, ctx } = await makeSfx();
    sfx.setRounds([{ number: 1, startTick: 0, freezeEndTick: 64 }]);
    sfx.setLandmarks([
      { kind: 'kill', headshot: true, victimHelmet: true, weapon: 'AK-47', tick: 1000, round: 1 },
      { kind: 'kill', headshot: true, victimHelmet: false, weapon: 'AK-47', tick: 1004, round: 1 },
      // Unknown helmet → NO cue (the pure gate already pins it; nothing
      // here may play for it).
      { kind: 'kill', headshot: true, victimHelmet: null, weapon: 'AK-47', tick: 1006, round: 1 },
      // Crossed ONLY by the forward jump below — it must stay silent
      // (no match-point-style exception for this list).
      { kind: 'kill', headshot: true, victimHelmet: true, weapon: 'AK-47', tick: 2000, round: 1 },
    ]);
    engine.emit({ playing: true, speed: 1, tick: 990 }); // first draw → seed (jump)
    engine.emit({ playing: true, speed: 1, tick: 1005 }); // ordinary step → crosses 1000/1004
    const dink = ctx.sources.filter(
      (s) => s.buffer && s.buffer.url === '/api/sounds/headshot_armor_e1.wav',
    );
    assert.equal(dink.length, 1, 'the dink plays exactly once');
    assert.equal(dink[0].bus, ctx.gains[0], 'headshot cues ride the guns bus (1st gain)');
    const bare = ctx.sources.filter(
      (s) => s.buffer && /^\/api\/sounds\/headshot_noarmor_\d+\.wav$/.test(s.buffer.url),
    );
    assert.equal(bare.length, 1, 'the bare-head cue plays exactly once (a random variant of the set)');
    assert.equal(bare[0].bus, ctx.gains[0], 'the bare cue rides the guns bus too');
    assert.equal(
      ctx.sources.length,
      2,
      'exactly the two cues — the unknown-helmet row stayed silent',
    );
    // A forward jump over the tick-2000 kill replays NOTHING (every cue
    // list except the match-point stinger re-seeds on a jump).
    engine.emit({ playing: true, speed: 1, tick: 4000 });
    assert.equal(
      ctx.sources.filter((s) => s.buffer && s.buffer.url === '/api/sounds/headshot_armor_e1.wav').length,
      1,
      'the jump across tick 2000 never played its dink',
    );
    assert.equal(ctx.sources.length, 2, 'the jump added no source at all');
    sfx.destroy();
  } finally {
    restoreFetch();
  }
});

// The FOOTSTEP cue through the REAL play path: sound_events rows pushed
// by setSoundEvents (the Replay does it only for a match whose presence
// total was > 0) → rebuildCues → (prevTick, curTick] → playGroup on the
// 5th bus, with the manifest keys gating the material→group resolution.
test('engine: footstep cues play on the 5th (footsteps) bus; unextracted surfaces stay silent', async () => {
  resetSoundManifest();
  const restoreFetch = stubManifestFetch();
  try {
    const { sfx, engine, ctx } = await makeSfx();
    sfx.setSoundEvents([
      { tick: 1000, kind: 'step', material: 'Gravel', teamPrefix: '' },
      { tick: 1010, kind: 'fall' },
      { tick: 1020, kind: 'step', material: 'Cardboard', teamPrefix: '' }, // no such group
    ]);
    engine.emit({ playing: true, speed: 1, tick: 995 }); // first draw → seed (jump)
    engine.emit({ playing: true, speed: 1, tick: 1010 }); // ordinary step (≤19.2 ticks) → crosses both rows
    const steps = ctx.sources.filter((s) => s.buffer && s.buffer.url === '/api/sounds/gravel_01.wav');
    assert.equal(steps.length, 1, 'the gravel step plays exactly once');
    assert.equal(steps[0].bus, ctx.gains[4], 'footsteps ride the 5th bus');
    assert.equal(
      ctx.sources.filter((s) => s.buffer && s.buffer.url === '/api/sounds/damage1.wav').length,
      1,
      'the fall-damage cue rides the same bus',
    );
    // EXACTLY those two: the Cardboard step resolved to a family the
    // manifest does not carry, so it made no cue (silence, no substitute).
    assert.equal(ctx.sources.length, 2, 'only the two extracted groups played');
    // The footsteps fader ships at 0.8 (FOOTSTEPS_VOL_DEFAULT) while the
    // bus ships MUTED — the same window with the fader untouched still
    // spawns sources (the gain node is what silences them); unmuting
    // raises it to 0.8 × STEP_GAIN_SCALE (pinned in the applyGains test
    // below).
    assert.equal(ctx.gains[4].gain.value, 0, 'the footsteps bus ships muted (fader 0.8, mute on)');
    sfx.destroy();
  } finally {
    restoreFetch();
  }
});

// The internal mix calibration through the REAL applyGains path: every
// bus's gain IS its fader level × the exported scale, so the halved
// ANNOUNCER/C4 constants (owner instruction 2026-11-09), the 1/3
// FOOTSTEPS scale and the muted-by-default footsteps bus (owner
// instruction 2026-11-10, A1) reach the mixer while the user-facing
// fader stays a plain 0..1 level.
test('engine: applyGains multiplies each fader by its bus scale (six buses, footsteps and drops ship muted)', async () => {
  resetSoundManifest();
  const restoreFetch = stubManifestFetch();
  try {
    const { sfx, ctx } = await makeSfx();
    // Creation order pins the gains (sfx.js): guns=0, utility=1, C4=2,
    // announcer=3, footsteps=4 — the four established indexes never move
    // (the 5th bus is created AFTER the announcer), and every bus starts
    // at its own default fader × its own scale. The footsteps fader's
    // default is 0.8 (FOOTSTEPS_VOL_DEFAULT = 80 %, owner instruction
    // 2026-11-12) but its bus ships
    // MUTED (stepMuted), so its gain starts at 0 — FOOTSTEPS_VOL_DEFAULT
    // × STEP_GAIN_SCALE would be a bug (the bus would blare on launch).
    assert.deepEqual(
      ctx.gains.map((g) => g.gain.value),
      [
        AUDIO_VOL_DEFAULT * GUNS_GAIN_SCALE,
        AUDIO_VOL_DEFAULT * UTILITY_GAIN_SCALE,
        AUDIO_VOL_DEFAULT * C4_GAIN_SCALE,
        AUDIO_VOL_DEFAULT * ANNOUNCER_GAIN_SCALE,
        0,
        0, // drops: muted by default (6th bus)
      ],
    );
    // Faders are still plain 0..1 levels (untouched ranges): a full C4
    // fader yields the halved internal gain, a full announcer fader the
    // halved one — the reduction never leaks into the slider value.
    sfx.setC4Volume(1);
    sfx.setAnnouncerVolume(1);
    assert.equal(ctx.gains[2].gain.value, C4_GAIN_SCALE, 'C4 at 1/6 behind a 100% fader');
    assert.equal(ctx.gains[3].gain.value, ANNOUNCER_GAIN_SCALE, 'announcer at 1/2 behind a 100% fader');
    // The footsteps fader behaves like every other one (0..1 in, scale
    // applied inside the mixer) — it simply STARTS muted, so raising the
    // fader alone changes nothing until the session mute comes off.
    sfx.setFootstepsVolume(1);
    assert.equal(ctx.gains[4].gain.value, 0, 'the fader alone never lifts a MUTED bus');
    sfx.setMuted('footsteps', false);
    assert.equal(ctx.gains[4].gain.value, STEP_GAIN_SCALE, 'footsteps at 1/3 behind a 100% fader');
    sfx.setFootstepsVolume(0.5);
    assert.equal(ctx.gains[4].gain.value, 0.5 * STEP_GAIN_SCALE, 'the fader stays a plain 0..1 level');
    // A mute still zeroes the bus outright (structure untouched).
    sfx.setMuted('announcer', true);
    assert.equal(ctx.gains[3].gain.value, 0);
    sfx.setMuted('footsteps', true);
    assert.equal(ctx.gains[4].gain.value, 0, 'the footsteps mute zeroes its own bus');
    sfx.setMuted('footsteps', false);
    assert.equal(ctx.gains[4].gain.value, 0.5 * STEP_GAIN_SCALE, 'unmuting restores the fader level');
    sfx.destroy();
  } finally {
    restoreFetch();
  }
});

// Owner instruction 2026-11-10 (A1): footsteps MUTED by default — the
// user unmutes instead of hunting the slider, and the internal gain is
// 1/3. Owner instruction 2026-11-12: the fader LEVEL default follows the
// other five at 80 % (100 % → 80 %). The two defaults come from
// FOOTSTEPS_VOL_DEFAULT (the fader) and stepMuted (the bus), and only
// their COMBINATION decides the gain.
test('engine: footsteps default = fader 0.8 + muted → gain 0; unmute → 0.8 × STEP_GAIN_SCALE', async () => {
  resetSoundManifest();
  const restoreFetch = stubManifestFetch();
  try {
    const { sfx, ctx } = await makeSfx();
    assert.equal(FOOTSTEPS_VOL_DEFAULT, 0.8, 'the fader ships at 80 %');
    assert.equal(ctx.gains[4].gain.value, 0, '…but the bus ships muted → gain 0');
    // One unmute is all it takes: the fader is already at 0.8.
    sfx.setMuted('footsteps', false);
    assert.equal(
      ctx.gains[4].gain.value,
      0.8 * STEP_GAIN_SCALE,
      'unmuting alone yields the default fader × the 1/3 internal scale',
    );
    // …and re-muting silences it again without touching the fader.
    sfx.setMuted('footsteps', true);
    assert.equal(ctx.gains[4].gain.value, 0, 'the mute wins over the 0.8 fader');
    sfx.destroy();
  } finally {
    restoreFetch();
  }
});

// --- suspension / device-failure contract (the voice harness's modes) ---
// The two non-running resume modes pin the liveness contract at the
// unit level: a SUSPENDED context spawns no cue (every play path gates
// on running — silence, never a queued backlog) and a REJECTED resume
// reports the GStreamer hint exactly once — a later play-edge attempt
// must never re-report or resurrect the retry.

test('engine: a suspended context spawns no cue (silence, never a backlog)', async () => {
  const prevMode = resumeMode;
  resumeMode = 'blocked';
  resetSoundManifest();
  const restoreFetch = stubManifestFetch();
  try {
    const { sfx, engine, ctx } = await makeSfx();
    assert.equal(ctx.state, 'suspended', 'a blocked resume keeps the context suspended');
    sfx.setLandmarks(c4Rows('A'));
    engine.emit({ playing: true, speed: 8, tick: C4_PLANT });
    await new Promise((r) => setTimeout(r, 20));
    assert.equal(ctx.sources.length, 0, 'no beep (and no cue) while suspended');
    assert.equal(sfx.state.error, '', 'mere suspension is never an error');
    sfx.destroy();
  } finally {
    restoreFetch();
    resumeMode = prevMode;
  }
});

test('engine: a REJECTED resume reports the GStreamer hint exactly once', async () => {
  const prevMode = resumeMode;
  resumeMode = 'broken';
  resetSoundManifest();
  const restoreFetch = stubManifestFetch();
  try {
    const engine = fakeEngine();
    const errors = [];
    // Constructed by hand (not makeSfx): the construction attempt is
    // ALREADY the device failure here, so makeSfx's zero-errors
    // precondition does not apply.
    const sfx = createSfxEngine({ engine, matchId: 1, onError: (m) => errors.push(m) });
    await new Promise((r) => setTimeout(r, 20));
    assert.equal(errors.length, 1, 'the broken device is reported once');
    assert.match(sfx.state.error, /gst-plugins-good|GStreamer/);
    // A later play-edge attempt (the engine retries on every play
    // start) must neither re-report nor re-arm the retry.
    engine.emit({ playing: true, speed: 1, tick: 0 });
    await new Promise((r) => setTimeout(r, 20));
    assert.equal(errors.length, 1, 'exactly one report — no second failure');
    sfx.destroy();
  } finally {
    restoreFetch();
    resumeMode = prevMode;
  }
});

// stubManifestFetch — the engine's preload pulls /api/sounds/manifest.json
// and the URLs it lists; the decoded buffer is tagged with its URL so the
// tests can assert WHICH sample a source plays. `manifest` defaults to the
// full fixture — pass a reduced/rewritten one for the fail-soft cases (a
// missing group, a URL without a known duration). Returns the un-stub.
function stubManifestFetch(manifest = BEEP_MANIFEST) {
  const prev = globalThis.fetch;
  globalThis.fetch = async (url) => {
    const u = String(url);
    if (u.includes('manifest.json')) {
      return { ok: true, json: async () => manifest };
    }
    return { ok: true, arrayBuffer: async () => ({ url: u }) };
  };
  return () => {
    globalThis.fetch = prev;
  };
}

// manifestWithout / manifestWithUrl — tiny manifest variants for the
// A3 fail-soft cases (the full fixture minus one group, or with one
// group pointed at a different file).
const manifestWithout = (name) => {
  const sounds = { ...BEEP_MANIFEST.sounds };
  delete sounds[name];
  return { sounds };
};
const manifestWithUrl = (name, url) => ({ sounds: { ...BEEP_MANIFEST.sounds, [name]: [url] } });

// --- prefs + manifest boundary ---------------------------------------------

test('prefVolume: unset/corrupt falls to the default, 0 stays 0', () => {
  assert.equal(prefVolume(null), AUDIO_VOL_DEFAULT);
  assert.equal(prefVolume(undefined), AUDIO_VOL_DEFAULT);
  assert.equal(prefVolume('nope'), AUDIO_VOL_DEFAULT);
  assert.equal(prefVolume(2), AUDIO_VOL_DEFAULT); // out of range
  assert.equal(prefVolume(-1), AUDIO_VOL_DEFAULT);
  assert.equal(prefVolume(0), 0); // a real 0-fader is a valid choice
  assert.equal(prefVolume(0.35), 0.35);
  assert.equal(prefVolume('0.5'), 0.5); // JSON round-trip through a string
  assert.equal(prefVolume(null, 0.25), 0.25); // explicit default
});

test('normalizeSoundManifest: fail-soft shape, variant lists only', () => {
  const empty = normalizeSoundManifest(null);
  assert.equal(empty.extracted, false);
  assert.equal(empty.count, 0);
  assert.deepEqual({ ...empty.sounds }, {});
  // Bad entries are dropped; count follows the surviving names.
  const m = normalizeSoundManifest({
    extracted: true,
    note: 42, // non-string note → dropped
    sounds: {
      'AK-47': ['/api/sounds/ak47_01.wav', 7, '', '/api/sounds/ak47_02.wav'],
      Empty: [],
      Broken: 'not-a-list',
      Bad: [null],
    },
  });
  assert.equal(m.extracted, true);
  assert.equal(m.count, 1);
  assert.deepEqual(m.sounds['AK-47'], [
    '/api/sounds/ak47_01.wav',
    '/api/sounds/ak47_02.wav',
  ]);
  assert.equal(m.note, '');
  // Nothing usable → the frozen empty manifest (never null).
  assert.equal(normalizeSoundManifest({ sounds: { x: [] } }).extracted, false);
});

// --- bomb-countdown song (sfx.js bombSongWindow / bombSongOffset and the
// engine's updateBombSong) ------------------------------------------------
const SONG_URL = '/api/sounds/bombtenseccount.wav';
const songSources = (ctx) => ctx.sources.filter((s) => s.buffer && s.buffer.url === SONG_URL);
// The bomb's window for `tick`, from the same row → c4BombAt → window path
// the engine uses.
// The song's length in seconds: a decoded buffer's duration (12 s here).
const SONG_S = 12;
const songWindowAt = (rows, tick, duration = SONG_S) =>
  bombSongWindow(c4BombAt(c4BeepRows(rows), tick, C4_TR), C4_TR, duration);
const S = (sec) => Math.round(sec * C4_TR); // seconds → ticks, fixture rate

test('bombSongWindow: starts duration·tr before the explode row, ends on the blast', () => {
  const win = songWindowAt(c4Rows('A'), C4_PLANT);
  assert.deepEqual(win, { start: C4_EXPLODE - SONG_S * C4_TR, end: C4_EXPLODE });
});

test('bombSongWindow: the window length follows the given duration', () => {
  assert.deepEqual(songWindowAt(c4Rows('A'), C4_PLANT, 8), {
    start: C4_EXPLODE - 8 * C4_TR,
    end: C4_EXPLODE,
  });
});

test('bombSongWindow: a missing or non-positive duration → null', () => {
  const bomb = { fuseEnd: 40 * C4_TR, stop: 40 * C4_TR };
  assert.equal(bombSongWindow(bomb, C4_TR, undefined), null);
  assert.equal(bombSongWindow(bomb, C4_TR, 0), null);
  assert.deepEqual(bombSongWindow(bomb, C4_TR, BOMB_SONG_FALLBACK_S), {
    start: (40 - BOMB_SONG_FALLBACK_S) * C4_TR,
    end: 40 * C4_TR,
  });
});

test('bombSongWindow: no explode row → the 40 s timer is the blast (fallback)', () => {
  const plantOnly = [{ kind: 'bomb_plant', bucket: 'plant', tick: C4_PLANT, round: 5, site: 'A', c4TimerS: 40 }];
  const win = songWindowAt(plantOnly, C4_PLANT);
  assert.deepEqual(win, {
    start: C4_PLANT + 40 * C4_TR - SONG_S * C4_TR,
    end: C4_PLANT + 40 * C4_TR,
  });
});

test('bombSongWindow: a seek to the blast tick minus 2 s is 10 s into a 12 s song', () => {
  const win = songWindowAt(c4Rows('A'), C4_PLANT);
  assert.equal(bombSongOffset(win, C4_EXPLODE - S(2), C4_TR, SONG_S), 10);
  // The blast tick itself sits at the buffer's end: the window has closed.
  assert.equal(bombSongOffset(win, C4_EXPLODE, C4_TR, SONG_S), null);
});

test('bombSongWindow: a defuse before the window opens leaves no song', () => {
  const defused = [
    ...c4Rows('A').slice(0, 1),
    { kind: 'bomb_defuse', bucket: 'defuse', tick: C4_PLANT + S(5), round: 5 },
  ];
  // The bomb is ticking at +6 s and stops at the +5 s defuse: the window
  // (+30 s … +40 s) is empty.
  assert.equal(songWindowAt(defused, C4_PLANT + S(6)), null);
});

test('bombSongWindow: a defuse inside the window cuts the song at the defuse', () => {
  const defused = [
    ...c4Rows('A').slice(0, 1),
    { kind: 'bomb_defuse', bucket: 'defuse', tick: C4_PLANT + S(35), round: 5 },
  ];
  assert.deepEqual(songWindowAt(defused, C4_PLANT + S(31)), {
    start: C4_PLANT + 40 * C4_TR - SONG_S * C4_TR,
    end: C4_PLANT + S(35),
  });
});

test('bombSongWindow: no bomb or a non-positive tick rate → null', () => {
  assert.equal(bombSongWindow(null, C4_TR), null);
  assert.equal(bombSongWindow({ fuseEnd: 10 * C4_TR, stop: 20 * C4_TR }, 0, SONG_S), null);
});

test('bombSongOffset: seconds into the song from the window start; null outside', () => {
  const win = { start: 1000, end: 1000 + 10 * C4_TR };
  assert.equal(bombSongOffset(win, 1000, C4_TR, 12), 0);
  assert.equal(bombSongOffset(win, 1000 + 3 * C4_TR, C4_TR, 12), 3);
  assert.equal(bombSongOffset(win, win.end, C4_TR, 12), null); // the blast ends it
  assert.equal(bombSongOffset(win, 999, C4_TR, 12), null);
  // A seek whose offset runs past a short file starts nothing.
  assert.equal(bombSongOffset(win, 1000 + 5 * C4_TR, C4_TR, 4), null);
  assert.equal(bombSongOffset(null, 1000, C4_TR, 12), null);
});

test('engine: the song starts at the playhead offset when playback lands inside the window', async () => {
  resetSoundManifest();
  const restoreFetch = stubManifestFetch();
  try {
    const { sfx, engine, ctx } = await makeSfx();
    sfx.setLandmarks(c4Rows('A'));
    // A seek straight to 4 s before the blast: 8 s into the 12 s song.
    engine.emit({ playing: true, speed: 1, tick: C4_EXPLODE - S(4) });
    const songs = songSources(ctx);
    assert.equal(songs.length, 1);
    assert.equal(songs[0].offset, 8);
    assert.equal(songs[0].started, 0);
    sfx.destroy();
  } finally {
    restoreFetch();
  }
});

test('engine: the song never starts before the window or after the blast', async () => {
  resetSoundManifest();
  const restoreFetch = stubManifestFetch();
  try {
    const { sfx, engine, ctx } = await makeSfx();
    sfx.setLandmarks(c4Rows('A'));
    engine.emit({ playing: true, speed: 1, tick: C4_EXPLODE - S(13) });
    engine.emit({ playing: true, speed: 1, tick: C4_EXPLODE + S(1) });
    assert.equal(songSources(ctx).length, 0);
    sfx.destroy();
  } finally {
    restoreFetch();
  }
});

test('engine: pause stops the song; resume restarts it at the new offset; same-tick redraws never restart it', async () => {
  resetSoundManifest();
  const restoreFetch = stubManifestFetch();
  try {
    const { sfx, engine, ctx } = await makeSfx();
    sfx.setLandmarks(c4Rows('A'));
    const t0 = C4_EXPLODE - S(8);
    engine.emit({ playing: true, speed: 1, tick: t0 });
    engine.emit({ playing: true, speed: 1, tick: t0 }); // same-tick redraw
    engine.emit({ playing: true, speed: 1, tick: t0 });
    assert.equal(songSources(ctx).length, 1, 'redraws while playing do not restart');
    engine.emit({ playing: false, speed: 1, tick: t0 });
    const first = songSources(ctx)[0];
    assert.equal(first.stopped, true, 'pause silences the song');
    engine.emit({ playing: false, speed: 1, tick: t0 }); // paused redraw
    assert.equal(songSources(ctx).length, 1, 'a paused redraw starts nothing');
    engine.emit({ playing: true, speed: 1, tick: t0 });
    const again = songSources(ctx)[1];
    assert.ok(again && again !== first, 'resume starts a new source');
    assert.equal(again.offset, 4); // 8 s before the blast in a 12 s song
    sfx.destroy();
  } finally {
    restoreFetch();
  }
});

test('engine: a seek (jump) restarts the song at the new offset; leaving the window stops it', async () => {
  resetSoundManifest();
  const restoreFetch = stubManifestFetch();
  try {
    const { sfx, engine, ctx } = await makeSfx();
    sfx.setLandmarks(c4Rows('A'));
    engine.emit({ playing: true, speed: 1, tick: C4_EXPLODE - S(9) });
    engine.emit({ playing: true, speed: 1, tick: C4_EXPLODE - S(2) }); // a 7 s jump
    const songs = songSources(ctx);
    assert.equal(songs.length, 2);
    assert.equal(songs[0].stopped, true, 'the seek stops the old source');
    assert.equal(songs[1].offset, 10);
    assert.equal(songs[1].stopped, false);
    engine.emit({ playing: true, speed: 1, tick: C4_EXPLODE + S(1) }); // the blast passed
    assert.equal(songs[1].stopped, true, 'leaving the window stops the song');
    sfx.destroy();
  } finally {
    restoreFetch();
  }
});

test('engine: a defuse before the window opens plays no song at all', async () => {
  resetSoundManifest();
  const restoreFetch = stubManifestFetch();
  try {
    const { sfx, engine, ctx } = await makeSfx();
    sfx.setLandmarks([
      ...c4Rows('A').slice(0, 1),
      { kind: 'bomb_defuse', bucket: 'defuse', tick: C4_PLANT + S(5), round: 5 },
    ]);
    engine.emit({ playing: true, speed: 1, tick: C4_PLANT + S(6) });
    engine.emit({ playing: true, speed: 1, tick: C4_PLANT + S(7) });
    assert.equal(songSources(ctx).length, 0);
    sfx.destroy();
  } finally {
    restoreFetch();
  }
});

// --- session sound bank + coalesced cue rebuild ------------------------------

test('cueGroupOrder: groups within the priority window come first, then by first tick', () => {
  const tr = 64;
  const window = CUE_PRIORITY_S * tr;
  const order = cueGroupOrder(
    [[{ tick: 1000 * tr, name: 'late' }, { tick: 10, name: 'soon' }, { tick: window + 1, name: 'edge' }]],
    0,
    tr,
  );
  assert.deepEqual(order, ['soon', 'edge', 'late']);
});

test('engine: a replay preload uses the warm bank and decodes nothing', async () => {
  resetSoundManifest();
  resetSoundBank();
  const restoreFetch = stubManifestFetch();
  try {
    await soundBank.warm();
    const warmed = soundBank.progress().ready;
    assert.equal(warmed, Object.values(BEEP_MANIFEST.sounds).flat().length, 'the bank holds every URL');
    FakeOfflineAudioContext.decodes.length = 0;
    const engine = fakeEngine();
    const sfx = createSfxEngine({ engine, matchId: 1, onError: () => assert.fail('no error') });
    for (let i = 0; i < 500 && !sfx.state.ready; i++) await new Promise((r) => setTimeout(r, 1));
    assert.ok(sfx.state.ready, JSON.stringify(sfx.state));
    assert.equal(FakeOfflineAudioContext.decodes.length, 0, 'preload awaited cached buffers only');
  } finally {
    restoreFetch();
  }
});

test('engine: a replay opening mid-warm goes urgent, and ends urgency when its preload settles', async () => {
  resetSoundManifest();
  resetSoundBank();
  const prev = globalThis.fetch;
  // One sample is held until the test opens it, so the preload stays pending
  // long enough to observe the urgent window.
  let openHeld = () => {};
  globalThis.fetch = async (url) => {
    const u = String(url);
    if (u.includes('manifest.json')) return { ok: true, json: async () => BEEP_MANIFEST };
    if (u.includes('c4_beep2')) await new Promise((r) => (openHeld = r));
    return { ok: true, arrayBuffer: async () => ({ url: u }) };
  };
  try {
    const engine = fakeEngine();
    const sfx = createSfxEngine({ engine, matchId: 1, onError: () => {} });
    for (let i = 0; i < 50 && soundBank.progress().urgent === 0; i++) await new Promise((r) => setTimeout(r, 1));
    assert.equal(soundBank.progress().urgent, 1, 'the open went urgent while its preload ran');
    assert.equal(soundBank.progress().limit, 6, 'urgent limit = the old preload pool size');
    openHeld();
    for (let i = 0; i < 500 && !sfx.state.ready; i++) await new Promise((r) => setTimeout(r, 1));
    assert.ok(sfx.state.ready);
    assert.equal(soundBank.progress().urgent, 0, 'urgency ends with the preload');
    assert.equal(soundBank.progress().limit, 2, 'back to idle');
  } finally {
    globalThis.fetch = prev;
  }
});

test('engine: a cue whose buffer is not decoded yet is silent and never throws', async () => {
  resetSoundManifest();
  resetSoundBank();
  const prev = globalThis.fetch;
  // The beep sample never arrives: its URL stays pending for the whole test.
  globalThis.fetch = async (url) => {
    const u = String(url);
    if (u.includes('manifest.json')) return { ok: true, json: async () => BEEP_MANIFEST };
    if (u.includes('c4_beep2')) return new Promise(() => {});
    return { ok: true, arrayBuffer: async () => ({ url: u }) };
  };
  try {
    const engine = fakeEngine();
    const errors = [];
    const sfx = createSfxEngine({ engine, matchId: 1, onError: (m) => errors.push(m) });
    await new Promise((r) => setTimeout(r, 20));
    assert.equal(sfx.state.ready, false, 'the stalled group keeps the engine un-ready');
    assert.equal(sfx.playGroup('C4 beep A'), false, 'no buffer → no source, no throw');
    assert.doesNotThrow(() => engine.emit({ playing: true, speed: 1, tick: 1000 }));
    assert.equal(errors.length, 0);
  } finally {
    globalThis.fetch = prev;
  }
});

test('engine: five setter pushes rebuild the cue lists once, at the next engine change', async () => {
  resetSoundManifest();
  const restoreFetch = stubManifestFetch();
  const { frameProbe } = await import('./replay/frameprobe.js');
  try {
    const { sfx, engine } = await makeSfx();
    engine.emit({ playing: false, speed: 1, tick: 0 }); // flush the preload's pending rebuild
    const real = frameProbe.mark;
    let rebuilds = 0;
    frameProbe.mark = (name, ms) => {
      if (name === 'sfx.rebuildCues') rebuilds++;
      return real.call(frameProbe, name, ms);
    };
    try {
      sfx.setLandmarks(c4Rows('A'));
      sfx.setLandmarks(c4Rows('A'));
      sfx.setRounds(null);
      sfx.setSoundEvents([]);
      sfx.setBullets([]);
      assert.equal(rebuilds, 0, 'the setters only mark the lists stale');
      engine.emit({ playing: false, speed: 1, tick: 0 });
      assert.equal(rebuilds, 1, 'one rebuild for the whole batch');
      engine.emit({ playing: false, speed: 1, tick: 0 });
      assert.equal(rebuilds, 1, 'no further rebuild without new pushes');
    } finally {
      frameProbe.mark = real;
    }
  } finally {
    restoreFetch();
  }
});

// prepareCues — the deferred step before play builds the cue lists so the
// first engine emit does not pay for the rebuild. The contract pinned here:
// callable once the engine is ready, idempotent, and a no-op after destroy.
test('engine: prepareCues builds the cue lists before play and is a no-op after destroy', async () => {
  resetSoundManifest();
  const restoreFetch = stubManifestFetch();
  try {
    const { sfx } = await makeSfx();
    assert.equal(typeof sfx.prepareCues, 'function');
    assert.doesNotThrow(() => sfx.prepareCues(0));
    assert.doesNotThrow(() => sfx.prepareCues(0));
    sfx.destroy();
    assert.doesNotThrow(() => sfx.prepareCues(0));
  } finally {
    restoreFetch();
  }
});

// --- spatial positions: footsteps, decoy shots, the C4 boom -----------------
// Footsteps fade by the PLAYER who made them (owner ruling); decoy shots by
// the decoy's REST position; the C4 explosion by its own row, else the
// round's bomb plant. Positions only reach the mixer in Attenuated mode.

test('footstepCues carry the steamId of the player who stepped', () => {
  const cues = footstepCues([snd({ tick: 10, steamId: '76561198000000001' })], PLAYER_KEYS);
  assert.equal(cues.length, 1);
  assert.equal(cues[0].steamId, '76561198000000001');
  assert.equal(cues[0].bucket, 'footsteps');
});

test('footstepCuePos: the player’s sampled position at the cue tick (slot via steamId, frame via tick)', () => {
  const seen = [];
  const view = {
    slotOf: (id) => (id === 'steamA' ? 3 : -1),
    frameOf: (tick) => tick - 100,
    playerPos: (slot, frame) => {
      seen.push([slot, frame]);
      return { x: 10, y: 20, z: 30 };
    },
  };
  const pos = footstepCuePos(view, { tick: 150, name: 'step gravel', steamId: 'steamA' });
  assert.deepEqual(pos, { x: 10, y: 20, z: 30 });
  assert.deepEqual(seen, [[3, 50]]);
});

test('footstepCuePos: any missing link means no position (plays inside, no attenuation)', () => {
  const full = {
    slotOf: (id) => (id === 'steamA' ? 1 : -1),
    frameOf: (t) => t,
    playerPos: () => ({ x: 1, y: 2 }),
  };
  assert.equal(footstepCuePos(null, { tick: 5, steamId: 'steamA' }), null, 'no view');
  assert.equal(footstepCuePos({ ...full, slotOf: undefined }, { tick: 5, steamId: 'steamA' }), null, 'no slot table');
  assert.equal(footstepCuePos(full, { tick: 5, steamId: 'stranger' }), null, 'unknown steamId');
  assert.equal(footstepCuePos(full, { tick: 5, steamId: '' }), null, 'empty steamId');
  assert.equal(footstepCuePos({ ...full, frameOf: () => NaN }, { tick: 5, steamId: 'steamA' }), null, 'no frame');
  assert.equal(footstepCuePos({ ...full, playerPos: () => null }, { tick: 5, steamId: 'steamA' }), null, 'dead / absent sample');
});

test('engine: a footstep with no position plays un-attenuated, straight onto the footsteps bus (Attenuated mode)', async () => {
  resetSoundManifest();
  const restoreFetch = stubManifestFetch();
  try {
    const { sfx, engine, ctx } = await makeSfx();
    sfx.setSpatialView({
      project: () => ({ x: 0, y: 0 }),
      size: () => ({ w: 100, h: 100 }),
      playerPos: () => null,
      slotOf: () => -1,
      frameOf: (t) => t,
    });
    sfx.setSpatialMode('attenuated');
    sfx.setSoundEvents([{ tick: 1000, kind: 'step', material: 'Gravel', teamPrefix: '', steamId: 'steamA' }]);
    engine.emit({ playing: true, speed: 1, tick: 995 });
    engine.emit({ playing: true, speed: 1, tick: 1010 });
    const step = ctx.sources.find((s) => s.buffer && s.buffer.url === '/api/sounds/gravel_01.wav');
    assert.ok(step, 'the step played');
    assert.equal(step.bus, ctx.gains[4], 'no position → connected straight to the footsteps bus');
    sfx.destroy();
  } finally {
    restoreFetch();
  }
});

test('engine: Off mode ignores the spatial view entirely (the step connects straight to its bus)', async () => {
  resetSoundManifest();
  const restoreFetch = stubManifestFetch();
  try {
    const { sfx, engine, ctx } = await makeSfx();
    let reads = 0;
    sfx.setSpatialView({
      project: () => ({ x: 9999, y: 0 }),
      size: () => ({ w: 100, h: 100 }),
      playerPos: () => {
        reads++;
        return { x: 9999, y: 0, z: 0 };
      },
      slotOf: () => 0,
      frameOf: (t) => t,
    });
    sfx.setSpatialMode('off');
    sfx.setSoundEvents([{ tick: 1000, kind: 'step', material: 'Gravel', teamPrefix: '', steamId: 'steamA' }]);
    engine.emit({ playing: true, speed: 1, tick: 995 });
    engine.emit({ playing: true, speed: 1, tick: 1010 });
    const step = ctx.sources.find((s) => s.buffer && s.buffer.url === '/api/sounds/gravel_01.wav');
    assert.equal(step.bus, ctx.gains[4]);
    assert.equal(reads, 0, 'Off never reads the player sample');
    sfx.destroy();
  } finally {
    restoreFetch();
  }
});

test('decoyCues keep the decoy REST position on every fake shot (absent when the plan row has none)', () => {
  const cues = decoyCues([
    { landTick: 100, weapon: 'AK-47', x: 1, y: 2, z: 3, shots: [{ tick: 140 }, { tick: 300 }] },
    { landTick: 200, weapon: 'AWP', shots: [{ tick: 260 }] },
  ]);
  assert.deepEqual(cues[0], { tick: 140, weapon: 'AK-47', pos: { x: 1, y: 2, z: 3 } });
  assert.deepEqual(cues[1], { tick: 260, weapon: 'AWP' }, 'no rest position → no pos key');
  assert.deepEqual(cues[2], { tick: 300, weapon: 'AK-47', pos: { x: 1, y: 2, z: 3 } });
});

test('grenadeCues: the C4 explosion rides the c4 bucket with its own position', () => {
  const [cue] = grenadeCues([{ kind: 'bomb_explode', tick: 900, round: 5, x: 4, y: 5, z: 6 }]);
  assert.equal(cue.bucket, 'c4');
  assert.deepEqual(cue.pos, { x: 4, y: 5, z: 6 });
});

test('grenadeCues: a C4 explosion with a null position falls back to the round’s bomb plant', () => {
  const cues = grenadeCues([
    { kind: 'bomb_plant', tick: 300, round: 5, x: 40, y: 50 },
    { kind: 'bomb_explode', tick: 900, round: 5, x: null, y: null },
  ]);
  assert.equal(cues.length, 1);
  assert.equal(cues[0].bucket, 'c4', 'still the c4 bucket, never flat');
  assert.deepEqual(cues[0].pos, { x: 40, y: 50 });
});

test('grenadeCues: a C4 explosion with no position and no plant in its round has no pos (never invented)', () => {
  const cues = grenadeCues([
    { kind: 'bomb_plant', tick: 300, round: 4, x: 40, y: 50 },
    { kind: 'bomb_explode', tick: 900, round: 5 },
  ]);
  assert.equal(cues.length, 1);
  assert.equal(cues[0].bucket, 'c4');
  assert.equal('pos' in cues[0], false);
});

// --- off-screen sound default -------------------------------------------------
// An unset spatial_audio key (null or undefined) reads as Attenuated; a stored value goes through
// the exact-match normalizer (anything but 'attenuated' is 'off').
test('prefSpatial: an unset key (null or undefined) is Attenuated by default', () => {
  assert.equal(SPATIAL_PREF, 'spatial_audio');
  assert.equal(prefSpatial(null), 'attenuated');
  assert.equal(prefSpatial(undefined), 'attenuated');
});

test('prefSpatial: a stored string is kept as stored (off stays off, anything else is off)', () => {
  assert.equal(prefSpatial('attenuated'), 'attenuated');
  assert.equal(prefSpatial('off'), 'off');
  assert.equal(prefSpatial('Attenuated'), 'off');
});

// The Wails transport returns {} for a nil Go value, so a missing key can arrive as an object.
// Only a string is a stored value; every non-string is unset and reads as Attenuated.
test('prefSpatial: a non-string (an object, a number, a boolean) is unset and reads as Attenuated', () => {
  assert.equal(prefSpatial({}), 'attenuated');
  assert.equal(prefSpatial(null), 'attenuated');
  assert.equal(prefSpatial(true), 'attenuated');
  assert.equal(prefSpatial(0), 'attenuated');
});

// An array is an object to typeof, so it is unset too (the transport never sends one, but the guard is typeof).
test('prefSpatial: an array (empty or with items) is unset and reads as Attenuated', () => {
  assert.equal(prefSpatial([]), 'attenuated');
  assert.equal(prefSpatial(['off']), 'attenuated');
});

// The empty string IS a string, so it is a stored value, and normalizeSpatialMode's exact match
// reads it as Off (only the exact 'attenuated' string is Attenuated). Pinned as the code stands.
test('prefSpatial: an empty stored string is a value, not unset, so it reads as Off', () => {
  assert.equal(prefSpatial(''), 'off');
});

// setSpatialMode (the live Settings change) takes the same exact-match rule: anything but
// 'attenuated' turns the engine's spatial attenuation off, and Off never reads the player sample.
test('engine: setSpatialMode is exact-match: only "attenuated" reads the player sample; anything else is Off', async () => {
  resetSoundManifest();
  const restoreFetch = stubManifestFetch();
  try {
    const { sfx, engine } = await makeSfx();
    let reads = 0;
    sfx.setSpatialView({
      project: () => ({ x: 0, y: 0 }),
      size: () => ({ w: 100, h: 100 }),
      playerPos: () => {
        reads++;
        return { x: 0, y: 0, z: 0 };
      },
      slotOf: () => 0,
      frameOf: (t) => t,
    });
    // Each mode gets its own step at its own tick, so the engine's played-cue bookkeeping never
    // suppresses a later window.
    const modes = ['attenuated', 'Attenuated', 'ATTENUATED', 'on', ''];
    sfx.setSoundEvents(modes.map((_, i) => ({ tick: 1000 + i * 1000, kind: 'step', material: 'Gravel', teamPrefix: '', steamId: 'steamA' })));
    const playStep = (mode, i) => {
      sfx.setSpatialMode(mode);
      reads = 0;
      const t = 1000 + i * 1000;
      engine.emit({ playing: true, speed: 1, tick: t - 5 });
      engine.emit({ playing: true, speed: 1, tick: t + 10 });
      return reads;
    };
    assert.ok(playStep('attenuated', 0) > 0, 'control: Attenuated samples the player position');
    for (let i = 1; i < modes.length; i++) {
      assert.equal(playStep(modes[i], i), 0, `${JSON.stringify(modes[i])} never reads the player sample`);
    }
    sfx.destroy();
  } finally {
    restoreFetch();
  }
});

// --- item landings (the DROPS bus) -------------------------------------------
// item_land rows (extract/sos.go itemLandDefs; the category rides the row's
// weapon column) cue their category's impact group on the drops bus. Every
// category is audible or silent by name, never substituted; the bus ships
// muted like footsteps.

test('itemLandCues: item_land rows cue `<category> drop` on the DROPS bus, with position', () => {
  const cues = itemLandCues([
    { kind: 'item_land', weapon: 'Rifle', tick: 10, x: 1, y: 2, z: 3 },
    { kind: 'item_land', weapon: 'Pistol', tick: 20, x: 4, y: 5, z: 6 },
    { kind: 'item_land', weapon: 'Molotov', tick: 30, x: 7, y: 8, z: 9 },
    { kind: 'item_land', weapon: 'HEGrenade', tick: 40, x: 0, y: 0, z: 0 },
    { kind: 'item_land', weapon: 'Defuser', tick: 50, x: 1, y: 1 }, // no z → 2-D pos
    // Silence, never a substitute: C4 and Incendiary share a VPK file with
    // another group (the no-collision rule), an unknown or missing category
    // makes no cue, and a non-landing kind is not this list's.
    { kind: 'item_land', weapon: 'C4', tick: 60, x: 1, y: 1, z: 1 },
    { kind: 'item_land', weapon: 'Incendiary', tick: 70, x: 1, y: 1, z: 1 },
    { kind: 'item_land', weapon: 'AK-47', tick: 80, x: 1, y: 1, z: 1 },
    { kind: 'item_land', weapon: '', tick: 85, x: 1, y: 1, z: 1 },
    { kind: 'kill', weapon: 'Rifle', tick: 90, x: 1, y: 1, z: 1 },
    null, // hostile input never throws
  ]);
  assert.deepEqual(
    cues.map((c) => `${c.tick}:${c.name}:${c.bucket}`),
    [
      '10:Rifle drop:drops',
      '20:Pistol drop:drops',
      '30:Molotov drop:drops',
      '40:HE Grenade drop:drops',
      '50:Defuser drop:drops',
    ],
  );
  assert.deepEqual(cues[0].pos, { x: 1, y: 2, z: 3 });
  assert.deepEqual(cues[4].pos, { x: 1, y: 1 }, 'z left out when absent');
  assert.equal(DROP_GROUPS.Rifle, 'Rifle drop');
});

test('itemLandCues: the key gate is the silence rule, identical landings dedupe, output is tick-sorted', () => {
  const rows = [
    { kind: 'item_land', weapon: 'Rifle', tick: 30, x: 1, y: 1, z: 1 },
    { kind: 'item_land', weapon: 'Rifle', tick: 30, x: 1, y: 1, z: 1 }, // same landing twice
    { kind: 'item_land', weapon: 'Pistol', tick: 10, x: 2, y: 2, z: 2 },
  ];
  assert.deepEqual(
    itemLandCues(rows).map((c) => c.name),
    ['Pistol drop', 'Rifle drop'],
  );
  // An unextracted group is silence: only the keys the manifest carries play.
  assert.deepEqual(
    itemLandCues(rows, new Set(['Rifle drop'])).map((c) => `${c.tick}:${c.name}`),
    ['30:Rifle drop'],
  );
  assert.deepEqual(itemLandCues(null), []);
});

test('drops: the mute persists under mute_drops, ships muted (true) and is diegetic', () => {
  assert.equal(MUTE_PREFS.drops, 'mute_drops');
  assert.equal(MUTE_DEFAULTS.drops, true, 'drops ship muted, like footsteps');
  assert.equal(prefMute(null, 'drops'), true);
  assert.equal(prefMute(false, 'drops'), false, 'a stored boolean wins');
  assert.equal(typeof DROPS_GAIN_SCALE, 'number');
});

test('engine: item landings play on the drops bus; Off mode never reads the spatial view', async () => {
  resetSoundManifest();
  const restoreFetch = stubManifestFetch(manifestWithUrl('Rifle drop', '/api/sounds/rifle_drop.wav'));
  try {
    const { sfx, engine, ctx } = await makeSfx();
    let reads = 0;
    sfx.setSpatialView({
      project: () => ({ x: 9999, y: 0 }),
      size: () => ({ w: 100, h: 100 }),
      playerPos: () => {
        reads++;
        return { x: 1, y: 1, z: 0 };
      },
      slotOf: () => 0,
      frameOf: (t) => t,
    });
    sfx.setSpatialMode('off');
    sfx.setMuted('drops', false);
    sfx.setLandmarks([{ kind: 'item_land', weapon: 'Rifle', tick: 1000, x: 5, y: 6, z: 7 }]);
    engine.emit({ playing: true, speed: 1, tick: 995 }); // first draw → seed (jump)
    engine.emit({ playing: true, speed: 1, tick: 1010 }); // crosses the landing
    const hit = ctx.sources.filter((s) => s.buffer && s.buffer.url === '/api/sounds/rifle_drop.wav');
    assert.equal(hit.length, 1, 'the landing plays exactly once');
    assert.equal(hit[0].bus, ctx.gains[5], 'drops ride the 6th bus');
    assert.equal(reads, 0, 'Off never reads the spatial view');
    sfx.destroy();
  } finally {
    restoreFetch();
  }
});

test('engine: the drops bus ships muted at fader 0.8 and unmutes to 0.8 × DROPS_GAIN_SCALE', async () => {
  resetSoundManifest();
  const restoreFetch = stubManifestFetch();
  try {
    const { sfx, ctx } = await makeSfx();
    assert.equal(ctx.gains[5].gain.value, 0, 'muted by default → gain 0');
    sfx.setMuted('drops', false);
    assert.equal(ctx.gains[5].gain.value, AUDIO_VOL_DEFAULT * DROPS_GAIN_SCALE);
    sfx.setMuted('drops', true);
    assert.equal(ctx.gains[5].gain.value, 0);
    sfx.destroy();
  } finally {
    restoreFetch();
  }
});

// --- C4 ending sounds (whine + warning beeps) ------------------------------
// The placement is the owner's and the file lengths': the warning starts
// 1.0 s before the blast, the whine 2.0 s before it. Both are windows on the
// bomb's own termination (c4BombAt), so a defuse or round end cuts them.
const endingWindowAt = (rows, tick, lead) => c4EndingWindow(c4BombAt(c4BeepRows(rows), tick, C4_TR), C4_TR, lead);

test('c4EndingWindow: the leads are the owner-placed 2.0 s whine and 1.0 s warning', () => {
  assert.equal(C4_WHINE_LEAD_S, 2);
  assert.equal(C4_WARN_LEAD_S, 1);
  assert.deepEqual(
    C4_ENDING_SLOTS.map((s) => [s.key, s.group, s.lead]),
    [
      ['whine', C4_WHINE_GROUP, 2],
      ['warn', C4_WARN_GROUP, 1],
    ],
  );
});

test('c4EndingWindow: opens lead·tr before the explode row and closes on the blast', () => {
  assert.deepEqual(endingWindowAt(c4Rows('A'), C4_PLANT, 2), { start: C4_EXPLODE - S(2), end: C4_EXPLODE });
  assert.deepEqual(endingWindowAt(c4Rows('A'), C4_PLANT, 1), { start: C4_EXPLODE - S(1), end: C4_EXPLODE });
});

test('c4EndingWindow: no explode row → the 40 s timer is the blast', () => {
  const plantOnly = [{ kind: 'bomb_plant', bucket: 'plant', tick: C4_PLANT, round: 5, site: 'A', c4TimerS: 40 }];
  assert.deepEqual(endingWindowAt(plantOnly, C4_PLANT, 1), {
    start: C4_PLANT + 40 * C4_TR - S(1),
    end: C4_PLANT + 40 * C4_TR,
  });
});

test('c4EndingWindow: a defuse before the window opens leaves nothing; inside it cuts it', () => {
  const early = [...c4Rows('A').slice(0, 1), { kind: 'bomb_defuse', bucket: 'defuse', tick: C4_PLANT + S(5), round: 5 }];
  assert.equal(endingWindowAt(early, C4_PLANT + S(6), 1), null);
  const inside = [...c4Rows('A'), { kind: 'bomb_defuse', bucket: 'defuse', tick: C4_EXPLODE - S(1.5), round: 5 }];
  assert.deepEqual(endingWindowAt(inside, C4_EXPLODE - S(1.8), 2), {
    start: C4_EXPLODE - S(2),
    end: C4_EXPLODE - S(1.5),
  });
  // The warning (lead 1) opened after the defuse at -1.5 s: nothing plays.
  assert.equal(endingWindowAt(inside, C4_EXPLODE - S(1.2), 1), null);
});

test('c4EndingWindow: no bomb, hostile inputs → null', () => {
  assert.equal(c4EndingWindow(null, C4_TR, 1), null);
  assert.equal(c4EndingWindow({ fuseEnd: 100, stop: 100 }, 0, 1), null);
  assert.equal(c4EndingWindow({ fuseEnd: 100, stop: 100 }, C4_TR, NaN), null);
});

// makerCues — the plant is made by T and the defuse by CT, at the bomb; the
// bomb's own sounds (beeps, whine, warning, blast) are never in the list.
test('makerCues: plant start is T, defuse start and complete are CT, each at the bomb; no other C4 sound', () => {
  const pos = { x: 1, y: 2, z: 3 };
  const out = makerCues({
    actionCues: [
      { tick: 100, name: 'C4 plant start', bucket: 'c4', pos },
      { tick: 300, name: 'C4 defuse start', bucket: 'c4', pos },
      { tick: 320, name: 'C4 defuse complete', bucket: 'c4', pos },
    ],
    // The bomb's own sounds are not in any list the maker reads: a beep row
    // with no maker is dropped even if it is passed in.
    utilCues: [{ tick: 150, name: 'C4 beep A', bucket: 'c4', pos }],
  });
  assert.deepEqual(out.map((c) => [c.tick, c.maker, c.bucket, c.pos]), [
    [100, 'T', 'c4', pos],
    [300, 'CT', 'c4', pos],
    [320, 'CT', 'c4', pos],
  ]);
});

// makerCues: the cues a player made, tick-sorted, from the three lists the
// sound pulse reads. A cue with no steamId (the bomb's own) is not a maker's.
test('makerCues: footsteps, detonations and throws with a steamId, tick-sorted; the bomb is not a maker', () => {
  const out = makerCues({
    stepCues: [{ tick: 30, name: 'step', bucket: 'footsteps', steamId: '3' }],
    utilCues: [
      { tick: 50, name: 'HE Grenade', bucket: 'utility', steamId: '7', pos: { x: 1, y: 2, z: 0 } },
      { tick: 20, name: 'C4', bucket: 'c4' }, // the bomb's explosion: no maker
    ],
    throwHits: [{ tick: 10, name: 'HE Grenade throw', steamId: '7' }],
  });
  assert.deepEqual(
    out.map((c) => c.name),
    ['HE Grenade throw', 'step', 'HE Grenade'],
  );
});

test('grenadeCues / throwCues carry the thrower as steamId; a bomb row carries none', () => {
  const det = grenadeCues([{ kind: 'grenade', bucket: 'he', tick: 100, weapon: 'HE Grenade', steamId: '7', x: 1, y: 2, z: 3 }], null);
  assert.equal(det[0].steamId, '7');
  assert.deepEqual(det[0].pos, { x: 1, y: 2, z: 3 });
  const thr = throwCues([{ kind: 'grenade_throw', tick: 90, weapon: 'HE Grenade', steamId: '7' }], null);
  assert.equal(thr[0].steamId, '7');
  const bomb = grenadeCues([{ kind: 'bomb_explode', bucket: 'explode', tick: 200, steamId: '' }], null);
  assert.equal(bomb[0].steamId, undefined);
});

test('c4BombAt: an unknown timer and no explode row → no ticking bomb (no countdown, no beeps)', () => {
  const tr = 64;
  const rows = c4BeepRows([bombRow({ tick: 1000, c4TimerS: null })]);
  // The bomb is planted but nothing in the demo says when it blows: no beep, no song.
  assert.equal(c4BombAt(rows, 1000 + 10 * tr, tr), null);
  // A known timer on the same plant is ticking again (the same rows, the demo's 45 s).
  const timed = c4BeepRows([bombRow({ tick: 1000, c4TimerS: 45 })]);
  const live = c4BombAt(timed, 1000 + 10 * tr, tr);
  assert.ok(live, 'a known timer ticks');
  assert.equal(live.fuseEnd, 1000 + 45 * tr);
});
