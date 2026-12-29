// soundpulse.js — the red SOUND PULSE: a hidden team's positional sound
// (today: gunfire) shown on the map as one red bloom pinned to the point it
// happened. Pure helpers, shared by the live replay and the video export.
//
// Two rules decide what shows:
//   1. the sound must be one the replay would PLAY (soundHeard): the master
//      on, the bus audible (volume above 0, not muted), the group's file
//      present, and in attenuated mode the gain at its distance above
//      silence. A muted bus still starts its sources at gain 0, so "a source
//      was started" is never the test. The live engine and the offline
//      mixer both build their answer through this one predicate.
//   2. the maker must be on the HIDDEN team (the caller's tint): a shown
//      team's sounds, the bomb's own sounds, the announcer and the music
//      never pulse.
//
// Selection is one pulse per maker: the newest eligible sound of a maker
// inside one bloom cycle (SOUND_PULSE_PERIOD_S is the voice bloom's own
// period, so the look and the duration match the talking pulse). A burst of
// fire from one player is one red bloom, not a stack of them.

// The gain below which a positional sound counts as silent. The attenuation
// curve's floor is -36 dB (spatialgain.js GAIN_FLOOR_DB), so today no
// positional sound falls under this; the test stays so a future curve that
// does is honoured.
export const SOUND_PULSE_SILENCE_GAIN = 0.001;

// soundHeard — would this cue be heard by the listener now?
//   master     — the replay sound as a whole (a number: > 0 is on; a boolean
//                false is off); absent means on
//   busGain    — busGain(bucket, level, muted): the bus's linear gain
//   hasFile    — the group's sound file exists (extracted, decodable or not
//                yet decoded: the file is what decides, not the decode)
//   attenGain  — the positional gain at the cue's distance, or null/absent
//                for a cue with no attenuation (flat, or no position)
// Pure.
export function soundHeard({ master, busGain, hasFile, attenGain = null } = {}) {
  if (master === false || (typeof master === 'number' && !(master > 0))) return false;
  if (!hasFile) return false;
  if (!(Number.isFinite(busGain) && busGain > 0)) return false;
  if (attenGain != null && !(attenGain > SOUND_PULSE_SILENCE_GAIN)) return false;
  return true;
}

// pulsesAt — the pulses to draw at replay tick `tick`, one bloom per maker
// at a time. A maker's sounds come in bursts (a rifle fires ten shots a
// second), so a bloom is started by a shot that comes at least one bloom
// cycle (periodS) after the last bloom started, and the bloom runs its one
// cycle from that shot. A burst therefore draws one full bloom per cycle,
// the same as the talking pulse's loop, rather than a bloom restarting on
// every shot and never getting past the dot. Each maker is walked in tick
// order from its first shot, so the answer depends only on the tick (a seek
// lands on the same bloom). `rows` must be tick-sorted (deriveBullets'
// contract). `makerOf(row)` is the maker's key, or null for a row that is
// not eligible; `heard(row)` is asked only for the bloom's starting shot, so
// a bloom whose sound would not play is not drawn. Returns [{ row, age }] in
// maker order, age in seconds since the bloom's start. Pure.
export function pulsesAt(rows, tick, tickRate, periodS, { makerOf, heard }) {
  if (!Array.isArray(rows) || !Number.isFinite(tick) || !(tickRate > 0) || !(periodS > 0)) return [];
  const cycle = periodS * tickRate; // ticks per bloom cycle
  const start = new Map(); // maker → the row that started its current bloom
  for (const r of rows) {
    if (!r || !Number.isFinite(r.tick)) continue;
    if (r.tick > tick) break; // tick-sorted: nothing later can have started yet
    const key = makerOf(r);
    if (key == null) continue;
    const cur = start.get(key);
    if (!cur || r.tick - cur.tick >= cycle) start.set(key, r);
  }
  const out = [];
  for (const [, row] of start) {
    const age = (tick - row.tick) / tickRate;
    if (!(age >= 0 && age < periodS)) continue;
    if (heard && !heard(row)) continue;
    out.push({ row, age });
  }
  return out;
}
