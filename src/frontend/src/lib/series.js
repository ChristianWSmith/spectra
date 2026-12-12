// Series arithmetic the built-in charts and panels share: a rolling mean, a chart's
// axis top, a percent of a maximum, pairing two lists, and runs of equal keys.

// rollingMean is the mean of each value and the w-1 before it: null until w values exist, and null for any
// window that holds a missing (null) value, never a mean that counts the gap as 0.
export function rollingMean(values, w) {
  return values.map((_, i) => {
    if (i + 1 < w) return null;
    const win = values.slice(i + 1 - w, i + 1);
    return win.some((v) => v == null) ? null : win.reduce((a, b) => a + b, 0) / w;
  });
}

// positiveMax is the largest value, or 1 when no value is above zero (a chart's axis never tops at zero).
export function positiveMax(values) {
  let max = 0;
  for (const v of values) if (v > max) max = v;
  return max > 0 ? max : 1;
}

// percentOfMax is v as a percent of max, clamped to 0..100; null without a value or a positive maximum.
export function percentOfMax(v, max) {
  if (v == null || !(max > 0)) return null;
  return Math.min(100, Math.max(0, (v / max) * 100));
}

// zipLongest pairs the two lists by position, to the longer one's length: a missing entry is undefined.
export function zipLongest(a, b) {
  const n = Math.max(a.length, b.length);
  return Array.from({ length: n }, (_, i) => [a[i], b[i]]);
}

// runsBy splits a list into its runs of equal keys, in order: [{ key, items }] for each run of
// consecutive items whose keyOf is the same.
export function runsBy(list, keyOf) {
  const out = [];
  for (const item of list) {
    const key = keyOf(item);
    const last = out[out.length - 1];
    if (last && last.key === key) last.items.push(item);
    else out.push({ key, items: [item] });
  }
  return out;
}
