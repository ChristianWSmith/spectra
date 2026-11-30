// Union of zone footprints as outline loops, so zones that overlap or touch
// are drawn as one shape. Pure: no DOM, no imports.
//
// Scope: axis-aligned rectangles (4 distinct corners of their bounding box).
// The researched zone data is of that kind. For any footprint that is not,
// unionRects returns null and the caller draws each piece on its own.
//
// Method (coordinate compression): the unique x and y values cut the plane
// into a grid of cells; a cell is covered when a rectangle contains it. A
// boundary edge is a cell side between a covered and an uncovered cell (or
// the grid edge). Each edge is directed with the covered cell on its left,
// so outer loops run counter-clockwise and holes run clockwise, and a single
// nonzero fill of all loops paints the union. Edges are chained into loops;
// at a pinch point (two covered cells touching only at a corner) the chain
// turns right, so the two parts stay separate loops. Collinear vertices are
// dropped.
//
// unionRects(polys) -> array of loops, each an array of [x, y] vertices in
// world units ([] for no area), or null when a footprint is not a rectangle.

export function unionRects(polys) {
  const rects = [];
  for (const poly of Array.isArray(polys) ? polys : []) {
    const r = axisRect(poly);
    if (!r) return null;
    if (r.x1 > r.x0 && r.y1 > r.y0) rects.push(r);
  }
  if (!rects.length) return [];

  const xs = [...new Set(rects.flatMap((r) => [r.x0, r.x1]))].sort((a, b) => a - b);
  const ys = [...new Set(rects.flatMap((r) => [r.y0, r.y1]))].sort((a, b) => a - b);
  const xi = new Map(xs.map((v, i) => [v, i]));
  const yi = new Map(ys.map((v, i) => [v, i]));
  const nx = xs.length - 1;
  const ny = ys.length - 1;
  const cov = new Uint8Array(nx * ny);
  for (const r of rects) {
    for (let i = xi.get(r.x0); i < xi.get(r.x1); i++) {
      for (let j = yi.get(r.y0); j < yi.get(r.y1); j++) cov[i * ny + j] = 1;
    }
  }
  const covered = (i, j) => i >= 0 && j >= 0 && i < nx && j < ny && cov[i * ny + j] === 1;

  // Directed boundary edges on grid vertices (i, j), keyed by start vertex.
  const out = new Map();
  const edge = (a, b) => {
    const k = a[0] + ',' + a[1];
    if (!out.has(k)) out.set(k, []);
    out.get(k).push(b);
  };
  for (let i = 0; i < nx; i++) {
    for (let j = 0; j < ny; j++) {
      if (!covered(i, j)) continue;
      if (!covered(i, j - 1)) edge([i, j], [i + 1, j]);
      if (!covered(i + 1, j)) edge([i + 1, j], [i + 1, j + 1]);
      if (!covered(i, j + 1)) edge([i + 1, j + 1], [i, j + 1]);
      if (!covered(i - 1, j)) edge([i, j + 1], [i, j]);
    }
  }

  const loops = [];
  for (;;) {
    const first = out.keys().next();
    if (first.done) break;
    const start = first.value.split(',').map(Number);
    let cur = start;
    let dir = null;
    const verts = [];
    do {
      const list = out.get(cur[0] + ',' + cur[1]);
      const k = pickEdge(list, cur, dir);
      const nxt = list.splice(k, 1)[0];
      if (!list.length) out.delete(cur[0] + ',' + cur[1]);
      verts.push(cur);
      dir = [nxt[0] - cur[0], nxt[1] - cur[1]];
      cur = nxt;
    } while (cur[0] !== start[0] || cur[1] !== start[1]);
    loops.push(
      dropCollinear(verts).map(([i, j]) => [xs[i], ys[j]]),
    );
  }
  return loops;
}

// Prefer the right turn, then straight, then left: keeps pinched parts apart.
function pickEdge(list, cur, dir) {
  if (!dir || list.length === 1) return 0;
  const [dx, dy] = dir;
  const prefs = [
    [dy, -dx],
    [dx, dy],
    [-dy, dx],
  ];
  for (const [px, py] of prefs) {
    const k = list.findIndex((b) => b[0] - cur[0] === px && b[1] - cur[1] === py);
    if (k >= 0) return k;
  }
  return 0;
}

function dropCollinear(verts) {
  const n = verts.length;
  return verts.filter((p, i) => {
    const a = verts[(i - 1 + n) % n];
    const b = verts[(i + 1) % n];
    const cross = (p[0] - a[0]) * (b[1] - p[1]) - (p[1] - a[1]) * (b[0] - p[0]);
    return cross !== 0;
  });
}

// A footprint is a rectangle when it has four distinct corners of its own
// bounding box (a closing repeat of the first point is allowed).
function axisRect(poly) {
  if (!Array.isArray(poly)) return null;
  let pts = poly;
  if (pts.length === 5 && pts[0][0] === pts[4][0] && pts[0][1] === pts[4][1]) pts = pts.slice(0, 4);
  if (pts.length !== 4 || !pts.every(isPair)) return null;
  const x0 = Math.min(...pts.map((p) => p[0]));
  const x1 = Math.max(...pts.map((p) => p[0]));
  const y0 = Math.min(...pts.map((p) => p[1]));
  const y1 = Math.max(...pts.map((p) => p[1]));
  const corners = pts.every(([x, y]) => (x === x0 || x === x1) && (y === y0 || y === y1));
  const distinct = new Set(pts.map((p) => p[0] + ',' + p[1])).size === 4;
  if (!corners || !distinct) return null;
  return { x0, x1, y0, y1 };
}

function isPair(p) {
  return Array.isArray(p) && p.length >= 2 && isFiniteN(p[0]) && isFiniteN(p[1]);
}

function isFiniteN(v) {
  return typeof v === 'number' && Number.isFinite(v);
}
