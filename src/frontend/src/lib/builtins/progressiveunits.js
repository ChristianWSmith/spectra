// progressiveunits.js — the metric reads a progressive panel makes, as units (the shape readUnit gives),
// through the frame's untracked read (readMetricsAsReady): the panel draws at once and each unit fills
// in when its read settles. A failed read is its own failed unit, never a throw.
//
//   reads.add('win', () => unitAsReady(spectra, 'team_clutch_wins'), { apply: (u) => (win = u) });
//   reads.each(METRICS, (n) => n, (n) => dimUnitAsReady(spectra, n), { apply: (u, slot) => ... });

import { dimKey } from './match/panelhelpers.js';

// unitAsReady: one metric read for this match, keyed by keyOf(row) (default: the subject). Resolves once the
// read has settled, with the same { state, error, doc, rows, map } readUnit gives.
export function unitAsReady(spectra, name, keyOf = (r) => r.subject) {
  return new Promise((resolve) => spectra.readMetricsAsReady([name], (_, m) => resolve(m))).then((m) => {
    const map = new Map();
    for (const r of m.rows) map.set(keyOf(r), r.value);
    return { state: m.state, error: m.error || '', doc: m.doc || '', rows: m.rows, map };
  });
}

// dimUnitAsReady: unitAsReady partitioned by a dim (the same keys readDimUnit gives).
export function dimUnitAsReady(spectra, name) {
  return unitAsReady(spectra, name, (r) => dimKey(r.subject, r.dim));
}
