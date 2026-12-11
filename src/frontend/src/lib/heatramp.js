// Heatmap rendering math for the canvas overlay (HeatmapLayer) and its
// legend (Heatmaps binds style={rampCss/signedRampCss(...)} on
// .heat-ramp — a complete `background:` declaration built from the SAME
// stop tables the canvas renders, so the legend can never drift from the
// renderer): the ONE stop-table home (the heatmap's tables and the
// zones' ZONE_STOPS and ZONE_KD_* families alike — zoneramp.js adds none of its own),
// the intensity curves, the legend
// gradients, and the field→pixels raster pass (renderHeatField).
//
// Intensity curve: t = sqrt(v / max) — nonlinear, so a lone sample
// stays faint while clusters read clearly hotter. The signed kd kind
// maps t = sign(v)·sqrt(|v| / maxAbs): positive (kills) rides
// HEAT_STOPS, negative (deaths) rides DEATH_STOPS, zero transparent.
//
// Renderer vs legend: hue and stop POSITIONS are shared; ALPHA belongs
// to the renderer alone. The canvas blends the translucent stops over
// the map (transparent at zero, see above), while the legend bar sits
// on the page — stop alpha there reads as the page color, which is how
// the kd legend's deaths half ended up painted black. The signed
// legend therefore renders the very same stops fully opaque
// (signedRampCss); the plain legend keeps alpha because its 0 end means
// "no signal" and is supposed to read as the background.
//
// Rendering model: cells are VALUES; color is resolved per OUTPUT pixel
// (sampleField → intensity → ramp LUT). Coloring cells and letting the
// browser interpolate RGBA instead would break the √ curve, band the
// 8-bit alpha per cell, and bleed the two kd ramps across zero.

// Stop = [t, r, g, b, a], ascending in t ∈ [0..1]. Colors: transparent
// amber → amber (fbac18, the app's existing heat hue) → red (e05b5b) →
// white-hot core.
export const HEAT_STOPS = [
  [0.0, 251, 172, 24, 0],
  [0.2, 251, 172, 24, 0.32],
  [0.45, 244, 132, 30, 0.66],
  [0.7, 224, 91, 91, 0.92],
  [1.0, 255, 242, 214, 1],
];

// Colorblind kills ramp (data-colorblind="on"): the same position and role as HEAT_STOPS, but
// the lightness rises monotonically from the dark stage up over a tan map (#8e7c5c), so the
// ramp reads without hue. Tuned with CIEDE2000 (adjacent stops >= 11 apart under deutan, protan
// and tritan, composited over both backgrounds); deaths stay the blue DEATH_STOPS.
export const HEAT_STOPS_CB = [
  [0.0, 200, 110, 0, 0],
  [0.2, 211, 124, 0, 0.49],
  [0.45, 251, 184, 50, 0.67],
  [0.7, 255, 215, 89, 1],
  [1.0, 255, 245, 200, 1],
];

// ZONE_STOPS — the ZONES' default fill ramp (zoneramp.js), owner ruling
// 2026-12-11: a zone's sequential gradient runs transparent → red and
// ENDS on a solid red, never the white-hot core. The positions and every
// stop below the core mirror HEAT_STOPS exactly, so a zone still reads
// like the heatmap it is drawn beside; only the last stop differs (that
// is the whole ruling). HEAT_STOPS itself must NOT move: the heatmap's
// raster, its legend, the CSS fallbacks and heatramp.test.js all pin it,
// so the zone end got its own table here — this file stays the ONE
// stop-table home, zoneramp.js adds none of its own.
export const ZONE_STOPS = [
  [0.0, 251, 172, 24, 0],
  [0.2, 251, 172, 24, 0.32],
  [0.45, 244, 132, 30, 0.66],
  [0.7, 224, 91, 91, 0.92],
  [1.0, 220, 28, 28, 1],
];

// ZONE_STOPS_CB — the zones' colorblind ramp (data-colorblind="on"),
// tuned to the same discipline as HEAT_STOPS_CB: stop positions and
// roles identical, alpha rising as above, and the composited lightness
// rising MONOTONICALLY over both backgrounds (the dark stage and the
// tan map), so the ramp reads without hue. The trade is inherent and
// worth stating: a saturated red sits at almost exactly the tan map's
// lightness, so over tan the rise can only live in a narrow band above
// the background's own lightness (the transparent stop shows the map
// through) — every stop is therefore derived so its COMPOSITE clears the
// one before it, and the end stop is the lightest red that still reads
// red (vermilion). Over the dark stage the same table spans the full
// range, and alpha carries most of the perceptual rise everywhere.
export const ZONE_STOPS_CB = [
  [0.0, 190, 34, 18, 0],
  [0.2, 255, 85, 59, 0.49],
  [0.45, 249, 93, 67, 0.67],
  [0.7, 248, 88, 62, 0.9],
  [1.0, 255, 84, 64, 1],
];

// ZONE_KD_BAD_STOPS / ZONE_KD_GOOD_STOPS — the ZONES' kd halves (the
// ratio split at 1.0, zoneramp.js), owner ruling 2026-12-11 (item 9,
// ZONES ONLY — the heatmap's kd raster keeps DEATH_STOPS/HEAT_STOPS):
// below the split a zone is BAD and reads RED — from the transparent
// center, light red deepening to the zones' own solid red pole at the
// lowest K/D — and above the split it is GOOD and reads GREEN — center
// to a solid green pole at the highest K/D. This SUPERSEDES the earlier
// arrangement the zones' kd used to ride (DEATH_STOPS below /
// ZONE_STOPS above), which painted a GOOD K/D red and a BAD one blue —
// exactly the inversion the owner asked to fix; the "same kinds use the
// same color scales" ruling is superseded for the zones' kd too (the
// note lives in zoneramp.js). Only the tables moved: the split stays at
// 1.0 and the ratio arithmetic is untouched. Positions and alphas mirror
// ZONE_STOPS, so both halves stay in the zones' family; HEAT_STOPS,
// HEAT_STOPS_CB and DEATH_STOPS must NOT move (the heatmap's raster,
// legend, CSS fallbacks and heatramp.test.js pin them — heatramp.test.js
// staying green is the proof).
export const ZONE_KD_BAD_STOPS = [
  [0.0, 255, 176, 166, 0],
  [0.2, 255, 150, 140, 0.32],
  [0.45, 252, 110, 98, 0.66],
  [0.7, 242, 66, 54, 0.92],
  [1.0, 220, 28, 28, 1],
];

export const ZONE_KD_GOOD_STOPS = [
  [0.0, 178, 235, 190, 0],
  [0.2, 140, 222, 158, 0.32],
  [0.45, 96, 200, 124, 0.66],
  [0.7, 56, 180, 96, 0.92],
  [1.0, 30, 160, 70, 1],
];

// ZONE_KD_BAD_STOPS_CB / ZONE_KD_GOOD_STOPS_CB — the colorblind kd
// halves (data-colorblind="on"), tuned to heatramp's documented CB
// discipline (HEAT_STOPS_CB's comment): the composited lightness rises
// MONOTONICALLY from the transparent center over both backgrounds (the
// dark stage and the tan map), and the adjacent stops sit ~10 apart in
// CIEDE2000 under deutan, protan and tritan over both backgrounds
// (checked offline; HEAT_STOPS_CB measures ≥ 10.8 in the same check,
// ZONE_STOPS_CB deliberately trades spacing for its saturated vermilion
// pole — the monotonic-lightness half is what the tests pin).
//
// The halves are deliberately NOT red/green here. Red and green are the
// classic deutan/protan-confusable pair, and the lightness discipline
// drives both halves toward comparable lightness: a deutan observer
// measures the stops nearest the split only ~2 apart (protan ~7) — a
// slightly-bad zone and a slightly-good zone would paint the SAME
// color. So this uses the standard colorblind diverging substitute,
// blue ↔ orange, with the semantics preserved by role: BLUE is the BAD
// half (below the split, red's role) and ORANGE the GOOD half (above
// it, green's role) — across halves the stops measure ≥ 10 apart under
// every deficiency over both backgrounds.
export const ZONE_KD_BAD_STOPS_CB = [
  [0.0, 130, 180, 255, 0],
  [0.2, 148, 178, 220, 0.49],
  [0.45, 175, 212, 255, 0.67],
  [0.7, 190, 224, 255, 1],
  [1.0, 243, 250, 255, 1],
];

export const ZONE_KD_GOOD_STOPS_CB = [
  [0.0, 255, 140, 30, 0],
  [0.2, 255, 150, 40, 0.43],
  [0.45, 255, 195, 90, 0.7],
  [0.7, 255, 220, 140, 1],
  [1.0, 255, 248, 215, 1],
];

// Deaths side of the signed kd ramp (magnitude 0..1): transparent →
// blue → a SOLID deep-blue core — the hue deepens monotonically (r, g,
// b never rise) from the pale-blue t=0 stop; the last stop continues the
// previous segment's delta (−30, −32, −9) exactly. Deliberately NOT a
// mirrored icy-white core: both kd poles then went near-white at high
// intensity — indistinguishable on the overlay and ambiguous as legend
// ends — so the deaths pole stays blue and the legend reads blue → red.
// The heatmap's signed kd raster rides this (zoneramp.js no longer
// does — see ZONE_KD_* above).
export const DEATH_STOPS = [
  [0.0, 130, 180, 255, 0],
  [0.2, 120, 172, 255, 0.3],
  [0.45, 86, 144, 255, 0.62],
  [0.7, 56, 112, 246, 0.9],
  [1.0, 26, 80, 237, 1],
];

// intensity maps a non-negative value onto 0..1 (sqrt curve; anything
// without a positive max normalizes to 0 — an empty grid paints
// nothing).
export function intensity(v, max) {
  if (!(max > 0) || !(v > 0)) return 0;
  const t = Math.sqrt(v / max);
  return t > 1 ? 1 : t;
}

// signedIntensity maps a signed value onto −1..1 (sqrt on the
// magnitude); the sign selects the ramp in the renderer.
export function signedIntensity(v, maxAbs) {
  if (!(maxAbs > 0) || v === 0) return 0;
  const t = Math.sqrt(Math.abs(v) / maxAbs);
  const m = t > 1 ? 1 : t;
  return v > 0 ? m : -m;
}

// rampColor samples the stop table at t ∈ [0..1] → [r, g, b, a]
// (linear interpolation inside the bracketing stops; t clamps).
export function rampColor(stops, t) {
  const x = t <= 0 ? 0 : t >= 1 ? 1 : t;
  let i = 1;
  while (i < stops.length - 1 && stops[i][0] < x) i++;
  const a = stops[i - 1];
  const b = stops[i];
  const span = b[0] - a[0];
  const f = span > 0 ? (x - a[0]) / span : 0;
  return [
    a[1] + (b[1] - a[1]) * f,
    a[2] + (b[2] - a[2]) * f,
    a[3] + (b[3] - a[3]) * f,
    a[4] + (b[4] - a[4]) * f,
  ];
}

// rampCss renders the stop table as the legend's background — a
// COMPLETE style declaration (`background: linear-gradient(…)`) because
// Heatmaps hands it straight to a style attribute (style={…}). A bare
// gradient there is not a declaration: the CSSOM drops the entire style
// and the stylesheet's static fallback renders instead — the bug that
// made the kd legend read "black to orange to red". The plain ramp keeps
// the stops' alpha: its 0 end is "no signal" and should read as the
// page background (contrast signedRampCss, which must be opaque).
export function rampCss(stops) {
  const parts = stops.map(
    ([t, r, g, b, a]) => `rgba(${r}, ${g}, ${b}, ${a}) ${(t * 100).toFixed(1)}%`,
  );
  return `background: linear-gradient(90deg, ${parts.join(', ')})`;
}

// signedRampCss is the diverging legend gradient, also one complete
// `background:` declaration (see rampCss): negStops (death magnitudes)
// laid out right-to-left across the −1..0 half as SOLID blues, posStops
// across 0..+1, the two halves meeting at their zero stops on 50%.
//
// Every stop is emitted at alpha 1 — the legend is opaque by design.
// The stop tables' alpha is the canvas renderer's blending channel; over
// the page background alpha<1 reads as the page color, which painted the
// deaths half black instead of blue. Hue and positions still come from
// the same stop tables the renderer samples, so legend and overlay
// cannot drift.
export function signedRampCss(negStops, posStops) {
  const neg = [...negStops]
    .reverse()
    .map(
      ([m, r, g, b]) => `rgba(${r}, ${g}, ${b}, 1) ${(((1 - m) / 2) * 100).toFixed(1)}%`,
    );
  const pos = posStops.map(
    ([t, r, g, b]) => `rgba(${r}, ${g}, ${b}, 1) ${(((1 + t) / 2) * 100).toFixed(1)}%`,
  );
  return `background: linear-gradient(90deg, ${[...neg, ...pos].join(', ')})`;
}

// --- Field → pixels (the canvas overlay's raster pass) --------------------

// smoothstepWeight is the interpolation curve between cell centers:
// f²(3−2f) — flat (zero slope) at both ends, so the interpolated field
// is C1 across every cell center. Plain bilinear leaves a slope kink at
// each center, which at the overlay's magnification reads as a diamond
// lattice over the blob ("pixelated").
export function smoothstepWeight(f) {
  return f * f * (3 - 2 * f);
}

// clampIndex clamps a neighbour index to [0, n−1] (edge extension).
function clampIndex(i, n) {
  return i < 0 ? 0 : i >= n ? n - 1 : i;
}

// axisSpan is the ONE interpolation rule for an output position along a
// single cell-space axis: the pair of cells it reads (edge-extended past
// the outer centers) and the smoothstep weight between them. sampleField
// (a point) and renderHeatField (a whole raster, planned once per
// row/column) both go through it, so the raster cannot drift from the
// point sampler.
export function axisSpan(n, pos) {
  const c = pos - 0.5;
  const i = Math.floor(c);
  return { a: clampIndex(i, n), b: clampIndex(i + 1, n), f: smoothstepWeight(c - i) };
}

// sampleField bilinearly interpolates the cell field at (u, v) in cell
// space: u ∈ [0..w] across, v ∈ [0..h] down with row 0 (grid.minY)
// FIRST; cell (r,c) is centered at (c+0.5, r+0.5). Weights between
// centers are smoothstepWeight (see above); past the outer centers the
// edge value extends. The signed kd field is sampled as raw values, so
// a zero crossing interpolates through exactly 0 (transparent) instead
// of blending the two ramps' colors — no sign artifact at zero.
export function sampleField(cells, w, h, u, v) {
  const col = axisSpan(w, u);
  const row = axisSpan(h, v);
  const r0 = row.a * w;
  const r1 = row.b * w;
  const top = cells[r0 + col.a] + (cells[r0 + col.b] - cells[r0 + col.a]) * col.f;
  const bot = cells[r1 + col.a] + (cells[r1 + col.b] - cells[r1 + col.a]) * col.f;
  return top + (bot - top) * row.f;
}

// rampLut samples a stop table into a flat RGBA byte table (n entries)
// so the per-pixel pass pays one index instead of the stop walk. Byte
// rounding is the output buffer's own precision, so the LUT adds no
// visible error; t=0 and t=1 land exactly on the end stops.
export function rampLut(stops, n = 512) {
  const lut = new Uint8ClampedArray(n * 4);
  for (let i = 0; i < n; i++) {
    const [r, g, b, a] = rampColor(stops, i / (n - 1));
    lut[i * 4] = r;
    lut[i * 4 + 1] = g;
    lut[i * 4 + 2] = b;
    lut[i * 4 + 3] = a * 255;
  }
  return lut;
}

// renderHeatField rasterizes the grid to an outW×outH RGBA buffer — one
// output pixel per device pixel of the grid's world-bounds rect. Each
// pixel samples the field at its center (axisSpan, planned once per
// row/column), maps the value through the intensity curve (sqrt, signed
// for the kd kind), and looks the ramp up in its LUT: color and alpha
// follow the value curve at every pixel, never banded per cell.
// Row 0 (grid.minY) lands at the BOTTOM of the buffer (image space
// flips Y). max is the normalization radius (g.max: |v|max for the
// signed kd kind); a zero/absent max yields a fully transparent buffer.
// colorblind picks the kills ramp (HEAT_STOPS_CB) for the positive side.
export function renderHeatField(cells, w, h, max, signed, outW, outH, colorblind = false) {
  const ow = Math.max(0, outW | 0);
  const oh = Math.max(0, outH | 0);
  const out = new Uint8ClampedArray(ow * oh * 4);
  if (!(max > 0) || ow === 0 || oh === 0) return out;
  const pos = rampLut(colorblind ? HEAT_STOPS_CB : HEAT_STOPS);
  const neg = signed ? rampLut(DEATH_STOPS) : null;
  const last = pos.length / 4 - 1;
  // Binding grids arrive as plain Arrays; the inner loop reads them as
  // Float64Array. Both axis plans are built through axisSpan (the ONE
  // interpolation rule), flattened to typed arrays for the hot loop.
  const src = cells instanceof Float64Array ? cells : Float64Array.from(cells);
  const colA = new Int32Array(ow);
  const colB = new Int32Array(ow);
  const colF = new Float64Array(ow);
  for (let x = 0; x < ow; x++) {
    const s = axisSpan(w, ((x + 0.5) * w) / ow);
    colA[x] = s.a;
    colB[x] = s.b;
    colF[x] = s.f;
  }
  const rowA = new Int32Array(oh);
  const rowB = new Int32Array(oh);
  const rowF = new Float64Array(oh);
  for (let y = 0; y < oh; y++) {
    const s = axisSpan(h, ((oh - y - 0.5) * h) / oh);
    rowA[y] = s.a;
    rowB[y] = s.b;
    rowF[y] = s.f;
  }
  for (let y = 0; y < oh; y++) {
    const r0 = rowA[y] * w;
    const r1 = rowB[y] * w;
    const fv = rowF[y];
    const base = y * ow * 4;
    for (let x = 0; x < ow; x++) {
      const ca = colA[x];
      const cb = colB[x];
      const fu = colF[x];
      const t00 = src[r0 + ca];
      const t01 = src[r0 + cb];
      const t10 = src[r1 + ca];
      const t11 = src[r1 + cb];
      const top = t00 + (t01 - t00) * fu;
      const bot = t10 + (t11 - t10) * fu;
      const val = top + (bot - top) * fv;
      const t = signed ? signedIntensity(val, max) : intensity(val, max);
      const lut = t < 0 && neg ? neg : pos;
      const idx = Math.round(Math.abs(t) * last) * 4;
      const o = base + x * 4;
      out[o] = lut[idx];
      out[o + 1] = lut[idx + 1];
      out[o + 2] = lut[idx + 2];
      out[o + 3] = lut[idx + 3];
    }
  }
  return out;
}

// sqrtShade is a cell's shade from 0 to 1: the square root of its value over the maximum (0 without a
// positive value or a positive maximum).
export function sqrtShade(value, max) {
  if (!(max > 0) || !(value > 0)) return 0;
  return Math.min(1, Math.sqrt(value / max));
}
