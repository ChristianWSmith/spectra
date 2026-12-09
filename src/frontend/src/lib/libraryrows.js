// The Library table's ONE row list: in-flight imports and library matches as a single keyed
// sequence, so an import is one <tr> from the moment it is enqueued until it is ready.
//
// A row's key is the import job that owns it (`j:<jobId>`) for as long as the view lives, and
// the match id (`m:<matchId>`) only for matches no import job owns (reprocesses, older imports).
// The key therefore does not change when the job's match row lands: the keyed {#each} keeps the
// same <tr> node through queued → copying → match created → parsing → ready.
//
// The job list and the match page are two independent reads, so either can be the newer one:
//   * jobs newer (the job already names its match, the page does not yet): the row renders from
//     the job, held until the page catches up (`held`, maintained by the view);
//   * matches newer (the page has the match row, the job still shows no matchId): the job is
//     linked to the match by path while the match is still queued or parsing (`links`).
//
// Pinning: a row whose import job is in flight is pinned above the sorted list, and stays pinned
// after it finishes (`pins`), so it does not jump into sort order mid-view. The view clears
// `pins` on a sort, filter, page or re-entry.
//
// Pure: no Svelte, no I/O. Run: node --test src/lib/libraryrows.test.js (from frontend/).

const IN_FLIGHT = new Set(['queued', 'running']);

export const rowKey = {
  job: (jobId) => 'j:' + jobId,
  match: (matchId) => 'm:' + matchId,
};

export function isInFlight(job) {
  return !!job && IN_FLIGHT.has(job.status);
}

// deriveLibraryRows(state, input) → { rows, links, pins }
//   state:  { links: Map<matchId, jobId>, pins: string[], aliases: Map<jobId, key> } from the previous call (empty on mount)
//   input:  { jobs, matches, held: Map<jobId, job>, filtered, starting: [{key, path, after, jobId}] }
//     jobs     the jobs snapshot (every kind; only kind 'import' owns rows)
//     matches  the match page's rows, in display order
//     held     Map<jobId, { job, seen }>: import jobs that finished while their match row was not
//              yet in the page (nextHeld fills it; `seen` is the view's jobs-reply sequence)
//     filtered true while a map/player facet narrows the list (a filtered-out match is not a gap)
// Each row: { key, jobId, matchId, job, match } — `match` null for a job-only row; `job` the
// owning job (an import in flight, a held import, or an active reprocess) or null.
export function deriveLibraryRows(state, input) {
  const prevLinks = (state && state.links) || new Map();
  const prevPins = (state && state.pins) || [];
  const prevAliases = (state && state.aliases) || new Map();
  const { jobs = [], matches = [], held = new Map(), filtered = false, starting: entries = [] } = input || {};

  const importJobs = jobs.filter((j) => j.kind === 'import');
  const jobById = new Map(importJobs.map((j) => [j.id, j]));
  const matchIds = new Set(matches.map((m) => m.id));

  // 0. Starting rows: an Import click draws its row at once, before the enqueue has replied, and
  //    the row keeps the click's key (`s:<n>`) when the job takes it over. A job is bound to an
  //    entry by the id the enqueue reply named, or, before that reply, by path among the import
  //    jobs created after the click (id > after). Either order gives the same row. An entry whose
  //    job is already keyed by another row (a re-click merged into an existing job) is a duplicate
  //    and is dropped. Entries still without a job stay in `starting` and draw a starting row.
  const aliases = new Map(prevAliases);
  const starting = [];
  for (const e of entries) {
    let job = e.jobId ? jobById.get(e.jobId) || null : null;
    if (!e.jobId) {
      job = importJobs
        .filter((j) => j.path === e.path && j.id > (e.after || 0) && !aliases.has(j.id))
        .sort((a, b) => a.id - b.id)[0] || null;
    }
    if (job) {
      if (!aliases.has(job.id)) aliases.set(job.id, e.key);
      continue;
    }
    starting.push(e);
  }
  // An alias lives as long as its job is in the snapshot or held after finishing.
  for (const id of [...aliases.keys()]) if (!jobById.has(id) && !held.has(id)) aliases.delete(id);
  const keyOfJob = (id) => aliases.get(id) ?? rowKey.job(id);

  // 1. Links: a job that names its match owns that match's row.
  const links = new Map(prevLinks);
  for (const j of importJobs) if (j.matchId) links.set(j.matchId, j.id);

  // 2. Matches newer than the jobs read: a job still pending (no matchId in its snapshot) is
  //    linked to the match row that was created for it. The jobs reply cannot name the match
  //    before SetJobMatch lands, so the path is the only key, and the link is made only when it
  //    cannot be a wrong join:
  //      - exactly one pending import has the path, and exactly one unowned queued/parsing match
  //        row has it (two of either is ambiguous: both stay separate rows);
  //      - the match is not owned by an active job (a reprocess of that match keeps its own row);
  //      - the match is not already linked to a job.
  const linkedJobIds = new Set(links.values());
  const pendingImports = importJobs.filter((j) => !j.matchId && isInFlight(j));
  const activeOwned = new Set();
  for (const j of jobs) if (j.matchId && isInFlight(j)) activeOwned.add(j.matchId);
  const candidateMatches = matches.filter(
    (m) => !links.has(m.id) && !activeOwned.has(m.id) && (m.status === 'queued' || m.status === 'parsing') && m.path,
  );
  for (const j of pendingImports) {
    if (linkedJobIds.has(j.id) || !j.path) continue;
    const sameJob = pendingImports.filter((x) => x.path === j.path && !linkedJobIds.has(x.id));
    const sameMatch = candidateMatches.filter((m) => m.path === j.path && !links.has(m.id));
    if (sameJob.length !== 1 || sameMatch.length !== 1) continue;
    links.set(sameMatch[0].id, j.id);
    linkedJobIds.add(j.id);
  }

  // Active job per match id (any kind): the cancel control and the progress of a reprocess row.
  const activeByMatch = new Map();
  for (const j of jobs) {
    if (j.matchId && isInFlight(j) && !activeByMatch.has(j.matchId)) activeByMatch.set(j.matchId, j);
  }

  const all = [];
  const seen = new Set();
  const push = (row) => {
    if (seen.has(row.key)) return;
    seen.add(row.key);
    all.push(row);
  };

  // 3. Job-only rows: pending imports (no match row anywhere yet) ...
  for (const j of pendingImports) {
    if (linkedJobIds.has(j.id)) continue; // its match row is in the page (step 4)
    push({ key: keyOfJob(j.id), jobId: j.id, matchId: 0, job: j, match: null });
  }
  // ... and the starting rows of Import clicks whose job has not been bound yet.
  for (const e of starting) {
    push({
      key: e.key,
      jobId: 0,
      matchId: 0,
      job: { id: 0, kind: 'import', path: e.path, status: 'queued', progress: 0, stage: 'queued', matchId: 0, error: '' },
      match: null,
      starting: true,
    });
  }
  // ... and imports whose match is named by the job but absent from the page: in flight (or
  // held after finishing) and not explained by a facet.
  if (!filtered) {
    for (const j of importJobs) {
      if (!j.matchId || matchIds.has(j.matchId)) continue;
      const live = isInFlight(j) ? j : (held.get(j.id) || {}).job || null;
      if (!live) continue;
      push({ key: keyOfJob(j.id), jobId: j.id, matchId: j.matchId, job: live, match: null });
    }
  }

  // 4. Match rows, in the page's order.
  for (const m of matches) {
    const jobId = links.get(m.id);
    const owner = jobId != null && jobById.has(jobId) ? jobById.get(jobId) : null;
    // The running job wins over the linked import: a reprocess of an imported (or interrupted)
    // match shows its own progress. The key stays the import's, so the row does not remount.
    const job = activeByMatch.get(m.id) || owner;
    push({
      key: jobId != null ? keyOfJob(jobId) : rowKey.match(m.id),
      jobId: jobId || 0,
      matchId: m.id,
      job,
      match: m,
    });
  }

  // 5. Pins: every in-flight import row joins the pins (new ones on top, in row order); pins
  //    persist after the job finishes. A pinned key with no row this call keeps its place.
  const pinSet = new Set(prevPins);
  const newPins = all
    .filter((r) => r.job && r.job.kind === 'import' && isInFlight(r.job) && !pinSet.has(r.key))
    .map((r) => r.key);
  const pins = [...new Set([...newPins, ...prevPins])];
  const pinned = new Set(pins);

  const byKey = new Map(all.map((r) => [r.key, r]));
  const pinnedRows = pins.map((k) => byKey.get(k)).filter(Boolean);
  const rest = all.filter((r) => !pinned.has(r.key));
  return { rows: [...pinnedRows, ...rest], links, pins, aliases, starting };
}

// The import jobs a view should hold as rows after they finish (see `held` above): those that
// were in flight in the previous snapshot, are terminal now, name a match, and whose match is
// not in the page. `seq` tags the entry with the jobs reply that created it; the view drops an
// entry on a page reply that was requested after that reply (the page is then authoritative).
export function nextHeld(prevHeld, prevInFlight, jobs, matchIds, seq) {
  const next = new Map(prevHeld);
  for (const j of jobs) {
    if (j.kind !== 'import' || !j.matchId) continue;
    if (!isInFlight(j) && prevInFlight.has(j.id) && !matchIds.has(j.matchId)) next.set(j.id, { job: j, seen: seq });
  }
  return next;
}

export function inFlightIds(jobs) {
  return new Set(jobs.filter((j) => j.kind === 'import' && isInFlight(j)).map((j) => j.id));
}
