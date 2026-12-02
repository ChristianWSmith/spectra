import { S, metricStateTitle, metricPresentation, listMetrics, getProfile, listPlayers, DEFAULT_CARDS, composedSequence, fmtMetric, fmtPercent, progressive, metricsByMatch } from '../../helperdefs.js';
// shared.js — the presentation rules the Profile panels share. A panel reads
// its values through `spectra.metric()` (a MetricRead: state, value, rows),
// and this module maps one read onto what a cell shows: a value, the honest
// dash, or a state chip. NULL is a dash, never a zero (owner ruling 23); only
// a failed metric draws a chip (lib/metricstate.js: processing and behind show the dash).

// defaultCardDefs: the profile-scope metric definitions of the default selection
// (DEFAULT_CARDS.profile), in the default sequence. The Career cards and their
// read both take their names from it, so they cannot disagree.
export function defaultCardDefs(defs) {
  return composedSequence('profile', defs)
    .filter((e) => e.kind === 'metric' && DEFAULT_CARDS.profile.includes(e.name))
    .map((e) => e.def);
}

// cellFormat: the formatter of a metric's value cell, by its catalog format. A percent cell is
// already scaled (the split reads' dimValue, or the 0..100 value of a fetched rate); other formats
// go through fmtMetric. `defs` is the Map of catalog definitions by metric name.
export function cellFormat(defs, name) {
  const f = defs.get(name)?.format;
  return f === 'percent' ? fmtPercent : (v) => fmtMetric(v, f);
}

const NO_DATA_TITLE = 'no data for this player';

// pendingCell: the cell of a read that has not arrived yet. It is neither the dash (a true no-data) nor
// a chip (a compute is not running): MetricCell draws the pending marker for it. Only the progressive
// panels (CareerPanel) build one; a read that is missing from a Map that is complete is the dash, as before.
export function pendingCell() {
  return { kind: 'pending', title: '', label: S.profiles.p1PendingLabel };
}

// awaitedCell is one cell of a read that may still be in flight: the pending marker until `reads` has
// the metric, then `build`'s cell (readCell or percentCell) of the arrived read.
export function awaitedCell(reads, name, def, progress, build) {
  return reads.has(name) ? build(def, reads.get(name), progress) : pendingCell();
}

// liveState: the word a cell shows for its metric. A sweep running on the
// metric right now (the live progress feed, keyed by metric id) wins over
// the read's own state.
function liveState(def, read, progress) {
  if (def && progress && progress.has(def.id)) return 'processing';
  return read ? read.state : '';
}

// cell maps one value cell onto its presentation. `value` is the fresh
// number for this cell, or null when the fresh read has no row for it.
export function cell(def, read, progress, value) {
  const pres = metricPresentation(liveState(def, read, progress), value != null ? { value } : null, false);
  if (pres.kind === 'value') return { kind: 'value', value, title: def ? def.title || def.name : '' };
  if (pres.kind === 'nodata') return { kind: 'nodata', title: NO_DATA_TITLE };
  return { kind: 'chip', state: pres.state, title: metricStateTitle(pres.state, read ? read.error : '') };
}

// readCell is the cell of a whole-subject read (one value per player): the value
// is the read's own, and only a fresh read has one.
export function readCell(def, read, progress) {
  return cell(def, read, progress, read && read.state === 'fresh' ? read.value : null);
}

// percentCell is a whole-subject read's cell for a percent metric on the 0..100 scale the percent
// cells draw: readCell keeps the stored 0..1 fraction (fmtMetric's percent scales it at format time),
// and a ring (RateRing) draws and formats the 0..100 value, so its cell is scaled here. Other
// formats, and any value that is not a value, are readCell's own.
export function percentCell(def, read, progress) {
  const pres = readCell(def, read, progress);
  return def?.format === 'percent' && pres.kind === 'value' ? { ...pres, value: pres.value * 100 } : pres;
}

// emptyChip: a table with no rows shows the chip of a failed metric across its
// own metrics. Only failed draws a chip; null keeps the empty text (a processing
// or behind table shows it too). `defs` and `reads` are Maps by metric name.
export function emptyChip(defs, reads, progress, names) {
  for (const n of names) {
    const def = defs.get(n);
    const read = reads.get(n);
    if (!def && !read) continue;
    if (liveState(def, read, progress) === 'failed') return { state: 'failed', def, read };
  }
  return null;
}

// loadProfile reads the metric catalog and one player's profile together: the catalog
// names the cards, the profile carries the headline numbers. Kept for the curated surface; a panel
// draws through progressive() instead, so nothing waits on this batch.
export function loadProfile(spectra, sid) {
  return spectra.track(Promise.all([listMetrics(), getProfile(sid)]));
}

// matchSlots defines one progressive slot per match id, each reading the named match-scope metrics of
// the player for that match alone (metricsByMatch over one id). The slot's value is the match's
// Map(name -> MetricRead); store(id, byName) keeps it. A names list is filtered by the catalog rows the
// slot waits on (after), so a name the catalog lacks is never read, and a failed read fills its names.
export function matchSlots(reads, { sid, ids, names, after, store }) {
  return reads.each(
    ids,
    (id) => id,
    (id, catalogRows) =>
      metricsByMatch(sid, names.filter((n) => (catalogRows || []).some((d) => d && d.name === n)), [id]).then((m) => m.get(id) ?? new Map()),
    {
      after,
      apply: (byName, slot) => store(slot.name, byName ?? new Map()),
      fail: (error, slot) => store(slot.name, new Map(names.map((n) => [n, { name: n, state: 'failed', error, value: null, rows: [] }]))),
    },
  );
}

// historyRead reads a match-history panel's data for one player, each piece on its own: the metric
// catalog (listMetrics) and the profile (getProfile, whose history lists the matches). Once the profile
// settles, each distinct match is a slot of the match-scope rates (matchSlots), after the catalog.
// sinks: catalog(Map by name), history(list), match(matchId, Map by name), failed(error).
export function historyRead(sid, names, isCurrent, sinks) {
  const reads = progressive({ isCurrent });
  const catalog = reads.add('catalog', () => listMetrics(), {
    apply: (rows) => sinks.catalog(new Map((rows || []).filter((d) => d).map((d) => [d.name, d]))),
    fail: (_, slot) => sinks.failed(slot.cause),
  });
  reads.add('profile', () => getProfile(sid), {
    apply: (profile) => {
      const list = profile ? profile.history || [] : [];
      sinks.history(list);
      matchSlots(reads, { sid, ids: [...new Set(list.map((h) => h.matchId))], names, after: catalog, store: sinks.match });
    },
    fail: (_, slot) => {
      sinks.history([]);
      sinks.failed(slot.cause);
    },
  });
}

// matchCell: the cell of one match's stored read while that match has not settled (the pending
// marker), or the cell readCell gives once it has (its value, dash or state chip).
export function matchCell(byMatch, matchId, def, name, progress) {
  return byMatch.has(matchId) ? readCell(def, byMatch.get(matchId)?.get(name), progress) : pendingCell();
}

// loadSplit reads a split table's catalog and its seed metrics for the
// context's player: the catalog read, then loadSeeds over it. The three split
// panels (sides, maps, weapons) load through this one chain.
export function loadSplit(spectra, names) {
  return spectra.track(listMetrics()).then((rows) => loadSeeds(spectra, names, rows || []));
}

// loadSeeds reads the named metrics of a split table (sides, maps, weapons)
// for the context's player. A name the catalog does not carry is never read:
// its cells show the honest dash, not an error. Each read is one metric()
// call, so its dims come back in `rows`.
export async function loadSeeds(spectra, names, catalog) {
  const defs = new Map(catalog.filter((d) => d && names.includes(d.name)).map((d) => [d.name, d]));
  const found = [...defs.keys()];
  return { defs, reads: await spectra.readMetrics(found) };
}

// dimValue is one split cell's fresh number: the read's row for the dim,
// scaled to display (a percent seed stores the 0..1 fraction; the tables
// render 0..100). Null when the fresh read has no row for the dim.
export function dimValue(def, read, dim) {
  const row = read && read.rows ? read.rows.find((r) => r.dim === dim) : null;
  if (!row || row.value == null) return null;
  return def && def.format === 'percent' ? row.value * 100 : row.value;
}

// dimsOf is the union of the dims the fresh reads carry, in first-seen order.
export function dimsOf(reads, names) {
  const dims = new Set();
  for (const n of names) for (const r of reads.get(n)?.rows ?? []) if (r.dim) dims.add(r.dim);
  return [...dims];
}
