// metricreads.js — reading stored metrics by name: the one way a panel reads
// several at once. A read that rejects is a MetricRead in state 'failed' with
// the message, never a throw, so one broken metric shows its own failed chip
// and the rest of the panel still renders.
//
//   const reads = await spectra.readMetrics(['match_kills', 'match_deaths']);  // bound by the frame
//   reads.get('match_kills').state   // 'fresh' | 'processing' | … | 'failed'

// failedRead is the read a panel holds for a metric whose read threw.
export function failedRead(e, errText) {
  return { state: 'failed', error: errText(e), value: null, rows: [] };
}

// readMetrics reads each named metric for the context's subject (spectra.metric
// binds default from the mounting surface). The result is a Map by name, in
// the order given.
export async function readMetrics(spectra, names, errText) {
  const results = await Promise.all(names.map((n) => spectra.metric(n).catch((e) => failedRead(e, errText))));
  return new Map(names.map((n, i) => [n, results[i]]));
}

// readMetricsAsReady is the helper form of the frame's spectra.readMetricsAsReady: the same reads, each handed to
// onRead as it settles, bound to a spectra object (as readMetrics is). The frame's own method reads untracked.
export function readMetricsAsReady(spectra, names, errText, onRead) {
  return readEach((n) => spectra.metric(n), names, errText, onRead);
}

// readEach reads each named metric like readMetrics, but hands each read to onRead as it settles, so a
// panel draws the cells that have arrived while the slow ones are still in flight. It resolves once
// every read has settled, with the same Map readMetrics gives. A read that rejects is a failed read.
export function readEach(metric, names, errText, onRead) {
  return Promise.all(
    names.map((n) =>
      metric(n)
        .catch((e) => failedRead(e, errText))
        .then((read) => {
          onRead(n, read);
          return read;
        }),
    ),
  );
}
