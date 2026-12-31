// Telestration drawing, pure: the canvas calls for a list of marks (and one draft). No renderer
// state: the renderer passes its panels, camera, canvas size and the latched high vis mode.
//
// Sizes. Shape geometry (a circle's radius, a square's and a triangle's size, a cross's span, a
// line's points) is in world units, so a mark keeps its place on the map at every zoom. The stroke
// width, an arrowhead's length and a label's badge radius are in CSS px, so they read at every zoom.
// The context carries the device-pixel-ratio transform (renderer resize), so these CSS px are
// device-crisp on any screen and in any snapshot.
//
// Every mark is drawn through the panel whose id is its layer. A mark whose layer the pack does not
// have draws nothing: it is never drawn on another floor.

import { arrowhead, crossSegments, projectOnPanel, squareCorners, triangleCorners } from './geometry.js';
import { colorFor } from './palette.js';
import { isLightTone, outlineStroke } from '../replay/outline.js';

export const STROKE_PX = 3; // the outline stroke of every shape and line
export const ARROW_PX = 14; // an arrowhead's length
export const LABEL_PX = 10; // a label badge's radius
export const LABEL_FONT_PX = 13; // the character on a badge
export const LABEL_TEXT = '#000000'; // the character: black on every palette colour
export const LABEL_SAMPLE = Object.freeze({ number: '1', letter: 'A' }); // the character a toolbar icon shows
export const DRAFT_ALPHA = 0.6; // the draft mark, drawn translucent so it reads as not yet placed

// A panel's screen projection of a world point, as [x, y].
function projectPt(p, cam, cssW, cssH, wx, wy) {
  const o = projectOnPanel(p, cam, cssW, cssH, wx, wy);
  return [o.x, o.y];
}

// Screen points of one mark, in the panel's CSS px: the path the mark draws, plus its arrowhead when
// it has one. Shapes are built from their world corners, so a flipped axis still reads right.
function screenGeometry(mark, p, cam, cssW, cssH) {
  const s = cam.fit * cam.zoom;
  const k = s / p.tf.scale; // CSS px per world unit on this panel
  const at = (wx, wy) => projectPt(p, cam, cssW, cssH, wx, wy);
  switch (mark.kind) {
    case 'line': {
      const poly = mark.points.map(([x, y]) => at(x, y));
      const head = mark.arrow ? arrowhead({ kind: 'line', arrow: true, points: poly }, ARROW_PX) : null;
      return { poly, head };
    }
    case 'circle':
      return { center: at(mark.center[0], mark.center[1]), r: mark.radius * k };
    case 'square':
      return { poly: squareCorners(mark.center, mark.size).map(([x, y]) => at(x, y)), closed: true };
    case 'triangle':
      return { poly: triangleCorners(mark.center, mark.size).map(([x, y]) => at(x, y)), closed: true };
    case 'cross':
      return {
        segs: crossSegments(mark.center, mark.size).map(([ax, ay, bx, by]) => [...at(ax, ay), ...at(bx, by)]),
      };
    case 'label':
      return { center: at(mark.at[0], mark.at[1]) };
    default:
      return null;
  }
}

// Paths of one mark's stroke, so the outline and the colour stroke build the same geometry.
function strokePath(ctx, g, kind) {
  ctx.beginPath();
  if (kind === 'circle') {
    ctx.arc(g.center[0], g.center[1], g.r, 0, Math.PI * 2);
  } else if (kind === 'cross') {
    for (const [ax, ay, bx, by] of g.segs) {
      ctx.moveTo(ax, ay);
      ctx.lineTo(bx, by);
    }
  } else {
    const pts = g.poly;
    ctx.moveTo(pts[0][0], pts[0][1]);
    for (let i = 1; i < pts.length; i++) ctx.lineTo(pts[i][0], pts[i][1]);
    if (g.closed) ctx.closePath();
  }
}

function headPath(ctx, head) {
  ctx.beginPath();
  ctx.moveTo(head.tip[0], head.tip[1]);
  ctx.lineTo(head.left[0], head.left[1]);
  ctx.lineTo(head.right[0], head.right[1]);
  ctx.closePath();
}

// drawMark(ctx, panels, cam, cssW, cssH, mark, hv, alpha) → true when the mark was drawn. alpha
// multiplies the context's alpha (the draft's translucency). hv is the latched high vis mode: the
// outline of outline.js goes under the colour, the stored colour never changes.
export function drawMark(ctx, panels, cam, cssW, cssH, mark, hv, alpha = 1) {
  const p = panels.find((q) => q.id === mark.layer);
  if (!p) return false;
  const colour = colorFor(mark.color);
  if (!colour) return false;
  const g = screenGeometry(mark, p, cam, cssW, cssH);
  if (!g) return false;
  const light = isLightTone(colour);
  ctx.save();
  ctx.globalAlpha = (ctx.globalAlpha ?? 1) * alpha;
  ctx.lineJoin = 'round';
  ctx.lineCap = 'round';
  if (mark.kind === 'label') {
    const pathFn = () => {
      ctx.beginPath();
      ctx.arc(g.center[0], g.center[1], LABEL_PX, 0, Math.PI * 2);
    };
    if (hv) outlineStroke(ctx, pathFn, 0, light);
    ctx.fillStyle = colour;
    pathFn();
    ctx.fill();
    ctx.fillStyle = LABEL_TEXT;
    ctx.font = `bold ${LABEL_FONT_PX}px sans-serif`;
    ctx.textAlign = 'center';
    ctx.textBaseline = 'middle';
    ctx.fillText(mark.text, g.center[0], g.center[1] + 0.5);
    ctx.restore();
    return true;
  }
  const linePath = () => strokePath(ctx, g, mark.kind);
  if (hv) outlineStroke(ctx, linePath, STROKE_PX, light);
  ctx.strokeStyle = colour;
  ctx.lineWidth = STROKE_PX;
  linePath();
  ctx.stroke();
  if (g.head) {
    if (hv) outlineStroke(ctx, () => headPath(ctx, g.head), 0, light);
    ctx.fillStyle = colour;
    headPath(ctx, g.head);
    ctx.fill();
  }
  ctx.restore();
  return true;
}

// drawMarks(ctx, panels, cam, cssW, cssH, marks, hv): every mark in array order, so the last one is
// on top. An empty list makes no canvas call.
export function drawMarks(ctx, panels, cam, cssW, cssH, marks, hv) {
  for (let i = 0; i < marks.length; i++) drawMark(ctx, panels, cam, cssW, cssH, marks[i], hv, 1);
}
