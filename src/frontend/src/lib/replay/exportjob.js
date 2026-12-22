// exportjob — the one live "Export video" job the app shows. A plain-JS module
// (no runes, no services.js import, so node --test can load it): it owns the
// job's state store, starts one runVideoExport at a time, and forwards the Go
// side's spectra:export-progress reports into the store. The panel
// (components/ExportProgress.svelte) reads the store and offers Cancel; the App
// shell mounts the panel, so the job stays visible on any view.
//
// Lifetime. The job holds its own references (the replay data and the sound
// bank); it never reads the Replay view's DOM, so leaving the replay does not
// stop it. Quit is not handled here: the Go session does not abort on quit yet
// (see the report on the export host), so a quit mid-export leaves its temp
// file for the session sweep.

import { runVideoExport } from './exportHost.js';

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
  status: 'idle', // idle | saving | rendering | finishing | done | cancelled | error
  id: '',
  frame: 0,
  frameCount: 0,
  bytes: 0,
  chunks: 0,
  dest: '',
  error: '',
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

// startVideoExportJob(args) — args as runVideoExport, minus signal, onProgress
// and onSession (the job wires them). Returns { promise, cancel } or throws
// when a job is already running (one export at a time, as the Go side).
export function startVideoExportJob(args) {
  if (live) throw new Error('an export is already running');
  const controller = new AbortController();
  live = { controller, id: '' };
  exportJob.set({ ...IDLE, status: 'saving' });

  const transport = {
    ...args.transport,
    // The session is complete on the driver's side; the Go side writes the file now.
    finish: (id, dest) => {
      patch({ status: 'finishing' });
      return args.transport.finish(id, dest);
    },
  };

  const promise = runVideoExport({
    ...args,
    transport,
    signal: controller.signal,
    chooseDest: async (defaultName) => {
      const dest = await args.chooseDest(defaultName);
      if (!dest) {
        // The dialog cancelled or refused: nothing started, nothing to show.
        exportJob.set(IDLE);
        return '';
      }
      patch({ dest });
      return dest;
    },
    onSession: (id) => {
      live.id = id;
      patch({ status: 'rendering', id });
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
    .then((out) => {
      if (out.state === 'done') patch({ status: 'done' });
      else if (out.state === 'cancelled') patch({ status: 'cancelled' });
      return out;
    })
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

// cancelVideoExport() — aborts the running job. The driver cancels the session
// (CancelExport) and the store moves to cancelled. No-op when nothing runs.
export function cancelVideoExport() {
  if (!live) return;
  patch({ status: 'cancelling' });
  live.controller.abort();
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
