// The import-finish content notice: when a finished import (or reprocess) left
// its match with content Spectra doesn't know, the Library says so in one line.
// The decision lives here, plain and testable; Library.svelte wires it to the
// spectra:job-done stream and shows the count it reports.
//
// A bulk import finishes many jobs close together, so the job-done events are
// gathered for a quiet window and checked together: one fetch per distinct
// match, and at most one report per window. Imports usually finish further apart
// than that, so the flagged matches add up across windows until the user dismisses
// the line. A job is counted once (its id is kept), so
// a repeated event never refetches, and a match finished twice in one window is
// read once. A failed read is silent: it never reports, never throws, and never
// holds up the import result, which the caller settles on its own path.

export const IMPORT_NOTICE_QUIET_MS = 1500;

// createImportNotice returns { jobDone, flush, dismiss }. fetchNotices(matchId)
// resolves the match's notices (an array, empty when clean); report(count) is
// called with how many matches have notices since the last dismiss, whenever a
// window finds a match with notices or clears one it had counted.
export function createImportNotice({
  fetchNotices,
  report,
  quietMs = IMPORT_NOTICE_QUIET_MS,
  setTimer = setTimeout,
  clearTimer = clearTimeout,
}) {
  const seenJobs = new Set();
  const flagged = new Set();
  let pending = new Set();
  let timer = null;

  async function flush() {
    timer = null;
    const ids = [...pending];
    pending = new Set();
    if (ids.length === 0) return;
    let changed = false;
    await Promise.all(
      ids.map(async (id) => {
        try {
          const notices = await fetchNotices(id);
          if (Array.isArray(notices) && notices.length > 0) {
            flagged.add(id);
            changed = true;
          } else if (flagged.delete(id)) {
            changed = true;
          }
        } catch {
          // a failed read is silent
        }
      }),
    );
    if (changed) report(flagged.size);
  }

  // dismiss starts the count over: only matches finished from here on are shown.
  function dismiss() {
    flagged.clear();
    report(0);
  }

  // jobDone takes the spectra:job-done payload. Only a finished job with a
  // match counts: failed and cancelled jobs have nothing new to read.
  function jobDone(d) {
    if (!d || d.status !== 'done' || !(d.matchId > 0)) return;
    if (seenJobs.has(d.jobId)) return;
    seenJobs.add(d.jobId);
    pending.add(d.matchId);
    if (timer !== null) clearTimer(timer);
    timer = setTimer(flush, quietMs);
  }

  return { jobDone, flush, dismiss };
}
