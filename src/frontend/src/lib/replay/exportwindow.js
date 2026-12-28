// exportwindow — the two-window serial export: the pieces both windows share.
//
// "Export video" runs in a SECOND window of the app while the visible replay
// stays in the first window and keeps playing. The first window (the one the
// user is in) shows the save dialog, opens the export window with the request in
// the route hash, and shows the job's progress and Cancel from job snapshots.
// The export window loads the same replay view, runs the unchanged serial
// export (exportjob.js runInExportWindow), and mirrors its job store to the first
// window as spectra:export-job events. When the job ends it stays open and shows
// the result; its Close button (or a confirmed exit) closes it.
//
// This module is plain JS with no bindings import: the window bridge (open,
// close, emit, on, closeSelf) is injected by the caller, so node --test can
// drive every path with fakes. The live bridge is services.js exportWindowIO.
//
// Failure paths, decided here or by the caller:
//   - the window cannot be created: open() rejects; the caller runs the export
//     in the first window instead (exportjob.js), and says so in the panel;
//   - the window does not report a start in START_TIMEOUT_MS: the job fails,
//     and the window is closed (its session ends with it);
//   - the window closes before its job reports a final state: the job fails
//     (or, after a Cancel, ends cancelled);
//   - Cancel before the export started: the window is closed, the job ends
//     cancelled; Cancel after: the window's job aborts and reports cancelled.

// The route parameter that marks the export window's route.
export const EXPORT_WINDOW_PARAM = 'exportwin';
// Events between the two windows (Wails events reach every window).
export const EVENT_JOB = 'spectra:export-job';
export const EVENT_CANCEL = 'spectra:export-cancel';
export const EVENT_WINDOW_CLOSED = 'spectra:export-window-closed';
// The Go close trap asks a window to confirm its close (target: 'main' or 'export').
export const EVENT_WINDOW_CLOSE_REQUEST = 'spectra:window-close-request';
// The Go side's progress reports for the export session (exportservice.go).
export const EVENT_PROGRESS = 'spectra:export-progress';
// How long the first window waits for the export window to report a start.
export const START_TIMEOUT_MS = 120000;
// The export window's progress snapshots are throttled to one per this many ms
// per status; status changes and final states always go out.
export const MIRROR_GAP_MS = 150;
// The export window waits this long for its final snapshot to reach the first
// window before it closes.
export const FLUSH_TIMEOUT_MS = 2000;
// How often each window reads the relay: the job's report (first window) and the
// cancel request (export window).
export const POLL_MS = 250;

export const FINAL_STATUSES = Object.freeze(['done', 'cancelled', 'error']);

// exportWindowHash({ replayId, jobId, settings, dest, tickSpan? }) → the route
// hash that opens the export window: #/replay/<id>?exportwin=1&req=<json>.
export function exportWindowHash({ replayId, jobId, settings, dest, tickSpan = null }) {
  const payload = { replayId: String(replayId), jobId, settings, dest, tickSpan };
  const req = encodeURIComponent(JSON.stringify(payload));
  return `#/replay/${encodeURIComponent(String(replayId))}?${EXPORT_WINDOW_PARAM}=1&req=${req}`;
}

// isExportWindowHash(hash) — true for any export-window route, valid or not.
export function isExportWindowHash(hash) {
  const query = String(hash || '').split('?')[1] || '';
  return new URLSearchParams(query).get(EXPORT_WINDOW_PARAM) === '1';
}

// readExportWindowRequest(hash, { isDestination }) → { replayId, jobId, settings,
// dest, tickSpan } | null. null when the route is not an export-window route or
// the request is malformed; the export window then shows nothing and runs nothing.
export function readExportWindowRequest(hash, { isDestination = () => true } = {}) {
  if (!isExportWindowHash(hash)) return null;
  const query = String(hash || '').split('?')[1] || '';
  let req;
  try {
    req = JSON.parse(new URLSearchParams(query).get('req') || '');
  } catch {
    return null;
  }
  if (!req || typeof req !== 'object' || Array.isArray(req)) return null;
  if (typeof req.replayId !== 'string' || req.replayId === '') return null;
  if (typeof req.jobId !== 'string' || req.jobId === '') return null;
  if (!req.settings || typeof req.settings !== 'object' || Array.isArray(req.settings)) return null;
  if (typeof req.dest !== 'string' || !isDestination(req.dest)) return null;
  const tickSpan = req.tickSpan && typeof req.tickSpan === 'object' ? req.tickSpan : null;
  return { replayId: req.replayId, jobId: req.jobId, settings: req.settings, dest: req.dest, tickSpan };
}

// snapshotOf(st) — the job-store fields a window reports to the other.
export function snapshotOf(st) {
  return {
    jobId: st.jobId || '',
    status: st.status,
    id: st.id || '',
    frame: st.frame || 0,
    frameCount: st.frameCount || 0,
    bytes: st.bytes || 0,
    chunks: st.chunks || 0,
    dest: st.dest || '',
    error: st.error || '',
    notice: st.notice || '', // the finished export's plain note (some tiles could not be read)
  };
}

// mirrorExportJob(store, { jobId, emit, publish?, gapMs?, now? }) — export-window
// side. Sends a snapshot of the job store on every status change, and on progress
// at most once per gapMs. A final status always goes out. Each snapshot carries a
// seq that rises with every report. publish(snap) stores it in the Go relay (the
// authoritative path, a call); emit(EVENT_JOB, snap) is the same snapshot as an
// event, a fast path the other window may miss. Returns { off, flush }: off()
// unsubscribes; flush() resolves once the last publish has been accepted, and
// rejects if it was not, so the window can close after its final report has left.
export function mirrorExportJob(store, { jobId, emit, publish = null, gapMs = MIRROR_GAP_MS, now = () => Date.now() }) {
  let lastStatus = '';
  let lastAt = -Infinity;
  let seq = 0;
  // Publishes go out in order, one after another. The first failure is kept and
  // reported by flush(), so no rejection goes unhandled.
  let pending = Promise.resolve();
  let failure = null;
  const off = store.subscribe((st) => {
    if (!st || st.status === 'idle' || st.jobId !== jobId) return;
    const final = FINAL_STATUSES.includes(st.status);
    const t = now();
    if (!final && st.status === lastStatus && t - lastAt < gapMs) return;
    lastStatus = st.status;
    lastAt = t;
    seq += 1;
    const snap = { ...snapshotOf(st), seq };
    // The event is a fast path, so its rejection is not the job's failure.
    Promise.resolve(emit(EVENT_JOB, snap)).catch(() => {});
    if (publish) {
      pending = pending.then(() => publish(snap)).catch((err) => {
        failure = failure || err;
      });
    }
  });
  return {
    off,
    flush: () =>
      pending.then(() => {
        if (failure) throw failure;
      }),
  };
}

// awaitExportWindowJob({ jobId, controller, io, patch, onSession?, startTimeoutMs? })
// — first-window side. Resolves { state, result?, error? } when the export
// window reports a final status, closes, or the start times out:
//   state 'done'      result: { bytes, chunks }
//   state 'cancelled'
//   state 'error'     error: Error
// patch(fields) updates the job store. io is the window bridge (open already
// succeeded). controller.abort() is the user's Cancel.
export function awaitExportWindowJob({ jobId, controller, io, patch, onSession = null, startTimeoutMs = START_TIMEOUT_MS }) {
  return new Promise((resolve) => {
    let started = false;
    let cancelRequested = false;
    let settled = false;
    let timer = null;
    let pollTimer = null;
    let lastSeq = 0;
    const offs = [];

    // keepWindow: the window reported the final state itself, so it stays open and
    // shows the result (its Close button closes it). Otherwise the window is closed here.
    const settle = (out, { keepWindow = false } = {}) => {
      if (settled) return;
      settled = true;
      if (timer) clearTimeout(timer);
      if (pollTimer) clearInterval(pollTimer);
      for (const off of offs) off();
      controller.signal.removeEventListener('abort', onAbort);
      if (out.state === 'done') patch({ status: 'done', notice: out.notice || '' });
      else if (out.state === 'cancelled') patch({ status: 'cancelled' });
      else patch({ status: 'error', error: out.error ? out.error.message || String(out.error) : '' });
      // A failure to close the window is not the job's failure.
      if (!keepWindow) {
        Promise.resolve()
          .then(() => io.close(jobId))
          .catch(() => {});
      }
      resolve(out);
    };

    const onSnapshot = (s) => {
      if (settled || !s || s.jobId !== jobId) return;
      // A report the window already sent (an event and the relay read can carry
      // the same one) is ignored; a report without a seq is taken as it comes.
      if (typeof s.seq === 'number') {
        if (s.seq <= lastSeq) return;
        lastSeq = s.seq;
      }
      started = true;
      if (onSession && s.id) onSession(s.id);
      if (FINAL_STATUSES.includes(s.status)) {
        const keepWindow = true;
        if (s.status === 'done') {
          settle({ state: 'done', result: { bytes: s.bytes || 0, chunks: s.chunks || 0 }, notice: s.notice || '' }, { keepWindow });
        } else if (s.status === 'cancelled') {
          settle({ state: 'cancelled' }, { keepWindow });
        } else {
          settle({ state: 'error', error: new Error(s.error || 'export failed') }, { keepWindow });
        }
        return;
      }
      patch({
        status: cancelRequested ? 'cancelling' : s.status,
        id: s.id || '',
        frame: s.frame,
        frameCount: s.frameCount,
        bytes: s.bytes,
        chunks: s.chunks,
        dest: s.dest || undefined,
      });
    };

    const onAbort = () => {
      if (settled) return;
      cancelRequested = true;
      patch({ status: 'cancelling' });
      if (!started) {
        // The window has not reported a start: it has nothing to cancel yet.
        settle({ state: 'cancelled' });
        return;
      }
      io.emit(EVENT_CANCEL, { jobId });
      // The relay carries the same request as a call, which the export window polls for.
      Promise.resolve()
        .then(() => io.requestCancel(jobId))
        .catch((err) => {
          const why = err && err.message ? err.message : String(err);
          if (!settled) settle({ state: 'error', error: new Error(`the cancel did not reach the export window: ${why}`) });
        });
    };

    offs.push(io.on(EVENT_JOB, onSnapshot));
    offs.push(
      io.on(EVENT_WINDOW_CLOSED, (payload) => {
        // Only this job's window: every window hears every close.
        if (!payload || payload.jobId !== jobId) return;
        // Before the window reported a start no export ran, so its close (the
        // user's confirmed exit while the window loaded or waited) is a cancel.
        if (cancelRequested || !started) settle({ state: 'cancelled' });
        else settle({ state: 'error', error: new Error('the export window closed before the export finished') });
      }),
    );
    controller.signal.addEventListener('abort', onAbort);
    // The relay read: the job's latest report, whether or not its event arrived.
    // A failed read is the job's failure, not a retry-forever.
    pollTimer = setInterval(() => {
      if (settled) return;
      Promise.resolve()
        .then(() => io.read(jobId))
        .then((s) => {
          if (s && s.seq) onSnapshot(s);
        }, (err) => {
          const why = err && err.message ? err.message : String(err);
          if (!settled) settle({ state: 'error', error: new Error(`the export report could not be read: ${why}`) });
        });
    }, POLL_MS);
    timer = setTimeout(() => {
      if (started || settled) return;
      io.emit(EVENT_CANCEL, { jobId });
      settle({ state: 'error', error: new Error('the export window did not start the export') });
    }, startTimeoutMs);
  });
}
