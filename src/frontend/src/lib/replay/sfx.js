// Replay sound-effect engine (lib/replay/sfx.js) — gun fire, utility
// detonation and C4 audio locked to the M2 replay clock, the sound half
// of the voice engine's contract (lib/replay/audio.js).
//
// Sources: Go extracts the game's firing/detonation sounds from the
// user's own CS2 install (internal/mappack/sounds.go — Valve IP never
// ships) and serves them at /api/sounds/… described by
// /api/sounds/manifest.json; keys are the CANONICAL equipment names the
// replay state stream and the landmark rows already carry ("AK-47",
// "HE Grenade", "C4") plus `<name> throw` for a utility's throw group
// ("HE Grenade throw" — throwCues), the C4 beep groups the beep
// scheduler builds (`C4 beep <site>` — c4BeepGroup), the two
// HEADSHOT-kill groups ("Headshot dink" / "Headshot bare" —
// headshotKillCues), the
// THREE played plant/defuse lifecycle cue groups (bombActionCues —
// "C4 plant start", "C4 defuse start", "C4 defuse complete"; the
// plant-complete device sound "C4 plant complete" is still extracted
// but its PLAYBACK is removed — owner instruction 2026-11-09, see
// bombActionCues), the five ANNOUNCER voice lines
// (roundEndCues / bombAnnouncerCues — "ctwin", "terwin", "rounddraw",
// "bombpl", "bombdef") and the match-point freeze stinger
// (matchPointCues — "matchpoint"), the five grenade BOUNCE groups
// (`<name> bounce` — bounceCues) and the player-sound groups the
// footstep resolution lands on (`step <file-family>`, `land concrete`,
// `jump`, `gear CT`/`gear T`, `falldamage` — footstepCues), so a cue is
// one exact-match lookup.
// A logical item with several variants keeps ALL of them and picks one
// at RANDOM per play, so a spray doesn't loop one sample — the beep
// groups are single-sample on purpose (the site must never substitute
// at random), and so are the three played lifecycle cues, the five
// announcer lines and the match-point stinger (each is a distinct
// moment, not a variant).
//
// This engine owns its OWN AudioContext: it must work for matches without
// voice (the voice engine may not exist at all). Autoplay policy mirrors
// audio.js — there is NO gesture-pending UX: the context starts by itself
// wherever the platform allows it, and while it stays suspended a
// persistent document pointerdown/keydown capture listener (registered
// for as long as the context is not running, removed on running/destroy)
// retries SILENTLY — being suspended is never an error. A resume() that
// REJECTS is a device failure and surfaces through onError with the
// GStreamer hint.
//
// Contract with the clock (engine.onChange):
//   - cues fire ONLY while st.playing and the context is running;
//   - gun cues are the bullets.js rows pushed through setBullets, in
//     (prevTick, curTick] — ONE row per shot, guns-only and
//     freeze-filtered by bullets.js' own contract (a grenade equip or
//     throw and a knife swing are never bullets, so they never make a
//     gun sound here); the rows' `draw` flag is TRACER selection only —
//     sfx plays EVERY row (the real fire cadence, see bullets.js);
//   - utility cues are the landmark rows' DETONATIONS (grenadeCues),
//     their THROWS (throwCues — the `${weapon} throw` manifest groups)
//     and their BOUNCES (bounceCues — the `${weapon} bounce` groups,
//     bucket 'utility'), the FIRE CUES (fireCues — the smoke⇄fire
//     extinguish / air-burst failure / fire fade rows,
//     models.EventExtinguish … EventFadeOut, at the
//     demo-recorded tick, unconditionally — no smoke/fire-state gating,
//     bucket 'utility'), knife cues are their damage rows — all in
//     (prevTick, curTick] and all freeze-gated at cue-build time
//     (rounds.js inFreezeTime — the game forbids firing/utility during
//     freeze);
//   - headshot kill cues (headshotKillCues) play in (prevTick, curTick]
//     on the GUNS channel for a LETHAL headshot only: the Replay stamps
//     `victimHelmet` (true/false/null) onto every kill row from the
//     sidecar state stream BEFORE normalizeEvent (slotAliveHelmetAt
//     builds the stamp — see the builder below), and this engine cues
//     "Headshot dink" (helmet) or "Headshot bare" (no helmet) — a
//     non-lethal headshot, a non-headshot kill, a knife kill and an
//     UNKNOWN helmet state (no stream, no slot, no alive sample) all
//     make NO cue (silence, never a guess). Freeze-gated like every
//     damage-adjacent cue AND counted-round-gated (only a round the
//     lookup KNOWS as counted cues — rounds.js isCounted, the
//     roundEndCues shape), both at cue-build time;
//   - the PLAYER sounds (footstepCues — footsteps/lands/jumps/fall
//     damage off the sound_events rows the Replay pushed through
//     setSoundEvents, gated against the manifest's own group keys) play
//     in the same window on the FOOTSTEPS bus — no freeze gate (players
//     move during freeze), and no cue at all for a match whose
//     GetSoundEventPresence total was 0;
//   - the plant/defuse ATTEMPT cues (bombActionCues — bomb.js
//     ACTION_KINDS → THREE of the manifest's four lifecycle groups)
//     play in (prevTick, curTick] on the C4 bus; the abort rows are
//     silent and so is the plant-COMPLETE row (the "C4 plant complete"
//     device sound's playback is removed — owner instruction
//     2026-11-09; the announcer `bombpl` line still fires from that
//     same row);
//   - the ANNOUNCER voice lines (roundEndCues + bombAnnouncerCues +
//     matchPointCues — ctwin/terwin/rounddraw from the round_end rows
//     joined to GetRounds' winner/reason, bombpl/bombdef from the
//     canonical plant/defuse rows, matchpoint at a MATCH-POINT round's
//     freeze start derived from the scoreline) play in the same window
//     on the announcer bus, ordered by announcerOrder (a defuse line
//     precedes the round-win line when both land in one window: the win
//     line waits for the defuse line's own DURATION plus
//     ANNOUNCER_SEQUENCE_GAP_S — computed at play time in
//     playAnnouncerInRange, with ANNOUNCER_ORDER_DELAY_S as the fallback
//     when the buffer is not decoded);
//   - DELIBERATE EXCEPTION #2 (after matchPointCues' missing freeze
//     gate): the match-point stinger also fires when a FORWARD jump
//     (skip_freeze crossing the freeze in one step, a scrub) lands
//     across the round's freeze start — see onEngineChange's jump path.
//     Ordinary playback and ordinary crossings are untouched; the jump
//     path is guarded by a persistent once-per-cue-tick set so repeated
//     scrubs cannot machine-gun the 4.1 s stinger;
//   - decoy noise cues are the decoy PLAN's fake shots (setDecoyPlan —
//     lib/replay/decoy.js), played on the GUNS channel with the mimic
//     weapon's own samples (see decoyCues);
//   - the planted C4's BEEP is the one sound that is SCHEDULED AHEAD
//     instead of played on arrival: demos carry no per-beep event, so
//     updateC4Beeps walks c4BeepTicks' synthesized cadence against an
//     AudioContext anchor (the voice engine's lookahead pattern —
//     lib/replay/audio.js), picks each sample deterministically by
//     site, re-seeds on a seek/loop wrap (cueGapJump — a scrub never
//     fast-forwards through missed beeps) and stops while paused or
//     once the bomb is defused, detonated or the next round starts
//     (bombEndTick);
//   - a seek / loop wrap / paused scrub advances the compare point
//     WITHOUT playing (cueGapJump — the renderer's fireJump idea), so
//     scrubbing never machine-guns the cues it crossed — except the
//     match-point stinger, which plays across a forward jump (the
//     deliberate exception above), and except a queued announcer line
//     whose delay the jump cancels (cancelQueuedAnnouncer).
//
// Pure cue-selection math is exported and unit-tested by
// frontend/src/lib/sfx.test.js.

import { errText } from '../services.js';
import { inFreezeTime, isCounted, roundsByNumber } from '../rounds.js';
import { DETONATION_BUCKETS } from './landmarks.js';
import { bombEndTick, ACTION_KINDS } from './bomb.js';
import { GST_AUDIO_HINT } from './audio.js';
// THE resume retry (gesture listeners + the RESUME_MS race) — shared
// with replay/audio.js; see audioresume.js's header.
import { createResumeRetry } from './audioresume.js';
import { frameProbe, probeTimed } from './frameprobe.js';
import { loadSoundManifest } from './soundmanifest.js';
import { soundBank, manifestSoundUrls } from './soundbank.js';
import { soundHeard } from './soundpulse.js';
import {
  SPATIAL_CONSTANTS,
  SPATIAL_MODE,
  BOMB_SONG_BUCKET,
  UNITY,
  attenuationAt,
  isDiegeticBucket,
  normalizeSpatialMode,
  rhoFor,
} from './spatialgain.js';

// The sound-manifest memo lives in soundmanifest.js; re-exported so existing
// importers keep their path.
export { loadSoundManifest, normalizeSoundManifest, resetSoundManifest } from './soundmanifest.js';

// Default fader level for the five 0.8-default categories — the kvstore
// prefs voice_volume/guns_volume/utility_volume/c4_volume/announcer_volume
// (prefs.go) override
// it; the Settings tab imports this so both surfaces share one default.
// The FOOTSTEPS fader is deliberately NOT one of them: its default is
// FOOTSTEPS_VOL_DEFAULT below (0.8 = 80 %), read with
// prefVolume(v, FOOTSTEPS_VOL_DEFAULT) at both surfaces. Footsteps are
// muted by the SESSION mute instead of by the fader (the engine's
// stepMuted ships true — owner instruction 2026-11-10), so an untouched
// slider reads 80 % and the user only has to unmute to hear them.
export const AUDIO_VOL_DEFAULT = 0.8;
// Level default 0.8 (80 %) — owner instruction 2026-11-12: "bring it
// inline with the others, so default 100 → 80" (footsteps was the ONE
// fader defaulting to 1; voice/guns/utility/C4/announcer all default to
// AUDIO_VOL_DEFAULT). The footsteps fader is still the only one carrying
// a separate constant, because it is still the only one MUTED by
// default: the 2026-11-10 session-mute ruling stands — the fader carries
// the level, the session mute (stepMuted / the popover's toggle) carries
// the silence. Still NO pref-key migration: a saved footsteps_volume
// keeps winning over this fallback; only the fallback constant changed.
export const FOOTSTEPS_VOL_DEFAULT = 0.8;

// Internal mix calibration — GUNS_GAIN_SCALE / UTILITY_GAIN_SCALE /
// C4_GAIN_SCALE / ANNOUNCER_GAIN_SCALE / STEP_GAIN_SCALE are applied to
// the fader level in
// applyGains(), so a user-facing 80% still READS 80% (AUDIO_VOL_DEFAULT,
// the sliders, prefs.go and Settings are all untouched): the reduction
// lives inside the mixer, invisible to the fader. The numbers exist
// because this is a relative-mix decision, not a default change: the raw
// extracted samples
// play far hotter than the voice/announcer bus, so the gun and utility
// buses each run at 1/12 of their fader level (spec 2026-11-08: "halve
// internal gain on guns/util one more time (should go to 1/12)" — two
// halvings of the previous 1/3, which was itself the original × 2/3 cut
// halved once for utility, spec 2026-11-07; the slider/pref/default stay
// untouched). C4 follows the same owner instruction one notch: it took
// the explosion over from the utility bus at × 1/3 (deliberately NOT
// following utility down to 1/12 — its level must not move with that
// retune, and the beeps are simply quieter samples than a grenade), and
// the 2026-11-09 instruction halved it again to × 1/6. The ANNOUNCER bus
// was added UNSCALED (its gain WAS the fader value, like the voice
// master) and the SAME 2026-11-09 instruction halves it to × 1/2 — it
// carries the game's own announcer VO, so it sits near the voice level,
// not at the 1/12 the raw weapon/utility samples run at. Voice (the
// separate voice engine, audio.js) is deliberately NOT scaled: its
// master gain stays exactly the fader value. Retune the balance here,
// never by moving the pref default.
export const GUNS_GAIN_SCALE = 1 / 12;
export const UTILITY_GAIN_SCALE = 1 / 12;
// Owner instruction 2026-11-09: HALVE the internal gain of the C4 and
// ANNOUNCER buses (1/3 → 1/6, unscaled ×1 → ×1/2).
export const C4_GAIN_SCALE = 1 / 6;
export const ANNOUNCER_GAIN_SCALE = 1 / 2;
// Owner instruction 2026-11-10: the FOOTSTEPS bus — the 5th gain,
// carrying the player-sound rows (footsteps / lands / jumps / fall
// damage) — runs at × 1/3. These are raw extracted game samples (the
// hot 1/12 family), but they sit under the mix as texture; and the bus
// ships MUTED anyway (stepMuted defaults true — the session mute, not a
// 0 fader), so the scale only shows once the user unmutes it.
export const STEP_GAIN_SCALE = 1 / 3;
// The DROPS bus (item landings — itemLandCues). Muted by default like the
// footsteps bus; the scale is a provisional mix value, tuned by ear.
export const DROPS_GAIN_SCALE = 1 / 9;

// Live-source cap: a new AudioBufferSourceNode per play IS the Web Audio
// contract for unlimited simultaneous instances of one buffer, but a
// pathological burst (8× through a full magazine) still gets a ceiling —
// when over the cap the OLDEST still-playing source is stopped rather
// than refusing the newest cue.
const LIVE_CAP = 32;
// A browser without a user gesture may keep ctx.resume()'s promise
// pending forever; the RESUME_MS race that concludes "still suspended"
// lives in audioresume.js (THE resume-retry home, shared with audio.js).
// C4 beep scheduler constants — the voice engine's lookahead scale
// (audio.js LOOKAHEAD / DRIFT_S): beeps are queued this far ahead of
// the replay clock against an anchor, and the anchor is rebuilt when the
// replay and the AudioContext clocks disagree by more than the drift
// threshold (replay seconds).
const BEEP_LOOKAHEAD = 1.5; // wall seconds of queued beeps
const BEEP_DRIFT_S = 0.05; // re-anchor threshold, replay seconds
// Fan-out ceiling for the QUEUED-beep track — a whole 40 s fuse is ~110
// beeps, so this never trips in practice, and it must not: the cap drops
// the OLDEST entry, which for a queue is the beep due NEXT (at 4×/8× the
// lookahead legitimately holds dozens of them).
const BEEP_TRACK_CAP = 256;
// The bomb-countdown song (manifest group "bomb ten seconds", the CS2
// default music kit's bombtenseccount). It is queued to END on the blast
// tick: its window opens `duration` replay-seconds before the fuse ends
// (the decoded buffer's length) and plays until the bomb stops ticking
// (defuse, round end or blast). BOMB_SONG_FALLBACK_S is the measured
// length (12.0 s, 2026-12-09), used only until the buffer is decoded.
// It rides the C4 bus through its own node at BOMB_SONG_GAIN, so the
// C4 fader/mute still govern it and the song sits as a bed under the
// beeps and the blast (a judgment call, not measured).
export const BOMB_SONG_GROUP = 'bomb ten seconds';
export const BOMB_SONG_FALLBACK_S = 12;
export const BOMB_SONG_GAIN = 0.5;

// The planted C4's ENDING sounds (owner, 2026-12-28): the rising whine
// (C4.ExplodeTriggerTrip, sounds/items/nvg_on, 1.76 s, event volume 1.0)
// that leads into the rapid beeps (C4.ExplodeWarning, sounds/ui/arm_bomb,
// 1.24 s, 12 fast beeps in the first 1.03 s, event volume 0.8). The game
// client plays both; demos carry neither. PLACEMENT IS NOT FROM THE GAME:
// the warning's beeps start C4_WARN_LEAD_S before the blast, which is the
// 40 s timer's zero (the blast lands 1 s after it in every golden demo,
// so the lead is inferred from the file's length, not measured), and the
// whine starts C4_WHINE_LEAD_S before the blast (2.0 s, from the owner's
// description of the sound leading into the beeps). Both leads are
// measured back from the blast tick (the bomb_explode row, else the timer).
// Each cue is ONE file on the C4 bus, positioned at the bomb like the
// beeps; the event volumes are the internal gains (the beeps are the
// reference at 1.0). Missing files: silence.
export const C4_WHINE_LEAD_S = 2.0;
export const C4_WARN_LEAD_S = 1.0;
export const C4_WHINE_GROUP = 'C4 explode whine';
export const C4_WARN_GROUP = 'C4 explode warning';
export const C4_WHINE_LEVEL = 1.0;
export const C4_WARN_LEVEL = 0.8;
// The two ending cues, in play order — the live scheduler and the offline
// mixer both read this list, so the pair cannot drift apart.
export const C4_ENDING_SLOTS = Object.freeze([
  Object.freeze({ key: 'whine', group: C4_WHINE_GROUP, lead: C4_WHINE_LEAD_S, level: C4_WHINE_LEVEL }),
  Object.freeze({ key: 'warn', group: C4_WARN_GROUP, lead: C4_WARN_LEAD_S, level: C4_WARN_LEVEL }),
]);

// SOUND_DETONATION_BUCKETS — the drawable grenade buckets that MAKE a
// detonation sound: every bucket landmarks.js DETONATION_BUCKETS can
// produce. It used to exclude 'decoy' (CS2 ships no decoy detonation
// sound — see mappack soundTable); the 'decoy' bucket no longer EXISTS:
// a decoy detonation buckets 'he' (landmarks.detonationStyle — the game
// plays BaseGrenade.Explode, the HE files) and grenadeCues remaps the
// cue name to "HE Grenade", so the exclusion died with the bucket. Kept
// as the named contract the cue gate reads.
export const SOUND_DETONATION_BUCKETS = DETONATION_BUCKETS;

// SFX_CUE_KINDS — every landmark EVENT kind the cue builders below read
// out of the WORLD rows (the draw feed Replay pushes through
// setLandmarks): the AUDIO half of the draw set, named so the world
// contract can pin it (src/lib/replay-world-contract.test.js asserts
// SFX_CUE_KINDS ⊆ DRAW_KINDS). The tie matters both ways: a cue kind
// outside the draw set would be fed rows the fetch never returns (dead
// silence), and a draw kind dropped from the draw set would silently
// kill its cue. The sound_events kinds (step/jump/land/fall) are NOT
// here — they come from the sounds stream, not the landmark rows.
export const SFX_CUE_KINDS = [
  'kill', // headshotKillCues (the dink/bare pair)
  'damage', // knifeCues
  'grenade_throw', // throwCues
  'grenade', // grenadeCues (detonation) + bombActionCues (plant/defuse begin+complete)
  'grenade_bounce', // bounceCues
  'item_land', // itemLandCues (the drops bus: weapon/util/kit impacts on the world)
  // The three FIRE-CUE kinds (fireCues below — models.EventExtinguish …
  // EventFadeOut): audio-only cue rows the owner ruled not feed-visible
  // (2026-11-12), fetched through DRAW_KINDS so this engine sees them.
  'extinguish', // smoke⇄fire suppression cue (Molotov.Extinguish)
  'start_failed', // the AIR-BURST failure cue (owner ruling 2026-11-12)
  'fade_out', // the fire fading out (Inferno.FadeOut)
  'bomb_explode', // grenadeCues (the C4 explosion)
  'bomb_plant', // bombAnnouncerCues + c4BeepRows (bucket 'plant')
  'bomb_plant_begin', // bombActionCues (plant start)
  'bomb_defuse', // bombAnnouncerCues + bombActionCues (defuse complete) + c4BeepRows (bucket 'defuse')
  'bomb_defuse_start', // bombActionCues (defuse start)
  'round_end', // roundEndCues (the win is an event, never a bomb cut)
  'round_start', // matchPointCues + c4BeepRows (bucket 'start')
];

// prefVolume coerces a kvstore read into a 0..1 fader level: the store
// round-trips JSON (an unset key arrives as null), so anything missing,
// non-numeric or out of range falls back to the default — a corrupt pref
// must never bind a 0-fader slider. Shared by Replay's volume popover and
// Settings' Audio & voice section (one coercion, both surfaces).
export function prefVolume(v, def = AUDIO_VOL_DEFAULT) {
  if (v == null || v === '') return def;
  const n = Number(v);
  return Number.isFinite(n) && n >= 0 && n <= 1 ? n : def;
}

// The saved starting mutes (Settings > Audio & voice): every replay opens with these. Keyed like
// the volume faders; the kvstore keys are mute_voice, mute_guns, ... (prefs.go). Footsteps ship
// muted, as they always have. A stored value that is not a boolean means the default.
export const MUTE_PREFS = {
  voice: 'mute_voice',
  guns: 'mute_guns',
  utility: 'mute_utility',
  c4: 'mute_c4',
  announcer: 'mute_announcer',
  footsteps: 'mute_footsteps',
  drops: 'mute_drops',
};
export const MUTE_DEFAULTS = {
  voice: false,
  guns: false,
  utility: false,
  c4: false,
  announcer: false,
  footsteps: true,
  drops: true,
};

// prefMute reads one saved mute: a boolean is used as stored, anything else is the bucket's default.
// Spatial audio mode (frontend-owned kvstore key). Attenuated is the default. Only a stored string
// counts as a value: anything else (null, undefined, a number, a boolean, an object) is unset and
// reads as Attenuated. The Wails transport returns {} for a nil Go value (a missing key), so an
// object must not fall through to normalizeSpatialMode, which would read it as Off.
export const SPATIAL_PREF = 'spatial_audio';
export function prefSpatial(v) {
  if (typeof v !== 'string') return SPATIAL_MODE.ATTENUATED;
  return normalizeSpatialMode(v);
}

export function prefMute(v, bucket) {
  return typeof v === 'boolean' ? v : MUTE_DEFAULTS[bucket];
}

// cuePosOf — a landmark/bomb row's world position as {x, y[, z]}, or null when
// the row has no usable x/y. z is left out when absent so the renderer's default
// panel claims the point (the projection's own rule, never guessed here).
export function cuePosOf(row) {
  if (!row || !Number.isFinite(row.x) || !Number.isFinite(row.y)) return null;
  const p = { x: row.x, y: row.y };
  if (Number.isFinite(row.z)) p.z = row.z;
  return p;
}

// withPos — attach the row's position to a cue object when it has one.
function withPos(cue, row) {
  const p = cuePosOf(row);
  if (p) cue.pos = p;
  // The maker (grenade rows carry the thrower as their attacker): the sound
  // pulse reads it. Absent on the world's own cues (the bomb).
  if (row && row.steamId) cue.steamId = String(row.steamId);
  return cue;
}

// makerCues — the cues with a maker behind them, in tick order. A player
// maker: the footstep and landing rows (steamId), the grenade detonation and
// throw cues that carry their thrower's steamId. A TEAM maker: the plant
// sounds (C4 plant start, made by T) and the defuse sounds (C4 defuse start
// and complete, made by CT), each at the bomb's position (maker 'T' | 'CT').
// The bomb's own sounds (beeps, whine, warning, blast) are not in any of
// these lists, so they never pulse. The sound pulse reads this one list live
// and in the export, so the two cannot disagree on who made a sound. Pure.
const TEAM_MAKER_OF_ACTION = { 'C4 plant start': 'T', 'C4 defuse start': 'CT', 'C4 defuse complete': 'CT' };
export function makerCues({ stepCues = [], utilCues = [], throwHits = [], actionCues = [] } = {}) {
  const out = [];
  for (const c of stepCues) if (c && c.steamId) out.push(c);
  for (const c of utilCues) if (c && c.steamId) out.push(c);
  for (const c of throwHits) if (c && c.steamId) out.push(c);
  for (const c of actionCues) {
    const maker = c && TEAM_MAKER_OF_ACTION[c.name];
    if (maker) out.push({ tick: c.tick, name: c.name, bucket: 'c4', pos: c.pos || null, maker });
  }
  return out.sort((a, b) => a.tick - b.tick);
}

// grenadeCues — landmark rows → the tick-sorted detonation cue list
// [{tick, name, bucket}]. Accepts the Replay's drawNorm rows
// (pre-bucketed by landmarks.js normalizeEvent — no second
// classification here):
//   kind 'grenade'      → the detonation bucket decides; any non-
//                         detonation bucket is skipped;
//   kind 'bomb_explode' → the C4 explosion — the ONE explosive
//                         detonation the replay renders; its manifest
//                         key ("C4") comes from the kind. It cues on the C4
//                         BUS (bucket 'c4' — the bomb's own fader/mute,
//                         sfx.js applyGains), every other detonation on
//                         'utility'.
// THROWS, equips and plants make NO detonation cue (throws have their
// own cue list — throwCues below), and a cue whose tick sits in a
// round's FREEZE time is dropped (rounds.js inFreezeTime — the freeze
// gate; `rounds` is the GetRounds rows, absent → nothing is gated).
// DECOY REMAP: a decoy detonation row (bucket 'he', weapon "Decoy
// Grenade") cues "HE Grenade" — the domain fact (spec research
// 2026-11-07, verified 5/5 demos) is that the exploding decoy plays
// BaseGrenade.Explode = the HE files, and CS2.md "Sound assets" records
// that the decoy has no detonation sound of its own; the manifest has no
// "Decoy Grenade" key, so without the remap the cue would play nothing.
// The remap happens AFTER the dedupe so an HE and a decoy detonating on
// the same tick still make two sounds (they are two grenades).
// DEDUPE by (tick, weapon): CS2.md documents that demoinfocs v6 dispatches
// events.FlashExplode TWICE (the game event AND the projectile's
// entity on-destroy) — 182 grenade rows at 91 distinct ticks in the
// golden demo — so without the dedupe every flashbang plays twice.
// Pure — unit-tested by src/lib/sfx.test.js.
export function grenadeCues(rows, rounds) {
  const seen = new Set();
  const out = [];
  // The bomb_explode row's own x/y/z can be null (the import passes the
  // bomb entity's position only when it is known) — fall back to the
  // round's bomb_plant position so the C4 boom always has a place to
  // fade from. Nearest plant at/before the explosion of the same round.
  const plants = (rows || []).filter((r) => r && r.kind === 'bomb_plant' && cuePosOf(r) && Number.isFinite(r.tick));
  const plantPosFor = (row) => {
    let best = null;
    for (const p of plants) {
      if (p.round !== row.round || p.tick > row.tick) continue;
      if (!best || p.tick > best.tick) best = p;
    }
    return best ? cuePosOf(best) : null;
  };
  for (const row of rows || []) {
    if (!row || !Number.isFinite(row.tick)) continue;
    const kind = String(row.kind || '');
    if (kind === 'grenade') {
      if (!SOUND_DETONATION_BUCKETS.includes(String(row.bucket || ''))) continue;
    } else if (kind !== 'bomb_explode') {
      continue; // equips, throws, kills, … make no detonation sound
    }
    // The canonical key the manifest uses: the grenade's weapon for a
    // detonation. The C4 explosion keys on its KIND (bomb_explode → "C4",
    // the manifest's C4 boom); the import stores no weapon for it.
    const weapon = kind === 'bomb_explode'
      ? 'C4'
      : row.weapon == null || row.weapon === '' ? null : String(row.weapon);
    if (!weapon) continue;
    if (inFreezeTime(rounds, row.tick)) continue;
    const key = `${row.tick}|${weapon}`;
    if (seen.has(key)) continue;
    seen.add(key);
    const cue = {
      tick: row.tick,
      name: weapon === 'Decoy Grenade' ? 'HE Grenade' : weapon,
      // The bus the cue rides: only the C4 explosion leaves utility.
      bucket: kind === 'bomb_explode' ? 'c4' : 'utility',
    };
    const pos = cuePosOf(row) || (kind === 'bomb_explode' ? plantPosFor(row) : null);
    if (pos) cue.pos = pos;
    // The thrower (a grenade row's attacker): the sound pulse's maker. The C4 has none.
    if (kind === 'grenade' && row.steamId) cue.steamId = String(row.steamId);
    out.push(cue);
  }
  out.sort((a, b) => a.tick - b.tick);
  return out;
}

// throwCues — the utility THROW cue list: grenade_throw rows →
// [{tick, name: `<weapon> throw`}] in tick order. The manifest carries
// one flat `<name> throw` group per grenade (mappack soundTable — the
// per-grenade throw soundevents' files), so the cue key is built the
// same way here: the row's canonical weapon + " throw", never an
// invented name (a row without a weapon makes nothing). Equip-shaped or
// detonation-shaped rows make NOTHING from this list — only kind
// 'grenade_throw' qualifies. Freeze-gated with the same rule as
// grenadeCues (rounds.js inFreezeTime — the game forbids throwing
// during freeze; belt and braces for a mis-stamped row), deduped by
// (tick, name) like every other cue list (double dispatch — CS2.md).
// Pure — unit-tested by src/lib/sfx.test.js.
export function throwCues(rows, rounds) {
  const seen = new Set();
  const out = [];
  for (const row of rows || []) {
    if (!row || !Number.isFinite(row.tick)) continue;
    if (String(row.kind || '') !== 'grenade_throw') continue;
    const weapon = row.weapon == null || row.weapon === '' ? null : String(row.weapon);
    if (!weapon) continue;
    if (inFreezeTime(rounds, row.tick)) continue;
    const name = `${weapon} throw`;
    const key = `${row.tick}|${name}`;
    if (seen.has(key)) continue;
    seen.add(key);
    out.push(withPos({ tick: row.tick, name }, row));
  }
  out.sort((a, b) => a.tick - b.tick);
  return out;
}

// BOUNCE_GROUPS — the FIVE manifest groups a grenade bounce can cue
// (internal/mappack/sounds.go's grenade BOUNCE entries — read-only, the
// exact keys the extracted manifest carries: each is the bounce
// soundevent's own file set). A bounce row's weapon is the canonical
// equipment name extract stored from the soundevent (grenadeBounceDefs),
// so the cue key is `<weapon> bounce` — and a weapon whose group is NOT
// in this set makes NOTHING: a DECOY has no bounce soundevent at all
// (there is no decoy bounce — extract/sos.go), and an unknown weapon is
// never substituted with another grenade's sample. Silence, not a guess.
const BOUNCE_GROUPS = new Set([
  'HE Grenade bounce',
  'Flashbang bounce',
  'Smoke Grenade bounce',
  'Molotov bounce',
  'Incendiary Grenade bounce',
]);

// bounceCues — the grenade BOUNCE cue list: grenade_bounce rows →
// [{tick, name: `<weapon> bounce`, bucket:'utility'}] in tick order. The
// bounce rides the UTILITY channel (it is utility audio, exactly like the
// throw and detonation cues beside it) and is played through the SAME
// path (rebuildCues merges it into the util list; playUtilInRange plays
// it). Freeze-gated with the same rule as throwCues (rounds.js
// inFreezeTime — a bounce inside freeze time would be a mis-stamped row),
// deduped by (tick, name) like every other cue list (the extractor
// already dedupes per (entity, tick, name) — two grenades bouncing on
// one tick stay two cues, one per weapon). Pure — unit-tested by
// src/lib/sfx.test.js.
export function bounceCues(rows, rounds) {
  const seen = new Set();
  const out = [];
  for (const row of rows || []) {
    if (!row || !Number.isFinite(row.tick)) continue;
    if (String(row.kind || '') !== 'grenade_bounce') continue;
    const weapon = row.weapon == null || row.weapon === '' ? null : String(row.weapon);
    if (!weapon) continue;
    if (inFreezeTime(rounds, row.tick)) continue;
    const name = `${weapon} bounce`;
    if (!BOUNCE_GROUPS.has(name)) continue; // decoy/unknown weapon → silence
    const key = `${row.tick}|${name}`;
    if (seen.has(key)) continue;
    seen.add(key);
    out.push(withPos({ tick: row.tick, name, bucket: 'utility' }, row));
  }
  out.sort((a, b) => a.tick - b.tick);
  return out;
}

// --- fire cues (smoke ⇄ fire interactions / detonation / fade) ---------------

// FIRE_CUE_GROUPS — the manifest groups the fire-cue kinds address
// (internal/mappack/sounds.go soundTable — read-only, the exact keys the
// extracted manifest carries): the NADE-NEUTRAL cues (the install has ONE
// extinguish sound and ONE fade sound — no Incendiary variant — so the
// kind alone picks the group) and the per-nade cue (the air-burst files
// differ per nade; the row's weapon — spelled by the soundevent name at
// extract time, sos.go fireCueDefs — picks between them). An
// unknown/missing weapon makes NO cue: silence, never a substitute
// (the BOUNCE_GROUPS rule).
const FIRE_CUE_NAMES = {
  extinguish: 'Fire extinguish',
  fade_out: 'Fire fade out',
};
const FIRE_NADE_CUE_GROUPS = {
  start_failed: new Map([
    ['Molotov', 'Molotov start failed'],
    ['Incendiary Grenade', 'Incendiary Grenade start failed'],
  ]),
};

// fireCues — the FIRE-CUE list: models.EventExtinguish … EventFadeOut
// rows → [{tick, name, bucket:'utility'}] in tick order, the cue at the
// demo-recorded SOS tick. The cue fires UNCONDITIONALLY — no
// smoke/fire-state gating: the demo recorded this sound at this tick, so
// the replay plays it (the owner's fidelity rule; the pool shows every
// scenario: smoke kills a burning fire, a firebomb lands in smoke and
// never ignites, an air-burst, a fire burning out).
// Freeze-gated with the SAME rule as grenadeCues/throwCues/bounceCues
// (rounds.js inFreezeTime — the existing convention, not a new one: fires
// are cleared at the round boundary, so a cue tick inside freeze would be
// a mis-stamped row; belt and braces for one, and the gate FAILS OPEN
// when no rounds are pushed, exactly like its siblings). DE-duped by
// (tick, name) like every other cue list — the extractor already dedupes
// per (entity, tick, name), and two same-named cues on one tick are one
// sound; the extinguish + fade PAIR carries different names, so BOTH
// play (they co-fire from the same source at 59/66 pool extinguish
// cues). Rides the UTILITY channel (bucket 'utility') through
// rebuildCues' utilCues merge → playUtilInRange → setMuted('utility') /
// setUtilityVolume, the same fader/mute as the detonation cues beside it.
// Pure — unit-tested by src/lib/sfx.test.js.
export function fireCues(rows, rounds) {
  const seen = new Set();
  const out = [];
  for (const row of rows || []) {
    if (!row || !Number.isFinite(row.tick)) continue;
    const kind = String(row.kind || '');
    let name = FIRE_CUE_NAMES[kind];
    if (!name) {
      const byNade = FIRE_NADE_CUE_GROUPS[kind];
      if (byNade) {
        const weapon = row.weapon == null || row.weapon === '' ? null : String(row.weapon);
        if (!weapon) continue; // no weapon on the row → no cue, never invented
        name = byNade.get(weapon);
        if (!name) continue; // unknown nade → silence (the BOUNCE_GROUPS rule)
      }
    }
    if (!name) continue; // not a fire-cue kind
    if (inFreezeTime(rounds, row.tick)) continue;
    const key = `${row.tick}|${name}`;
    if (seen.has(key)) continue;
    seen.add(key);
    out.push(withPos({ tick: row.tick, name, bucket: 'utility' }, row));
  }
  out.sort((a, b) => a.tick - b.tick);
  return out;
}

// --- player sounds (footsteps / lands / jumps / fall damage) ----------------
// The sound_events rows (models.SoundEvent — kind, material, teamPrefix,
// sosName) → [{tick, name, bucket:'footsteps'}]. CS2 spells the SURFACE
// into the SOS name (CS2.md "SOS sound events…"), so the row's
// kind/material/teamPrefix decide the manifest group — and the group must
// EXIST in the extracted manifest: resolution is gated against the real
// soundTable player-sound keys (internal/mappack/sounds.go), so an
// unmapped material, a `Silent` one, or a kind we do not model makes
// NOTHING. Never substitute another surface's sample.

// STEP_FAMILY_ALIASES — materials whose install FILE FAMILY is not the
// mechanical lowercase of their name (the `step <family>` groups are file
// families: sounds/player/footsteps/<family>_NN.vsnd_c, probed read-only
// from the local install; the row's material is the game's surface
// token). Keyed by the LOWERCASED material; only name-evidenced decisions:
//   concrete / wetconcrete → concrete_ct (the install's ONLY concrete
//     step set — the spec's "concrete variants → step concrete_ct")
//   chainlink → metal_chainlink (the same words; the family carries the
//     metal_ prefix — ChainLink.BulletImpact plays metal_chainlink_*)
//   solidmetal → metal_solid (the only solid-metal family)
//   metalrailing → metal_railing_a (the only railing family)
//   woodladder → ladder_wood (the only wooden-ladder family)
//   wade → water_wade (Player.Wade plays water_wade_*; the material comes
//     from the game's lowercase ct_wade.StepLeft)
// Everything else resolves mechanically (camelCase → snake_case, lower)
// and is then gated against the manifest keys — a family that is not
// extracted (Cardboard, Drywall, Foliage, Water, WetMud/WetTile/Wet_Sand,
// Plastic_Box/autoCover/milkCrate, MetalBarrel/Vehicle, Ceiling_Tile,
// GlassBottle, Default, Flesh/PlayerFlesh, Grenade, Weapon, Slime,
// SlipperySlime, WoodBox/Crate/Panel/Solid/Basket …) is a reported GAP:
// silence, never a wrong surface.
const STEP_FAMILY_ALIASES = new Map([
  ['concrete', 'concrete_ct'],
  ['wetconcrete', 'concrete_ct'],
  ['chainlink', 'metal_chainlink'],
  ['solidmetal', 'metal_solid'],
  ['metalrailing', 'metal_railing_a'],
  ['woodladder', 'ladder_wood'],
  ['wade', 'water_wade'],
]);

// stepFamily — the material → install file-family token ('' = no family,
// so no group). `Silent` resolves to '' ON PURPOSE: CT_Silent/T_Silent
// have no extracted group (the silent materials play nothing —
// internal/mappack/sounds.go) and their rows must stay silent.
function stepFamily(material) {
  const m = String(material || '').trim();
  if (!m) return '';
  const lower = m.toLowerCase();
  if (lower === 'silent') return '';
  const alias = STEP_FAMILY_ALIASES.get(lower);
  if (alias) return alias;
  return m.replace(/([a-z0-9])([A-Z])/g, '$1_$2').toLowerCase();
}

// keyHas — the manifest-key gate over a Set or an array (the engine
// passes a Set built from the loaded manifest; tests pass either).
function keyHas(keys, name) {
  if (!keys || !name) return false;
  if (typeof keys.has === 'function') return keys.has(name);
  return Array.isArray(keys) && keys.includes(name);
}

// footstepGroup — ONE sound_events row → its manifest group (or null =
// silence). Data-driven: the kind picks the family of rules, the row's
// own material/teamPrefix pick the group, and `keys` (the extracted
// manifest's player-sound keys) is what makes "unmapped → silence"
// literal.
//   kind 'fall'  → 'falldamage'            (Player.DamageFall*)
//   kind 'jump'  → 'gear CT'/'gear T' when the row carries a team prefix
//                   (Gear.JumpLand.CT/.T → suit_ct/suit_t), else 'jump'
//                   (Default.WalkJump → jump_launch)
//   kind 'land'  → the PER-MATERIAL land key when the manifest ships one
//                   (`land <family>` — only 'land concrete' exists today),
//                   else the ONE land family it ships: 'land concrete'
//                   (soundTable's land_concrete file — the game's
//                   Land.Thud landing thud). A material-less land row
//                   (Land.Thud / Default.Land) lands on that same family.
//   kind 'step'  → `step <family>` (gated against the keys by
//                   footstepCues — an unextracted family is silence)
//   anything else → null (never a guessed group)
// Pure — unit-tested by src/lib/sfx.test.js.
export function footstepGroup(ev, keys) {
  if (!ev) return null;
  const kind = String(ev.kind || '');
  if (kind === 'fall') return 'falldamage';
  if (kind === 'jump') {
    const team = String(ev.teamPrefix || '').toLowerCase();
    if (team === 'ct' || team === 't') return `gear ${team.toUpperCase()}`;
    return 'jump';
  }
  if (kind === 'land') {
    const fam = stepFamily(ev.material);
    const per = fam ? `land ${fam}` : '';
    if (per && keys && keyHas(keys, per)) return per;
    return 'land concrete';
  }
  if (kind === 'step') {
    const fam = stepFamily(ev.material);
    return fam ? `step ${fam}` : null;
  }
  return null;
}

// cueGroupOrder — the manifest groups the cue lists use, nearest the playhead
// first: a group whose first cue falls within CUE_PRIORITY_S of `fromTick` is
// tier 0, the rest tier 1, and each tier is ordered by its first cue tick.
// Pure (the bank's decode order); lists are arrays of {tick, name} cues.
export const CUE_PRIORITY_S = 10;
export function cueGroupOrder(lists, fromTick, tickRate) {
  const first = new Map();
  for (const list of lists) {
    for (const cue of list || []) {
      if (!cue || typeof cue.name !== 'string' || !Number.isFinite(cue.tick)) continue;
      const cur = first.get(cue.name);
      if (cur === undefined || cue.tick < cur) first.set(cue.name, cue.tick);
    }
  }
  const hi = fromTick + CUE_PRIORITY_S * tickRate;
  const rank = (t) => (t >= fromTick && t <= hi ? 0 : 1);
  return [...first]
    .sort((a, b) => rank(a[1]) - rank(b[1]) || a[1] - b[1])
    .map(([name]) => name);
}

// DROP_GROUPS — item-landing category (the row's weapon; extract/sos.go
// itemLandDefs) → the manifest group its impact sound plays. Category
// sounds, not materials: the game names the impact by item type, so the
// surface is not in the cue. C4 and Incendiary have NO group on purpose:
// their impact files are the rifle and incendiary-bounce files (one VPK
// path, one group — the table's no-collision rule), so they stay silent
// rather than borrow a sound. Pure.
export const DROP_GROUPS = Object.freeze({
  Rifle: 'Rifle drop',
  Pistol: 'Pistol drop',
  SMG: 'SMG drop',
  Shotgun: 'Shotgun drop',
  Sniper: 'Sniper drop',
  Heavy: 'Heavy drop',
  Flashbang: 'Flashbang drop',
  HEGrenade: 'HE Grenade drop',
  Molotov: 'Molotov drop',
  Defuser: 'Defuser drop',
});

// itemLandCues — item_land rows → [{tick, name, bucket:'drops', pos?}] in
// tick order. The landing is the world's (no player), so the cue carries the
// row's own position (withPos) and the DROPS bus is diegetic. No freeze gate:
// the owner's ruling is to play every landing. `keys` is the extracted
// manifest's group set: a group not in it is silence. Identical landings
// (tick, group, position) dedupe. Pure — unit-tested by src/lib/sfx.test.js.
export function itemLandCues(rows, keys) {
  const seen = new Set();
  const out = [];
  for (const row of rows || []) {
    if (!row || !Number.isFinite(row.tick)) continue;
    if (String(row.kind || '') !== 'item_land') continue;
    const cat = row.weapon == null ? '' : String(row.weapon);
    if (!Object.prototype.hasOwnProperty.call(DROP_GROUPS, cat)) continue;
    const name = DROP_GROUPS[cat];
    if (keys && !keyHas(keys, name)) continue;
    const key = `${row.tick}|${name}|${row.x}|${row.y}|${row.z}`;
    if (seen.has(key)) continue;
    seen.add(key);
    out.push(withPos({ tick: row.tick, name, bucket: 'drops' }, row));
  }
  out.sort((a, b) => a.tick - b.tick);
  return out;
}

// footstepCues — the player-sound cue list: sound_events rows →
// [{tick, name, bucket:'footsteps'}] in tick order, played on the
// FOOTSTEPS bus. `keys` is the extracted manifest's group set (the engine
// passes the one its preload proved non-empty): a resolved group that is
// NOT in it makes no cue — silence, never a substitute. Without keys (a
// manifest not loaded yet) the resolution stands on its own and the
// playback side's exact-name lookup still refuses an unknown group.
// Deduped by (tick, name) like every other cue list — two players
// stepping on the same surface in the same tick are ONE cue (the
// concurrency bound is the engine's LIVE_CAP). NO freeze gate: players
// move (and land) during freeze time, unlike utility/knife cues.
// Each cue carries the steamId of the player who made it (footstepCuePos
// resolves that player's position at the cue's tick).
// Pure — unit-tested by src/lib/sfx.test.js.
export function footstepCues(events, keys) {
  const seen = new Set();
  const out = [];
  for (const ev of events || []) {
    if (!ev || !Number.isFinite(ev.tick)) continue;
    const name = footstepGroup(ev, keys);
    if (!name) continue;
    if (keys && !keyHas(keys, name)) continue; // unextracted group → silence
    const key = `${ev.tick}|${name}`;
    if (seen.has(key)) continue;
    seen.add(key);
    out.push({ tick: ev.tick, name, bucket: 'footsteps', steamId: String(ev.steamId || '') });
  }
  out.sort((a, b) => a.tick - b.tick);
  return out;
}

// footstepCuePos — the world position a footstep fades by: the PLAYER who
// made it (owner ruling), read at the cue's tick through the renderer's
// read-only sample. The view supplies slotOf(steamId) (the sidecar slot
// table, meta.players) and frameOf(tick) (the replay's frame index); any
// missing link, an absent view, or a missing sample returns null — the
// cue then plays as inside the viewport (no attenuation). Pure.
export function footstepCuePos(view, cue) {
  if (!view || !cue || !view.slotOf || !view.frameOf || !view.playerPos) return null;
  const slot = view.slotOf(cue.steamId);
  if (!Number.isInteger(slot) || slot < 0) return null;
  const frame = view.frameOf(cue.tick);
  if (!Number.isInteger(frame) || frame < 0) return null;
  return view.playerPos(slot, frame) || null;
}

// knifeCues — the knife's ONLY sound source: DAMAGE rows (kind
// 'damage', weapon 'Knife') → [{tick, name:'Knife'}] in tick order.
// Swings and wall hits make no cue (they are not damage), and neither
// does a kill row on its own — the flesh-hit sound accompanies the
// DAMAGE the demo records for the hit (a backstab records damage too).
// The manifest's "Knife" group is the game's networked
// Weapon_Knife.Hit.*.Flesh set (internal/mappack/sounds.go), so a hit
// on an enemy plays the real hit sound and a swing plays nothing.
// Freeze-gated with the same rule as grenadeCues (rounds.js).
// Pure — unit-tested by src/lib/sfx.test.js.
export function knifeCues(rows, rounds) {
  const out = [];
  for (const row of rows || []) {
    if (!row || !Number.isFinite(row.tick)) continue;
    if (String(row.kind || '') !== 'damage') continue;
    if (String(row.weapon || '') !== 'Knife') continue;
    if (inFreezeTime(rounds, row.tick)) continue;
    out.push(withPos({ tick: row.tick, name: 'Knife' }, row));
  }
  out.sort((a, b) => a.tick - b.tick);
  return out;
}

// slotAliveHelmetAt — THE victim-helmet read behind headshotKillCues
// below: the slot's HELMET as of the last state record at/before
// `frame` at which the slot's hp was still > 0, or null when that is
// unknowable. The Replay calls it at its drawRows stamping join
// (Replay.svelte — the dropsBySeq template) with the victim's slot
// (meta.players) and the kill tick's frame (positions stream).
//
// Why not a plain stateAt(helmet, frame): on death the extractor
// samples the pawn AS-READ — hp 0, armor 0, helmet false — so a read AT
// the kill frame zeroes a helmeted victim's flag and would classify
// every dink as a bare-head kill (internal/sidecar state_test.go
// `deadSample` pins the death shape; this helper is the frontend's
// guard against it).
//
// How the walk works: hp and helmet are separate series, so the "last
// record where hp > 0" is found in the MERGE of the two — a
// helmet-ONLY record (e.g. the freeze-time helmet buy, whose hp never
// changed off the round seed) is a record too, and is often the LAST
// one before the killing blow (reading the helmet at the last HP record
// instead would miss it and report the pre-buy value). The walk steps
// backward over both series from `frame` and stops at the first merged
// frame whose standing hp > 0; the helmet there is `helmet.values[j]`
// directly — j is the last helmet record at/before `frame`, and no
// helmet record can sit between that frame and the merged frame (both
// are ≤ `frame`), which is exactly stateAt's answer without a second
// search. A slot/frame outside the index, an hp series with no sample
// at/before frame, or a helmet never recorded → null — unknown, never a
// guess.
// Placed HERE, beside its ONLY consumer (the stamp's shape and the cue
// predicate can never drift apart — the bomb.js ACTION_KINDS pattern),
// not in state.js. Pure — unit-tested by src/lib/sfx.test.js.
export function slotAliveHelmetAt(index, slot, frame) {
  if (!index || !index.slots || !Number.isFinite(frame)) return null;
  const s = index.slots[slot];
  if (!s) return null;
  const hp = s.hp || { frames: [], values: [] };
  const hel = s.helmet || { frames: [], values: [] };
  // lastLE — the last series index whose frame is ≤ frame (-1 = none),
  // the same binary search stateAt does.
  const lastLE = (frames) => {
    let lo = 0;
    let hi = frames.length - 1;
    let ans = -1;
    while (lo <= hi) {
      const mid = (lo + hi) >> 1;
      if (frames[mid] <= frame) {
        ans = mid;
        lo = mid + 1;
      } else {
        hi = mid - 1;
      }
    }
    return ans;
  };
  let i = lastLE(hp.frames);
  let j = lastLE(hel.frames);
  while (i >= 0) {
    const fHp = hp.frames[i];
    const fHel = j >= 0 ? hel.frames[j] : -Infinity;
    const f = fHp >= fHel ? fHp : fHel;
    // hp at the merged frame: the hp series is unchanged since its own
    // last record (i is that record), so hp.values[i] stands at f.
    if (hp.values[i] > 0) return j >= 0 ? hel.values[j] : null;
    // Dead at f (the death sample) — step back past whichever series
    // holds f, so a record-less frame gap cannot trap the walk.
    if (fHel === f && fHp === f) {
      i--;
      j--;
    } else if (fHp === f) {
      i--;
    } else {
      j--;
    }
  }
  return null; // no alive hp sample at/before frame — unknown
}

// headshotKillCues — the LETHAL-headshot cue list: kill rows →
// [{tick, name, bucket:'guns'}] in tick order, one of the two manifest
// groups the game's headshot impact plays (internal/mappack/sounds.go
// soundTable, event→file mapping probed with cs2find 2026-11-11):
//
//   victimHelmet === true  → 'Headshot dink'   (helmeted head — the
//                             metallic dink, headshot_armor_e1)
//   victimHelmet === false → 'Headshot bare'   (no helmet — the
//                             5-variant headshot_noarmor_01..05 set)
//   anything else          → NO cue (helmet unknown — silence, never
//                             a guess)
//
// `victimHelmet` is stamped onto the kill rows by the Replay BEFORE
// normalizeEvent (Replay.svelte's drawRows join — the dropsBySeq
// template), read from the sidecar state stream as of the victim's
// LAST record while hp > 0: the death sample zeroes hp and helmet
// AS-READ (internal/sidecar state_test.go deadSample pins it), so a
// read AT the kill frame would mis-classify every helmeted victim as
// bare. A row without the stamp (no state stream / no victim slot) is
// unknown → silent.
//
// Predicate gates, in order: kind 'kill' (a damage row or a grenade
// blast makes no headshot cue — the flag lives on player_death only),
// `headshot === true` STRICT (non-headshot kills and non-lethal hits
// are not this pair's business — the demo's headshot flag marks the
// hit, and a non-LETHAL headshot simply has no kill row), weapon
// NOT 'Knife' (knife kills already fire knifeCues' flesh hit, and the
// game's knife-vs-helmet behavior is unestablished — never double-cue,
// never guess), the freeze gate (knifeCues' rule — rounds.js
// inFreezeTime) and the counted gate (roundEndCues' rule: a round the
// lookup does not KNOW as counted makes nothing — knife/warmup rounds
// never cue). Deduped by (tick|name) like every other cue list (a
// dink and a bare-head kill can share a tick — a trade — and stay two
// cues; a duplicated dispatch collapses). Pure — unit-tested by
// src/lib/sfx.test.js.

export function headshotKillCues(rows, rounds) {
  const byNumber = roundsByNumber(rounds);
  const seen = new Set();
  const out = [];
  for (const row of rows || []) {
    if (!row || !Number.isFinite(row.tick)) continue;
    if (String(row.kind || '') !== 'kill') continue;
    if (row.headshot !== true) continue;
    if (String(row.weapon || '') === 'Knife') continue; // knife kills keep their own cue
    const helmet = row.victimHelmet;
    if (helmet !== true && helmet !== false) continue; // unknown → silence, never a guess
    const rnd = byNumber.get(row.round);
    if (!rnd || !isCounted(rnd)) continue; // unknown or knife/warmup round → silence
    if (inFreezeTime(rounds, row.tick)) continue;
    const name = helmet ? 'Headshot dink' : 'Headshot bare';
    const key = `${row.tick}|${name}`;
    if (seen.has(key)) continue;
    seen.add(key);
    out.push(withPos({ tick: row.tick, name, bucket: 'guns' }, row));
  }
  out.sort((a, b) => a.tick - b.tick);
  return out;
}

// bombActionCues — the plant/defuse ATTEMPT cue list: drawNorm rows →
// [{tick, name, bucket: 'c4'}] in tick order, one cue per lifecycle
// moment the game has a sound for AND spectra plays:
//
//   bomb_plant_begin  → 'C4 plant start'      (c4.initiate → c4_initiate)
//   bomb_defuse_start → 'C4 defuse start'     (c4.disarmstart → c4_disarmstart)
//   bomb_defuse       → 'C4 defuse complete'  (c4.disarmfinish → c4_disarmfinish)
//
// The plant-COMPLETE row (bomb_plant → 'C4 plant complete',
// c4.plant → c4_plant) deliberately makes NO cue: owner instruction
// 2026-11-09 removed the bomb-itself's plant sound from playback ("not
// the announcer 'bomb has been planted' sound — the sound of the bomb
// itself being planted"). The asset stays extracted and in the manifest
// (soundTable "C4 plant complete" — extraction stability wins), only
// the playback is gone, and the ANNOUNCER `bombpl` line still fires
// from that same row (bombAnnouncerCues below — a different list, a
// different bus).
// The kind → cue-name mapping comes from bomb.js ACTION_KINDS (THE
// lifecycle taxonomy the renderer's rings read too), so the arc and the
// sound can never disagree about which row is which; the manifest key
// each name builds is soundTable's (internal/mappack — those files are
// single-file groups, one cue each). The ABORT rows make NO cue:
// the game plays nothing when a plant/defuse is abandoned and spectra
// ships no cancel sound. Freeze-gated with the same rule as
// grenadeCues (a plant/defuse cannot begin inside freeze time — belt
// and braces for a mis-stamped row), deduped by (tick, name) like every
// other cue list. Pure — unit-tested by src/lib/sfx.test.js.
export function bombActionCues(rows, rounds) {
  const names = {
    [ACTION_KINDS.plant.begin]: 'C4 plant start',
    // [ACTION_KINDS.plant.complete] — 'C4 plant complete' is NOT played
    // (owner instruction 2026-11-09 — the removal lives HERE, in the one
    // cue builder, so no playback path can resurrect it).
    [ACTION_KINDS.defuse.begin]: 'C4 defuse start',
    [ACTION_KINDS.defuse.complete]: 'C4 defuse complete',
  };
  const seen = new Set();
  const out = [];
  for (const row of rows || []) {
    if (!row || !Number.isFinite(row.tick)) continue;
    const name = names[String(row.kind || '')];
    if (!name) continue;
    if (inFreezeTime(rounds, row.tick)) continue;
    const key = `${row.tick}|${name}`;
    if (seen.has(key)) continue;
    seen.add(key);
    out.push(withPos({ tick: row.tick, name, bucket: 'c4' }, row));
  }
  out.sort((a, b) => a.tick - b.tick);
  return out;
}

// --- announcer lines (ctwin / terwin / rounddraw / bombpl / bombdef) --------
// The five ANNOUNCER voice lines (owner-provided mapping 2026-11-09,
// NOT verified against primary sources — see internal/mappack/sounds.go
// soundTable for the asset paths). These are the game's round/bomb
// announcer VO, distinct from the C4 DEVICE sounds above (bombActionCues
// — the arm/disarm cues) and from the C4 boom (grenadeCues): they ride
// their own 'announcer' bus with their own fader (announcer_volume).
// The SIXTH announcer-group cue is the match-point stinger
// (matchPointCues — "matchpoint"): NOT owner-provided — cs2find
// discovered the game's Music.Match.MatchPoint soundevent
// (sounds/music/cs_stinger.vsnd_c, existence-verified against the local
// VPK 2026-11-09) when no match-point line exists under
// sounds/vo/announcer/cs2_classic/. It is a 4.1 s music stinger rather
// than a VO line, and the product spec routes it onto this same
// 'announcer' bus (no new gain, no new pref).

// ANNOUNCER_ORDER_DELAY_S — the owner-observed defuse ordering made
// deterministic: when `bombdef` and a round-end line land in the SAME
// playback window, the defuse line starts now and the round-win line
// starts this many wall-seconds later (the game's own "Bomb defused" …
// "Counter-Terrorists win" sequence). Explicit rather than incidental:
// both rows usually share a tick, so without the delay the two would
// start simultaneously and the sequence would be lost.
// Owner instruction 2026-11-10 (A3): this fixed 0.5 s is now the
// FALLBACK — when the defuse line's decoded duration is known,
// playAnnouncerInRange waits for the line to END plus
// ANNOUNCER_SEQUENCE_GAP_S instead (0.5 s would overlap a 1.776 s
// bombdef.wav by ~1.28 s).
export const ANNOUNCER_ORDER_DELAY_S = 0.5;

// ANNOUNCER_SEQUENCE_GAP_S — the silence between the defuse line's END
// and the round-win line's START (owner instruction 2026-11-10, A3:
// "sequence them one after the other … 'bomb has been defused' and THEN
// 'counter terrorists win'"). Counted AFTER the defuse line's own
// duration, so the win line starts at bombdef.duration + this gap; the
// fixed ANNOUNCER_ORDER_DELAY_S remains the fallback when the buffer is
// not decoded yet, and a defuse line that does not play AT ALL delays
// nothing (playAnnouncerInRange). Only bombdef windows sequence — every
// other window keeps delay 0.
export const ANNOUNCER_SEQUENCE_GAP_S = 0.15;

// The round-END lines — the only cues the ordering rule delays.
const ROUND_END_LINES = new Set(['ctwin', 'terwin', 'rounddraw']);

// announcerOrder — THE defuse-then-win ordering rule, applied to the
// window's announcer cues (in tick order) right before playback: a
// window containing `bombdef` delays its round-end line by
// ANNOUNCER_ORDER_DELAY_S; every other cue (and every cue in a window
// with no defuse) keeps delay 0 and plays on arrival. This is the pure
// "WHICH cues are ordered" rule — the actual WHEN of a defuse window is
// re-measured at play time in playAnnouncerInRange (the defuse line's
// decoded duration + ANNOUNCER_SEQUENCE_GAP_S, this constant as the
// fallback). Returns COPIES — the stored cue list is never mutated.
// Pure — unit-tested by src/lib/sfx.test.js.
export function announcerOrder(cues) {
  const list = cues || [];
  const defused = list.some((c) => c && c.name === 'bombdef');
  if (!defused) return list.map((c) => ({ ...c, delay: 0 }));
  return list.map((c) => ({
    ...c,
    delay: c && ROUND_END_LINES.has(String(c.name)) ? ANNOUNCER_ORDER_DELAY_S : 0,
  }));
}

// roundEndCues — the round-END announcer cue list: drawNorm round_end
// rows JOINED to the GetRounds rows (roundsByNumber's lookup — the
// winner/reason live on the ROUND row, never on the payload-free event
// row, so an unresolvable round makes NOTHING: missing data is silence,
// never a guessed side). Owner-provided mapping (2026-11-09, unverified):
//   winner 'ct'                    → 'ctwin'   (reason-independent)
//   winner 't'                     → 'terwin'  (reason-independent)
//   winner '' + reason 'Draw'
//     + round endTick > 0          → 'rounddraw'
// anything else (unknown winner, a non-draw row without a winner, a
// knife/warmup round — lib/rounds.js isCounted) makes no cue, so the
// knife round and warmup stay silent. No freeze gate: a round_end cannot
// fall inside freeze time by construction (the round is over), unlike
// the plant/defuse cues below. Deduped by (tick, name) like every other
// cue list. Pure — unit-tested by src/lib/sfx.test.js.
export function roundEndCues(rows, rounds) {
  const byNumber = roundsByNumber(rounds);
  const seen = new Set();
  const out = [];
  for (const row of rows || []) {
    if (!row || !Number.isFinite(row.tick)) continue;
    if (String(row.kind || '') !== 'round_end') continue;
    const rnd = byNumber.get(row.round);
    if (!rnd || !isCounted(rnd)) continue; // unknown or knife/warmup round → silence
    const winner = String(rnd.winner || '');
    let name;
    if (winner === 'ct') name = 'ctwin';
    else if (winner === 't') name = 'terwin';
    else if (
      winner === '' &&
      String(rnd.reason || '') === 'Draw' &&
      Number.isFinite(rnd.endTick) &&
      rnd.endTick > 0
    ) {
      name = 'rounddraw';
    } else {
      continue; // no winner and no draw evidence → never a guess
    }
    const key = `${row.tick}|${name}`;
    if (seen.has(key)) continue;
    seen.add(key);
    out.push({ tick: row.tick, name, bucket: 'announcer' });
  }
  out.sort((a, b) => a.tick - b.tick);
  return out;
}

// bombAnnouncerCues — the plant/defuse ANNOUNCER lines: the canonical
// completion rows of bomb.js ACTION_KINDS (the SAME taxonomy
// bombActionCues keys its device cues from — one source, two cue lists:
// the device arm/disarm cues and the voice line), so the two can never
// disagree about which row is which. The plant-COMPLETE row still plays
// its VOICE line here even though its DEVICE cue is gone
// (bombActionCues — owner instruction 2026-11-09 removed only the
// bomb's own plant sound).
//   bomb_plant  → 'bombpl'  (the plant event row)
//   bomb_defuse → 'bombdef' (the defuse event row — ordered before the
//                              round-win line by announcerOrder)
// Begin/abort rows make NOTHING (the game has no announcer line for an
// attempt). Freeze-gated with the same rule as bombActionCues (a
// plant/defuse cannot complete inside freeze — belt and braces for a
// mis-stamped row), and a KNOWN non-counted round (knife/warmup) makes
// nothing — a round the lookup does not know is kept (the canonical
// convention in landmarks.js normalizeEvent). Deduped by (tick, name).
// Pure — unit-tested by src/lib/sfx.test.js.
export function bombAnnouncerCues(rows, rounds) {
  const names = {
    [ACTION_KINDS.plant.complete]: 'bombpl',
    [ACTION_KINDS.defuse.complete]: 'bombdef',
  };
  const byNumber = roundsByNumber(rounds);
  const seen = new Set();
  const out = [];
  for (const row of rows || []) {
    if (!row || !Number.isFinite(row.tick)) continue;
    const name = names[String(row.kind || '')];
    if (!name) continue;
    const rnd = byNumber.get(row.round);
    if (rnd && !isCounted(rnd)) continue; // knife/warmup round → silent
    if (inFreezeTime(rounds, row.tick)) continue;
    const key = `${row.tick}|${name}`;
    if (seen.has(key)) continue;
    seen.add(key);
    out.push({ tick: row.tick, name, bucket: 'announcer' });
  }
  out.sort((a, b) => a.tick - b.tick);
  return out;
}

// --- match-point freeze cue (matchPointCues) --------------------------------
// The match-POINT stinger: at the FREEZE START of every counted round
// in which one more win clinches the match, the game's own match-point
// sound plays (soundTable "matchpoint" → sounds/music/cs_stinger.vsnd_c
// — the Music.Match.MatchPoint soundevent, cs2find-discovered and
// existence-verified 2026-11-09; NOT one of the five owner-provided
// announcer lines, see internal/mappack/sounds.go). It rides the
// 'announcer' bus per the product spec (bus choice — no new gain, no
// new pref, no new event).

// matchPointCues — the match-POINT cue list: drawNorm round_start rows
// JOINED to the GetRounds rows, the same roundEndCues shape (the
// round_start event row is stamped at the SAME tick as the round row's
// startTick — extract.agg.roundStart — and startTick IS the round's
// FREEZE START: rounds.js inFreezeTime's window is
// [startTick, freezeEndTick), whose end the freeze-end handler stamps,
// so the cue fires exactly where freeze begins). One cue per match-point
// round, so consecutive match-point rounds (12-X stays a point until
// clinched) each get their own line:
//   counted round whose teams-block row (the analysis stream, setTeams)
//     carries a clinch flag → 'matchpoint', bucket 'announcer'. The flag is
//     rules.MatchPoint over the stored TEAM scoreline (Go); this cue reads it
//     and derives nothing (no side-based scoreline, no clinch rule here)
//   unknown round / knife/warmup (isCounted) → NO cue
//   no teams row for the round (analysis pending, or the scoreline unresolved)
//     or rounds absent (setRounds has not arrived) → silence, never a guess
// NO freeze gate, deliberately: unlike every other cue list here this
// cue SITS at freeze start, so inFreezeTime (which opens the round's
// window on this very tick) would always drop it. Deduped by (tick|name)
// like every other cue list. Pure — unit-tested by src/lib/sfx.test.js.
// DELIBERATE EXCEPTION #2 (the second one in this file — see the header
// contract): this cue ALSO plays across a FORWARD JUMP over its tick.
// With skip_freeze the playhead jumps the whole freeze in one step
// (cueGapJump → the re-seed path), so no frame ever carries a tick
// inside [startTick, freezeEndTick) and the ordinary guarded window
// would never fire the stinger (measured on the golden inferno demo:
// round 24's cue tick 173342, freeze 173342→177634). onEngineChange's
// jump path therefore plays match-point cues in (prevTick, st.tick] via
// matchPointJumpCues, guarded by a persistent once-per-cue-tick set (a
// repeated scrub over the same freeze cannot machine-gun the 4.1 s
// stinger). Ordinary non-jump crossings keep their existing
// re-fire-per-crossing behaviour — loops included; only the jump path
// consults the set.
export function matchPointCues(rows, rounds, teams) {
  const byNumber = roundsByNumber(rounds);
  const byRound = new Map();
  for (const t of teams || []) if (t && Number.isFinite(t.round)) byRound.set(t.round, t);
  const seen = new Set();
  const out = [];
  for (const row of rows || []) {
    if (!row || !Number.isFinite(row.tick)) continue;
    if (String(row.kind || '') !== 'round_start') continue;
    const rnd = byNumber.get(row.round);
    if (!rnd || !isCounted(rnd)) continue; // unknown or knife/warmup round → silence
    const t = byRound.get(rnd.number);
    // The clinch flags are the analysis stream's (teams block, rules.MatchPoint over the
    // stored team scoreline). No row (pending, or the round is not in the stream) is silence.
    if (!t || !(t.matchPointCT || t.matchPointT)) continue;
    const key = `${row.tick}|matchpoint`;
    if (seen.has(key)) continue;
    seen.add(key);
    out.push({ tick: row.tick, name: 'matchpoint', bucket: 'announcer' });
  }
  out.sort((a, b) => a.tick - b.tick);
  return out;
}

// matchPointJumpCues — the JUMP-path selector behind deliberate
// exception #2 (see matchPointCues above and the header contract): the
// match-point cues inside (fromTick, toTick] that `fired` does NOT
// already hold. `fired` is the engine's persistent once-per-cue-tick
// set — a cue's tick is added once the jump path has played it, so a
// second scrub over the same freeze cannot re-fire the 4.1 s stinger.
// The set is consulted ONLY by this jump path: ordinary non-jump
// crossings keep their existing re-fire-per-crossing behaviour (loops
// included). Pure — unit-tested by src/lib/sfx.test.js.
// Cadence criterion (display transforms): cue timing is display only — it claims no game event.
export function matchPointJumpCues(cues, fromTick, toTick, fired) {
  const out = [];
  for (const cue of utilCuesInRange(cues, fromTick, toTick)) {
    if (fired && fired.has(cue.tick)) continue;
    out.push(cue);
  }
  return out;
}

// tickRange — the ONE (from, to] selector over ANY tick-sorted list:
// open at the left (the previous compare point already played its tick),
// closed at the right (the current tick is reached this draw). Binary
// search — the lists are tick-sorted, so a full-match sweep stays
// O(log n) per draw. Shared by the utility and the bullet cue lists (the
// two exported wrappers below pin the names their callers use).
function tickRange(list, fromTick, toTick) {
  if (!list || !list.length || !Number.isFinite(fromTick) || !Number.isFinite(toTick)) return [];
  let lo = 0;
  let hi = list.length - 1;
  let first = list.length; // first index with tick > fromTick
  while (lo <= hi) {
    const mid = (lo + hi) >> 1;
    if (list[mid].tick > fromTick) {
      first = mid;
      hi = mid - 1;
    } else {
      lo = mid + 1;
    }
  }
  const out = [];
  for (let i = first; i < list.length && list[i].tick <= toTick; i++) out.push(list[i]);
  return out;
}

// utilCuesInRange — the detonation/knife cues in (fromTick, toTick].
// Pure — unit-tested by src/lib/sfx.test.js.
export function utilCuesInRange(cues, fromTick, toTick) {
  return tickRange(cues, fromTick, toTick);
}

// bulletCuesInRange — the bullets.js rows in (fromTick, toTick] whose
// gun sounds play this draw: EVERY row in range (the `draw` flag is the
// tracer selection — sounds are the full fire cadence, see bullets.js).
// Rows are globally tick-sorted by deriveBullets' contract; the engine
// only calls this while cueGapJump says the movement was ordinary
// playback (a seek re-seeds instead of playing the crossed rows).
// Pure — unit-tested by src/lib/sfx.test.js.
export function bulletCuesInRange(rows, fromTick, toTick) {
  return tickRange(rows, fromTick, toTick);
}

// decoyCues — the decoy PLAN (lib/replay/decoy.js buildDecoyPlan output)
// flattened into the fake-gunshot cue list [{tick, weapon}] in tick
// order. Each plan row's shots carry the thrower's MAIN weapon name
// (mainWeaponOf resolved at plan build — one weapon per plan row, so
// every fake shot of one decoy sounds like the same gun); rows without a
// resolved weapon contribute nothing (never a guessed gun). The noise
// rides the GUNS channel on purpose: these ARE gunshots (the decoy
// mimics the thrower's weapon), so they share the gun fader, mute and
// internal gain with real fire — the utility bus is for utility.
// Each cue carries the decoy's REST position (the plan row's x/y/z — the
// place the decoy lies, where the fake shots come from) when the plan has
// one, so the fake shots fade by that spot (owner ruling).
// Pure — unit-tested by src/lib/sfx.test.js.
export function decoyCues(plan) {
  const out = [];
  for (const p of plan || []) {
    if (!p || !p.weapon) continue;
    const pos = cuePosOf(p);
    for (const s of p.shots || []) {
      if (!s || !Number.isFinite(s.tick)) continue;
      const cue = { tick: s.tick, weapon: String(p.weapon) };
      if (pos) cue.pos = pos;
      out.push(cue);
    }
  }
  out.sort((a, b) => a.tick - b.tick);
  return out;
}

// decoyCuesInRange — the plan's fake gunshots in (fromTick, toTick];
// same open/closed window as every other cue list (the compare point
// that just played its tick never replays it). Pure — unit-tested by
// src/lib/sfx.test.js.
export function decoyCuesInRange(cues, fromTick, toTick) {
  return tickRange(cues, fromTick, toTick);
}

// --- C4 beeps ---------------------------------------------------------------
// The planted C4's beep cadence is SYNTHESIZED from the landmark rows:
// demos carry no per-beep event at all (demoinfocs has no BombBeep), so
// the schedule is derived from the plant / detonation ticks the replay
// already has (setLandmarks' drawNorm rows). All four helpers below are
// pure — unit-tested by frontend/src/lib/sfx.test.js.

// c4BeepRows — the ONE filter of drawNorm rows into the bomb lifecycle
// lists the beep scheduler consumes, keyed by the PRE-BUCKETED landmark
// buckets (landmarks.js drawBucket — no second classification here).
export function c4BeepRows(rows) {
  const out = { plants: [], explodes: [], defuses: [], roundStarts: [] };
  for (const r of rows || []) {
    if (!r || !Number.isFinite(r.tick)) continue;
    switch (String(r.bucket || '')) {
      case 'plant':
        out.plants.push(r);
        break;
      case 'explode':
        out.explodes.push(r);
        break;
      case 'defuse':
        out.defuses.push(r);
        break;
      case 'start':
        out.roundStarts.push(r);
        break;
    }
  }
  return out;
}

// c4BombAt — the bomb that is TICKING at `tick`: the last plant at or
// before it, plus
//   stop    — when beeping must STOP (defuse / detonation / next round
//             start / the 40 s timer): bombEndTick, THE
//             planted-C4 termination rule from lib/replay/bomb.js — it
//             is imported, never re-implemented here;
//   fuseEnd — the detonation timeline the cadence is measured AGAINST
//             (c4BeepTicks stops the beeps one ending lead before it):
//             the plant's own bomb_explode row, else the plant's C4 timer
//             (plantTimerS, read from the demo). Computed through the SAME
//             bombEndTick call with only the explode list, so "earliest
//             same-round terminator, 40 s fallback when none is loaded"
//             has exactly one home. Deliberately NOT cut by a defuse: a
//             bomb defused at half its fuse beeps at the half-fuse
//             cadence, not a cadence racing toward a blast that never
//             happens.
// Null when nothing is planted or the round already resolved it, and null when
// the detonation timeline is unknown (no explode row and no C4 timer in the
// demo): no countdown, no beeps, no song. The bomb still ends at its defuse or
// the round's end (stop), and nothing is drawn as a countdown.
// Pure — unit-tested by frontend/src/lib/sfx.test.js.
export function c4BombAt(bombRows, tick, tr) {
  if (!bombRows || !Number.isFinite(tick) || !Number.isFinite(tr) || tr <= 0) return null;
  let plant = null;
  for (const p of bombRows.plants || []) {
    if (p && Number.isFinite(p.tick) && p.tick <= tick) plant = p;
  }
  if (!plant) return null;
  const stop = bombEndTick(plant, tr, bombRows.explodes, bombRows.defuses, bombRows.roundStarts);
  if (!(tick < stop)) return null;
  const fuseEnd = bombEndTick(plant, tr, bombRows.explodes, null, null);
  if (!Number.isFinite(fuseEnd)) return null;
  return { plant, stop, fuseEnd, site: String(plant.site || '') };
}

// bombSongWindow — the replay-tick window the countdown song covers for a
// ticking bomb (c4BombAt's result): [fuseEnd − duration·tr, stop), so the
// song's last sample lands on the blast tick. `duration` is the song's
// length in seconds (the decoded buffer's, or BOMB_SONG_FALLBACK_S). A
// defuse (or the round's end) before the window opens leaves it empty, so
// no song at all; a defuse inside the window cuts it at the defuse.
// Null when there is no bomb or the window is empty. Pure.
export function bombSongWindow(bomb, tr, duration) {
  if (!bomb || !Number.isFinite(tr) || tr <= 0) return null;
  if (!Number.isFinite(duration) || duration <= 0) return null;
  const start = bomb.fuseEnd - duration * tr;
  if (!Number.isFinite(start) || !(bomb.stop > start)) return null;
  return { start, end: bomb.stop };
}

// bombSongOffset — where in the song a replay tick lands: seconds from
// the window's start (ticks ÷ tickRate — the replay speed scales the
// playbackRate, not this offset). Null when the tick is outside the
// window, or when the offset is past the file's `duration` (a seek into
// the tail of a song that has already run out: nothing to start). Pure.
export function bombSongOffset(win, tick, tr, duration) {
  if (!win || !Number.isFinite(tick) || !Number.isFinite(tr) || tr <= 0) return null;
  if (!(tick >= win.start && tick < win.end)) return null;
  const offset = (tick - win.start) / tr;
  if (Number.isFinite(duration) && offset >= duration) return null;
  return offset;
}

// c4BeepRate — beeps per second at fraction p of the beeping span (0 at
// the plant, 1 where the ending sound starts: c4BeepTicks maps the span
// to the detonation minus the ending's lead): the CS:GO-measured fit
// g(p) = 1.04865 · e^(0.24402·p + 1.76380·p²) — ≈1.05/s right after the
// plant (first beep ~0.95 s in), ≈7.8/s (~128 ms apart) at p = 1.
// APPROXIMATE FOR CS2: the curve was fitted to CS:GO's 45 s fuse
// (gritter.nl/posts/csgo-bomb-beep-pattern, 2020-07-21) and is evaluated
// here against CS2's 40 s timer — the shape is right, the exact spacing
// is not claimed to be CS2-verified. p is clamped to [0,1] so a hostile
// tick can never produce an absurd rate. Pure.
export function c4BeepRate(p) {
  const x = Math.max(0, Math.min(1, p));
  return 1.04865 * Math.exp(0.24402 * x + 1.7638 * x * x);
}

// c4BeepTicks — the beep schedule of ONE fuse: every tick a beep fires
// from the plant up to the ENDING's start (the detonation minus the
// longest ending lead, C4_ENDING_SLOTS), integrating c4BeepRate over the
// tick domain (a beep fires when the accumulated beeps-per-second cross
// 1). The curve is squeezed into that span, so the fastest beeps land
// just before the whine and no beep overlaps the ending sounds.
// Deterministic — the same (plant, fuse, tickRate) always yields the
// same ticks — and because the accumulation runs in TICKS, the whole
// schedule compresses with the replay clock (8× → beeps 8× closer in
// wall time; deliberate, like every other replay sound). No beep lands
// ON the plant tick (the first arrives one interval in). A fuse no
// longer than the lead yields no beeps. Pure — unit-tested by
// frontend/src/lib/sfx.test.js.
export function c4BeepTicks(plantTick, fuseEndTick, tr) {
  const out = [];
  if (
    !Number.isFinite(plantTick) ||
    !Number.isFinite(fuseEndTick) ||
    !Number.isFinite(tr) ||
    tr <= 0 ||
    !(fuseEndTick > plantTick)
  ) {
    return out;
  }
  // The ending starts this many ticks before the blast: the earliest
  // (largest) lead among the ending cues.
  const endingLead = Math.max(...C4_ENDING_SLOTS.map((s) => s.lead)) * tr;
  const end = fuseEndTick - endingLead;
  if (!(end > plantTick)) return out;
  const fuse = end - plantTick;
  let acc = 0;
  for (let t = Math.floor(plantTick) + 1; t < end; t++) {
    acc += c4BeepRate((t - plantTick) / fuse) / tr;
    while (acc >= 1) {
      out.push(t);
      acc -= 1;
    }
  }
  return out;
}

// c4BeepGroup — the manifest key of ONE beep, chosen DETERMINISTICALLY:
// the plant row's site picks the tone (the game's own C4.PlantSound /
// C4.PlantSoundB sample pairs — mappack soundTable `C4 beep A|B`). A
// site we cannot name resolves to null — silence, never a guessed tone.
// Nothing else picks a sample: the WHOLE fuse plays this one tone at the
// established cadence (c4BeepRate / c4BeepTicks — no phase switch). Each
// group holds exactly one sample, so the engine's random pickVariant is
// the identity here. Pure — unit-tested by frontend/src/lib/sfx.test.js.
export function c4BeepGroup(site) {
  if (site !== 'A' && site !== 'B') return null;
  return `C4 beep ${site}`;
}

// firstBeepAfter — index of the first beep tick STRICTLY after `tick`
// (binary search like tickRange — the schedule is tick-sorted). The
// scheduler's re-seed rule: beeps the playhead already reached are never
// queued again, and a scrub never plays the ones it crossed.
function firstBeepAfter(ticks, tick) {
  let lo = 0;
  let hi = ticks.length;
  while (lo < hi) {
    const mid = (lo + hi) >> 1;
    if (ticks[mid] <= tick) lo = mid + 1;
    else hi = mid;
  }
  return lo;
}

// c4EndingWindow — the replay-tick window one ending sound covers for a
// ticking bomb (c4BombAt's result): it opens `leadS` replay-seconds before
// the blast (fuseEnd, which is the bomb_explode row's tick, else the
// 40 s timer's end) and closes where the bomb stops ticking (`stop`:
// defuse, round end or blast). A defuse before the window opens leaves it
// empty, so nothing plays; a defuse inside it cuts it. Null when there is
// no bomb or the window is empty. Pure.
export function c4EndingWindow(bomb, tr, leadS) {
  if (!bomb || !Number.isFinite(tr) || tr <= 0 || !Number.isFinite(leadS)) return null;
  const start = bomb.fuseEnd - leadS * tr;
  if (!Number.isFinite(start) || !(bomb.stop > start)) return null;
  return { start, end: bomb.stop };
}

// cueGapJump — the seek/frame-jump detector for the sound cues (the
// renderer's fireJump idea, renderer.js): true when the playhead moved
// somewhere the previous compare point cannot be compared across, so the
// cursors re-SEED instead of playing every cue they crossed.
//   - first draw (prevTick not finite) → seed;
//   - backwards (loop restart, reverse scrub) → seed;
//   - the same tick (paused redraw) → NOT a jump;
//   - forward by more than one normal playback step (with slack for the
//     engine's 0.25 s dt clamp at `speed`×) → seed.
// Pure — unit-tested by src/lib/sfx.test.js.
export function cueGapJump(tick, prevTick, speed, tickRate) {
  if (!Number.isFinite(tick) || !Number.isFinite(prevTick)) return true;
  const gap = tick - prevTick;
  if (gap < 0) return true;
  if (gap === 0) return false;
  const tr = Number.isFinite(tickRate) && tickRate > 0 ? tickRate : 64;
  const sp = Number.isFinite(speed) && speed > 0 ? speed : 1;
  return gap > sp * tr * 0.3;
}

// pickVariant — one random variant of a logical item's buffers (the
// "extract ALL variants, pick one at random each play" rule). rand is
// injectable for tests; an empty list returns null (the caller skips).
// Pure — unit-tested by src/lib/sfx.test.js.
export function pickVariant(buffers, rand = Math.random) {
  if (!buffers || buffers.length === 0) return null;
  const i = Math.floor(rand() * buffers.length);
  return buffers[Math.min(Math.max(i, 0), buffers.length - 1)];
}

// buildSfxCues — every cue list the engine plays, built from the rows it
// was handed. PURE: the live engine (rebuildCues) and the offline export
// mixer (exportAudio.js) call this one function, so the two cannot disagree
// about which sound fires at which tick. Inputs: landmarkRows (drawNorm),
// rounds (GetRounds), teams (analysis teams rows), soundEvents (sound_events
// rows), manifestKeys (Set of extracted group names, or null = no gating).
// Output lists are tick-sorted (bombRows is the C4 beep scheduler's row set).
export function buildSfxCues({ landmarkRows = [], rounds = null, teams = [], soundEvents = [], manifestKeys = null } = {}) {
  // The util list merges detonations, BOUNCES and the FIRE CUES
  // (bounceCues/fireCues carry bucket 'utility') — one tick-sorted list.
  const utilCues = [
    ...grenadeCues(landmarkRows, rounds),
    ...bounceCues(landmarkRows, rounds),
    ...fireCues(landmarkRows, rounds),
  ].sort((a, b) => a.tick - b.tick);
  const throwHits = throwCues(landmarkRows, rounds);
  const knifeHits = knifeCues(landmarkRows, rounds);
  const headshotHits = headshotKillCues(landmarkRows, rounds);
  const actionCues = bombActionCues(landmarkRows, rounds);
  // The footsteps list is built from the sound_events rows (not landmark
  // rows) and gated against the manifest keys.
  const stepCues = footstepCues(soundEvents, manifestKeys);
  // The item landings are world rows, gated against the manifest keys like
  // the footsteps: an unextracted impact is silence.
  const dropCues = itemLandCues(landmarkRows, manifestKeys);
  // The announcer list merges the three voice-line builders, bomb lines
  // FIRST so a same-tick bombdef/ctwin pair iterates in the owner-observed
  // order; matchPointCues rides last. The match-point sub-list is kept
  // separately for the jump path (deliberate exception #2).
  const matchPointList = matchPointCues(landmarkRows, rounds, teams);
  const announcerCues = [
    ...bombAnnouncerCues(landmarkRows, rounds),
    ...roundEndCues(landmarkRows, rounds),
    ...matchPointList,
  ].sort((a, b) => a.tick - b.tick);
  const bombRows = c4BeepRows(landmarkRows);
  return { utilCues, throwHits, knifeHits, headshotHits, actionCues, stepCues, dropCues, matchPointList, announcerCues, bombRows };
}

// busGain — the linear gain a bucket's bus carries for a fader level and a
// mute: 0 when muted, else level × the bucket's internal calibration scale
// (applyGains' formula, exported so the offline mixer reads the same table).
// Unknown buckets use the utility scale, exactly like busFor's fallback.
export const BUS_GAIN_SCALE = Object.freeze({
  guns: GUNS_GAIN_SCALE,
  utility: UTILITY_GAIN_SCALE,
  c4: C4_GAIN_SCALE,
  announcer: ANNOUNCER_GAIN_SCALE,
  footsteps: STEP_GAIN_SCALE,
  drops: DROPS_GAIN_SCALE,
});
export function busGain(bucket, level, muted) {
  if (muted) return 0;
  const scale = BUS_GAIN_SCALE[bucket] ?? UTILITY_GAIN_SCALE;
  return level * scale;
}

// createSfxEngine wires the sound-effect mixer to the replay engine.
// The manifest is read through loadSoundManifest() (memoized — the
// Replay checks it first and skips construction entirely when nothing
// has been extracted: no context, no retry listener, silent replay).
// Setup never throws: per-file preload failures are swallowed (the
// FIRST one is reported through onError), and a cue whose buffer is not
// decoded yet is silently skipped — a sound must never break playback.
export function createSfxEngine({ engine, matchId, onError, audioContext }) {
  // matchId mirrors createVoiceEngine's signature (kept for parity —
  // every sound is a shared static file, so nothing is keyed per match).
  void matchId;
  const tr = engine.tickRate;

  let ctx = null;
  let gunGain = null;
  let utilGain = null;
  let c4Gain = null;
  let announcerGain = null;
  // 5th bus — the footsteps channel (player sounds: step/land/jump/fall).
  // Creation order pins the test fixture's gain indexes (guns=0,
  // utility=1, C4=2, announcer=3, footsteps=4).
  let stepGain = null;
  // 6th bus — drops (item landings: itemLandCues). Created after footsteps,
  // so the five established indexes never move.
  let dropsGain = null;
  let destroyed = false;
  let error = '';
  let reported = false; // onError fires at most once (first failure)
  let gunVol = AUDIO_VOL_DEFAULT;
  let utilVol = AUDIO_VOL_DEFAULT;
  let c4Vol = AUDIO_VOL_DEFAULT;
  let annVol = AUDIO_VOL_DEFAULT;
  // The footsteps fader ships at FOOTSTEPS_VOL_DEFAULT (0.8 = 80 %) — the
  // bus is silenced by the SESSION mute instead (stepMuted ships true,
  // so even a caller that never calls setMuted stays silent; both
  // surfaces read footsteps_volume with prefVolume(v,
  // FOOTSTEPS_VOL_DEFAULT)). Every other fader starts at the shared
  // default.
  let stepVol = FOOTSTEPS_VOL_DEFAULT;
  let dropsVol = AUDIO_VOL_DEFAULT;
  let gunMuted = false;
  let utilMuted = false;
  let c4Muted = false;
  let annMuted = false;
  let stepMuted = true; // footsteps ship MUTED (the starting mute comes from MUTE_DEFAULTS)
  let dropsMuted = true; // drops ship MUTED too (MUTE_DEFAULTS.drops)

  const buffers = new Map(); // name → AudioBuffer[] (manifest order)
  // The manifest's name → URLs map (set by preload): the cue-order prioritize
  // reads it to turn a cue group into the URLs the bank must decode first.
  let manifestSounds = null;
  // Cue lists are rebuilt lazily: the setters mark them dirty, and the first
  // engine change consumes the flag (one rebuild per batch of pushes).
  let cuesDirty = false;
  // Ends this engine's urgent bank claim (beginUrgent) once its preload settles.
  let endUrgent = null;
  let total = 0;
  let loaded = 0;
  // Live sources, OLDEST first ({src, when} — the cap drops the head):
  // `live` holds the cues that started immediately, `beepLive` the C4
  // beeps queued at a future AudioContext time (the lookahead
  // scheduler), so a burst of gunfire can never drop a queued beep.
  const live = [];
  const beepLive = [];
  // The bomb-countdown song (updateBombSong): at most ONE live source,
  // tracked apart from `live` so its cap and lifecycle stay its own.
  // songKey identifies the window it was started for, songSpeed the
  // playbackRate it was started at; songGain is its lazily-built node
  // (created on the first start, after the fixed bus-index construction).
  const songLive = [];
  let songKey = '';
  let songSpeed = 0;
  let songGain = null;
  // Spatial audio (Attenuated mode only — see spatialgain.js). spatialMode is
  // the user's pref; spatialView is the renderer's read-only projection and
  // canvas size ({project(pos), size(), playerPos(slot, frame)}); attenLive
  // holds the live sources that carry an attenuation chain. Off builds none.
  // Attenuated is the default (prefSpatial's unset-key default); the replays set the pref'd mode at construction.
  let spatialMode = SPATIAL_MODE.ATTENUATED;
  let spatialView = null;
  const attenLive = new Set();

  // Cue inputs (pushed by the Replay at its load/engine push sites).
  let landmarkRows = []; // drawNorm — the ONE source of util + knife cues
  let rounds = null; // GetRounds rows — the freeze gate (rounds.js)
  let teams = []; // the analysis stream's teams rows (analysisstream.js teamRows) — the clinch flags
  let utilCues = []; // grenadeCues + bounceCues merged (rebuildCues) — tick-sorted
  let throwHits = []; // throwCues(landmarkRows, rounds) — tick-sorted
  let soundEvents = []; // setSoundEvents — the sound_events rows (footsteps…)
  // The manifest's group names (set by preload): the gate the footstep
  // resolution checks every resolved group against, so an unextracted
  // surface is silence at CUE-BUILD time (footstepCues).
  let manifestKeys = null;
  let stepCues = []; // footstepCues(soundEvents, manifestKeys) — tick-sorted
  let dropCues = []; // itemLandCues(landmarkRows, manifestKeys) — tick-sorted
  let knifeHits = []; // knifeCues(landmarkRows, rounds) — tick-sorted
  let headshotHits = []; // headshotKillCues(landmarkRows, rounds) — tick-sorted
  let actionCues = []; // bombActionCues(landmarkRows, rounds) — tick-sorted
  let makerCache = null; // makerCues over the lists above; null when stale
  let announcerCues = []; // roundEndCues + bombAnnouncerCues + matchPointCues merged, tick-sorted
  let matchPointList = []; // matchPointCues alone — the JUMP path's own list (no full scan)
  // The JUMP path's once-per-cue-tick guard (deliberate exception #2):
  // a match-point cue tick that jump-played stays played for the life of
  // this engine, so repeated forward scrubs over one freeze cannot
  // machine-gun the 4.1 s stinger. Ordinary crossings never read it.
  // Cadence criterion (display transforms): cue timing is display only — it claims no game event.
  const mpJumpFired = new Set();
  let bullets = []; // setBullets — bullets.js rows, tick-sorted
  let decoyShots = []; // setDecoyPlan → decoyCues(plan), tick-sorted
  let bombRows = c4BeepRows([]); // the C4 beep scheduler's row lists
  // C4 beep scheduler state (see updateC4Beeps): the schedule belongs to
  // ONE bomb at a time — `beepBombKey` identifies it, `beepTicks` is its
  // c4BeepTicks output, `beepCursor` the next index to queue, and
  // `beepAnchor` the {ctxNow, tick, speed} mapping replay ticks onto
  // AudioContext time (audio.js's anchor idea).
  let beepBombKey = '';
  let beepTicks = [];
  let beepCursor = 0;
  let beepAnchor = null;
  // Compare point of the last engine change (see the header contract).
  let prevTick = null;
  let lastPlaying = false; // play-START edge → one silent resume retry

  const offChange = engine.onChange((st) => probeTimed('sfx.onEngineChange', () => onEngineChange(st)));

  function fail(msg) {
    if (reported || destroyed) return;
    reported = true;
    error = msg;
    if (onError) onError(msg);
  }

  // busState — one bus's fader level and mute (the same fields applyGains
  // reads); an unknown bucket reads the utility bus, as busFor does.
  function busState(bucket) {
    switch (bucket) {
      case 'guns':
        return { vol: gunVol, muted: gunMuted };
      case 'c4':
        return { vol: c4Vol, muted: c4Muted };
      case 'announcer':
        return { vol: annVol, muted: annMuted };
      case 'footsteps':
        return { vol: stepVol, muted: stepMuted };
      case 'drops':
        return { vol: dropsVol, muted: dropsMuted };
      default:
        return { vol: utilVol, muted: utilMuted };
    }
  }

  function applyGains() {
    // Internal mix calibration (see GUNS_GAIN_SCALE): the fader keeps
    // its user-facing 0..1 meaning, the bus gain carries the reduction.
    // The ANNOUNCER bus scales like every other bus here, by
    // ANNOUNCER_GAIN_SCALE (×1/2 — owner instruction 2026-11-09 halved
    // it from its previously UNSCALED ×1, when the C4 bus was halved
    // too): these are the game's own announcer VO lines, so they belong
    // near the voice level, not at the 1/12 the raw weapon/utility
    // samples run at.
    if (gunGain) gunGain.gain.value = gunMuted ? 0 : gunVol * GUNS_GAIN_SCALE;
    if (utilGain) utilGain.gain.value = utilMuted ? 0 : utilVol * UTILITY_GAIN_SCALE;
    if (c4Gain) c4Gain.gain.value = c4Muted ? 0 : c4Vol * C4_GAIN_SCALE;
    if (announcerGain) announcerGain.gain.value = annMuted ? 0 : annVol * ANNOUNCER_GAIN_SCALE;
    // The FOOTSTEPS bus scales like every other bus here (× 1/3 —
    // STEP_GAIN_SCALE); its fader ships at 0.8 (FOOTSTEPS_VOL_DEFAULT)
    // but the bus is MUTED (stepMuted), so this reads 0 until a surface
    // unmutes it — the mute, not the fader, is what silences it.
    if (stepGain) stepGain.gain.value = stepMuted ? 0 : stepVol * STEP_GAIN_SCALE;
    if (dropsGain) dropsGain.gain.value = dropsMuted ? 0 : dropsVol * DROPS_GAIN_SCALE;
  }

  // THE resume retry (audioresume.js — THE canonical gesture-retry
  // home, shared with replay/audio.js): the gesture listeners park at
  // construction and stay until running/failure/destroy. Merely
  // suspended stays SILENT — no pending flag, no UI, no error (the
  // autoplay policy is not a failure, the sounds simply start on the
  // first interaction or by themselves where the platform allows it) —
  // and a REJECTED resume() reports the device failure exactly once
  // through fail() with the GStreamer hint.
  const retry = createResumeRetry({
    getCtx: () => ctx,
    active: () => !destroyed,
    rearm: () => !reported, // a reported failure never re-arms the listeners
    onFailure: (state) =>
      fail(
        `Failed to start the audio device (AudioContext state "${state}"). ` + GST_AUDIO_HINT,
      ),
  });

  // Own context: created only when the engine is (i.e. sounds EXIST —
  // matches without extracted audio never get here), independent of the
  // voice engine so gun/utility audio works with no voice at all. An
  // EARLY context primed by the Replay (load() entry — created within
  // the opening click's user activation window, so the first resume
  // attempt is not born outside it) is adopted as-is; a missing or
  // closed one falls back to a fresh construction.
  try {
    const Ctx = window.AudioContext || window.webkitAudioContext;
    ctx = audioContext && audioContext.state !== 'closed' ? audioContext : new Ctx();
    gunGain = ctx.createGain();
    utilGain = ctx.createGain();
    c4Gain = ctx.createGain();
    // 4th bus — the creation order pins the test fixture's gain indexes
    // (guns=0, utility=1, C4=2, announcer=3) and keeps them stable.
    announcerGain = ctx.createGain();
    // 5th bus — footsteps (indexes: …announcer=3, footsteps=4), created
    // AFTER the announcer so the four established indexes never move.
    stepGain = ctx.createGain();
    dropsGain = ctx.createGain();
    gunGain.connect(ctx.destination);
    utilGain.connect(ctx.destination);
    c4Gain.connect(ctx.destination);
    announcerGain.connect(ctx.destination);
    stepGain.connect(ctx.destination);
    dropsGain.connect(ctx.destination);
    applyGains();
  } catch (e) {
    fail(errText(e));
  }

  // First attempt starts the context wherever the platform allows it;
  // the retry listeners are armed from the start so an interaction
  // during the attempt window is never missed (cleared on success).
  if (ctx) {
    retry.arm();
    retry.attempt();
  }

  // --- preload -------------------------------------------------------------
  // Every manifest URL comes from the session-wide sound bank (soundbank.js),
  // normally warmed at app start, so a replay opens with its buffers ready and
  // decodes nothing. A URL the bank lacks is decoded through the bank now (the
  // bank's urgent mode lifts its limit to the old pool size while this preload
  // runs), and the decode is counted under sfx.decode. Each name keeps ALL of
  // its variants (manifest order — the slot is assigned up front). Per-file
  // failures are swallowed after the ONE onError report; the rest keep loading.
  // Nothing in playback waits on this: a cue whose buffer is not ready is
  // skipped by pickReady.
  async function preload() {
    // frameprobe: total preload span (manifest + every fetch/decode) — the
    // mark lands after the pool drains, on any path that reaches the end.
    const preloadT0 = performance.now();
    const manifest = await loadSoundManifest().catch(() => null);
    if (destroyed || !ctx || !manifest || !manifest.sounds) return;
    manifestSounds = manifest.sounds;
    const tasks = [];
    for (const [name, urls] of Object.entries(manifest.sounds)) {
      if (!Array.isArray(urls)) continue;
      const slots = new Array(urls.length).fill(null);
      buffers.set(name, slots);
      urls.forEach((url, i) => tasks.push({ name, url, slots, i }));
    }
    total = tasks.length;
    // The manifest's group names gate the footstep cue build (the
    // material→group resolution must land on a key that EXISTS —
    // footstepCues): re-derive the cue lists now that the keys are known
    // (consumed by the next engine change, see flushCues).
    manifestKeys = new Set(buffers.keys());
    cuesDirty = true;
    if (total === 0) {
      frameProbe.mark('sfx.preload', performance.now() - preloadT0);
      return;
    }
    // A decode counts as a REPLAY decode only when its URL was neither cached
    // nor in flight at open — after a completed warm-up sfx.decode reads ~0.
    const missingAtOpen = new Set(
      tasks.filter((t) => !soundBank.getBuffer(t.url) && !soundBank.isDecoding(t.url)).map((t) => t.url),
    );
    endUrgent = soundBank.beginUrgent(manifestSoundUrls(manifest));
    try {
      await Promise.all(
        tasks.map(async (t) => {
          if (destroyed) return;
          try {
            const decodeT0 = missingAtOpen.has(t.url) ? performance.now() : null;
            const audio = await soundBank.whenDecoded(t.url);
            if (decodeT0 !== null) frameProbe.mark('sfx.decode', performance.now() - decodeT0);
            if (destroyed) return;
            t.slots[t.i] = audio;
          } catch (e) {
            fail(errText(e)); // first failure only — the rest stay silent
          }
          loaded++;
        }),
      );
    } finally {
      endUrgent();
      endUrgent = null;
    }
    frameProbe.mark('sfx.preload', performance.now() - preloadT0);
  }
  preload();

  // --- playback ------------------------------------------------------------
  // busFor — the ONE bucket → GainNode routing: 'guns' → gunGain,
  // 'c4' → c4Gain (the bomb's own fader/mute), 'announcer' →
  // announcerGain (the round/bomb VO lines' fader/mute), 'footsteps' →
  // stepGain (the player-sound bus — footstepCues' bucket), everything
  // else the historical default, utilGain (throw/bounce/detonation/knife
  // cues ride 'utility').
  function busFor(bucket) {
    if (bucket === 'guns') return gunGain;
    if (bucket === 'c4') return c4Gain;
    if (bucket === 'announcer') return announcerGain;
    if (bucket === 'footsteps') return stepGain;
    if (bucket === 'drops') return dropsGain;
    return utilGain;
  }

  // pickReady — one RANDOM ready variant of a manifest group (the
  // "extract ALL variants, pick one at random per play" rule). Only
  // READY variants are candidates: a file still decoding (or one that
  // failed) is skipped silently — a sound must never break play. The C4
  // beep groups hold exactly ONE sample each, so their pick is the
  // identity (deterministic by construction).
  function pickReady(name) {
    const variants = buffers.get(name);
    const ready = variants ? variants.filter(Boolean) : null;
    return pickVariant(ready);
  }

  // makeAtten — the per-source attenuation pair between a source and its bus:
  // a second-order lowpass (Q from the constants block) into a gain. The
  // values are written by applyAtten, never here.
  function makeAtten(dest, pos) {
    const filter = ctx.createBiquadFilter();
    filter.type = 'lowpass';
    filter.Q.value = SPATIAL_CONSTANTS.FILTER_Q;
    const gain = ctx.createGain();
    filter.connect(gain);
    gain.connect(dest);
    return { filter, gain, pos };
  }

  // releaseAtten — drop a source's attenuation chain once it is stopped or
  // ended (idempotent: every removal path may call it).
  function releaseAtten(entry) {
    const a = entry && entry.atten;
    if (!a) return;
    entry.atten = null;
    attenLive.delete(entry);
    try {
      a.filter.disconnect();
    } catch {
      /* already detached */
    }
    try {
      a.gain.disconnect();
    } catch {
      /* already detached */
    }
  }

  // spatialSize — the viewport rectangle's size from the renderer (read-only).
  function spatialSize() {
    if (!spatialView) return null;
    return spatialView.size();
  }

  // applyAtten — ramp one source's gain and cutoff to the value for its current
  // projected position. snap (seeks, jumps, a new source) sets the values
  // directly; otherwise they glide (GLIDE_TAU_S). A missing position, a missing
  // view, or Off mode all target UNITY — the parameter ramps back, never restarts.
  function applyAtten(entry, snap, size) {
    const a = entry.atten;
    if (!a || !ctx) return;
    let target = UNITY;
    if (spatialMode === SPATIAL_MODE.ATTENUATED && spatialView && size) {
      const p = a.pos ? spatialView.project(a.pos) : null;
      target = attenuationAt(rhoFor(p, size.w, size.h));
    }
    const now = ctx.currentTime;
    const g = a.gain.gain;
    const f = a.filter.frequency;
    if (snap) {
      g.cancelScheduledValues(now);
      g.setValueAtTime(target.gain, now);
      f.cancelScheduledValues(now);
      f.setValueAtTime(target.cutoffHz, now);
    } else {
      g.setTargetAtTime(target.gain, now, SPATIAL_CONSTANTS.GLIDE_TAU_S);
      f.setTargetAtTime(target.cutoffHz, now, SPATIAL_CONSTANTS.GLIDE_TAU_S);
    }
  }

  // applyAllAtten — refresh every live attenuated source (one size read per call).
  function applyAllAtten(snap) {
    if (!ctx || !attenLive.size) return;
    const size = spatialSize();
    for (const entry of attenLive) applyAtten(entry, snap, size);
  }

  // spawnSource — the ONE "new AudioBufferSourceNode onto a bus, cap the
  // fan-out, track its lifecycle" routine behind every sound here (that
  // one-node-per-play IS the Web Audio contract for unlimited
  // simultaneous instances of one buffer — no pooling, no voice-stealing
  // between cues). `when` null starts immediately (cue playback into
  // `live`); a future AudioContext time queues it (the C4 beep scheduler
  // into `beepLive`). `cap` is the fan-out ceiling for THIS track (see
  // BEEP_TRACK_CAP — a queue's oldest entry is its NEXT beep, so the
  // immediate-cue ceiling must not be reused there). Returns the tracked
  // entry, or null when the start was refused. `opts` (optional, immediate
  // starts only in practice): { offset } starts that many seconds into the
  // buffer, { rate } sets playbackRate, { out } routes to a node other
  // than the bucket's bus (the bomb song's own gain stage).
  function spawnSource(buf, bucket, when, track, cap, opts = null) {
    const src = ctx.createBufferSource();
    src.buffer = buf;
    if (opts && Number.isFinite(opts.rate) && opts.rate > 0) src.playbackRate.value = opts.rate;
    const dest = opts && opts.out ? opts.out : busFor(bucket);
    // The attenuation chain (src → lowpass → gain → bus): only in Attenuated
    // mode, for a diegetic cue that carries a position, and never for a cue
    // routed through its own node (the song). Off and flat cues connect straight
    // to the bus, exactly as before.
    const atten =
      spatialMode === SPATIAL_MODE.ATTENUATED && !(opts && opts.out) && isDiegeticBucket(bucket) && opts && opts.pos
        ? makeAtten(dest, opts.pos)
        : null;
    // opts.level: a per-source gain (the ending sounds' event volume);
    // absent or 1 builds no node, so every other cue is wired as before.
    let level = null;
    let head = src;
    if (opts && Number.isFinite(opts.level) && opts.level !== 1) {
      level = ctx.createGain();
      level.gain.value = opts.level;
      src.connect(level);
      head = level;
    }
    if (atten) head.connect(atten.filter);
    else head.connect(dest);
    // Cap the fan-out: drop the OLDEST still-playing source so the
    // newest cue always gets through.
    while (track.length >= cap) {
      const oldest = track.shift();
      try {
        oldest.src.stop();
      } catch {
        /* already ended */
      }
      try {
        oldest.src.disconnect();
      } catch {
        /* already detached */
      }
      if (oldest.level) {
        try {
          oldest.level.disconnect();
        } catch {
          /* already detached */
        }
      }
      releaseAtten(oldest);
    }
    const entry = { src, when: when == null ? ctx.currentTime : when, atten: null, level };
    src.onended = () => {
      const at = track.indexOf(entry);
      if (at >= 0) track.splice(at, 1);
      try {
        src.disconnect();
      } catch {
        /* already detached */
      }
      if (level) {
        try {
          level.disconnect();
        } catch {
          /* already detached */
        }
      }
      releaseAtten(entry);
    };
    track.push(entry);
    try {
      if (when == null) {
        if (opts && Number.isFinite(opts.offset) && opts.offset > 0) src.start(0, opts.offset);
        else src.start();
      } else src.start(when);
    } catch (e) {
      fail(errText(e));
      const at = track.indexOf(entry);
      if (at >= 0) track.splice(at, 1);
      // The chain was never registered: detach its nodes directly.
      if (atten) {
        try {
          atten.filter.disconnect();
          atten.gain.disconnect();
        } catch {
          /* already detached */
        }
      }
      return null;
    }
    if (atten) {
      entry.atten = atten;
      attenLive.add(entry);
      applyAtten(entry, true, spatialSize());
    }
    return entry;
  }

  // playGroup — one cue of a manifest group on a bus, right now (the
  // scheduled-beep path calls spawnSource directly with a future time).
  // delay > 0 starts the cue that many wall-seconds from now instead
  // (the announcer ordering rule — announcerOrder); it still tracks on
  // the immediate-cue `live` list, which is bounded by LIVE_CAP like any
  // other cue (a window carries at most a handful of announcer lines).
  function playGroupAt(name, bucket, delay, pos) {
    if (destroyed || !ctx || ctx.state !== 'running') return false;
    return playBufferAt(pickReady(name), bucket, delay, pos);
  }

  // playBufferAt — the spawn half of playGroupAt for an ALREADY-PICKED
  // buffer, so a caller that must both play AND measure one exact
  // variant (playAnnouncerInRange reads the defuse line's own duration)
  // cannot pick twice. Returns false when the buffer is missing or
  // playback is unavailable.
  function playBufferAt(buf, bucket, delay, pos) {
    if (destroyed || !ctx || ctx.state !== 'running' || !buf) return false;
    const when = delay > 0 ? ctx.currentTime + delay : null;
    return !!spawnSource(buf, bucket, when, live, LIVE_CAP, pos ? { pos } : null);
  }

  // playGroup — pos (optional, Attenuated mode only) is the cue's world position.
  function playGroup(name, bucket, pos) {
    return playGroupAt(name, bucket, 0, pos);
  }

  // bulletPos — a gunshot row's shooter position at its frame (the renderer's
  // sample, read-only); null in Off mode, so Off never touches the view.
  function bulletPos(row) {
    if (spatialMode !== SPATIAL_MODE.ATTENUATED || !spatialView || !spatialView.playerPos) return null;
    return spatialView.playerPos(row.slot, row.frame);
  }

  // --- clock cues ----------------------------------------------------------
  function playUtilInRange(fromTick, toTick) {
    for (const cue of utilCuesInRange(utilCues, fromTick, toTick)) {
      // The cue carries its bus (grenadeCues): only the C4 explosion
      // rides 'c4', every grenade detonation stays on 'utility'.
      playGroup(cue.name, cue.bucket || 'utility', cue.pos);
    }
  }

  // playThrowInRange — one throw sound per grenade_throw row in range,
  // on the UTILITY channel (a throw is utility audio, not a gunshot).
  function playThrowInRange(fromTick, toTick) {
    for (const cue of utilCuesInRange(throwHits, fromTick, toTick)) {
      playGroup(cue.name, 'utility', cue.pos);
    }
  }

  // playFootstepInRange — the player sounds (footstepCues: footsteps,
  // lands, jumps, fall damage) in (prevTick, curTick] on the FOOTSTEPS
  // bus. Called only inside the guarded block, so a seek/loop wrap/pause
  // re-seeds through cueGapJump like every other cue list (a scrub never
  // replays the steps it crossed). Steps run ~5–8/s per player — the
  // immediate-cue LIVE_CAP (drop the OLDEST still-playing source) is the
  // concurrency bound, exactly as for gunfire.
  function playFootstepInRange(fromTick, toTick) {
    for (const cue of utilCuesInRange(stepCues, fromTick, toTick)) {
      // The player who stepped (Attenuated mode only — Off returns null).
      const pos = spatialMode === SPATIAL_MODE.ATTENUATED ? footstepCuePos(spatialView, cue) : null;
      playGroup(cue.name, cue.bucket || 'footsteps', pos);
    }
  }

  // playDropInRange — the item landings (itemLandCues) on the DROPS bus. The
  // cue carries the landing's own position: Attenuated mode attenuates it
  // (spawnSource, diegetic bucket); Off plays it straight to the bus.
  function playDropInRange(fromTick, toTick) {
    for (const cue of utilCuesInRange(dropCues, fromTick, toTick)) {
      playGroup(cue.name, 'drops', cue.pos);
    }
  }

  function playKnifeInRange(fromTick, toTick) {
    for (const cue of utilCuesInRange(knifeHits, fromTick, toTick)) {
      // The guns bucket: a knife hit shares the gun fader/mute, and the
      // manifest's "Knife" group is the networked flesh-hit set.
      playGroup(cue.name, 'guns', cue.pos);
    }
  }

  // playHeadshotInRange — the lethal-headshot cues (headshotKillCues:
  // "Headshot dink" / "Headshot bare") in (prevTick, curTick] on the
  // GUNS channel — the same fader/mute as gunfire (the cue carries
  // bucket 'guns'). Called only inside the guarded block, so a seek /
  // loop wrap / paused scrub re-seeds through cueGapJump like every
  // other cue list (no jump exception — a scrub never replays the
  // kills it crossed).
  function playHeadshotInRange(fromTick, toTick) {
    for (const cue of utilCuesInRange(headshotHits, fromTick, toTick)) {
      playGroup(cue.name, cue.bucket || 'guns', cue.pos);
    }
  }

  // playActionInRange — the THREE played plant/defuse lifecycle cues,
  // all on the C4 bus (bombActionCues carries bucket 'c4' — the bomb's
  // own fader/mute, like the explosion and the beeps). The
  // plant-complete device cue is never built (bombActionCues — owner
  // instruction 2026-11-09), so nothing filters it out here.
  function playActionInRange(fromTick, toTick) {
    for (const cue of utilCuesInRange(actionCues, fromTick, toTick)) {
      playGroup(cue.name, 'c4', cue.pos);
    }
  }

  // playAnnouncerInRange — the announcer voice lines (roundEndCues +
  // bombAnnouncerCues + matchPointCues) in (prevTick, curTick] on the
  // ANNOUNCER bus. The window's cues go through announcerOrder first (the
  // pure "which cues are ordered" rule): a `bombdef` and a round-end line
  // in the SAME window start in the owner-observed order — the one place
  // two cues must not start together. The WHEN of that ordering is
  // re-measured HERE, at play time (owner instruction 2026-11-10, A3):
  // the defuse line is picked and played FIRST, and when its decoded
  // buffer carries a duration the round-win line starts at
  // `bombdef.duration + ANNOUNCER_SEQUENCE_GAP_S` — the line plays out,
  // then a beat of silence, then the win line (no more ~1.28 s of
  // overlap on a 1.776 s bombdef.wav). Fallbacks: no duration info →
  // announcerOrder's fixed ANNOUNCER_ORDER_DELAY_S; the defuse line did
  // NOT play at all (no buffer — pickReady/decode failed) → no delay for
  // the win line. Everything else starts on arrival, exactly like the
  // other cue lists (same open/closed window, same seek/pause guards —
  // it is called only inside the guarded block), which is what makes the
  // match-point stinger fire once per match-point round at freeze start
  // and re-seed on a seek.
  function playAnnouncerInRange(fromTick, toTick) {
    const win = utilCuesInRange(announcerCues, fromTick, toTick);
    if (!win.length) return;
    const ordered = announcerOrder(win);
    // The window's defuse cue, if any: play it first so the round-end
    // line's delay can depend on whether it actually sounded (and on how
    // long it is). Only bombdef windows sequence — every other window
    // keeps announcerOrder's delay 0.
    const defIdx = ordered.findIndex((c) => c && c.name === 'bombdef');
    let roundEndDelay = null; // null → keep announcerOrder's cue.delay
    if (defIdx >= 0) {
      const cue = ordered[defIdx];
      const buf = pickReady('bombdef'); // ONE pick: played AND measured
      const played = playBufferAt(buf, cue.bucket || 'announcer', cue.delay || 0);
      roundEndDelay = !played
        ? 0 // the defuse line did not play at all → never delay the win line
        : buf && Number.isFinite(buf.duration) && buf.duration > 0
          ? buf.duration + ANNOUNCER_SEQUENCE_GAP_S // the line's END, then a beat
          : ANNOUNCER_ORDER_DELAY_S; // no duration info → the fixed fallback
    }
    for (let i = 0; i < ordered.length; i++) {
      if (i === defIdx) continue; // already played above
      const cue = ordered[i];
      const delay =
        roundEndDelay != null && ROUND_END_LINES.has(String(cue.name)) ? roundEndDelay : cue.delay || 0;
      playGroupAt(cue.name, cue.bucket || 'announcer', delay);
    }
  }

  // playMatchPointJump — deliberate exception #2 (see the header
  // contract and matchPointCues): the match-point cues whose freeze start
  // the playhead jumped ACROSS (skip_freeze steps the whole freeze in
  // one frame; a forward scrub does the same), played on the announcer
  // bus. Reached only for a FORWARD jump with a real compare point — the
  // first frame and backward jumps re-seed silently, exactly as before —
  // and each cue tick plays at most once per engine (mpJumpFired), so
  // scrubbing back and forth over the same freeze cannot machine-gun the
  // 4.1 s stinger. A cue whose buffer is not decoded yet stays eligible
  // (nothing is recorded unless it actually started).
  // Cadence criterion (display transforms): cue timing is display only — it claims no game event.
  function playMatchPointJump(fromTick, toTick) {
    for (const cue of matchPointJumpCues(matchPointList, fromTick, toTick, mpJumpFired)) {
      if (playGroupAt(cue.name, cue.bucket || 'announcer', 0)) mpJumpFired.add(cue.tick);
    }
  }

  // playBulletsInRange — ONE gun sound per bullets.js row in range.
  // EVERY row plays: `draw` is the renderer's tracer selection, not a
  // sound filter (bullets.js contract — the real fire cadence). The rows
  // themselves are already guns-only and freeze-filtered there, so this
  // engine never re-checks either rule.
  function playBulletsInRange(fromTick, toTick) {
    for (const row of bulletCuesInRange(bullets, fromTick, toTick)) {
      playGroup(row.weapon, 'guns', bulletPos(row));
    }
  }

  // playDecoyInRange — the decoy's FAKE gunshots (the plan's scheduled
  // shots), on the GUNS channel with the mimic weapon's own samples
  // (decoyCues' comment): the noise is a gunshot, so it rides the gun
  // fader/mute. The plan is already the deterministic schedule (seeded
  // by landTick — same shots every redraw/seek), so a seek re-seeds the
  // compare point via cueGapJump like every other cue list.
  function playDecoyInRange(fromTick, toTick) {
    for (const cue of decoyCuesInRange(decoyShots, fromTick, toTick)) {
      // The decoy's rest position (Attenuated mode only — spawnSource
      // ignores positions in Off).
      playGroup(cue.weapon, 'guns', spatialMode === SPATIAL_MODE.ATTENUATED ? cue.pos : null);
    }
  }

  // --- C4 beep scheduler ---------------------------------------------------
  // One bomb's schedule at a time, queued ahead against an
  // AudioContext anchor (the voice engine's lookahead pattern —
  // audio.js LOOKAHEAD / DRIFT_S): beeps land at exact Web Audio times
  // instead of wherever a rAF frame happens to arrive, so the
  // accelerating cadence stays even. A re-seed (a seek or loop wrap, a
  // speed change, >BEEP_DRIFT_S of clock drift) drops the QUEUED —
  // not-yet-started — beeps and re-seeds the cursor, so a scrub NEVER
  // fast-forwards through the beeps it crossed (cueGapJump's contract)
  // and a beep that already sounded is never queued twice. While paused,
  // with the context suspended, or with no bomb ticking it goes silent.

  function stopSourceEntry(entry) {
    try {
      entry.src.stop();
    } catch {
      /* already ended */
    }
    try {
      entry.src.disconnect();
    } catch {
      /* already detached */
    }
    if (entry.level) {
      try {
        entry.level.disconnect();
      } catch {
        /* already detached */
      }
    }
    releaseAtten(entry);
  }

  // clearBeeps — stop and drop EVERY tracked beep (ringing and queued):
  // a re-arm belongs to a NEW schedule (a new bomb, or playback finding
  // the bomb again after a pause) and inherits nothing.
  function clearBeeps() {
    for (const entry of beepLive.splice(0)) stopSourceEntry(entry);
  }

  // cancelQueuedBeeps — drop only the beeps whose AudioContext time has
  // not arrived; an already-ringing beep plays out (≤180 ms) and removes
  // itself through onended.
  function cancelQueuedBeeps() {
    if (!ctx) return;
    for (let i = beepLive.length - 1; i >= 0; i--) {
      if (beepLive[i].when > ctx.currentTime) {
        stopSourceEntry(beepLive[i]);
        beepLive.splice(i, 1);
      }
    }
  }

  // cancelQueuedAnnouncer — the same not-yet-started rule for the
  // ANNOUNCER bus's FUTURE-scheduled lines (only announcerOrder queues
  // anything: every other cue starts with when = ctx.currentTime, so
  // `when > currentTime` selects exactly the lines waiting out their
  // defuse→win gap). A cueGapJump re-anchors the playback position, so a
  // line queued against the pre-seek clock must not fire after the scrub
  // (mirrors cancelQueuedBeeps — an already-ringing line plays out).
  // The gap is ≤ ~2 s, but a seek during it is a real interaction.
  function cancelQueuedAnnouncer() {
    if (!ctx) return;
    for (let i = live.length - 1; i >= 0; i--) {
      if (live[i].when > ctx.currentTime) {
        stopSourceEntry(live[i]);
        live.splice(i, 1);
      }
    }
  }

  // armC4Beeps — (re)build the schedule for `bomb` and anchor it at the
  // playhead: the cursor starts past the playhead (a beep the playhead
  // already reached is never queued) and the anchor maps its ticks onto
  // AudioContext time.
  function armC4Beeps(bomb, st) {
    clearBeeps();
    beepBombKey = `${bomb.plant.tick}|${bomb.stop}|${bomb.fuseEnd}|${bomb.site}`;
    beepTicks = c4BeepTicks(bomb.plant.tick, bomb.fuseEnd, tr);
    beepCursor = firstBeepAfter(beepTicks, st.tick);
    beepAnchor = { ctxNow: ctx.currentTime, tick: st.tick, speed: st.speed };
  }

  // c4BeepDrift — replay seconds between the anchor's mapping of time
  // and the engine's own clock (audio.js's drift test).
  function c4BeepDrift(st) {
    const expected = beepAnchor.tick / tr + (ctx.currentTime - beepAnchor.ctxNow) * beepAnchor.speed;
    return Math.abs(st.tick / tr - expected);
  }

  // reseedC4Beeps — the same-bomb re-seed: drop the queued beeps (their
  // `when` came from the anchor being replaced) and re-anchor here. The
  // new cursor floors at the LAST BEEP THAT ALREADY SOUNDED —
  // `wallTick` is where the old anchor says the replay should be right
  // now (a stalled rAF lets queued beeps fire while the replay clock is
  // frozen), never past what was actually queued. A BACKWARD seek floors
  // at the playhead instead: its region replays as playback re-crosses
  // it, exactly like the gun cues.
  function reseedC4Beeps(st) {
    cancelQueuedBeeps();
    const lastQueued = beepCursor > 0 ? beepTicks[beepCursor - 1] : -Infinity;
    const wallTick =
      beepAnchor.tick + (ctx.currentTime - beepAnchor.ctxNow) * tr * beepAnchor.speed;
    const fired = Math.min(wallTick, lastQueued);
    const floor = st.tick < prevTick ? st.tick : Math.max(st.tick, fired);
    beepCursor = firstBeepAfter(beepTicks, floor);
    beepAnchor = { ctxNow: ctx.currentTime, tick: st.tick, speed: st.speed };
  }

  function scheduleC4Beep(beatTick, bomb) {
    // Deterministic sample: the site picks the tone (c4BeepGroup) —
    // the whole fuse beeps the same normal beep.
    const name = c4BeepGroup(bomb.site);
    if (!name) return; // a site we cannot name — silence, never a guess
    const buf = pickReady(name);
    if (!buf) return; // not extracted / not decoded yet — silent, no error
    let when = beepAnchor.ctxNow + (beatTick - beepAnchor.tick) / (tr * beepAnchor.speed);
    // A re-anchor can leave `when` a hair in the past (drift is bounded
    // by BEEP_DRIFT_S) — a beep never starts before now.
    if (when < ctx.currentTime) when = ctx.currentTime;
    const pos = spatialMode === SPATIAL_MODE.ATTENUATED ? cuePosOf(bomb.plant) : null;
    spawnSource(buf, 'c4', when, beepLive, BEEP_TRACK_CAP, pos ? { pos } : null);
  }

  function updateC4Beeps(st, jump, running) {
    if (destroyed || !ctx) return;
    const bomb = running ? c4BombAt(bombRows, st.tick, tr) : null;
    if (!st.playing || !bomb) {
      // Pause, a suspended context or no ticking bomb (not planted yet,
      // defused, round over): silence the queued beeps and re-arm from
      // scratch when playback finds the bomb again.
      cancelQueuedBeeps();
      beepBombKey = '';
      beepAnchor = null;
      return;
    }
    const key = `${bomb.plant.tick}|${bomb.stop}|${bomb.fuseEnd}|${bomb.site}`;
    if (key !== beepBombKey || !beepAnchor) {
      armC4Beeps(bomb, st);
    } else if (jump || st.speed !== beepAnchor.speed || c4BeepDrift(st) > BEEP_DRIFT_S) {
      reseedC4Beeps(st);
    }
    const horizon = st.tick + BEEP_LOOKAHEAD * tr * st.speed;
    while (beepCursor < beepTicks.length && beepTicks[beepCursor] <= horizon) {
      scheduleC4Beep(beepTicks[beepCursor], bomb);
      beepCursor++;
    }
  }

  // stopBombSong — silence the countdown song and forget its window.
  function stopBombSong() {
    for (const entry of songLive.splice(0)) stopSourceEntry(entry);
    songKey = '';
    songSpeed = 0;
  }

  // updateBombSong — the countdown song's playback rule (bombSongWindow):
  // it runs only while playing, inside the window of a ticking bomb, and
  // it is ONE source that is started at the playhead's offset into the
  // file. Pause, a seek/jump, leaving the window, a speed change and a
  // window change all stop it; a play/seek that lands back inside the
  // window restarts it at the new offset. A same-tick redraw while
  // playing finds the source live and leaves it alone. The window is
  // sized from the decoded buffer's duration, so it moves once when the
  // buffer finishes decoding (the fallback length applies until then).
  function updateBombSong(st, jump, running) {
    if (destroyed || !ctx) return;
    const bomb = running ? c4BombAt(bombRows, st.tick, tr) : null;
    const buf = bomb ? pickReady(BOMB_SONG_GROUP) : null;
    const win = bomb
      ? bombSongWindow(bomb, tr, buf ? buf.duration : BOMB_SONG_FALLBACK_S)
      : null;
    const key = win ? `${bomb.plant.tick}|${win.start}|${win.end}` : '';
    const inWindow = st.playing && running && bombSongOffset(win, st.tick, tr) !== null;
    if (songLive.length && (!inWindow || jump || key !== songKey || st.speed !== songSpeed)) {
      stopBombSong();
    }
    if (!inWindow || songLive.length) return;
    if (!buf) return; // not extracted / not decoded yet — silent
    // A seek into the tail of the window past the file's end starts nothing.
    const offset = bombSongOffset(win, st.tick, tr, buf.duration);
    if (offset === null) return;
    if (!songGain) {
      // The song is announcer-category (owner ruling): it rides the announcer
      // bus, flat, with the gain that keeps its level at the old C4-bus level.
      songGain = ctx.createGain();
      songGain.gain.value = BOMB_SONG_GAIN * (C4_GAIN_SCALE / ANNOUNCER_GAIN_SCALE);
      songGain.connect(busFor(BOMB_SONG_BUCKET));
    }
    const entry = spawnSource(buf, BOMB_SONG_BUCKET, null, songLive, 1, {
      offset,
      rate: st.speed,
      out: songGain,
    });
    if (entry) {
      songKey = key;
      songSpeed = st.speed;
    }
  }

  // --- C4 ending sounds (C4_WHINE_* / C4_WARN_*) ----------------------------
  // The whine and the warning beeps are two one-shot cues placed at the
  // blast (c4EndingWindow). Each slot holds at most ONE live source, keyed
  // by the bomb window it started for and the rate it started at, exactly
  // like the countdown song: pause, a seek or jump, leaving the window, a
  // speed change and a window change all stop it; a play or seek that
  // lands back inside the window restarts it at the new file offset. A
  // sound that has run out of file never restarts (bombSongOffset).
  const endingSlots = Object.fromEntries(
    C4_ENDING_SLOTS.map((s) => [s.key, { ...s, live: [], key: '', speed: 0 }]),
  );
  function stopEnding(slot) {
    for (const entry of slot.live.splice(0)) stopSourceEntry(entry);
    slot.key = '';
    slot.speed = 0;
  }
  function updateC4Ending(st, jump, running) {
    if (destroyed || !ctx) return;
    const bomb = running ? c4BombAt(bombRows, st.tick, tr) : null;
    for (const slot of Object.values(endingSlots)) {
      const win = bomb ? c4EndingWindow(bomb, tr, slot.lead) : null;
      const key = win ? `${bomb.plant.tick}|${win.start}|${win.end}` : '';
      const inWindow = st.playing && running && bombSongOffset(win, st.tick, tr) !== null;
      if (slot.live.length && (!inWindow || jump || key !== slot.key || st.speed !== slot.speed)) {
        stopEnding(slot);
      }
      if (!inWindow || slot.live.length) continue;
      const buf = pickReady(slot.group); // not extracted / not decoded yet — silent
      if (!buf) continue;
      const offset = bombSongOffset(win, st.tick, tr, buf.duration);
      if (offset === null) continue;
      const pos = spatialMode === SPATIAL_MODE.ATTENUATED ? cuePosOf(bomb.plant) : null;
      const entry = spawnSource(buf, 'c4', null, slot.live, 1, {
        offset,
        rate: st.speed,
        level: slot.level,
        pos,
      });
      if (entry) {
        slot.key = key;
        slot.speed = st.speed;
      }
    }
  }

  function onEngineChange(st) {
    if (destroyed) return;
    flushCues(st.tick);
    // Silent resume retry when playback (re)starts: the platform may
    // grant the context by now — never a hint, never an error (a
    // rejected resume surfaces through the retry).
    if (st.playing && !lastPlaying) retry.attempt();
    lastPlaying = st.playing;
    const jump = cueGapJump(st.tick, prevTick, st.speed, tr);
    const running = !!ctx && ctx.state === 'running';
    // A jump re-anchors playback: any announcer line still WAITING out
    // its defuse→win delay was scheduled against the old clock and must
    // not fire after the scrub (mirrors cancelQueuedBeeps).
    if (jump) cancelQueuedAnnouncer();
    updateC4Beeps(st, jump, running);
    updateBombSong(st, jump, running);
    updateC4Ending(st, jump, running);
    // Spatial attenuation: glide on camera moves, snap on a seek or jump.
    applyAllAtten(jump);
    if (st.playing && running && !jump) {
      playUtilInRange(prevTick, st.tick);
      playThrowInRange(prevTick, st.tick);
      playKnifeInRange(prevTick, st.tick);
      playHeadshotInRange(prevTick, st.tick);
      playBulletsInRange(prevTick, st.tick);
      playDecoyInRange(prevTick, st.tick);
      playActionInRange(prevTick, st.tick);
      playAnnouncerInRange(prevTick, st.tick);
      playFootstepInRange(prevTick, st.tick);
      playDropInRange(prevTick, st.tick);
    } else if (st.playing && running && jump && prevTick != null && st.tick > prevTick) {
      // DELIBERATE EXCEPTION #2: a FORWARD jump across a match-point
      // round's freeze start still plays the stinger (skip_freeze jumps
      // the whole freeze in one step, so no ordinary frame ever crosses
      // its tick). Every OTHER cue list keeps re-seeding here.
      // Cadence criterion (display transforms): cue timing is display only — it claims no game event.
      playMatchPointJump(prevTick, st.tick);
    }
    // EVERY path advances the compare point: a seek, a loop wrap or a
    // paused scrub must not machine-gun the cues it crossed when
    // playback (or the context) comes back.
    prevTick = st.tick;
  }

  // rebuildCues re-derives the landmark cue lists (detonations, throws,
  // bounces, knife, headshot kills, the announcer lines), the footstep cue list and the
  // C4 beep scheduler's bomb rows
  // from the rows last pushed — called by setLandmarks, setRounds and
  // setSoundEvents
  // (either input may arrive second; the freeze gate and the
  // match-point scoreline both need the pair). The decoy plan is NOT
  // rebuilt here: it arrives pre-derived through setDecoyPlan
  // (lib/replay/decoy.js).
  // flushCues — consume the dirty flag: the setters (startEngine pushes 4-5 of
  // them) only mark the cue lists stale, and the first engine change rebuilds
  // once. Every cue-list reader runs under onEngineChange, so none sees a stale
  // list. The rebuild also asks the bank to decode the groups the cues use
  // first (nearest the playhead).
  function flushCues(tick) {
    if (!cuesDirty) return;
    cuesDirty = false;
    rebuildCues();
    if (!manifestSounds) return;
    const urls = [];
    for (const name of cueGroupOrder(
      [utilCues, throwHits, stepCues, dropCues, knifeHits, headshotHits, actionCues, announcerCues],
      tick,
      tr,
    )) {
      for (const u of manifestSounds[name] || []) urls.push(u);
    }
    if (urls.length > 0) soundBank.prioritize(urls);
  }

  function rebuildCues() {
    const cuesT0 = performance.now(); // frameprobe: 'sfx.rebuildCues' span
    const c = buildSfxCues({ landmarkRows, rounds, teams, soundEvents, manifestKeys });
    utilCues = c.utilCues;
    throwHits = c.throwHits;
    knifeHits = c.knifeHits;
    headshotHits = c.headshotHits;
    actionCues = c.actionCues;
    makerCache = null;
    stepCues = c.stepCues;
    dropCues = c.dropCues;
    matchPointList = c.matchPointList;
    announcerCues = c.announcerCues;
    bombRows = c.bombRows;
    frameProbe.mark('sfx.rebuildCues', performance.now() - cuesT0);
  }

  return {
    // setSpatialMode(mode) — Off | Attenuated (anything else is Off). Off ramps
    // any attenuated source back to unity; sources are never restarted.
    setSpatialMode(mode) {
      spatialMode = normalizeSpatialMode(mode);
      applyAllAtten(false);
    },
    // setSpatialView({project, size, playerPos, slotOf, frameOf}) — the renderer's
    // read-only projection, viewport size and player-position sample, plus the
    // steamId → slot and tick → frame lookups footsteps need. Replay wires it.
    setSpatialView(view) {
      spatialView = view || null;
      applyAllAtten(false);
    },
    // refreshSpatial() — re-read the camera now (paused camera moves).
    refreshSpatial() {
      applyAllAtten(false);
    },
    // prepareCues(tick) — build the cue lists NOW (the deferred step after
    // construction, before play) instead of inside the first engine emit:
    // the first onChange would otherwise pay the whole rebuild (~47 ms on
    // a real match, the probe's sfx.rebuildCues) in the first played frame.
    // Same flushCues the engine emit runs; a repeat call is a no-op.
    prepareCues(tick) {
      if (destroyed) return;
      flushCues(tick);
    },
    get state() {
      return {
        ready: total > 0 && loaded >= total && buffers.size > 0,
        total,
        error,
      };
    },
    // setLandmarks pushes the Replay's drawNorm rows (pre-bucketed by
    // landmarks.js); repeats are tolerated — the cue list is rebuilt
    // from scratch each call.
    setLandmarks(rows) {
      landmarkRows = rows || [];
      cuesDirty = true;
    },
    // setRounds hands over GetRounds' rows — the freeze gate the util,
    // knife and headshot cue lists are built under (rounds.js
    // inFreezeTime; the headshot list's counted gate reads the same rows
    // — bullets are freeze-filtered upstream in bullets.js) and the
    // scoreline the match-point cue derives its clinch decision from
    // (silence until this arrives).
    setRounds(rs) {
      rounds = rs || null;
      cuesDirty = true;
    },
    // setTeams hands over the analysis stream's teams rows (analysisstream.js
    // teamRows; [] while the analysis is pending). The match-point cue reads
    // its clinch flags from them and plays nothing without them.
    setTeams(rs) {
      teams = Array.isArray(rs) ? rs : [];
      cuesDirty = true;
    },
    // setSoundEvents pushes the match's sound_events rows (the Replay
    // fetches them ONLY after GetSoundEventPresence proved the match has
    // any — a match never re-imported under the sound work never calls
    // this, so its footsteps stay silent with no error). Rebuilds the
    // footstep cue list under it; tolerates a repeat push like setRounds.
    setSoundEvents(rows) {
      soundEvents = rows || [];
      cuesDirty = true;
    },
    // setBullets pushes the bullets.js rows (deriveBullets — globally
    // tick-sorted, guns-only, freeze-filtered; see bullets.js). Tolerates
    // a repeat push; compare points are engine-side and unaffected.
    setBullets(rows) {
      bullets = rows || [];
    },
    // setDecoyPlan pushes the decoy plan (lib/replay/decoy.js
    // buildDecoyPlan — {landTick, detTick, weapon, shots:[{tick}]} rows,
    // the SAME plan the renderer draws its rest icon + noise pulses
    // from). Flattened once into the fake-gunshot cue list; tolerates a
    // repeat push exactly like setBullets.
    setDecoyPlan(plan) {
      decoyShots = decoyCues(plan);
    },
    // playGroup is exported on the engine for one-off cues (and tests).
    playGroup,
    setVolume(v) {
      gunVol = Math.max(0, Math.min(1, Number(v) || 0));
      applyGains();
    },
    setUtilityVolume(v) {
      utilVol = Math.max(0, Math.min(1, Number(v) || 0));
      applyGains();
    },
    // setC4Volume — the C4 fader (beeps + the explosion), the same
    // 0..1 coercion as the other two sfx faders.
    setC4Volume(v) {
      c4Vol = Math.max(0, Math.min(1, Number(v) || 0));
      applyGains();
    },
    // setAnnouncerVolume — the announcer fader (the round/bomb voice
    // lines), the same 0..1 coercion as the other sfx faders.
    setAnnouncerVolume(v) {
      annVol = Math.max(0, Math.min(1, Number(v) || 0));
      applyGains();
    },
    // setFootstepsVolume — the FOOTSTEPS fader (the player-sound bus).
    // Same 0..1 coercion as the other sfx faders; its DEFAULT is 0.8
    // (FOOTSTEPS_VOL_DEFAULT — 80 %), but the bus ships MUTED (see
    // stepVol/stepMuted), so a caller that never calls setMuted stays
    // silent by construction even with the fader at 0.8.
    setFootstepsVolume(v) {
      stepVol = Math.max(0, Math.min(1, Number(v) || 0));
      applyGains();
    },
    // setDropsVolume — the DROPS fader (item landings). 0..1, default 0.8; the
    // bus ships muted (dropsMuted), so the fader alone never makes sound.
    setDropsVolume(v) {
      dropsVol = Math.max(0, Math.min(1, Number(v) || 0));
      applyGains();
    },
    // setMuted(bucket, m) — 'guns' | 'utility' | 'c4' | 'announcer' |
    // 'footsteps' | 'drops'. The engine only holds the flag; the popover persists
    // the toggle under its MUTE_PREFS key (like the faders). An
    // unknown bucket is ignored on purpose — it never silently mutes a
    // different bus.
    setMuted(bucket, m) {
      if (bucket === 'guns') gunMuted = !!m;
      else if (bucket === 'utility') utilMuted = !!m;
      else if (bucket === 'c4') c4Muted = !!m;
      else if (bucket === 'announcer') annMuted = !!m;
      else if (bucket === 'footsteps') stepMuted = !!m;
      else if (bucket === 'drops') dropsMuted = !!m;
      applyGains();
    },
    // playerSoundCues — the cues a player made (makerCues: footsteps, landings,
    // grenade detonations and throws, each with its steamId), tick-sorted,
    // rebuilt first when a push made them stale. Read by the renderer's sound
    // pulse, which asks the same heard predicate about each cue's bus.
    playerSoundCues() {
      if (destroyed) return [];
      if (cuesDirty) {
        cuesDirty = false;
        rebuildCues();
      }
      // Cached until the cue lists are rebuilt: the same array identity
      // between frames, so the renderer's pulse index is not rebuilt per draw.
      if (!makerCache) makerCache = makerCues({ stepCues, utilCues, throwHits, actionCues });
      return makerCache;
    },
    // pulseKey() — a string of everything the heard predicate reads that is
    // not a cue's own position: the bus volumes and mutes, the spatial mode and
    // the view size (the attenuation projection). The renderer's pulse index is
    // rebuilt when it changes (a fader or a mute), and never per frame.
    pulseKey() {
      if (destroyed) return 'destroyed';
      const parts = [spatialMode];
      for (const b of ['guns', 'utility', 'c4', 'announcer', 'footsteps', 'drops']) {
        const st = busState(b);
        parts.push(b, st.vol, st.muted ? 1 : 0);
      }
      const size = spatialView && spatialView.size ? spatialView.size() : null;
      if (size) parts.push(size.w, size.h);
      return parts.join('|');
    },
    // heardAt(bucket, group, pos) — would this group, on this bucket, be
    // heard NOW? The live half of the sound-pulse predicate (soundpulse.js
    // soundHeard): the bus's gain (volume and mute as the fader holds them),
    // the group's file present in the manifest, and in attenuated mode the
    // gain at the position's distance. Read by the renderer's pulse gate.
    heardAt(bucket, group, pos) {
      if (destroyed) return false;
      const b = busState(bucket);
      const hasFile = buffers.has(group) && buffers.get(group).length > 0;
      let attenGain = null;
      if (pos && spatialMode === SPATIAL_MODE.ATTENUATED && isDiegeticBucket(bucket) && spatialView && spatialView.project) {
        const size = spatialView.size ? spatialView.size() : null;
        if (size) attenGain = attenuationAt(rhoFor(spatialView.project(pos), size.w, size.h)).gain;
      }
      return soundHeard({ master: true, busGain: busGain(bucket, b.vol, b.muted), hasFile, attenGain });
    },
    // getCtx — the AudioContext (null before it exists). Read-only; the
    // dev-only close-and-reopen probe (closereopenprobe.js) reads it.
    getCtx: () => ctx,
    destroy() {
      destroyed = true;
      retry.clear(); // never leak the parked retry listeners
      offChange();
      // Every tracked source, cue and QUEUED beep alike — a scheduled
      // beep must not outlive its engine.
      const endingLive = Object.values(endingSlots).flatMap((slot) => slot.live.splice(0));
      for (const entry of live.splice(0).concat(beepLive.splice(0), songLive.splice(0), endingLive)) {
        stopSourceEntry(entry);
      }
      const c = ctx;
      ctx = null;
      if (c) {
        try {
          c.close();
        } catch {
          /* already closed */
        }
      }
    },
  };
}

