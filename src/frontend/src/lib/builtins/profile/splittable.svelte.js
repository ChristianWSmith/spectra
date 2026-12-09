import { whileCurrent, metricStateTitle, liveMetrics, progressive, reportSlot, settledValue, readAsReady, listedPlayers, NODATA_READ } from '../../helperdefs.js';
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

// playerNames(() => spectra) is the library's player list as names by steam id (bots are never listed). The list is one
// progressive slot: a name shows as its pending marker until the list lands. nameRead is the read of a
// name cell: the failed list as it is, no data once the list has settled without the player, else pending.
export function playerNames(getSpectra) {
  let names = $state(new Map());
  let slot = $state(undefined);
  $effect(() =>
    whileCurrent((isCurrent) => {
      const spectra = getSpectra();
      progressive({ isCurrent }).add('players', () => settledValue(spectra.stateful.listPlayers('')), {
        apply: (rows, s) => {
          names = new Map(listedPlayers(rows || []).map((r) => [r.steamId, r.name || '']));
          slot = s;
        },
        fail: (e, s) => {
          slot = s;
          spectra.report(s.cause);
        },
      });
    }),
  );
  return {
    nameOf: (sid) => names.get(sid) || '',
    get nameRead() {
      return slot?.state === 'failed' ? slot : slot && slot.state !== 'pending' ? NODATA_READ : undefined;
    },
  };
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
            const catalog = table.add('catalog', () => settledValue(spectra.stateful.listMetrics()), {
        apply: (rows) => {
          defs = new Map((rows || []).filter((d) => d && seeds.includes(d.name)).map((d) => [d.name, d]));
        },
        // A failed catalog is the frame's banner (no retry here): an empty table would otherwise lie.
        fail: reportSlot(spectra),
      });
      table.each(
        seeds,
        (name) => name,
        // The catalog's rows name the seeds it carries: a seed it does not carry is read as no data.
        (name, rows) => ((rows || []).some((d) => d && d.name === name) ? readAsReady(spectra, name) : null),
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
