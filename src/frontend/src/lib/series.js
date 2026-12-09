// Series arithmetic the built-in charts and panels share: a rolling mean, a chart's
// axis top, a percent of a maximum, pairing two lists, and runs of equal keys.

// rollingMean is the mean of each value and the w-1 before it, null until w values exist.
export function rollingMean(values, w) {
  return values.map((_, i) => (i + 1 < w ? null : values.slice(i + 1 - w, i + 1).reduce((a, b) => a + b, 0) / w));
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

// nullableRatio is n over d; null when n is missing or d is missing or zero.
export function nullableRatio(n, d) {
  return n == null || !d ? null : n / d;
}

// nullableSum is a plus b; null when either is missing.
export function nullableSum(a, b) {
  return a == null || b == null ? null : a + b;
}
