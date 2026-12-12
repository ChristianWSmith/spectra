// Zone colour maths for the Zones radar (components/ZonesRadar.svelte).
// Pure — values in, a ramp position and a CSS colour out: no DOM, no
// component state, so the geometry/colour half is unit tested here rather
// than through a canvas (a jsdom harness gets no pixels).
//
// The stops are heatramp.js's OWN tables (the one stop-table home), so
// this module adds NO stop table of its own — but since the owner's
// 2026-12-11 rulings ("the zone default gradient ends alpha → red, no
// white end"; items 8/9 of the heatmap/zones batch) the zones no longer
// ride HEAT_STOPS: the sequential kinds ride ZONE_STOPS / ZONE_STOPS_CB
// and the kd branch rides ZONE_KD_BAD_STOPS / ZONE_KD_GOOD_STOPS (and
// their _CB twins), all declared in heatramp.js beside the tables they
// diverge from. This SUPERSEDES the earlier ruling pinned in
// zoneramp.test.js ("the same kinds use the same color scales") — for
// ZONES only, SEQUENTIAL AND KD alike: the heatmap's raster, legend,
// CSS fallbacks and heatramp.test.js still pin HEAT_STOPS /
// HEAT_STOPS_CB / DEATH_STOPS unchanged.
//
// Three further divergences from the heatmap's raster, all the owner's
// rulings (the stops' divergence is the header note above):
//
//   * sequential kinds (presence, kills, deaths, damage, the grenade kinds)
//     run heatramp's sqrt intensity over the MAX OF THE ZONES ON SCREEN —
//     the analogue of the heatmap's per-grid max (a floor switch rescales,
//     exactly as the heatmap's per-floor raster does);
//   * `kd` is a RATIO (kills ÷ max(deaths, 1), NULL when both 0), NOT the
//     heatmap's signed kills − deaths, so its SPLIT IS 1.0: below 1 the
//     zone is bad and rides the RED half, above 1 it is good and rides the
//     GREEN half (blue/orange under data-colorblind="on" — the standard
//     diverging substitute for the deutan/protan-confusable red/green
//     pair, roles preserved), exactly 1.0 lands on the split — the mirror
//     of the heatmap's signed curve anchored at 0. The owner ratified the
//     divergence explicitly ("the fact that zones and heatmaps diverge
//     TECHNICALLY on that point doesn't matter") and ruled the halves'
//     colors on 2026-12-11 ("the K/D gradient should be red (bad) to
//     green (good)", zones only);
//   * and (owner, 2026-12-11, the positioning batch) every zone fill runs
//     at HALF opacity — the hues untouched. That halving is applied ONCE,
//     at zoneFill's output below, so the stop tables stay exactly what
//     they are (their alpha discipline is pinned in zoneramp.test.js) and
//     the outline stroke and the labels — drawn from their own rgba, not
//     from this string — keep their strengths.
//
// A stored NULL (the kd row with no kills AND no deaths) is a MISSING
// value: no fill, the dash in the label — never a fabricated 0. A real 0
// is a value and takes the ramp's worst end (t = 0), the same answer the
// heatmap's curve gives it.
import {
  ZONE_STOPS,
  ZONE_STOPS_CB,
  ZONE_KD_BAD_STOPS,
  ZONE_KD_GOOD_STOPS,
  ZONE_KD_BAD_STOPS_CB,
  ZONE_KD_GOOD_STOPS_CB,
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
// gives −1..1, negative being BELOW the 1.0 split (the red half, or the
// blue one under the colorblind flag — see zoneFill).
export function zoneT(value, kind, scale) {
  if (!Number.isFinite(value) || scale == null) return null;
  if (kind === 'kd') return signedIntensity(value - 1, scale);
  return intensity(value, scale);
}

// zoneFill — the CSS colour of one drawn zone, or null when it carries
// no stored value (the canvas's twin of the label's dash: no fill).
// The kd branch samples the zones' OWN diverging halves — below the
// split (t < 0) the red family (blue under the colorblind flag), above
// it the green family (orange under the flag) — each sampled from its
// transparent center at the split out to its solid pole, so a bad K/D
// reads red and a good one green (the owner's 2026-12-11 ruling; the
// colorblind pair is the standard blue/orange substitute, roles
// preserved). Sequential kinds keep the zones' sequential ramp —
// ZONE_STOPS_CB when the flag is on, ZONE_STOPS otherwise — ending on
// the solid red the owner's earlier ruling asks for. The split itself
// (t = 0) takes the good half's transparent center stop; the same sign
// split renderHeatField makes, so the two surfaces stay one
// vocabulary.
export function zoneFill(value, kind, scale, colorblind = false) {
  const t = zoneT(value, kind, scale);
  if (t === null) return null;
  const stops =
    t < 0
      ? colorblind
        ? ZONE_KD_BAD_STOPS_CB
        : ZONE_KD_BAD_STOPS
      : kind === 'kd'
        ? colorblind
          ? ZONE_KD_GOOD_STOPS_CB
          : ZONE_KD_GOOD_STOPS
        : colorblind
          ? ZONE_STOPS_CB
          : ZONE_STOPS;
  const [r, g, b, a] = rampColor(stops, Math.abs(t));
  // Owner's 2026-12-11 ruling (the positioning/zones batch): the zone
  // gradients keep their hues but run at HALF opacity. The halving lives
  // here, at the OUTPUT, so the stop tables stay exactly what they are —
  // alpha-discipline-pinned in zoneramp.test.js — and the outline stroke
  // and the labels (drawn from the same tables' hues, not this string)
  // are untouched. A transparent stop halves to 0, so the split/zero
  // stop still paints nothing.
  return `rgba(${Math.round(r)}, ${Math.round(g)}, ${Math.round(b)}, ${a / 2})`;
}
