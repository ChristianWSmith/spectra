// Zone colour maths for the Zones radar (components/ZonesRadar.svelte).
// Pure — values in, a ramp position and a CSS colour out: no DOM, no
// component state, so the geometry/colour half is unit tested here rather
// than through a canvas (a jsdom harness gets no pixels).
//
// The stops are heatramp.js's OWN tables (the one stop-table home): a zone
// paints with exactly the colours the heatmap paints with, so the two
// surfaces cannot drift, and this module adds NO stop table of its own.
//
// Two divergences from the heatmap's raster, both the owner's rulings:
//
//   * sequential kinds (presence, kills, deaths, damage, the grenade kinds)
//     run heatramp's sqrt intensity over the MAX OF THE ZONES ON SCREEN —
//     the analogue of the heatmap's per-grid max (a floor switch rescales,
//     exactly as the heatmap's per-floor raster does);
//   * `kd` is a RATIO (kills ÷ max(deaths, 1), NULL when both 0), NOT the
//     heatmap's signed kills − deaths, so its SPLIT IS 1.0: below 1 rides
//     the deaths ramp, above 1 the kills ramp, exactly 1.0 lands on the
//     split — the mirror of the heatmap's signed curve anchored at 0. The
//     owner ratified the divergence explicitly ("the fact that zones and
//     heatmaps diverge TECHNICALLY on that point doesn't matter").
//
// A stored NULL (the kd row with no kills AND no deaths) is a MISSING
// value: no fill, the dash in the label — never a fabricated 0. A real 0
// is a value and takes the ramp's worst end (t = 0), the same answer the
// heatmap's curve gives it.
import {
  HEAT_STOPS,
  HEAT_STOPS_CB,
  DEATH_STOPS,
  intensity,
  signedIntensity,
  rampColor,
} from '../heatramp.js';

// zoneScale — the normalisation radius of the zones actually drawn:
// the largest value (sequential), or the largest |value − 1| (kd, the
// deviation from the split). null when no drawn zone carries a number,
// so nothing paints rather than every zone painting at full heat.
export function zoneScale(values, kind) {
  let max = 0;
  let seen = false;
  for (const v of values) {
    if (!Number.isFinite(v)) continue;
    seen = true;
    const d = kind === 'kd' ? Math.abs(v - 1) : v;
    if (d > max) max = d;
  }
  return seen ? max : null;
}

// zoneT — one drawn zone's ramp position. null when the zone has no
// stored value (never a fabricated 0). Sequential kinds give 0..1; kd
// gives −1..1, negative being BELOW the 1.0 split (the deaths ramp).
export function zoneT(value, kind, scale) {
  if (!Number.isFinite(value) || scale == null) return null;
  if (kind === 'kd') return signedIntensity(value - 1, scale);
  return intensity(value, scale);
}

// zoneFill — the CSS colour of one drawn zone, or null when it carries
// no stored value (the canvas's twin of the label's dash: no fill).
// Below the kd split (t < 0) the deaths ramp is sampled; everything else
// the kills ramp, the colourblind table when the flag is on — the same
// split renderHeatField makes, so the two surfaces stay one vocabulary.
export function zoneFill(value, kind, scale, colorblind = false) {
  const t = zoneT(value, kind, scale);
  if (t === null) return null;
  const stops = t < 0 ? DEATH_STOPS : colorblind ? HEAT_STOPS_CB : HEAT_STOPS;
  const [r, g, b, a] = rampColor(stops, Math.abs(t));
  return `rgba(${Math.round(r)}, ${Math.round(g)}, ${Math.round(b)}, ${a})`;
}
