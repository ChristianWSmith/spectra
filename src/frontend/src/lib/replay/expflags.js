// expflags — DEV-ONLY experiment switches for the frame-jank hunt (see
// frameprobe.js; AGENTS.md "Non-interactive replay probe session").
//
// `#/replay/<id>?probe=1&exp=noshadow,nofire` disables the named suspects
// for ONE session. Read once, at module load, from the start hash — the
// same hash the probe latch reads — and inert without BOTH `probe=1` and a
// known `exp` name: a plain session never has a flag set, so every gate
// below takes its normal branch. Unknown names are ignored (never throw).
//
//   noshadow  — canvas shadowBlur forced off (the label/ammo/smoke-letter halos)
//   nosmoke   — smoke areas and the smoke bloom skipped
//   nofire    — lingering fire areas skipped
//   nofx      — detonation bloom rings and the flash/damage overlays skipped
//   nodomfx   — the Replay root gets `.exp-nodomfx`: CSS filters, backdrop
//               filters, box-shadows and animations off under the replay
//   nocards   — the side team columns hidden
//   nofeed    — the kill feed canvas layer skipped
//   cardmut   — DOM mutations under the side cards counted into probe marks
//               (cm.<node>.<attr>): which card bindings change per frame
//   tiledirect — the radar tiles: every level but the two coarsest is drawn tile
//               by tile (the direct path), as if its canvas could not be made

export const EXP_FLAG_NAMES = Object.freeze([
  'noshadow',
  'nosmoke',
  'nofire',
  'nofx',
  'nodomfx',
  'nocards',
  'nofeed',
  'cardmut',
  'tiledirect',
]);

// parseExpFlags(hash) — the known flag names in a `#/…?probe=1&exp=a,b`
// hash, as a Set. Pure (tested); anything else yields an empty Set.
export function parseExpFlags(hash) {
  const out = new Set();
  if (typeof hash !== 'string') return out;
  const q = hash.indexOf('?');
  if (q < 0) return out;
  const params = new URLSearchParams(hash.slice(q + 1));
  if (params.get('probe') !== '1') return out;
  for (const name of (params.get('exp') || '').split(',')) {
    if (EXP_FLAG_NAMES.includes(name)) out.add(name);
  }
  return out;
}

const active = (() => {
  try {
    return parseExpFlags(globalThis.location?.hash ?? '');
  } catch {
    return new Set();
  }
})();

// expOn(name) — true only when this session started with the flag.
export function expOn(name) {
  return active.has(name);
}

// expActive() — the active flag names (for the probe report environment).
export function expActive() {
  return [...active];
}
