// Geometry of the built-in line charts: a series as SVG path data on a box of width w and height h.
// Point i sits at the centre of its slot among n; a value is scaled so max is the top, with padTop
// and padBottom kept clear.

// xOf is the x of slot i among n on a box of width w (0 when there are no slots).
export function xOf(i, n, w) {
  return n > 0 ? ((i + 0.5) / n) * w : 0;
}

// yOf is the y of value v on a box of height h, scaled so max is the top; padTop and padBottom are kept clear.
export function yOf(v, max, { h, padTop = 0, padBottom = 0 }) {
  return padTop + (1 - v / max) * (h - padTop - padBottom);
}

// linePath is the path of values from index from to index to (inclusive). A single point is drawn
// as a zero-length line, and an empty range is the empty path. A missing value (null or not finite)
// is a gap: the line lifts there and resumes at the next present value, never drawn as 0.
export function linePath(values, { n = values.length, w, h, padTop = 0, padBottom = 0, max, from = 0, to = n - 1 } = {}) {
  const runs = [];
  let run = null;
  for (let i = from; i <= to; i++) {
    if (!Number.isFinite(values[i])) {
      run = null;
      continue;
    }
    const x = xOf(i, n, w);
    const y = yOf(values[i], max, { h, padTop, padBottom });
    if (!run) {
      run = [];
      runs.push(run);
    }
    run.push(x.toFixed(1) + ',' + y.toFixed(1));
  }
  return runs
    .map((pts) => {
      const pair = pts.length === 1 ? [pts[0], pts[0]] : pts;
      return pair.map((p, i) => (i === 0 ? 'M' : 'L') + p).join(' ');
    })
    .join(' ');
}
