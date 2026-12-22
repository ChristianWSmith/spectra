// Viewport-relative attenuation (spatial audio direction, SPATIAL-AUDIO-DIRECTION.md).
//
// Pure math only: no Web Audio, no DOM. The sfx engine reads the renderer's
// projection (read-only) and hands the projected point and the canvas size
// here; this module turns that into a distance-beyond-viewport value (rho)
// and maps rho to a gain and a low-pass cutoff. There is NO directional
// audio of any kind: no panning, no HRTF, no left/right or front/back.
//
// Rules this module encodes:
//   - inside the viewport rho is 0 and nothing attenuates (full level, full
//     frequency response) regardless of zoom or distance from the centre;
//   - outside, gain and cutoff ease in continuously (zero slope at the edge),
//     so there is no step when a source crosses the boundary;
//   - a missing position counts as inside the viewport (no attenuation);
//   - only DIEGETIC categories attenuate; flat categories never do.

// --- CONSTANTS (provisional until the owner's listening pass) --------------
// Change tuning HERE and nowhere else. Gain is
//   L(rho) = -ANCHOR_DB * log10(1 + (rho / A)^2) / log10(1 + (1 / A)^2)
// which is -ANCHOR_DB at rho = 1 and has zero slope at rho = 0.
// Cutoff is CUTOFF_TOP_HZ * 2^(-OCTAVES_PER_UNIT * rho), clamped at FLOOR_HZ.
export const SPATIAL_CONSTANTS = Object.freeze({
  GAIN_A: 0.5, // shape of the zero-slope quadratic gain curve
  GAIN_ANCHOR_DB: -9, // gain at one viewport unit beyond the edge
  GAIN_FLOOR_DB: -36, // sounds stay audible: never below this
  CUTOFF_TOP_HZ: 20000, // cutoff at the viewport edge (transparent there)
  CUTOFF_OCTAVES_PER_UNIT: 1, // one octave of muffling per viewport unit
  CUTOFF_FLOOR_HZ: 900, // hard floor for the low-pass cutoff
  FILTER_Q: 0.707, // second-order Butterworth, resonance-free
  GLIDE_TAU_S: 0.05, // camera moves: first-order glide time constant (~50 ms)
});

// The two user-facing modes. Off is today's audio exactly (the default).
export const SPATIAL_MODE = Object.freeze({ OFF: 'off', ATTENUATED: 'attenuated' });

// Category map: which sound buckets are diegetic (they attenuate) and which
// are flat (they never do). The bomb countdown song is NOT diegetic: it is
// spawned on the announcer bucket (owner ruling), so it is flat.
export const DIEGETIC_BUCKETS = Object.freeze(['guns', 'utility', 'footsteps', 'drops', 'c4']);
export const FLAT_BUCKETS = Object.freeze(['voice', 'announcer']);
// The C4 10-second countdown music rides the announcer bucket (owner ruling).
export const BOMB_SONG_BUCKET = 'announcer';

export function isDiegeticBucket(bucket) {
  return DIEGETIC_BUCKETS.includes(bucket);
}

// normalizeSpatialMode — anything but the exact 'attenuated' string is Off.
export function normalizeSpatialMode(v) {
  return v === SPATIAL_MODE.ATTENUATED ? SPATIAL_MODE.ATTENUATED : SPATIAL_MODE.OFF;
}

// rhoFor — distance beyond the viewport rectangle [0,0,width,height] in
// viewport units: euclidean distance from the projected point to the rect
// (zero inside), divided by min(width, height). A missing point (null or
// non-finite coordinates) or an unusable viewport is treated as inside (0).
export function rhoFor(point, width, height) {
  if (!point || !Number.isFinite(point.x) || !Number.isFinite(point.y)) return 0;
  const m = Math.min(width, height);
  if (!(m > 0) || !Number.isFinite(m)) return 0;
  const dx = Math.max(0 - point.x, 0, point.x - width);
  const dy = Math.max(0 - point.y, 0, point.y - height);
  return Math.hypot(dx, dy) / m;
}

// attenuationAt — rho → { gain (linear), cutoffHz }. rho <= 0 is unity
// (gain 1, cutoff at the top constant, which the boundary leaves transparent).
export function attenuationAt(rho) {
  const C = SPATIAL_CONSTANTS;
  if (!(rho > 0)) return { gain: 1, cutoffHz: C.CUTOFF_TOP_HZ };
  const a = C.GAIN_A;
  const ratio = Math.log10(1 + (rho / a) * (rho / a)) / Math.log10(1 + (1 / a) * (1 / a));
  const dB = Math.max(C.GAIN_FLOOR_DB, C.GAIN_ANCHOR_DB * ratio);
  const cutoff = C.CUTOFF_TOP_HZ * Math.pow(2, -C.CUTOFF_OCTAVES_PER_UNIT * rho);
  return {
    gain: Math.pow(10, dB / 20),
    cutoffHz: Math.max(C.CUTOFF_FLOOR_HZ, cutoff),
  };
}

// The unity target used by Off mode and by any source with no attenuation.
export const UNITY = Object.freeze(attenuationAt(0));
