  import { whileCurrent, metricStateTitle, liveMetrics, progressive } from '../../helperdefs.js';
// splittable.svelte.js — the data of a profile split table (sides, maps,
// weapons): the catalog and the seed metrics' reads for the context's player.
// The table reloads when the player changes or a metric finishes, and a player
// change first clears what was shown (the old player's numbers never linger).
// Call it once from a component's top level.
//
//   const table = splitTable(() => ({ spectra, steamId, seeds: SEEDS, errText }));
//   const sweep = table.sweep;   // the live sweep: chips and the reload
//   const defs = $derived(table.defs);
//   const reads = $derived(table.reads);
//   <td>{table.cellFor(name, dim)}</td>   the cell's presentation for a dim
//   table.rawValue(name, dim)              the dim's fresh number (null if none)
//   table.empty                            the chip of an empty table, with its title (null when up to date)
//
// The table draws at once: the catalog is one progressive slot, and each seed is one slot that
// waits on it (after: catalog). A seed the catalog does not carry is never read: its slot settles to
// null and its cells show the dash. A cell whose seed has not settled shows the pending dot.

import { cell, dimValue, emptyChip, pendingCell } from './shared.js';

// settled is the promise of a stateful read's settled value: a failed slot rejects with its cause, as the raw read did.
const settled = (slot) => slot.done.then((s) => (s.state === 'failed' ? Promise.reject(s.cause ?? new Error(s.error)) : s.value));

// readSeed reads one seed through readMetricsAsReady, which is not a tracked read: a tracked spectra.metric
// holds the whole panel behind its busy frame until the seed arrives. The read settles as a MetricRead
// (a failure is its failed read), so the promise always resolves with it.
function readSeed(spectra, name) {
  return new Promise((resolve) => spectra.readMetricsAsReady([name], (_, read) => resolve(read)));
}

export function splitTable(getInputs) {
  // The panel's live sweep: the reload that re-reads the table, and the progress
  // that the table's chips show.
  const sweep = liveMetrics();
  let defs = $state(new Map());
  let reads = $state(new Map());
  let loadedFor = null;
  $effect(() =>
    whileCurrent((isCurrent) => {
      const { spectra, steamId, seeds, errText } = getInputs();
      sweep.reload;
      const sid = steamId;
      const newPlayer = sid !== loadedFor;
      loadedFor = sid;
      if (newPlayer) defs = new Map();
      if (newPlayer) reads = new Map();
      if (!sid) return;
      const setRead = (name, read) => {
        reads = new Map(reads).set(name, read);
      };
      const table = progressive({ isCurrent, errText });
            const catalog = table.add('catalog', () => settled(spectra.stateful.listMetrics()), {
        apply: (rows) => {
          defs = new Map((rows || []).filter((d) => d && seeds.includes(d.name)).map((d) => [d.name, d]));
        },
        // A failed catalog is the frame's banner (no retry here): an empty table would otherwise lie.
        fail: (_, slot) => spectra.report(slot.cause),
      });
      table.each(
        seeds,
        (name) => name,
        // The catalog's rows name the seeds it carries: a seed it does not carry is read as no data.
        (name, rows) => ((rows || []).some((d) => d && d.name === name) ? readSeed(spectra, name) : null),
        {
          after: catalog,
          apply: (read, slot) => setRead(slot.name, read),
          // A failed seed (its catalog failed, so it never read) is the failed read a metric read gives.
          fail: (error, slot) => setRead(slot.name, { state: 'failed', error, value: null, rows: [] }),
        },
      );
    }),
  );
  // A seed whose read has not settled, of a player the table is loading for, is the pending dot.
  const awaiting = (name) => !reads.has(name) && !!getInputs().steamId;
  // cellFor and rawValue read the table's current defs and reads, so a template
  // that calls them tracks the load.
  const cellFor = (name, dim) =>
    awaiting(name)
      ? pendingCell()
      : cell(defs.get(name), reads.get(name), sweep.progress, dimValue(defs.get(name), reads.get(name), dim));
  const rawValue = (name, dim) => dimValue(defs.get(name), reads.get(name), dim);
  return {
    // pendingOf(names): one of the names is still in flight, so a table of them draws its headers and waits for rows.
    pendingOf: (names) => names.some(awaiting),
    sweep,
    get defs() {
      return defs;
    },
    get reads() {
      return reads;
    },
    cellFor,
    rawValue,
    // The chip of an empty table (null when up to date), with its tooltip.
    get empty() {
      const e = emptyChip(defs, reads, sweep.progress, getInputs().seeds);
      return e && { ...e, title: metricStateTitle(e.state, e.read?.error) };
    },
  };
}
