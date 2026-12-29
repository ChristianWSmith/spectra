// High vis outline (lib/highvis.js): the one rule that draws the outline around a map mark.
//
// Two-tone (the default): a 1 px white line directly outside the shape, and outside it a 1 px
// black line. Light marks (white or near-white: names, the white flash and bloom pops, the
// C4 and drop icons): the white line would melt into the mark, so only the black line is drawn,
// directly at the edge. One rule, in outlineBands(); every draw path reads it from here.
//
// Method (a), for paths: the path is stroked below its fill. A stroke of width W covers W/2 on
// each side of the path, so a band at 'inner' px and 'outer' px is one stroke of width
// (strokeWidth + 2 * inner) and one of width (strokeWidth + 2 * outer): the part inside the shape
// is covered by the fill. Icons and text use the same bands (renderer.js hvIconOutline, hvText).
//
// Coordinates are CSS px: the replay context already carries the device-pixel-ratio transform.

export const HV_STEP = 1; // CSS px per outline band
export const HV_INNER = '#ffffff'; // the line next to the shape (two-tone marks only)
export const HV_OUTER = '#000000'; // the line outside it (every mark)

// outlineBands(light) → { inner, outer } in CSS px: the white band (0 for light marks) and the
// black band that ends it. Light marks get the black band alone, at the edge.
export function outlineBands(light = false) {
  return light ? { inner: 0, outer: HV_STEP } : { inner: HV_STEP, outer: 2 * HV_STEP };
}

// isLightTone(color) — true for a white or near-white CSS colour ('#rgb', '#rrggbb' or 'rgb(...)'),
// false for anything else or an unparseable value (those keep the two-tone outline).
export function isLightTone(color) {
  if (typeof color !== 'string') return false;
  let r;
  let g;
  let b;
  const hex = /^#([0-9a-f]{3}|[0-9a-f]{6})$/i.exec(color.trim());
  if (hex) {
    const h = hex[1].length === 3 ? hex[1].split('').map((c) => c + c).join('') : hex[1];
    r = parseInt(h.slice(0, 2), 16);
    g = parseInt(h.slice(2, 4), 16);
    b = parseInt(h.slice(4, 6), 16);
  } else {
    const rgb = /^rgba?\(\s*(\d+)[\s,]+(\d+)[\s,]+(\d+)/i.exec(color.trim());
    if (!rgb) return false;
    r = Number(rgb[1]);
    g = Number(rgb[2]);
    b = Number(rgb[3]);
  }
  return Math.min(r, g, b) >= 200;
}

// outlineStroke paints the outline for the shape pathFn() builds. pathFn is called once per
// band (it must build the same path each time, starting with beginPath()); call it before the
// fill. The caller's globalAlpha stays in force, so the outline fades with its mark. strokeWidth
// is the mark's own stroke width (0 for a filled shape). The strokeStyle and lineWidth the caller
// had are restored; the path is left in place for the caller's fill.
export function outlineStroke(ctx, pathFn, strokeWidth = 0, light = false) {
  const { inner, outer } = outlineBands(light);
  const prevStroke = ctx.strokeStyle;
  const prevWidth = ctx.lineWidth;
  ctx.strokeStyle = HV_OUTER;
  ctx.lineWidth = strokeWidth + 2 * outer;
  pathFn();
  ctx.stroke();
  if (inner > 0) {
    ctx.strokeStyle = HV_INNER;
    ctx.lineWidth = strokeWidth + 2 * inner;
    pathFn();
    ctx.stroke();
  }
  ctx.strokeStyle = prevStroke;
  ctx.lineWidth = prevWidth;
}
