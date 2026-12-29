// The Library's "Recent import problems" panel: which failed or cancelled jobs it lists, what
// each one is called, and which ones the user has dismissed. Pure: no Svelte, no I/O.
// Run: node --test src/lib/importproblems.test.js   (from frontend/)

// The panel's window: the newest PROBLEM_MAX live problems.
export const PROBLEM_MAX = 10;

// The kvstore key of the dismissal mark (frontend-owned, see prefs.go).
export const PROBLEMS_PREF = 'library_problems_dismissed';

function basename(p) {
  const s = String(p || '');
  const i = Math.max(s.lastIndexOf('/'), s.lastIndexOf('\\'));
  return i >= 0 ? s.slice(i + 1) : s;
}

// The thing a problem is about: its match when the job has one, else its file (an import that
// never got a match row). A later job with the same key supersedes the problem.
export function problemKey(job) {
  return job.matchId ? 'm:' + job.matchId : 'p:' + job.path;
}

// A failed job, or a cancelled one that ran. A cancel that never started is a pure dequeue
// (the user removed a waiting job): nothing was interrupted, so it is not a problem.
export function isProblem(job) {
  if (job.status === 'failed') return true;
  return job.status === 'cancelled' && !!job.startedAt;
}

// problemEntries(jobs, matches) → [{ id, job, name, file, reparse }], newest first.
//   jobs     every job, newest first (the ListJobs order)
//   matches  the match page's rows (match.path is the user's original file)
// A problem is dropped once a later job with the same key finished ('done'). Each entry is
// named by the match's original file (else the import job's file for that match, else the job's
// own path); `file` is the full path that name came from.
export function problemEntries(jobs = [], matches = []) {
  const doneMax = new Map(); // problemKey → newest done job id
  for (const j of jobs) {
    if (j.status !== 'done') continue;
    const k = problemKey(j);
    if ((doneMax.get(k) ?? 0) < j.id) doneMax.set(k, j.id);
    // A finished import has a match, but the older problem of the same file may have none.
    const file = 'p:' + j.path;
    if (j.kind === 'import' && (doneMax.get(file) ?? 0) < j.id) doneMax.set(file, j.id);
  }
  const matchPath = new Map(matches.map((m) => [m.id, m.path]));
  const importPath = new Map(); // matchId → the path of that match's import job (newest)
  for (const j of jobs) {
    if (j.kind === 'import' && j.matchId && !importPath.has(j.matchId)) importPath.set(j.matchId, j.path);
  }
  return jobs
    .filter((j) => isProblem(j) && !((doneMax.get(problemKey(j)) ?? 0) > j.id))
    .slice(0, PROBLEM_MAX)
    .map((job) => {
      const file = job.matchId
        ? matchPath.get(job.matchId) || importPath.get(job.matchId) || job.path
        : job.path;
      return { id: job.id, job, name: basename(file), file, reparse: job.kind === 'reprocess' };
    });
}

// The dismissal mark: { id, at } — the newest dismissed job id and its creation time in ms.
// A job is dismissed when it is no newer than the mark in BOTH senses, so a job id the store
// could reuse (a reset database) or a clock-ordered job that is new never reads as dismissed.
export function parseDismissed(v) {
  if (!v || typeof v !== 'object') return null;
  const { id, at } = v;
  return Number.isInteger(id) && id > 0 && Number.isFinite(at) && at > 0 ? { id, at } : null;
}

export function isDismissed(entry, mark) {
  return !!mark && entry.job.id <= mark.id && Date.parse(entry.job.createdAt) <= mark.at;
}

export function unseenProblems(entries, mark) {
  return entries.filter((e) => !isDismissed(e, mark));
}

// The mark after dismissing `entries`: the previous mark merged with theirs (each field only
// grows), so an earlier dismissal is never undone.
export function dismissMark(prev, entries) {
  let id = prev ? prev.id : 0;
  let at = prev ? prev.at : 0;
  for (const e of entries) {
    id = Math.max(id, e.job.id);
    const t = Date.parse(e.job.createdAt);
    if (Number.isFinite(t)) at = Math.max(at, t);
  }
  return { id, at };
}
