// exportAudio — the OFFLINE audio source for "Export video".
//
// createExportAudio() returns { render, attenuation } where render({fromTick,
// toTick, samples, sampleRate, channels}) resolves to `channels` planar
// Float32Arrays of `samples` each: the mix of every sound the live replay
// plays in that tick span. It is a hand-written mixer: NO AudioContext, no
// playback, no resampling by the platform. Live replay is untouched.
//
// Sources of truth (shared with the live engine, never copied):
//   - the cue lists come from sfx.js buildSfxCues (the same builders
//     createSfxEngine calls in rebuildCues);
//   - the per-bucket level/mute maths comes from sfx.js busGain;
//   - the C4 beep cadence (c4BeepTicks / c4BombAt), the bomb countdown song
//     window (bombSongWindow) and the decoy shot list come from the same
//     pure helpers;
//   - the attenuation curve is spatialgain.js attenuationAt / rhoFor.
//
// Timing. The driver (exportDriver.js) calls render for consecutive blocks
// of a piecewise-linear tick map: within one block a tick t lands at output
// sample  cursor + (t - fromTick) * samples / (toTick - fromTick). The block
// boundaries are the driver's own (tickAtSec), so events line up with the
// frames the canvas shows. A render whose fromTick is not the previous
// toTick starts a fresh span (state reset), so the same span always renders
// the same audio.
//
// Determinism. Variant choice (sfx's pickVariant, one random sample per
// variant group) is made ONCE per cue at build time, in cue order, from the
// injected rand. The live engine re-picks on every play; the export keeps
// one sample per event so two exports of one span are byte-identical.
//
// Spatial attenuation. Needs the projection of a cue's world position at its
// tick. The host passes `projection` = { project(pos, tick) -> {x, y} in
// viewport px, size() -> {w, h}, and optionally playerPos(slot, frame),
// slotOf(steamId), frameOf(tick) for footsteps and bullets (the same view
// shape sfx.js takes) }. Without `projection`, attenuation is OFF for every
// event (gain 1, no lowpass) and `attenuation` reports 'absent'. The live
// engine glides gains on camera moves; the export snaps each source to the
// projection at its start tick (live's new-source behaviour).
//
// Voice. Per player and per 1 s window: fetchVoicePCM(matchId, steamId,
// from, to) (16 kHz s16le mono from the sidecar), pitch-corrected with
// stretchPCM at speed != 1, then resampled to the output rate by linear
// interpolation (resampleLinear, documented there). Windows the server's
// sparse index proves empty are never fetched; muted or soloed-out players
// are never fetched. Fetched windows sit in a bounded LRU.
//
// Limits (stated, not silent). Attenuation is sampled once per source, not
// glided. Announcer sequencing uses the defuse line's measured duration
// for cues on the same tick only. A cue on a freeze-skipped span is dropped
// (settings.skipWindows), the same as live playback's jump re-seed.

import {
  AUDIO_VOL_DEFAULT,
  ANNOUNCER_GAIN_SCALE,
  ANNOUNCER_ORDER_DELAY_S,
  ANNOUNCER_SEQUENCE_GAP_S,
  BOMB_SONG_GAIN,
  BOMB_SONG_GROUP,
  C4_GAIN_SCALE,
  FOOTSTEPS_VOL_DEFAULT,
  MUTE_DEFAULTS,
  announcerOrder,
  bombSongWindow,
  C4_ENDING_SLOTS,
  makerCues,
  c4EndingWindow,
  busGain,
  buildSfxCues,
  c4BeepGroup,
  c4BeepTicks,
  c4BombAt,
  cuePosOf,
  decoyCues,
  footstepCuePos,
  pickVariant,
  utilCuesInRange,
} from './sfx.js';
import {
  BOMB_SONG_BUCKET,
  SPATIAL_CONSTANTS,
  SPATIAL_MODE,
  attenuationAt,
  isDiegeticBucket,
  normalizeSpatialMode,
  rhoFor,
} from './spatialgain.js';
import { soundHeard } from './soundpulse.js';
import { stretchPCM } from './stretch.js';
import { buildVoiceWindowIndex, voiceWindowTicks, windowHasVoice } from './voicewindows.js';

export const EXPORT_AUDIO_RATE = 48000;
export const VOICE_RATE = 16000;
// Bounded LRU of fetched, stretched voice windows (each is 1 s of 16 kHz PCM).
export const VOICE_CACHE_MAX = 32;

const TWO_PI = Math.PI * 2;

// resampleLinear(samples, fromRate, toRate) — linear-interpolation resampler.
// Output length is round(n * toRate / fromRate); output i reads the input at
// position i * fromRate / toRate. Linear interpolation is the documented
// choice: it is cheap, deterministic, and voice is band-limited speech at
// 16 kHz (the 8 kHz Nyquist sits above the speech band where it matters).
// Equal rates return a copy. Non-finite input samples are read as silence.
export function resampleLinear(samples, fromRate, toRate) {
  if (!(fromRate > 0) || !(toRate > 0)) throw new RangeError('resampleLinear needs positive rates');
  const n = samples ? samples.length : 0;
  if (n === 0) return new Float32Array(0);
  if (fromRate === toRate) return Float32Array.from(samples, (v) => (Number.isFinite(v) ? v : 0));
  const outLen = Math.round((n * toRate) / fromRate);
  const out = new Float32Array(outLen);
  const step = fromRate / toRate;
  const at = (k) => {
    const v = samples[k];
    return Number.isFinite(v) ? v : 0;
  };
  for (let i = 0; i < outLen; i++) {
    const pos = i * step;
    const i0 = Math.floor(pos);
    const frac = pos - i0;
    const a = at(Math.min(i0, n - 1));
    const b = i0 + 1 < n ? at(i0 + 1) : a;
    out[i] = a + (b - a) * frac;
  }
  return out;
}

// lowpassCoefs — RBJ second-order lowpass, the same topology as the Web
// Audio BiquadFilter the live engine uses (Q from SPATIAL_CONSTANTS).
function lowpassCoefs(cutoffHz, sampleRate) {
  const f = Math.min(cutoffHz, sampleRate / 2 - 1);
  const w0 = (TWO_PI * f) / sampleRate;
  const cosw = Math.cos(w0);
  const alpha = Math.sin(w0) / (2 * SPATIAL_CONSTANTS.FILTER_Q);
  const a0 = 1 + alpha;
  return {
    b0: (1 - cosw) / 2 / a0,
    b1: (1 - cosw) / a0,
    b2: (1 - cosw) / 2 / a0,
    a1: (-2 * cosw) / a0,
    a2: (1 - alpha) / a0,
  };
}

// toMono — a buffer-like (AudioBuffer or {getChannelData} or {channels}) as
// one Float32Array, channels averaged. Returns { data, sampleRate }.
function toMono(buf) {
  const sr = Number(buf.sampleRate) > 0 ? Number(buf.sampleRate) : EXPORT_AUDIO_RATE;
  const chans = [];
  if (typeof buf.getChannelData === 'function') {
    for (let c = 0; c < (buf.numberOfChannels || 1); c++) chans.push(buf.getChannelData(c));
  } else if (Array.isArray(buf.channels)) {
    for (const c of buf.channels) chans.push(c);
  } else if (buf.data) {
    chans.push(buf.data);
  }
  if (chans.length === 0) return { data: new Float32Array(0), sampleRate: sr };
  const n = chans[0].length;
  if (chans.length === 1) return { data: chans[0], sampleRate: sr };
  const out = new Float32Array(n);
  for (const ch of chans) for (let i = 0; i < n; i++) out[i] += ch[i] / chans.length;
  return { data: out, sampleRate: sr };
}

// createExportAudio(opts) — see the header. opts:
//   matchId, tickRate
//   cueInputs   { landmarkRows, rounds, teams, soundEvents, bullets, decoyPlan,
//                 manifestKeys (Set | null) }
//   settings    { speed?=1, spatial?='attenuated', skipWindows?=[{start,end}],
//                 levels?, mutes?, voice? { level, mutedAll, solo, muted,
//                 levels }, players?=[steamId], voiceWindows? (GetVoiceIndex
//                 result, fails open without it), matchEndTick? (the match's
//                 DurationTicks: voice windows start before it and are clipped
//                 to it; absent or <= 0 = no bound) }
//   fetchVoicePCM?  (matchId, steamId, from, to) -> {sampleRate, samples}
//   bank        { variants(name) -> buffer-like[] | null }
//   projection? see the header
//   rand?       () -> [0,1), default Math.random (used at build only)
export function createExportAudio({
  matchId,
  tickRate,
  cueInputs = {},
  settings = {},
  fetchVoicePCM = null,
  bank,
  projection = null,
  rand = Math.random,
}) {
  if (!bank || typeof bank.variants !== 'function') throw new RangeError('createExportAudio needs bank.variants');
  const tr = Number(tickRate) > 0 ? Number(tickRate) : 64;
  const speed = settings.speed === undefined ? 1 : Number(settings.speed);
  if (!(speed > 0) || !Number.isFinite(speed)) throw new RangeError(`speed must be > 0 (got ${settings.speed})`);
  const spatialOn = normalizeSpatialMode(settings.spatial ?? SPATIAL_MODE.ATTENUATED) === SPATIAL_MODE.ATTENUATED;
  const attenuationActive = spatialOn && !!projection && typeof projection.project === 'function';
  const attenuation = !spatialOn ? 'off' : attenuationActive ? 'projection' : 'absent';
  const skipWindows = Array.isArray(settings.skipWindows) ? settings.skipWindows : [];
  const levels = {
    guns: AUDIO_VOL_DEFAULT,
    utility: AUDIO_VOL_DEFAULT,
    c4: AUDIO_VOL_DEFAULT,
    announcer: AUDIO_VOL_DEFAULT,
    footsteps: FOOTSTEPS_VOL_DEFAULT,
    drops: AUDIO_VOL_DEFAULT,
    ...(settings.levels || {}),
  };
  const mutes = { ...MUTE_DEFAULTS, ...(settings.mutes || {}) };
  const voiceCfg = settings.voice || {};
  const voiceLevel = Number.isFinite(voiceCfg.level) ? voiceCfg.level : AUDIO_VOL_DEFAULT;
  const voiceSolo = voiceCfg.solo instanceof Set ? voiceCfg.solo : new Set();
  const voiceMuted = voiceCfg.muted instanceof Set ? voiceCfg.muted : new Set();
  const voiceLevels = voiceCfg.levels instanceof Map ? voiceCfg.levels : new Map();
  const mutedAll = voiceCfg.mutedAll === true;
  const players = Array.isArray(settings.players) ? settings.players.map(String) : [];
  const voiceIndex = settings.voiceWindows ? buildVoiceWindowIndex(settings.voiceWindows, voiceWindowTicks(tr)) : null;
  const wt = voiceWindowTicks(tr);
  // The match end bounds every voice window: the server rejects a window at or
  // past DurationTicks (HTTP 400 "empty tick range"). Absent = unbounded.
  const matchEnd = Number(settings.matchEndTick) > 0 ? Number(settings.matchEndTick) : null;

  // audible(sid) — the live rule (audio.js): mute-all beats solo, solo beats mutes.
  const audible = (sid) => {
    if (mutedAll) return false;
    if (voiceSolo.size) return voiceSolo.has(sid);
    return !voiceMuted.has(sid);
  };

  const inSkip = (tick) => {
    for (const w of skipWindows) if (tick >= w.start && tick < w.end) return true;
    return false;
  };


  // ---- build (once) -------------------------------------------------------
  const cues = buildSfxCues({
    landmarkRows: cueInputs.landmarkRows || [],
    rounds: cueInputs.rounds ?? null,
    teams: cueInputs.teams || [],
    soundEvents: cueInputs.soundEvents || [],
    manifestKeys: cueInputs.manifestKeys ?? null,
  });

  // variantsOf(name) — the non-empty buffers of one manifest group, in manifest order.
  const variantsOf = (name) => {
    const v = bank.variants(name);
    return Array.isArray(v) ? v.filter(Boolean) : [];
  };
  // pickIndex — one variant index for one cue, via sfx's pickVariant and the
  // injected rand. -1 when the group has no decoded variant (silence).
  const pickIndex = (name) => {
    const n = variantsOf(name).length;
    if (n === 0) return -1;
    return pickVariant(
      Array.from({ length: n }, (_, i) => i),
      rand,
    );
  };

  // attenuatesHere — whether a cue of this bucket with this position takes a gain/lowpass.
  const attenuatesHere = (bucket, pos) => attenuationActive && spatialOn && isDiegeticBucket(bucket) && !!pos;

  // makeCue — one played event: tick, group name, bucket, the one variant
  // pick, its world position (null = no attenuation) and an optional delay.
  const makeCue = (tick, name, bucket, pos, delay = 0) => ({
    tick,
    name,
    bucket,
    pos: attenuatesHere(bucket, pos) ? pos : null,
    variant: pickIndex(name),
    delay,
  });

  const lists = [];
  for (const c of cues.utilCues) lists.push(makeCue(c.tick, c.name, c.bucket || 'utility', c.pos));
  for (const c of cues.throwHits) lists.push(makeCue(c.tick, c.name, 'utility', c.pos));
  for (const c of cues.knifeHits) lists.push(makeCue(c.tick, c.name, 'guns', c.pos));
  for (const c of cues.headshotHits) lists.push(makeCue(c.tick, c.name, c.bucket || 'guns', c.pos));
  for (const c of cues.actionCues) lists.push(makeCue(c.tick, c.name, 'c4', c.pos));
  for (const c of cues.dropCues) lists.push(makeCue(c.tick, c.name, 'drops', c.pos));
  for (const c of cues.stepCues) {
    const pos = attenuationActive && spatialOn ? footstepCuePos(projection, c) : null;
    lists.push(makeCue(c.tick, c.name, c.bucket || 'footsteps', pos));
  }

  // Announcer: per tick group, announcerOrder decides WHICH line waits; the
  // defuse line's own measured duration decides WHEN (same-tick groups only).
  const annByTick = new Map();
  for (const c of cues.announcerCues) {
    if (!annByTick.has(c.tick)) annByTick.set(c.tick, []);
    annByTick.get(c.tick).push(c);
  }
  for (const group of annByTick.values()) {
    const ordered = announcerOrder(group);
    const built = ordered.map((c) => makeCue(c.tick, c.name, c.bucket || 'announcer', null, c.delay || 0));
    const defIdx = built.findIndex((c) => c.name === 'bombdef');
    if (defIdx >= 0 && built[defIdx].variant >= 0) {
      const buf = variantsOf('bombdef')[built[defIdx].variant];
      const dur = buf.duration ?? buf.length / (buf.sampleRate || EXPORT_AUDIO_RATE);
      const winDelay = dur > 0 ? dur + ANNOUNCER_SEQUENCE_GAP_S : ANNOUNCER_ORDER_DELAY_S;
      built.forEach((c, i) => {
        if (i !== defIdx && c.delay > 0) c.delay = winDelay;
      });
    }
    lists.push(...built);
  }

  // Bullets: the shooter's position at its frame when the host supplies playerPos.
  const bulletList = (cueInputs.bullets || []).map((r) => {
    const pos =
      attenuationActive && spatialOn && projection.playerPos ? projection.playerPos(r.slot, r.frame) || null : null;
    return makeCue(r.tick, r.weapon, 'guns', pos);
  });
  const decoyList = decoyCues(cueInputs.decoyPlan || []).map((c) => makeCue(c.tick, c.weapon, 'guns', c.pos));

  // C4 beeps and the countdown song, per bomb (the live scheduler's rules:
  // beeps only while the bomb is ticking, i.e. before `stop`).
  const bombRows = cues.bombRows;
  const beeps = [];
  const songs = [];
  const endings = [];
  const seenBomb = new Set();
  for (const p of bombRows.plants) {
    const bomb = c4BombAt(bombRows, p.tick, tr);
    if (!bomb) continue;
    const key = `${bomb.plant.tick}|${bomb.stop}|${bomb.fuseEnd}|${bomb.site}`;
    if (seenBomb.has(key)) continue;
    seenBomb.add(key);
    const name = c4BeepGroup(bomb.site);
    if (name && variantsOf(name).length) {
      const pos = cuePosOf(bomb.plant);
      for (const t of c4BeepTicks(bomb.plant.tick, bomb.fuseEnd, tr)) {
        if (t < bomb.stop) beeps.push(makeCue(t, name, 'c4', pos));
      }
    }
    const songBufs = variantsOf(BOMB_SONG_GROUP);
    if (songBufs.length) {
      const buf = songBufs[pickIndex(BOMB_SONG_GROUP)];
      const dur = buf.duration ?? buf.length / (buf.sampleRate || EXPORT_AUDIO_RATE);
      const win = bombSongWindow(bomb, tr, dur);
      if (win) songs.push({ win, buf });
    }
  }
  // The planted C4's ending sounds (the whine and the warning beeps): one
  // per slot per bomb, placed by the same window the live scheduler uses
  // (c4EndingWindow via c4BombAt). A group with no decoded file is silent.
  for (const p of bombRows.plants) {
    const bomb = c4BombAt(bombRows, p.tick, tr);
    if (!bomb) continue;
    for (const slot of C4_ENDING_SLOTS) {
      const bufs = variantsOf(slot.group);
      if (!bufs.length) continue;
      const win = c4EndingWindow(bomb, tr, slot.lead);
      if (!win) continue;
      endings.push({ win, buf: bufs[pickIndex(slot.group)], slot, pos: cuePosOf(bomb.plant) });
    }
  }
  const byTick = (a, b) => a.tick - b.tick;
  const played = {
    lists: lists.sort(byTick),
    bullets: bulletList.sort(byTick),
    decoys: decoyList.sort(byTick),
    beeps: beeps.sort(byTick),
  };

  // ---- per-span state -------------------------------------------------------
  const monoCache = new Map(); // buffer object -> { mono, byRate }
  const bankAt = (buf, rate) => {
    let entry = monoCache.get(buf);
    if (!entry) {
      entry = { mono: toMono(buf), byRate: new Map() };
      monoCache.set(buf, entry);
    }
    if (!entry.byRate.has(rate)) {
      entry.byRate.set(rate, resampleLinear(entry.mono.data, entry.mono.sampleRate, rate));
    }
    return entry.byRate.get(rate);
  };
  const variantAt = (name, idx) => (idx >= 0 ? variantsOf(name)[idx] || null : null);

  const voiceCache = new Map(); // `${sid}|${W}` -> Promise<{data, rate}|null>, LRU
  const voiceWindow = (sid, from, to) => {
    const key = `${sid}|${from}`;
    if (voiceCache.has(key)) {
      const hit = voiceCache.get(key);
      voiceCache.delete(key);
      voiceCache.set(key, hit);
      return hit;
    }
    const p = (async () => {
      const res = await fetchVoicePCM(matchId, sid, from, to);
      const n = (res && res.samples && res.samples.length) || 0;
      if (n === 0) return null;
      const f32 = new Float32Array(n);
      for (let i = 0; i < n; i++) f32[i] = res.samples[i] / 32768;
      const rate = res.sampleRate || VOICE_RATE;
      return { data: speed === 1 ? f32 : stretchPCM(f32, rate, 1 / speed), rate };
    })();
    voiceCache.set(key, p);
    while (voiceCache.size > VOICE_CACHE_MAX) voiceCache.delete(voiceCache.keys().next().value);
    return p;
  };

  let st = null;
  const freshSpan = (fromTick) => ({
    cursor: 0, // output sample index of the next block's first sample
    lastTo: fromTick,
    sources: [],
    voiceWindows: new Map(), // `${sid}|${W}` -> W, windows already activated
    songsStarted: new Set(),
    endingsStarted: new Set(),
  });

  // gainOf — the bucket's bus gain (sfx.js busGain: fader × calibration, or 0 muted).
  const gainOf = (bucket) => busGain(bucket, levels[bucket] ?? AUDIO_VOL_DEFAULT, mutes[bucket] === true);

  // attenuationFor — the snap gain and cutoff for a diegetic cue at its tick.
  const attenuationFor = (cue) => {
    if (!cue.pos || !attenuationActive) return { gain: 1, cutoffHz: null };
    const size = projection.size ? projection.size() : null;
    if (!size) return { gain: 1, cutoffHz: null };
    const target = attenuationAt(rhoFor(projection.project(cue.pos, cue.tick), size.w, size.h));
    const cutoffHz = target.cutoffHz >= SPATIAL_CONSTANTS.CUTOFF_TOP_HZ ? null : target.cutoffHz;
    return { gain: target.gain, cutoffHz };
  };

  // addSource — register one source; a zero-gain source is never mixed.
  const addSource = (blk, data, startSample, { offset = 0, rate = 1, gain, cutoffHz = null, endTick = null }) => {
    if (!data || data.length === 0 || !(gain > 0)) return;
    st.sources.push({
      data,
      start: Math.round(startSample),
      offset,
      rate,
      gain,
      endTick,
      done: false,
      coef: cutoffHz ? lowpassCoefs(cutoffHz, blk.sampleRate) : null,
      x1: 0,
      x2: 0,
      y1: 0,
      y2: 0,
    });
  };

  // playEvent — one played cue becomes a source at its tick's sample (+ delay).
  const playEvent = (blk, cue, sampleOf) => {
    const buf = variantAt(cue.name, cue.variant);
    if (!buf) return;
    const a = attenuationFor(cue);
    addSource(blk, bankAt(buf, blk.sampleRate), sampleOf(cue.tick) + (cue.delay || 0) * blk.sampleRate, {
      gain: gainOf(cue.bucket) * a.gain,
      cutoffHz: a.cutoffHz,
    });
  };

  // activateEndings — a C4 ending sound starts when its window first overlaps
  // a block, exactly like the countdown song: a window that opened before the
  // span starts at the span's first sample, offset into the file by the time
  // already elapsed; a span past the file's end starts nothing. The source
  // rides the C4 bus at the slot's event volume and the bomb's attenuation.
  const activateEndings = (blk, sampleOf) => {
    endings.forEach((e, i) => {
      if (st.endingsStarted.has(i)) return;
      if (!(e.win.start < blk.toTick && e.win.end > blk.fromTick)) return;
      st.endingsStarted.add(i);
      const fileSec = e.buf.duration ?? e.buf.length / (e.buf.sampleRate || EXPORT_AUDIO_RATE);
      const offsetSec = Math.max(0, (blk.fromTick - e.win.start) / tr);
      if (offsetSec >= fileSec) return;
      const startSample = e.win.start >= blk.fromTick ? sampleOf(e.win.start) : blk.start;
      const offset = Math.round(offsetSec * blk.sampleRate);
      const a = attenuationFor({ pos: attenuatesHere('c4', e.pos) ? e.pos : null });
      addSource(blk, bankAt(e.buf, blk.sampleRate), startSample, {
        offset,
        rate: speed,
        gain: gainOf('c4') * e.slot.level * a.gain,
        cutoffHz: a.cutoffHz,
        endTick: e.win.end,
      });
    });
  };

  // activateSongs — a countdown song starts when its window first overlaps a
  // block. A window that opened before the span starts at the span's first
  // sample, offset into the file by the replay time already elapsed.
  const activateSongs = (blk, sampleOf) => {
    songs.forEach((s, i) => {
      if (st.songsStarted.has(i)) return;
      if (!(s.win.start < blk.toTick && s.win.end > blk.fromTick)) return;
      st.songsStarted.add(i);
      let startSample = blk.start;
      let offset = 0;
      if (s.win.start >= blk.fromTick) startSample = sampleOf(s.win.start);
      else offset = Math.round(((blk.fromTick - s.win.start) / tr) * blk.sampleRate);
      // The song rides the announcer bus through its own stage (live: songGain).
      const gain = BOMB_SONG_GAIN * (C4_GAIN_SCALE / ANNOUNCER_GAIN_SCALE) * gainOf(BOMB_SONG_BUCKET);
      addSource(blk, bankAt(s.buf, blk.sampleRate), startSample, {
        offset,
        rate: speed,
        gain,
        endTick: s.win.end,
      });
    });
  };

  // activateVoice — fetch and start every audible, non-empty voice window that
  // overlaps the block. A window that began before the span starts at the
  // span's first sample, offset into its stretched buffer.
  const activateVoice = async (blk, sampleOf) => {
    if (!fetchVoicePCM || players.length === 0) return;
    const jobs = [];
    const firstW = Math.floor(blk.fromTick / wt) * wt - wt;
    for (let W = firstW; W < blk.toTick; W += wt) {
      if (W + wt <= blk.fromTick) continue;
      // Clamp to [0, matchEnd): a window at or past the end is never fetched,
      // and one that straddles it is clipped to it. Frames past the end are
      // silence (no source covers them).
      if (W < 0 || (matchEnd != null && W >= matchEnd)) continue;
      const to = matchEnd != null ? Math.min(W + wt, matchEnd) : W + wt;
      for (const sid of players) {
        const key = `${sid}|${W}`;
        if (st.voiceWindows.has(key) || !audible(sid)) continue;
        if (!windowHasVoice(voiceIndex, sid, W)) continue;
        st.voiceWindows.set(key, W);
        jobs.push({ sid, W, to });
      }
    }
    const pcm = await Promise.all(jobs.map((j) => voiceWindow(j.sid, j.W, j.to)));
    jobs.forEach((j, i) => {
      const w = pcm[i];
      if (!w || !w.data.length) return;
      let startSample = blk.start;
      let offset = 0;
      if (j.W >= blk.fromTick) startSample = sampleOf(j.W);
      else offset = Math.round(((blk.fromTick - j.W) / (tr * speed)) * blk.sampleRate);
      const level = voiceLevel * (voiceLevels.get(j.sid) ?? 1);
      addSource(blk, resampleLinear(w.data, w.rate, blk.sampleRate), startSample, { offset, gain: level });
    });
    for (const [key, W] of st.voiceWindows) if (W + wt <= blk.fromTick) st.voiceWindows.delete(key);
  };

  // mixBlock — add every active source's samples for this block into planes.
  const mixBlock = (blk, planes, sampleOf) => {
    const blockEnd = blk.start + blk.samples;
    for (const src of st.sources) {
      if (src.done) continue;
      let endSample = blockEnd;
      if (src.endTick != null && src.endTick <= blk.toTick) {
        endSample = Math.min(endSample, Math.max(blk.start, Math.round(sampleOf(src.endTick))));
        src.done = true;
      }
      const d = src.data;
      const n = d.length;
      for (let j = Math.max(src.start, blk.start); j < endSample; j++) {
        const pos = src.offset + (j - src.start) * src.rate;
        const i0 = Math.floor(pos);
        if (i0 >= n) {
          src.done = true;
          break;
        }
        if (i0 < 0) continue;
        const frac = pos - i0;
        const a = d[i0];
        const b = i0 + 1 < n ? d[i0 + 1] : a;
        let x = a + (b - a) * frac;
        if (src.coef) {
          const c = src.coef;
          const y = c.b0 * x + c.b1 * src.x1 + c.b2 * src.x2 - c.a1 * src.y1 - c.a2 * src.y2;
          src.x2 = src.x1;
          src.x1 = x;
          src.y2 = src.y1;
          src.y1 = y;
          x = y;
        }
        const v = x * src.gain;
        const o = j - blk.start;
        for (let ch = 0; ch < planes.length; ch++) planes[ch][o] += v;
      }
    }
    // Drop sources that ended at or before the next block's first sample.
    const nextStart = blockEnd;
    st.sources = st.sources.filter((s) => {
      if (s.done) return false;
      const endS = s.start + (s.data.length - s.offset) / s.rate;
      return endS > nextStart;
    });
  };

  // ---- the renderer ----------------------------------------------------------
  const counters = { cues: 0 };
  return {
    // 'off' (spatial audio off), 'projection' (attenuation live), or
    // 'absent' (attenuation requested but no projection: every cue is gain 1).
    attenuation,
    counters,
    // makerSounds — the cues a player made (sfx.js makerCues over the export's
    // own cue lists): the same list the live engine's playerSoundCues returns.
    makerSounds: makerCues(cues),
    // heard(bucket, group, pos) — would this group be heard in this export?
    // The offline half of the sound-pulse predicate (soundpulse.js soundHeard):
    // the export's own bus gain (levels and mutes), the group's file in the
    // bank, and the attenuation at the position's distance. The live engine's
    // heardAt answers the same question for the live replay.
    heard(bucket, group, pos) {
      let attenGain = null;
      if (pos && attenuationActive && isDiegeticBucket(bucket)) {
        const size = projection.size ? projection.size() : null;
        if (size) attenGain = attenuationAt(rhoFor(projection.project(pos), size.w, size.h)).gain;
      }
      return soundHeard({
        master: true,
        busGain: gainOf(bucket),
        hasFile: variantsOf(group).length > 0,
        attenGain,
      });
    },
    async render({ fromTick, toTick, samples, sampleRate, channels }) {
      if (!Number.isFinite(fromTick) || !Number.isFinite(toTick) || toTick < fromTick) {
        throw new RangeError('render needs finite fromTick <= toTick');
      }
      if (!Number.isInteger(samples) || samples < 0) throw new RangeError('render needs integer samples >= 0');
      if (!Number.isInteger(channels) || channels < 1) throw new RangeError('render needs integer channels >= 1');
      if (!(sampleRate > 0)) throw new RangeError('render needs sampleRate > 0');
      // A render that does not continue the previous span starts fresh, so
      // the same span renders the same audio no matter what came before.
      if (!st || st.lastTo !== fromTick) st = freshSpan(fromTick);
      const blk = { fromTick, toTick, samples, sampleRate, start: st.cursor };
      const sampleOf = (t) =>
        toTick > fromTick ? blk.start + ((t - fromTick) * samples) / (toTick - fromTick) : blk.start;
      const planes = Array.from({ length: channels }, () => new Float32Array(samples));

      for (const c of utilCuesInRange(played.lists, fromTick, toTick)) {
        if (inSkip(c.tick)) continue;
        counters.cues += 1;
        playEvent(blk, c, sampleOf);
      }
      for (const list of [played.bullets, played.decoys, played.beeps]) {
        for (const c of utilCuesInRange(list, fromTick, toTick)) {
          if (inSkip(c.tick)) continue;
          counters.cues += 1;
          playEvent(blk, c, sampleOf);
        }
      }
      activateSongs(blk, sampleOf);
      activateEndings(blk, sampleOf);
      await activateVoice(blk, sampleOf);

      mixBlock(blk, planes, sampleOf);
      for (const p of planes) for (let i = 0; i < p.length; i++) p[i] = Math.max(-1, Math.min(1, p[i]));
      st.cursor += samples;
      st.lastTo = toTick;
      planes.attenuation = attenuation;
      return planes;
    },
  };
}
