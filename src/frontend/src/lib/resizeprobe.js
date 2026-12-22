// Resize probe: plain module-level counters of ResizeObserver callbacks and
// chart.resize calls, read by the DOM harness (test/tab-resize.dom.mjs). No UI;
// a counter bump is one property write.
const counts = {};

export function bumpResizeProbe(kind) {
  counts[kind] = (counts[kind] || 0) + 1;
}

export function resizeProbeCounts() {
  return { ...counts };
}
