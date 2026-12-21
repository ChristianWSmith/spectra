// The cell helpers the map panels share (MapOverview, MapEconomy): one read per map metric, held in
// the panel's reads Map (name -> read). The panel passes its reads by a getter, so each helper reads
// the current Map. A metric that is not fresh has no rows; a dim with no row is the no-data dot.
import { S, DASH, fmtInt, metricPresentation, metricStateTitle, ringPres, PENDING_PRES } from '../../helperdefs.js';

// mapCells returns the cell helpers over the reads Map that readsOf() returns.
export function mapCells(readsOf) {
  // The fresh rows of one metric; a metric that is not fresh has none.
  function rowsOf(name) {
    const r = readsOf().get(name);
    return r && r.state === 'fresh' && Array.isArray(r.rows) ? r.rows : [];
  }
  function rowOf(name, dim = '') {
    return rowsOf(name).find((r) => (r.dim || '') === dim) || null;
  }
  // The presentation of one cell: THE state ladder (metricstate.js metricPresentation — the one
  // mapping the match and profile cells read through) over this dim's row: the stored value, the
  // yellow no-data dot (a settled no-data read, or a fresh read with no row for this dim), the
  // grey pending dot (a read in flight or owed), the red dot when it failed. A percent cell is a
  // ring's, on the 0..100 scale (ringPres).
  function presOf(name, dim = '') {
    const r = readsOf().get(name);
    if (!r || r.state === undefined) return PENDING_PRES;
    const row = rowOf(name, dim);
    return ringPres(metricPresentation(r.state, row && Number.isFinite(row.value) ? { value: row.value } : null, false));
  }
  // The cell's tooltip when the read failed: the engine's error text — the reason the red dot
  // keeps (metricstate.js metricStateTitle) — and nothing for any other state.
  function titleOf(name) {
    const r = readsOf().get(name);
    return r && r.state === 'failed' ? metricStateTitle('failed', r.error) : '';
  }
  return { rowsOf, rowOf, presOf, titleOf };
}

// The count under a card: the row's extra column (rounds, or n), as "{n} <one|many>".
export function nOf(row, field, one, many) {
  const v = row?.extra?.[field];
  return Number.isFinite(v) ? S.fill(v === 1 ? one : many, { n: fmtInt(v) }) : DASH;
}

// The name of a side (CT or T) as the match's side label.
export const sideName = (side) => (side === 'ct' ? S.match.sideCt : S.match.sideT);
