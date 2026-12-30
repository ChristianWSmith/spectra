// Telestration geometry, pure: no DOM, no canvas, no renderer state. Everything here is in
// world units (CS2 Z-up, +Y is up on screen) except the screen points of the view functions.
//
// The projection is the renderer's (replay/renderer.js panelToScreen and buildPanels). The
// renderer keeps its camera and panels in a closure, so this module takes them as data:
//   layout  = panelLayout(packTf)        the panels, side by side, LAYER_GAP apart
//   cam     = { cx, cy, zoom, fit }      the renderer's camera (cam.fit * cam.zoom is the scale)
//   cssW, cssH                           the canvas size in CSS px
// worldToScreen and screenToWorld are exact inverses over that data. The renderer's projection is
// projectOnPanel (this file), and its layout is panelLayout: one formula, one layout rule.

import { layerIndexForZ } from '../replay/layers.js';

// Image px between side-by-side panels. Must equal replay/renderer.js LAYER_GAP; the geometry
// test pins the two against each other.
export const LAYER_GAP = 32;

// Samples per curved line when a curve is flattened to a polyline for hit tests.
export const CURVE_SAMPLES = 48;

// Half the width of an arrowhead as a fraction of its length (the size passed in).
export const ARROW_HALF_WIDTH = 0.5;

// panelLayout(packTf) → { panels, extW, extH } from a makeTransform result (components/mapxform.js).
// Each panel: { id, zMin, zMax, offsetX, width, height, tf: { pos_x, pos_y, scale } }.
// The rule is the renderer's buildPanels: default first, left to right, LAYER_GAP apart.
// A null transform has no layout (the renderer's blank-grid fallback), so it returns null.
export function panelLayout(packTf) {
  if (!packTf) return null;
  const defs = Array.isArray(packTf.layers) && packTf.layers.length ? packTf.layers : [null];
  const panels = [];
  let x = 0;
  for (const d of defs) {
    const width = (d && d.width) || packTf.width;
    const height = (d && d.height) || packTf.height;
    const src = (d && d.tf) || packTf;
    panels.push({
      id: (d && d.id) || 'default',
      zMin: d ? d.zMin : null,
      zMax: d ? d.zMax : null,
      offsetX: x,
      width,
      height,
      tf: { pos_x: src.posX, pos_y: src.posY, scale: src.scale > 0 ? src.scale : 1 },
    });
    x += width + LAYER_GAP;
  }
  const extW = Math.max(1, x - LAYER_GAP);
  const extH = Math.max(...panels.map((p) => p.height));
  return { panels, extW, extH };
}

// panelForZ(layout, z) → the index of the panel a world Z belongs to (layers.js, the one rule).
export function panelForZ(layout, z) {
  return layerIndexForZ(z, layout.panels);
}

function scaleOf(view) {
  return view.cam.fit * view.cam.zoom;
}

// projectOnPanel(p, cam, cssW, cssH, wx, wy, out) → { x, y } in CSS px: one panel's projection of a
// world point. THE canonical world→screen step: the renderer's panelToScreen is this call with its
// own camera and canvas size, so the two cannot drift. out (optional) is written and returned, so a
// hot loop passes a scratch point and allocates nothing.
export function projectOnPanel(p, cam, cssW, cssH, wx, wy, out) {
  const s = cam.fit * cam.zoom;
  const ix = (wx - p.tf.pos_x) / p.tf.scale + p.offsetX;
  const iy = (p.tf.pos_y - wy) / p.tf.scale;
  const o = out || { x: 0, y: 0 };
  o.x = cssW / 2 + (ix - cam.cx) * s;
  o.y = cssH / 2 + (iy - cam.cy) * s;
  return o;
}

// worldToScreen(view, panelIndex, wx, wy) → { x, y } in CSS px.
export function worldToScreen(view, panelIndex, wx, wy) {
  return projectOnPanel(view.layout.panels[panelIndex], view.cam, view.cssW, view.cssH, wx, wy);
}

// worldUnitsPerPx(view, panelIndex) → world units under one CSS px on that panel. A length in
// screen pixels (a label's badge, the hit tolerance) becomes a world length by this factor.
export function worldUnitsPerPx(view, panelIndex) {
  return view.layout.panels[panelIndex].tf.scale / scaleOf(view);
}

// screenToWorld(view, sx, sy) → { panel, id, x, y } for a point on a panel, or null when the point
// falls in the gap between two panels (or the camera has no scale). panel is the panel index, id
// its layer id; x and y are world units on that panel.
export function screenToWorld(view, sx, sy) {
  const s = scaleOf(view);
  if (!(s > 0) || !Number.isFinite(s)) return null;
  const ix = view.cam.cx + (sx - view.cssW / 2) / s;
  const iy = view.cam.cy + (sy - view.cssH / 2) / s;
  const panels = view.layout.panels;
  for (let i = 0; i < panels.length; i++) {
    const p = panels[i];
    if (ix < p.offsetX || ix > p.offsetX + p.width) continue;
    return {
      panel: i,
      id: p.id,
      x: (ix - p.offsetX) * p.tf.scale + p.tf.pos_x,
      y: p.tf.pos_y - iy * p.tf.scale,
    };
  }
  return null;
}

// --- Primitives -----------------------------------------------------------------

// distanceToSegment(px, py, ax, ay, bx, by) → the distance from a point to a segment.
export function distanceToSegment(px, py, ax, ay, bx, by) {
  const dx = bx - ax;
  const dy = by - ay;
  const len2 = dx * dx + dy * dy;
  let t = len2 > 0 ? ((px - ax) * dx + (py - ay) * dy) / len2 : 0;
  t = Math.min(1, Math.max(0, t));
  return Math.hypot(px - (ax + t * dx), py - (ay + t * dy));
}

// quadraticPoint(p0, c, p2, t) → the point of the quadratic Bezier at t in [0, 1].
export function quadraticPoint(p0, c, p2, t) {
  const u = 1 - t;
  return [u * u * p0[0] + 2 * u * t * c[0] + t * t * p2[0], u * u * p0[1] + 2 * u * t * c[1] + t * t * p2[1]];
}

// linePolyline(mark) → the line as points: its two ends, or the curve sampled CURVE_SAMPLES times.
export function linePolyline(mark) {
  const pts = mark.points;
  if (!mark.curved) return pts.slice();
  const [p0, c, p2] = pts;
  const out = [];
  for (let i = 0; i <= CURVE_SAMPLES; i++) out.push(quadraticPoint(p0, c, p2, i / CURVE_SAMPLES));
  return out;
}

// squareCorners(center, size) → four corners, counter-clockwise.
export function squareCorners(center, size) {
  const h = size / 2;
  const [cx, cy] = center;
  return [
    [cx - h, cy - h],
    [cx + h, cy - h],
    [cx + h, cy + h],
    [cx - h, cy + h],
  ];
}

// triangleCorners(center, size) → three corners, counter-clockwise. The apex points to +Y (screen up),
// the base sits at the bottom of the size box, and the orientation is fixed.
export function triangleCorners(center, size) {
  const h = size / 2;
  const [cx, cy] = center;
  return [
    [cx - h, cy - h],
    [cx + h, cy - h],
    [cx, cy + h],
  ];
}

// crossSegments(center, size) → the two diagonals of the cross (an X of span size).
export function crossSegments(center, size) {
  const h = size / 2;
  const [cx, cy] = center;
  return [
    [cx - h, cy - h, cx + h, cy + h],
    [cx - h, cy + h, cx + h, cy - h],
  ];
}

// insideConvex(corners, x, y) → true when the point is inside or on a convex polygon whose
// corners are in one winding order (both shapes here are).
function insideConvex(corners, x, y) {
  let sign = 0;
  for (let i = 0; i < corners.length; i++) {
    const [ax, ay] = corners[i];
    const [bx, by] = corners[(i + 1) % corners.length];
    const cross = (bx - ax) * (y - ay) - (by - ay) * (x - ax);
    if (cross === 0) continue;
    const s = Math.sign(cross);
    if (sign === 0) sign = s;
    else if (s !== sign) return false;
  }
  return true;
}

function distanceToPolygonEdges(corners, x, y) {
  let best = Infinity;
  for (let i = 0; i < corners.length; i++) {
    const [ax, ay] = corners[i];
    const [bx, by] = corners[(i + 1) % corners.length];
    best = Math.min(best, distanceToSegment(x, y, ax, ay, bx, by));
  }
  return best;
}

// --- Hit tests ------------------------------------------------------------------

// hitMark(mark, x, y, tol, labelRadius) → true when the world point is within tol world units of the
// mark. Lines and the circle are outlines; squares and triangles are filled; a cross is its two
// diagonals; a label is its badge around the anchor, labelRadius world units (the caller's badge
// radius: a constant screen size, so it changes with zoom). tol and labelRadius are world units:
// callers convert their pixel sizes with worldUnitsPerPx before the call.
export function hitMark(mark, x, y, tol, labelRadius) {
  switch (mark.kind) {
    case 'line': {
      const pts = linePolyline(mark);
      for (let i = 0; i + 1 < pts.length; i++) {
        const [ax, ay] = pts[i];
        const [bx, by] = pts[i + 1];
        if (distanceToSegment(x, y, ax, ay, bx, by) <= tol) return true;
      }
      return false;
    }
    case 'circle':
      return Math.abs(Math.hypot(x - mark.center[0], y - mark.center[1]) - mark.radius) <= tol;
    case 'square': {
      const corners = squareCorners(mark.center, mark.size);
      return insideConvex(corners, x, y) || distanceToPolygonEdges(corners, x, y) <= tol;
    }
    case 'triangle': {
      const corners = triangleCorners(mark.center, mark.size);
      return insideConvex(corners, x, y) || distanceToPolygonEdges(corners, x, y) <= tol;
    }
    case 'cross':
      return crossSegments(mark.center, mark.size).some(
        ([ax, ay, bx, by]) => distanceToSegment(x, y, ax, ay, bx, by) <= tol,
      );
    case 'label':
      return Math.hypot(x - mark.at[0], y - mark.at[1]) <= labelRadius + tol;
    default:
      return false;
  }
}

// hitTest(marks, layer, x, y, tol, labelRadius) → the topmost mark on that layer under the point, or
// null. The last mark drawn is the top one, so the search runs from the end. Marks on other layers
// never answer: a world point belongs to one panel (screenToWorld gives the layer).
export function hitTest(marks, layer, x, y, tol, labelRadius) {
  for (let i = marks.length - 1; i >= 0; i--) {
    const m = marks[i];
    if (m.layer === layer && hitMark(m, x, y, tol, labelRadius)) return m;
  }
  return null;
}

// --- Bounds and arrowheads -----------------------------------------------------

// boundsOf(mark, labelRadius) → { minX, minY, maxX, maxY } in world units. A curve's bounds are the
// bounds of its control points (the convex hull), which contain the curve: conservative, never too
// small. A label's box is its badge, labelRadius world units around the anchor.
export function boundsOf(mark, labelRadius) {
  let pts;
  switch (mark.kind) {
    case 'line':
      pts = mark.points;
      break;
    case 'label':
      pts = [
        [mark.at[0] - labelRadius, mark.at[1] - labelRadius],
        [mark.at[0] + labelRadius, mark.at[1] + labelRadius],
      ];
      break;
    case 'circle':
      pts = [
        [mark.center[0] - mark.radius, mark.center[1] - mark.radius],
        [mark.center[0] + mark.radius, mark.center[1] + mark.radius],
      ];
      break;
    case 'square':
      pts = squareCorners(mark.center, mark.size);
      break;
    case 'triangle':
      pts = triangleCorners(mark.center, mark.size);
      break;
    case 'cross':
      pts = crossSegments(mark.center, mark.size).flatMap(([ax, ay, bx, by]) => [[ax, ay], [bx, by]]);
      break;
    default:
      return null;
  }
  return extent(pts);
}

// boundsOfAll(marks, labelRadius) → the union of boundsOf over a list, or null for an empty list.
export function boundsOfAll(marks, labelRadius) {
  let out = null;
  for (const m of marks) {
    const b = boundsOf(m, labelRadius);
    if (!b) continue;
    out = out
      ? {
          minX: Math.min(out.minX, b.minX),
          minY: Math.min(out.minY, b.minY),
          maxX: Math.max(out.maxX, b.maxX),
          maxY: Math.max(out.maxY, b.maxY),
        }
      : b;
  }
  return out;
}

function extent(pts) {
  let minX = Infinity;
  let minY = Infinity;
  let maxX = -Infinity;
  let maxY = -Infinity;
  for (const [x, y] of pts) {
    minX = Math.min(minX, x);
    minY = Math.min(minY, y);
    maxX = Math.max(maxX, x);
    maxY = Math.max(maxY, y);
  }
  return { minX, minY, maxX, maxY };
}

// arrowhead(mark, size) → { tip, left, right } in world units for a line with the arrow flag, or null.
// The head is derived, never stored. Its direction is the end tangent: for a straight line the
// chord from the first point to the last; for a curve the tangent at the end, which is the last point
// minus the control point (the chord when the control point sits on the end). size is the head's
// length in world units, passed by the caller so the arrow scales with what it is drawn at.
export function arrowhead(mark, size) {
  if (mark.kind !== 'line' || !mark.arrow) return null;
  if (!Number.isFinite(size) || size <= 0) return null;
  const pts = mark.points;
  const end = pts[pts.length - 1];
  let dx = end[0] - (mark.curved ? pts[1][0] : pts[0][0]);
  let dy = end[1] - (mark.curved ? pts[1][1] : pts[0][1]);
  if (dx === 0 && dy === 0) {
    dx = end[0] - pts[0][0];
    dy = end[1] - pts[0][1];
  }
  const len = Math.hypot(dx, dy);
  if (len === 0) return null;
  const ux = dx / len;
  const uy = dy / len;
  const bx = end[0] - ux * size;
  const by = end[1] - uy * size;
  const half = size * ARROW_HALF_WIDTH;
  return {
    tip: [end[0], end[1]],
    left: [bx - uy * half, by + ux * half],
    right: [bx + uy * half, by - ux * half],
  };
}
