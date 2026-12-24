// exportjob — the one live "Export video" job the app shows. A plain-JS module
// (no runes, no services.js import, so node --test can load it): it owns the
// job's state store, starts one export at a time, and forwards the Go side's
// spectra:export-progress reports into the store. The panel
// (components/ExportProgress.svelte) reads the store and offers Cancel; the App
// shell mounts the panel, so the job stays visible on any view.
//
// Two places a job can run:
//   - this window (startVideoExportJob with no exportWindow option): the export
//     runs here, as it always has. It is also the fallback when the export window
//     cannot open;
//   - the export window (startVideoExportJob with exportWindow: the bridge): the
//     first window shows the save dialog and the panel, the export window runs
//     the job (runInExportWindow) and reports snapshots back, and Cancel reaches
//     it through an event. See exportwindow.js for the protocol and failure paths.
//
// Lifetime. The job holds its own references (the replay data and the sound
// bank); it never reads the Replay view's DOM, so leaving the replay does not
// stop it. Quit is not handled here: the Go session does not abort on quit, so a
// quit mid-export leaves its temp file for the session sweep.

import { runVideoExport, exportDefaultName } from './exportHost.js';
import { isExportDestination } from './exportSettings.js';
import {
  exportWindowHash,
  awaitExportWindowJob,
  mirrorExportJob,
  EVENT_CANCEL,
  EVENT_PROGRESS,
  FLUSH_TIMEOUT_MS,
  POLL_MS,
  START_TIMEOUT_MS,
} from './exportwindow.js';
import { exportVideo } from '../strings/export.js';

// A store in the svelte/store contract ($store auto-subscription reads
// subscribe), without importing svelte: this module stays plain JS.
function createStore(initial) {
  let value = initial;
  const subs = new Set();
  return {
    subscribe(fn) {
      subs.add(fn);
      fn(value);
      return () => subs.delete(fn);
    },
    set(next) {
      value = next;
      for (const fn of subs) fn(value);
    },
    update(fn) {
      this.set(fn(value));
    },
  };
}

const IDLE = Object.freeze({
  status: 'idle', // idle | waiting | saving | rendering | finishing | done | cancelled | error | cancelling
  id: '',
  jobId: '', // the job's id across the two windows (exportwindow.js)
  frame: 0,
  frameCount: 0,
  bytes: 0,
  chunks: 0,
  dest: '',
  error: '',
  note: '', // a notice about how the job runs (the export window's fallback)
  settings: null, // the export settings (resolution, fps) the panel shows
  startedAt: 0, // ms since the epoch, when rendering began (the time estimate)
});

export const exportJob = createStore(IDLE);

let live = null; // { controller, id } while a job runs

function patch(p) {
  exportJob.update((s) => ({ ...s, ...p }));
}

function messageOf(err) {
  if (err && typeof err.message === 'string' && err.message) return err.message;
  return String(err);
}

function newJobId() {
  return `${Date.now().toString(36)}-${Math.random().toString(36).slice(2, 10)}`;
}

// The job's final status, as the single-window path has always set it.
function finishStatus(out) {
  if (out.state === 'done') patch({ status: 'done' });
  else if (out.state === 'cancelled') patch({ status: 'cancelled' });
  return out;
}

// runLocal(args, controller, chooseDest) — the export in this window: the frame
// loop (runVideoExport) with the job store wired to it. Resolves the driver's
// outcome, or { state: 'error', error } when it fails.
function runLocal(args, controller, chooseDest) {
  const transport = {
    ...args.transport,
    // The session is complete on the driver's side; the Go side writes the file now.
    finish: (id, dest) => {
      patch({ status: 'finishing' });
      return args.transport.finish(id, dest);
    },
  };

  return runVideoExport({
    ...args,
    transport,
    signal: controller.signal,
    chooseDest,
    onSession: (id) => {
      if (live) live.id = id;
      patch({ status: 'rendering', id, startedAt: Date.now() });
    },
    // A pending cancel keeps its status; progress only moves a saving job on.
    onProgress: ({ frame, frameCount }) =>
      exportJob.update((st) => ({
        ...st,
        frame,
        frameCount,
        status: st.status === 'saving' ? 'rendering' : st.status,
      })),
  })
    .then(finishStatus)
    .catch((err) => {
      patch({ status: 'error', error: messageOf(err) });
      return { state: 'error', error: err };
    })
    .finally(() => {
      live = null;
    });
}

// startVideoExportJob(args, opts?) — args as runVideoExport, minus signal, onProgress
// and onSession (the job wires them). Returns { promise, cancel } or throws when a
// job is already running (one export at a time, across both windows).
//   opts?.exportWindow  the window bridge (services.js exportWindowIO). When set,
//                       the export runs in the export window, and falls back to
//                       this window if the window cannot open.
//   opts?.replayId, opts?.settings  the export window's replay and settings.
//   opts?.analysisGate  the fallback's wait for the analysis (the window path waits in the window).
//   opts?.dest          a destination already chosen (the probe): no save dialog.
export function startVideoExportJob(args, opts = null) {
  if (live) throw new Error('an export is already running');
  if (opts && opts.exportWindow) return startInExportWindow(args, opts);
  const controller = new AbortController();
  live = { controller, id: '' };
  exportJob.set({ ...IDLE, status: 'saving', jobId: args.jobId || '' });
  const promise = runLocal(args, controller, async (defaultName) => {
    const dest = await args.chooseDest(defaultName);
    if (!dest) {
      // The dialog cancelled or refused: nothing started, nothing to show.
      exportJob.set(IDLE);
      return '';
    }
    patch({ dest });
    return dest;
  });
  return {
    promise,
    cancel: () => cancelVideoExport(),
  };
}

// holdForAnalysis(gate, jobId?) — the export window's wait for the analysis gate
// (analysisGate.js). A settled gate resolves true at once, with no status change.
// Otherwise the job reads 'waiting' (the export window's panel says so, and its
// close trap cancels the wait) until the gate settles or times out (resolves true,
// the job idle again: the export starts), or cancelVideoExport aborts the wait
// (resolves false: nothing starts). jobId tags the waiting snapshot for the first
// window. base carries the job's dest and settings, which the panel shows while it waits.
// Throws when a job is already running, as startVideoExportJob does.
export function holdForAnalysis(gate, jobId = '', base = {}) {
  if (gate.settled) return Promise.resolve(true);
  if (live) throw new Error('an export is already running');
  const controller = new AbortController();
  live = { controller, id: '' };
  exportJob.set({ ...IDLE, ...base, status: 'waiting', jobId });
  return gate.wait(controller.signal).then(
    () => {
      live = null;
      exportJob.set(IDLE); // the start that follows sets saving; the hold leaves no waiting state
      return true;
    },
    (err) => {
      live = null;
      if (err && err.name === 'AbortError') {
        exportJob.set(IDLE);
        return false;
      }
      throw err;
    },
  );
}

// startInExportWindow(args, opts) — the two-window job, first-window side.
function startInExportWindow(args, opts) {
  const controller = new AbortController();
  const jobId = newJobId();
  live = { controller, id: '' };
  exportJob.set({ ...IDLE, status: 'saving', jobId });
  const io = opts.exportWindow;
  const promise = (async () => {
    let dest = opts.dest || '';
    if (!dest) {
      dest = await args.chooseDest(exportDefaultName(opts.settings, opts.replayId));
      if (!dest) {
        exportJob.set(IDLE);
        return { state: 'refused' };
      }
    }
    if (!isExportDestination(dest)) throw new RangeError(`export destination must end in .mp4 (got ${dest})`);
    if (controller.signal.aborted) {
      patch({ status: 'cancelled' });
      return { state: 'cancelled' };
    }
    patch({ dest });
    let opened = true;
    try {
      await io.open(
        exportWindowHash({
          replayId: opts.replayId,
          jobId,
          settings: opts.settings,
          dest,
          tickSpan: args.tickSpan ?? null,
        }),
      );
    } catch {
      opened = false;
    }
    if (!opened) {
      // The export window cannot be created: run the export in this window, as it always ran.
      // It waits for the analysis first (the same gate the export window would wait on).
      patch({ note: exportVideo.jobFallback });
      if (opts.analysisGate) {
        try {
          await opts.analysisGate.wait(controller.signal);
        } catch {
          patch({ status: 'cancelled' });
          return { state: 'cancelled' };
        }
      }
      return runLocal(args, controller, async () => dest);
    }
    return awaitExportWindowJob({
      jobId,
      controller,
      io,
      patch,
      onSession: (id) => {
        if (live) live.id = id;
      },
      startTimeoutMs: opts.startTimeoutMs ?? START_TIMEOUT_MS,
    });
  })()
    .catch((err) => {
      patch({ status: 'error', error: messageOf(err) });
      return { state: 'error', error: err };
    })
    .finally(() => {
      live = null;
    });
  return {
    promise,
    cancel: () => cancelVideoExport(),
  };
}

// watchRelayCancel(io, jobId, onCancel, pollMs?) — export-window side. Polls the Go
// relay for the first window's cancel request for jobId and calls onCancel once when
// it is there. Returns the stop function. A failed read is reported, not retried
// silently.
export function watchRelayCancel(io, jobId, onCancel, pollMs = POLL_MS) {
  let asked = false;
  const timer = setInterval(() => {
    Promise.resolve()
      .then(() => io.cancelRequested(jobId))
      .then(
        (yes) => {
          if (yes && !asked) {
            asked = true;
            onCancel();
          }
        },
        (err) => console.error('export window: the cancel request could not be read', err),
      );
  }, pollMs);
  return () => clearInterval(timer);
}

// runInExportWindow(args, { jobId, dest, io, gate }) — the export window's side:
// waits for the replay's analysis (gate, bounded by the gate's timeout; the panel
// shows 'waiting' and its close trap can cancel the wait), runs the job here (the
// same frame loop, the destination already chosen), mirrors its store to the first
// window, and obeys the first window's cancel. The window stays open after the job
// reports its final state: the panel shows the result. windowReport resolves once
// that final report has left (exitExportWindow waits for it).
let windowReport = null;
export function runInExportWindow(args, { jobId, dest, io, gate = null }) {
  let reportDone = () => {};
  windowReport = new Promise((resolve) => {
    reportDone = resolve;
  });
  const mirror = mirrorExportJob(exportJob, { jobId, emit: io.emit, publish: io.publish });
  const offCancel = io.on(EVENT_CANCEL, (payload) => {
    if (payload && payload.jobId === jobId) cancelVideoExport();
  });
  // The first window's Cancel also goes to the relay as a call; the event above can
  // be missed, so the relay is polled for it.
  const stopRelayCancel = watchRelayCancel(io, jobId, () => cancelVideoExport());
  // The bytes written come from the Go side's progress events; this window's panel shows them.
  const offProgress = io.on(EVENT_PROGRESS, applyExportProgress);
  const promise = (async () => {
    const base = { dest, settings: args.settings || null };
    const ready = gate ? await holdForAnalysis(gate, jobId, base) : true;
    if (!ready) {
      exportJob.set({ ...IDLE, ...base, status: 'cancelled', jobId });
      return { state: 'cancelled' };
    }
    const job = startVideoExportJob({ ...args, jobId, chooseDest: async () => dest });
    patch({ settings: args.settings || null });
    return job.promise;
  })()
    .catch((err) => {
      patch({ status: 'error', error: messageOf(err) });
      return { state: 'error', error: err };
    })
    .finally(async () => {
      stopRelayCancel();
      offCancel();
      offProgress();
      // The final snapshot must leave before the panel can close; the wait is bounded.
      try {
        await Promise.race([mirror.flush(), new Promise((r) => setTimeout(r, FLUSH_TIMEOUT_MS))]);
      } catch (err) {
        console.error('export window: the job report did not reach the Go relay', err);
      }
      mirror.off();
      reportDone();
    });
  return {
    promise,
    cancel: () => cancelVideoExport(),
  };
}

// exitExportWindow(io) — the export window's exit, once the user has agreed to it
// (or no job needs agreement). A running job is cancelled, then the window closes
// after the job's final report has left. Closing the window is the only way out:
// the Go close trap refuses every other close.
export async function exitExportWindow(io) {
  if (live) cancelVideoExport();
  if (windowReport) await windowReport;
  await io.close();
}

// cancelVideoExport() — aborts the running job. The driver cancels the session
// (CancelExport) and the store moves to cancelled. In the export window the abort
// comes from the first window's Cancel event. No-op when nothing runs.
export function cancelVideoExport() {
  if (!live) return;
  patch({ status: 'cancelling' });
  live.controller.abort();
}

// cancelJobAtFrame(n) — dev-only (the export probe's cancelAfterFrames): cancels
// the running job once it has rendered n frames. Returns an unsubscribe.
export function cancelJobAtFrame(n) {
  let done = false;
  const off = exportJob.subscribe((st) => {
    if (done || st.frame < n || st.status !== 'rendering') return;
    done = true;
    off();
    cancelVideoExport();
  });
  return off;
}

// applyExportProgress(payload) — the Go side's spectra:export-progress report
// {id, state, bytes, chunks, final}. Only the live session's reports apply.
export function applyExportProgress(payload) {
  if (!payload || !live || payload.id !== live.id) return;
  patch({ bytes: payload.bytes ?? 0, chunks: payload.chunks ?? 0 });
}

// dismissExportJob() — hides a finished, cancelled or failed job's panel.
export function dismissExportJob() {
  if (live) return;
  exportJob.set(IDLE);
}
