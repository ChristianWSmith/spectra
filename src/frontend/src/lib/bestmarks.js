// bestmarks.js — the best marks of a table: each metric's best stored value over a player list (the
// lowest where the metric is lower-is-better, else the highest), and the tests that mark the cells
// holding it. A tie marks every tied cell; a metric with no finite value has no best.

import { cellValue } from './metricstate.js';

// directionNames is the set of metric names whose catalog direction is `direction` ('higher' | 'lower'): the
// catalog (metricCatalog, a Map by name) carries the side a value favours (metrics.direction). A catalog not
// yet landed (null or empty) has no names, so no metric is marked until it arrives.
export function directionNames(catalog, direction) {
  const out = new Set();
  if (catalog) {
    for (const [name, def] of catalog) if (def && def.direction === direction) out.add(name);
  }
  return out;
}

// bestMarks is the best stored value of each metric over a player list: the lowest where the
// metric is lower-is-better (a Set of metric names), else the highest. unitOf(metric) is the
// metric's read. A metric with no finite value has no best.
export function bestMarks(metrics, players, unitOf, lowerIsBetter) {
  const out = new Map();
  for (const metric of metrics) {
    const u = unitOf(metric);
    const vals = players.map((p) => cellValue(u, p.steam)).filter((v) => Number.isFinite(v));
    if (vals.length) out.set(metric, lowerIsBetter.has(metric) ? Math.min(...vals) : Math.max(...vals));
  }
  return out;
}

// isBestMark: a player's cell is the best when its stored value is its metric's best (a tie marks every tied cell).
export function isBestMark(bests, metric, u, steam) {
  const best = bests.get(metric);
  return best !== undefined && cellValue(u, steam) === best;
}

// markBestFn is the best-mark test of a player list: isBest(metric, steam) for a cell of bestMarks.
export function markBestFn(metrics, players, unitOf, lowerIsBetter) {
  const bests = bestMarks(metrics, players, unitOf, lowerIsBetter);
  return (metric, steam) => isBestMark(bests, metric, unitOf(metric), steam);
}

// bestDimMarks is the best stored value of each (metric, dim) over the rows of the fresh units: the lowest
// where the metric is lower-is-better (a Set of metric names), else the highest. A metric with no unit or
// no finite value has no best.
export function bestDimMarks(metrics, unitOf, lowerIsBetter) {
  const out = new Map();
  for (const metric of metrics) {
    const u = unitOf(metric);
    if (!u || u.state !== 'fresh') continue;
    for (const r of u.rows) {
      if (!r.dim || !Number.isFinite(r.value)) continue;
      const k = metric + '\u0002' + r.dim;
      const cur = out.get(k);
      if (cur === undefined || (lowerIsBetter.has(metric) ? r.value < cur : r.value > cur)) out.set(k, r.value);
    }
  }
  return out;
}

// isBestDim: a (metric, dim) cell's value is the best mark of that pair (a tie marks every tied cell).
export function isBestDim(bests, metric, dim, value) {
  const best = bests.get(metric + '\u0002' + dim);
  return best !== undefined && value === best;
}
