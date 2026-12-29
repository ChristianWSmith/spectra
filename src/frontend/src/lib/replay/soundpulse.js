// soundpulse.js — the red SOUND PULSE: a hidden team's positional sound
// (gunfire, footsteps, grenades, the team's plant and defuse) shown on the map as one red bloom pinned to the point it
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
// Selection is in the pulse index below. The bloom's period is the voice
// bloom's own, so the look and the duration match the talking pulse.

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

// The pulse index. Every sound is its own pulse at its own point, with ONE
// exception: a stream of the same kind from one maker (a rifle's shots, one
// player's footsteps) is thinned to one bloom per cycle, so a burst is one
// bloom and not a stack. The thinning chain is per maker AND bucket, and
// it runs over the HEARD sounds only, so a sound that would not play never
// takes a bloom slot from one that would. Throws, detonations, grenade
// landings, plant and defuse sounds have no chain and are never thinned.
//
// teamMakerHidden({ maker, tick, slots, tintOf, sideAt }) — is a team maker
// (the plant by 'T', the defuse by 'CT') on the HIDDEN team at this tick?
// The side is resolved at the cue's own tick: teams swap sides at half-time
// and in overtime, so a match-long side per player would be wrong. The maker
// is hidden when some slot with tint 'hidden' has side `maker` at `tick`
// (sideAt(slot, tick) → 'ct' | 't' | ''). A slot with no side at that tick
// is skipped, never guessed. Pure.
export function teamMakerHidden({ maker, tick, slots, tintOf, sideAt }) {
  const want = String(maker || '').toLowerCase();
  if (want !== 't' && want !== 'ct') return false;
  for (let i = 0; i < slots; i++) {
    if (tintOf(i) !== 'hidden') continue;
    if (sideAt(i, tick) === want) return true;
  }
  return false;
}

// buildPulseIndex(rows, { plan, heard, cycleTicks }) — the one-off pass,
// cached by the caller until its lists change:
//   plan(row)  → null (not a pulse: not a hidden maker, or not a sound
//                 this list draws), or { chain, thin }: chain is the
//                 maker+bucket key of a thinned stream, thin says whether
//                 the row is in one
//   heard(row) → would this sound play now (the gate, at the row's point)
//   cycleTicks → the bloom cycle in ticks (the bloom's own period)
// Returns { entries: [{tick, row}] } tick-sorted, the starts only. A row that
// is not heard is skipped before the chain check, so it cannot hide another.
export function buildPulseIndex(rows, { plan, heard, cycleTicks }) {
  const sorted = (rows || [])
    .filter((r) => r && Number.isFinite(r.tick))
    .slice()
    .sort((a, b) => a.tick - b.tick);
  const last = new Map(); // chain → tick of its last bloom start
  const entries = [];
  for (const r of sorted) {
    const p = plan(r);
    if (!p) continue;
    if (heard && !heard(r)) continue;
    if (p.thin) {
      const prev = last.get(p.chain);
      if (prev != null && r.tick - prev < cycleTicks) continue;
      last.set(p.chain, r.tick);
    }
    entries.push({ tick: r.tick, row: r });
  }
  return { entries, cycleTicks };
}

// pulsesFromIndex(index, tick, tickRate, periodS) — the pulses to draw at
// `tick`: the entries whose bloom is running, i.e. started in the window
// (tick - period, tick]. A binary search finds the window, so a draw costs
// the window's size, not the list's. Returns [{ row, age }], age in seconds
// since the bloom's start. Pure.
export function pulsesFromIndex(index, tick, tickRate, periodS) {
  if (!index || !Array.isArray(index.entries)) return [];
  if (!Number.isFinite(tick) || !(tickRate > 0) || !(periodS > 0)) return [];
  const lo = tick - periodS * tickRate; // exclusive
  const es = index.entries;
  let a = 0;
  let b = es.length;
  while (a < b) {
    const mid = (a + b) >> 1;
    if (es[mid].tick > lo) b = mid;
    else a = mid + 1;
  }
  const out = [];
  for (let i = a; i < es.length && es[i].tick <= tick; i++) {
    const age = (tick - es[i].tick) / tickRate;
    if (age >= 0 && age < periodS) out.push({ row: es[i].row, age });
  }
  return out;
}
