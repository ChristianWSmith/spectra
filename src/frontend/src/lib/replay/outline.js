// High vis outline (lib/highvis.js): the one helper that draws the two-tone 1 px outline
// around a map mark. The inner line is white, the outer black, both just outside the shape.
//
// Method (a): the shape's path is stroked twice BELOW its fill. A stroke of width W covers
// W/2 on each side of the path, so the white stroke (strokeWidth + 2) shows 1 px outside the
// shape's edge (the half inside the shape is covered by the fill), and the black stroke
// (strokeWidth + 4) shows 1 px more outside it. For a stroked mark of width w, pass w as
// strokeWidth so the outline sits outside the stroke, not under it.
//
// Coordinates are CSS px: the replay context already carries the device-pixel-ratio transform,
// so these widths scale with it like the other marks.

export const HV_STEP = 1; // CSS px per outline band
export const HV_INNER = '#ffffff'; // the line next to the shape
export const HV_OUTER = '#000000'; // the line outside the white one

// outlineStroke paints the outline for the shape pathFn() builds. pathFn is called twice
// (once per stroke) and must build the same path each time, starting with beginPath().
// Call it before the fill; the caller keeps its own globalAlpha, so the outline fades with
// its mark. strokeWidth is the mark's own stroke width (0 for a filled shape). The strokeStyle
// and lineWidth the caller had are restored; the path is left in place for the caller's fill.
export function outlineStroke(ctx, pathFn, strokeWidth = 0) {
  const prevStroke = ctx.strokeStyle;
  const prevWidth = ctx.lineWidth;
  ctx.strokeStyle = HV_OUTER;
  ctx.lineWidth = strokeWidth + 4 * HV_STEP;
  pathFn();
  ctx.stroke();
  ctx.strokeStyle = HV_INNER;
  ctx.lineWidth = strokeWidth + 2 * HV_STEP;
  pathFn();
  ctx.stroke();
  ctx.strokeStyle = prevStroke;
  ctx.lineWidth = prevWidth;
}
