// Geometry of the built-in line charts: a series as SVG path data on a box of width w and height h.
// Point i sits at the centre of its slot among n; a value is scaled so max is the top, with padTop
// and padBottom kept clear.

// linePath is the path of values from index from to index to (inclusive). A single point is drawn
// as a zero-length line, and an empty range is the empty path.
export function linePath(values, { n = values.length, w, h, padTop = 0, padBottom = 0, max, from = 0, to = n - 1 } = {}) {
  const pts = [];
  for (let i = from; i <= to; i++) {
    const x = n > 0 ? ((i + 0.5) / n) * w : 0;
    const y = padTop + (1 - values[i] / max) * (h - padTop - padBottom);
    pts.push(x.toFixed(1) + ',' + y.toFixed(1));
  }
  const pair = pts.length === 1 ? [pts[0], pts[0]] : pts;
  return pair.map((p, i) => (i === 0 ? 'M' : 'L') + p).join(' ');
}
