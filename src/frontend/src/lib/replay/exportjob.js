// exportjob — the "Export video" jobs this window runs. A plain-JS module (no
// runes, no services.js import, so node --test can load it): it owns the job
// state store, starts jobs (any number at once, each keyed by its job id), and
// forwards the Go side's spectra:export-progress reports to the job they belong
// to. The export window's panel (components/ExportProgress.svelte) reads the
// store and offers Cancel. A job waiting for a free export slot reads 'queued'.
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
  note: '', // a notice about how the job runs (the export window's fallback; not shown)
  notice: '', // a plain note the finished export shows after its result (some tiles could not be read)
  settings: null, // the export settings (resolution, fps) the panel shows
  startedAt: 0, // ms since the epoch, when rendering began (the time estimate)
});

export const exportJob = createStore(IDLE);

// The jobs this window is running, by job id: { key, controller, id } each. Several
// can run at once; each export reserves its own budget token in Go, and a job
// that has to wait for one reads 'queued'.
const live = new Map();

// activeJobs: the ids of the live jobs, for the main window's close guard
// (components/ExportCloseTrap.svelte holds one claim per job).
export const activeJobs = createStore([]);

function addLive(key, controller) {
  const entry = { key, controller, id: '' };
  live.set(key, entry);
  activeJobs.set([...live.keys()]);
  return entry;
}

function removeLive(key) {
  live.delete(key);
  activeJobs.set([...live.keys()]);
}

function patch(p) {
  exportJob.update((s) => ({ ...s, ...p }));
}

function messageOf(err) {
  if (err && typeof err.message === 'string' && err.message) return err.message;
  return String(err);
}

// The code the Go side leads the refusal with while a CS2 data read runs
// (exportwindow.go exportReadRunningCode). A refusal carrying it is final: the
// export does not start here either.
export const READ_RUNNING_CODE = 'export-read-running';

// readRunningRefusal(err) — true when err is the backend's refusal because a CS2
// data read runs. Recognised by the code, never by the sentence.
export function readRunningRefusal(err) {
  return messageOf(err).startsWith(`${READ_RUNNING_CODE}:`);
}

function newJobId() {
  return `${Date.now().toString(36)}-${Math.random().toString(36).slice(2, 10)}`;
}

// The job's final status, as the single-window path has always set it.
function finishStatus(out) {
  if (out.state === 'done') patch({ status: 'done', notice: out.degraded ? exportVideo.tilesDegraded : '' });
  else if (out.state === 'cancelled') patch({ status: 'cancelled' });
  return out;
}

// runLocal(args, controller, chooseDest) — the export in this window: the frame
// loop (runVideoExport) with the job store wired to it. Resolves the driver's
// outcome, or { state: 'error', error } when it fails.
function runLocal(args, entry, chooseDest) {
  const { key, controller } = entry;
  const transport = {
    ...args.transport,
    // A session refused because a CS2 data read runs ends the job with the reason.
    start: (dest, jobId) =>
      Promise.resolve(args.transport.start(dest, jobId)).catch((err) => {
        if (readRunningRefusal(err)) throw new Error(exportVideo.readRunning);
        throw err;
      }),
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
      entry.id = id;
      // A session that is still waiting for a token keeps the 'queued' status; the
      // Go progress report moves it on when the token is granted.
      exportJob.update((st) =>
        st.jobId !== key
          ? st
          : {
              ...st,
              id,
              status: st.status === 'queued' ? 'queued' : 'rendering',
              startedAt: st.status === 'queued' ? st.startedAt : Date.now(),
            },
      );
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
      removeLive(key);
    });
}

// startVideoExportJob(args, opts?) — args as runVideoExport, minus signal, onProgress
// and onSession (the job wires them). Returns { promise, cancel }. Jobs run in
// parallel: a job never refuses because another is running.
//   opts?.exportWindow  the window bridge (services.js exportWindowIO). When set,
//                       the export runs in the export window, and falls back to
//                       this window if the window cannot open.
//   opts?.replayId, opts?.settings  the export window's replay and settings.
//   opts?.analysisGate  the fallback's wait for the analysis (the window path waits in the window).
//   opts?.dest          a destination already chosen (the probe): no save dialog.
export function startVideoExportJob(args, opts = null) {
  if (opts && opts.exportWindow) return startInExportWindow(args, opts);
  const key = args.jobId || newJobId();
  const entry = addLive(key, new AbortController());
  exportJob.set({ ...IDLE, status: 'saving', jobId: key });
  const promise = runLocal({ ...args, jobId: key }, entry, async (defaultName) => {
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
export function holdForAnalysis(gate, jobId = '', base = {}) {
  if (gate.settled) return Promise.resolve(true);
  const key = jobId || newJobId();
  const entry = addLive(key, new AbortController());
  exportJob.set({ ...IDLE, ...base, status: 'waiting', jobId: key });
  return gate.wait(entry.controller.signal).then(
    () => {
      removeLive(key);
      exportJob.set(IDLE); // the start that follows sets saving; the hold leaves no waiting state
      return true;
    },
    (err) => {
      removeLive(key);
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
  const jobId = newJobId();
  const entry = addLive(jobId, new AbortController());
  const controller = entry.controller;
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
        jobId,
      );
    } catch (err) {
      // A read runs: the export must not start in this window either (it reads the
      // map files the read replaces). The job ends with the reason.
      if (readRunningRefusal(err)) throw new Error(exportVideo.readRunning);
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
      return runLocal({ ...args, jobId }, entry, async () => dest);
    }
    return awaitExportWindowJob({
      jobId,
      controller,
      io,
      patch,
      onSession: (id) => {
        entry.id = id;
      },
      startTimeoutMs: opts.startTimeoutMs ?? START_TIMEOUT_MS,
    });
  })()
    .catch((err) => {
      patch({ status: 'error', error: messageOf(err) });
      return { state: 'error', error: err };
    })
    .finally(() => {
      removeLive(jobId);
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

// How long the exit waits for the job report before it closes the window anyway.
const EXIT_REPORT_WAIT_MS = 5000;

// exitExportWindow(io, jobId) — the export window's exit, once the user has agreed to it
// (or no job needs agreement). A running job is cancelled, then the window closes
// after the job's final report has left. Closing the window is the only way out:
// the Go close trap refuses every other close.
export async function exitExportWindow(io, jobId = '', { waitMs = EXIT_REPORT_WAIT_MS } = {}) {
  if (live.size) cancelVideoExport();
  if (windowReport) {
    // The wait is bounded: a report that never settles must not keep the window open.
    let timer = null;
    const bound = new Promise((resolve) => {
      timer = setTimeout(resolve, waitMs);
    });
    await Promise.race([windowReport, bound]).finally(() => clearTimeout(timer));
  }
  await io.close(jobId);
}

// cancelVideoExport() — aborts the running jobs of this window (one in the export
// window; every job when the main window's close is confirmed). The driver cancels
// each session (CancelExport) and the store moves to cancelled. No-op when nothing runs.
export function cancelVideoExport() {
  if (!live.size) return;
  patch({ status: 'cancelling' });
  for (const entry of live.values()) entry.controller.abort();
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
// {id, jobId, state, bytes, chunks, final}. Only reports of a live job this window
// shows apply. A 'queued' report (the session waits for a budget token) reads
// 'queued'; the 'active' report that follows moves it to rendering.
export function applyExportProgress(payload) {
  if (!payload || !payload.jobId || !live.has(payload.jobId)) return;
  exportJob.update((st) => {
    if (st.jobId !== payload.jobId) return st;
    const next = { ...st, bytes: payload.bytes ?? 0, chunks: payload.chunks ?? 0 };
    if (payload.state === 'queued' && ['saving', 'queued', 'rendering'].includes(st.status)) {
      next.status = 'queued';
    } else if (payload.state === 'active' && st.status === 'queued') {
      next.status = 'rendering';
      next.startedAt = Date.now();
    }
    return next;
  });
}

// dismissExportJob() — hides a finished, cancelled or failed job's panel.
export function dismissExportJob() {
  if (live.size) return;
  exportJob.set(IDLE);
}
