// progressiveunits.js — the dim-partitioned metric unit a progressive panel reads. unitAsReady (panelhelpers.js)
// is the untracked unit read; this partitions it by (subject, dim), the keys readDimUnitAsReady gives.
//
//   reads.each(METRICS, (n) => n, (n) => dimUnitAsReady(spectra, n), { apply: (u, slot) => ... });

import { unitAsReady, dimKey } from './match/panelhelpers.js';

export function dimUnitAsReady(spectra, name) {
  return unitAsReady(spectra, name, (r) => dimKey(r.subject, r.dim));
}
