// jsdom driver for ExportProgress (the "Video export progress" panel, the one
// job panel the App shell mounts): hidden while no job runs, the progress line
// of a running job, that Cancel reaches the cancel path exactly once per click,
// and the done and failed end states (the saved path, and the error text in
// place of the success text).
//
// It drives the REAL job store (lib/replay/exportjob.js) and replaces only its
// export host (lib/replay/exportHost.js, the Wails-backed driver) and the
// services event bus (lib/services.js, Wails bindings) with stubs. A wrapper
// around cancelVideoExport counts the calls the panel's Cancel button makes.
//
// jsdom is intentionally not a project dependency; from frontend/ run:
//   npm i --no-save jsdom
//   node test/export-progress.dom.mjs
// (run with frontend/ as the working directory)
import { registerHooks } from 'node:module';
import { JSDOM } from 'jsdom';
import { compile } from 'svelte/compiler';
import { readFileSync, writeFileSync, mkdirSync } from 'node:fs';
import { join } from 'node:path';
import { pathToFileURL } from 'node:url';

const abs = (rel) => pathToFileURL(join(process.cwd(), rel)).href;
const dir = join('.dom-cache', 'export-progress');
mkdirSync(dir, { recursive: true });

// Stubs written next to the bundles. The export host stub records each
// runVideoExport call and its abort signal; the test resolves or rejects the
// run itself, the way the real driver would.
const hostStub = join(dir, 'export-host-stub.js');
writeFileSync(
  hostStub,
  `export const runs = [];
export function exportDefaultName(settings, matchId) {
  return 'spectra-' + matchId + '.mp4';
}
export function runVideoExport(opts) {
  return new Promise((resolve, reject) => {
    const run = { opts, resolve, reject, aborts: 0 };
    runs.push(run);
    opts.signal.addEventListener('abort', () => {
      run.aborts++;
    });
  });
}
`,
);
const svcStub = join(dir, 'services-stub.js');
writeFileSync(
  svcStub,
  `const subs = new Map();
export function onEvent(name, fn) {
  subs.set(name, fn);
  return () => subs.delete(name);
}
export function emitEvent(name, payload) {
  subs.get(name)?.(payload);
}
`,
);
// The panel's view of the job store: the real module, with cancelVideoExport
// wrapped so the test can count the calls the Cancel button makes.
const wrap = join(dir, 'export-job-wrap.js');
writeFileSync(
  wrap,
  `import * as job from ${JSON.stringify(abs('src/lib/replay/exportjob.js'))};
export const cancelCalls = { n: 0 };
export const exportJob = job.exportJob;
export const startVideoExportJob = job.startVideoExportJob;
export const applyExportProgress = job.applyExportProgress;
export const holdForAnalysis = job.holdForAnalysis;
export const dismissExportJob = job.dismissExportJob;
export function cancelVideoExport() {
  cancelCalls.n++;
  return job.cancelVideoExport();
}
`,
);

// svelte's package exports pick the SERVER build without the `browser`
// condition, so the driver adds it for every svelte specifier (the same hook
// export-video.dom.mjs installs). The exportjob → exportHost edge goes to the stub.
registerHooks({
  resolve(specifier, context, nextResolve) {
    if (specifier === 'svelte' || specifier.startsWith('svelte/')) {
      return nextResolve(specifier, {
        ...context,
        conditions: ['browser', ...(context.conditions || [])],
      });
    }
    if (specifier === './exportHost.js' && context.parentURL === abs('src/lib/replay/exportjob.js')) {
      return { url: pathToFileURL(hostStub).href, shortCircuit: true };
    }
    return nextResolve(specifier, context);
  },
});

const dom = new JSDOM('<!doctype html><html><body></body></html>', {
  pretendToBeVisual: true,
  url: 'http://localhost/',
});
for (const k of [
  'window', 'document', 'navigator', 'HTMLElement', 'HTMLButtonElement', 'HTMLInputElement', 'HTMLSelectElement',
  'SVGElement', 'Element', 'Node', 'Text', 'Comment', 'DocumentFragment',
  'getComputedStyle', 'requestAnimationFrame', 'cancelAnimationFrame',
  'CustomEvent', 'Event', 'MouseEvent', 'MutationObserver', 'DOMParser',
]) {
  if (!(k in dom.window)) continue;
  try {
    globalThis[k] = dom.window[k];
  } catch {
    Object.defineProperty(globalThis, k, { value: dom.window[k], configurable: true, writable: true });
  }
}
globalThis.window = dom.window;
globalThis.document = dom.window.document;
globalThis.navigator = dom.window.navigator;

const errors = [];
process.on('uncaughtException', (e) => {
  errors.push(e);
  console.error('UNCAUGHT: ' + (e && e.stack ? e.stack : e));
});
process.on('unhandledRejection', (e) => {
  errors.push(e);
  console.error('REJECTION: ' + (e && e.stack ? e.stack : e));
});

const svelteCompile = (src, filename, out) => {
  writeFileSync(out, compile(src, { filename, generate: 'client' }).js.code);
  return out;
};
const need = (src, from) => {
  if (!src.includes(from)) throw new Error(`driver rewrite target not found: ${from}`);
};
const rewrite = (src, pairs) =>
  pairs.reduce((s, [from, to]) => {
    need(s, from);
    return s.replace(from, to);
  }, src);

// RetryButton has no imports; ErrorBanner imports it.
const retryOut = svelteCompile(readFileSync('src/lib/components/RetryButton.svelte', 'utf8'), 'RetryButton.svelte', join(dir, 'retry.js'));
const bannerOut = svelteCompile(
  rewrite(readFileSync('src/lib/components/ErrorBanner.svelte', 'utf8'), [
    ["import RetryButton from './RetryButton.svelte';", `import RetryButton from '${pathToFileURL(retryOut).href}';`],
  ]),
  'ErrorBanner.svelte',
  join(dir, 'error-banner.js'),
);
const panelOut = svelteCompile(
  rewrite(readFileSync('src/lib/components/ExportProgress.svelte', 'utf8'), [
    ["import { onEvent } from '../services.js';", `import { onEvent } from '${pathToFileURL(svcStub).href}';`],
    ["from '../replay/exportjob.js'", `from '${pathToFileURL(wrap).href}'`],
    ["from '../strings/index.js'", `from '${abs('src/lib/strings/index.js')}'`],
    ["import ErrorBanner from './ErrorBanner.svelte';", `import ErrorBanner from '${pathToFileURL(bannerOut).href}';`],
  ]),
  'ExportProgress.svelte',
  join(dir, 'export-progress-bundle.js'),
);
const harnessOut = svelteCompile(
  rewrite(readFileSync('test/export-progress.harness.svelte', 'utf8'), [
    ["from './export-progress-bundle.js'", `from '${pathToFileURL(panelOut).href}'`],
  ]),
  'harness.svelte',
  join(dir, 'harness.js'),
);

const { mount, unmount } = await import('svelte');
const mod = await import(pathToFileURL(harnessOut).href);
const jobs = await import(pathToFileURL(wrap).href);
const host = await import(pathToFileURL(hostStub).href);
const svc = await import(pathToFileURL(svcStub).href);

const target = document.createElement('div');
document.body.appendChild(target);
const app = mount(mod.default, { target });

const sleep = (ms = 40) => new Promise((r) => setTimeout(r, ms));
await sleep();

let failures = 0;
function check(name, cond, detail = '') {
  if (cond) console.log('  ok   ' + name);
  else {
    failures++;
    console.log('  FAIL ' + name + (detail ? ' — ' + detail : ''));
  }
}
const $ = (sel) => [...document.querySelectorAll(sel)];
const click = (el) => el.dispatchEvent(new dom.window.MouseEvent('click', { bubbles: true }));
const panel = () => document.querySelector('section.export-job');
const text = () => (panel()?.textContent ?? '').replace(/\s+/g, ' ').trim();
const cancelBtn = () => $('section.export-job button').find((b) => b.textContent.trim() === 'Cancel export');
const dismissBtn = () => document.querySelector('section.export-job button[aria-label="Dismiss"]');
const alertText = () => panel()?.querySelector('[role=alert]')?.textContent.replace(/\s+/g, ' ').trim() ?? null;
const storeStatus = () => {
  let v;
  jobs.exportJob.subscribe((x) => (v = x))();
  return v.status;
};
// Starts a job the way Replay does; the host stub's run is the last one recorded.
const startJob = () => {
  const { promise } = jobs.startVideoExportJob({
    transport: { finish: async () => ({}) },
    chooseDest: async () => '/home/user/Videos/match.mp4',
  });
  return { promise, run: host.runs[host.runs.length - 1] };
};

// ---------------------------------------------------------------------------
console.log('1. hidden when there is no job');
check('no export-job section is rendered while idle', panel() === null);
check('the store is idle', storeStatus() === 'idle', storeStatus());
check('no progress line, no Cancel, no Dismiss while idle', !$('.export-job-line').length && !cancelBtn() && !dismissBtn());

// ---------------------------------------------------------------------------
console.log('2. the progress update shows the frame count of a running job');
const p = startJob();
await sleep();
check('a started job shows the saving line (role=status)', panel()?.getAttribute('role') === 'status' && text().includes('Choose where to save the video'), text());
await p.run.opts.chooseDest('match.mp4');
p.run.opts.onSession('sess-1');
await sleep();
check('the session starts rendering', storeStatus() === 'rendering', storeStatus());
check('rendering with no frame count yet shows the open line', text().includes('Rendering…'), text());
p.run.opts.onProgress({ frame: 45, frameCount: 300 });
await sleep();
// Broken change that fails this: onProgress not forwarded to the store, or the
// panel reading a stale frame field; the line would not move off 'Rendering…'.
check('the progress update shows Rendering frame 45 of 300', text().includes('Rendering frame 45 of 300'), text());
// Byte count arrives over the spectra:export-progress event for the live session.
svc.emitEvent('spectra:export-progress', { id: 'sess-1', state: 'rendering', bytes: 3 * 1024 * 1024, chunks: 2, final: false });
await sleep();
check('the export-progress event updates the MB written line', text().includes('3.0 MB written'), text());
check('the job line is not the success line', !text().includes('Export saved to'));
// End this job before the next case starts (cancel and failure are covered below).
p.run.resolve({ state: 'done' });
await p.promise;
await sleep();
dismissBtn().dispatchEvent(new dom.window.MouseEvent('click', { bubbles: true }));
await sleep();
check('dismissing the finished job hides the panel again', panel() === null);

// ---------------------------------------------------------------------------
console.log('3. Cancel reaches the cancel path exactly once per click');
const q = startJob();
await q.run.opts.chooseDest('match.mp4');
q.run.opts.onSession('sess-3');
q.run.opts.onProgress({ frame: 10, frameCount: 300 });
await sleep();
const before = jobs.cancelCalls.n;
check('the running job shows a Cancel export button', !!cancelBtn());
click(cancelBtn());
await sleep();
// Must-fail: a Cancel button wired to nothing (or to dismiss) leaves cancelCalls at 0
// and the run's abort count at 0; a button that cancels twice per click makes it 2.
check('one click calls cancelVideoExport exactly once', jobs.cancelCalls.n - before === 1, `calls ${jobs.cancelCalls.n - before}`);
check('the one call aborts the job signal once', q.run.aborts === 1, `aborts ${q.run.aborts}`);
check('the panel shows Cancelling while the driver winds down', text().includes('Cancelling…'), text());
// Must-fail: a Cancel that stays enabled during cancelling (the disabled binding
// and the cancelling guard both removed from ExportProgress.svelte) reports
// disabled=false here, and the second click below would call cancelVideoExport
// again, so the call count reaches 2.
check('the Cancel button is disabled while cancelling', !!cancelBtn() && cancelBtn().disabled === true, String(cancelBtn()?.disabled));
const afterFirst = jobs.cancelCalls.n;
click(cancelBtn());
await sleep();
check('a second click while cancelling does not call cancelVideoExport again', jobs.cancelCalls.n === afterFirst, `calls ${jobs.cancelCalls.n - before}`);
check('the second click does not abort the job signal again', q.run.aborts === 1, `aborts ${q.run.aborts}`);
q.run.resolve({ state: 'cancelled' });
await q.promise;
await sleep();
check('the cancelled end state shows the cancelled text', text().includes('Export cancelled. Nothing was saved.'), text());
check('the cancelled end state has no Cancel button', !cancelBtn());
dismissBtn().dispatchEvent(new dom.window.MouseEvent('click', { bubbles: true }));
await sleep();
check('dismiss after cancel hides the panel', panel() === null);

// ---------------------------------------------------------------------------
console.log('4. the done state shows the saved path');
const r = startJob();
await r.run.opts.chooseDest('/home/user/Videos/match.mp4');
r.run.opts.onSession('sess-4');
await sleep();
r.run.resolve({ state: 'done' });
await r.promise;
await sleep();
// Must-fail: a done line that drops the {path} fill (or reads job.frame) shows
// "Export saved to {path}" or no path; the exact text below would not match.
check('done shows Export saved to followed by the saved path', text().includes('Export saved to /home/user/Videos/match.mp4'), text());
check('done shows no error line', alertText() === null);
check('done has no Cancel button', !cancelBtn());
check('done offers Dismiss', !!dismissBtn());
dismissBtn().dispatchEvent(new dom.window.MouseEvent('click', { bubbles: true }));
await sleep();
check('dismiss after done hides the panel', panel() === null);

// ---------------------------------------------------------------------------
console.log('5. the failed state shows the error text, not the success text');
const f = startJob();
await f.run.opts.chooseDest('match.mp4');
f.run.opts.onSession('sess-5');
await sleep();
f.run.reject(new Error('disk full'));
await f.promise;
await sleep();
// Must-fail: a panel that shows the done line on any end state, or drops the
// error branch, leaves no role=alert with the error text.
check('failed shows the error text through the alert', alertText() === 'Export failed: disk full', String(alertText()));
check('failed does not show the success text', !text().includes('Export saved to'), text());
check('failed does not show the cancelled text', !text().includes('Export cancelled'));
check('failed has no Cancel button', !cancelBtn());
check('failed offers Dismiss on the error banner', !!dismissBtn());
dismissBtn().dispatchEvent(new dom.window.MouseEvent('click', { bubbles: true }));
await sleep();
check('dismiss after failure hides the panel', panel() === null);

// ---------------------------------------------------------------------------
// The job runs in the export window (exportwindow.js): the first window's panel
// shows that window's snapshots, its Cancel reaches the window as an event, and a
// window that closes under the job fails it. The bridge is a fake here; the
// protocol itself is covered by exportwindow.test.js.
console.log('6. the job runs in the export window: the panel follows its reports and Cancel reaches it');
// The protocol's event names (exportwindow.js EVENT_*), as the window bridge sees them.
const EVENT_JOB_NAME = 'spectra:export-job';
const EVENT_CANCEL_NAME = 'spectra:export-cancel';
const EVENT_WINDOW_CLOSED_NAME = 'spectra:export-window-closed';
const winHandlers = new Map();
const winEmits = [];
const winOpened = [];
let winCloses = 0;
const bridge = {
  open: async (hash) => {
    winOpened.push(hash);
  },
  close: async () => {
    winCloses++;
  },
  closeSelf: async () => {},
  emit: (name, data) => {
    winEmits.push({ name, data });
    return Promise.resolve();
  },
  on: (name, cb) => {
    if (!winHandlers.has(name)) winHandlers.set(name, new Set());
    winHandlers.get(name).add(cb);
    return () => winHandlers.get(name).delete(cb);
  },
};
const fromWindow = (name, data) => {
  for (const cb of winHandlers.get(name) || []) cb(data);
};
const jobIdOpened = () => new URLSearchParams(winOpened[winOpened.length - 1].split('?')[1]).get('req');
const w = jobs.startVideoExportJob(
  { transport: { finish: async () => ({}) }, chooseDest: async () => '/home/user/Videos/win.mp4', settings: { interval: { startRound: 1, endRound: 1 } } },
  { exportWindow: bridge, replayId: 'm1', settings: { interval: { startRound: 1, endRound: 1 } } },
);
await sleep();
const jobId = JSON.parse(jobIdOpened()).jobId;
check('the window was opened with a request naming the job', typeof jobId === 'string' && jobId.length > 0, String(jobId));
fromWindow(EVENT_JOB_NAME, { jobId, status: 'rendering', id: 'sess-6', frame: 45, frameCount: 300, bytes: 3 * 1024 * 1024, chunks: 2 });
await sleep();
check('the panel reports the export window progress', text().includes('Rendering frame 45 of 300'), text());
check('the panel shows the bytes the export window wrote', text().includes('3.0 MB written'), text());
const cancelsBefore = jobs.cancelCalls.n;
click(cancelBtn());
await sleep();
check('Cancel in the first window reaches the cancel path once', jobs.cancelCalls.n - cancelsBefore === 1);
check(
  'Cancel is sent to the export window for this job',
  winEmits.some((e) => e.name === EVENT_CANCEL_NAME && e.data && e.data.jobId === jobId),
  JSON.stringify(winEmits),
);
check('the panel shows Cancelling while the window stops', text().includes('Cancelling…'), text());
fromWindow(EVENT_JOB_NAME, { jobId, status: 'cancelled', id: 'sess-6' });
await w.promise;
await sleep();
check('the window reports cancelled and the panel shows the cancelled text', text().includes('Export cancelled. Nothing was saved.'), text());
check('the export window is closed when the job ends', winCloses === 1, String(winCloses));
dismissBtn().dispatchEvent(new dom.window.MouseEvent('click', { bubbles: true }));
await sleep();
check('dismiss after the window cancel hides the panel', panel() === null);

const wf = jobs.startVideoExportJob(
  { transport: { finish: async () => ({}) }, chooseDest: async () => '/home/user/Videos/win2.mp4', settings: { interval: { startRound: 1, endRound: 1 } } },
  { exportWindow: bridge, replayId: 'm1', settings: { interval: { startRound: 1, endRound: 1 } } },
);
await sleep();
fromWindow(EVENT_JOB_NAME, { jobId: JSON.parse(jobIdOpened()).jobId, status: 'rendering', id: 'sess-7', frame: 5, frameCount: 300 });
await sleep();
// The user closes the export window mid-export: the job fails with that reason.
fromWindow(EVENT_WINDOW_CLOSED_NAME, null);
await wf.promise;
await sleep();
check('a window closed mid-export shows the failure through the alert', (alertText() ?? '').includes('closed before the export finished'), String(alertText()));
dismissBtn().dispatchEvent(new dom.window.MouseEvent('click', { bubbles: true }));
await sleep();

// ---------------------------------------------------------------------------
console.log('7. the analysis wait shows in the panel with Cancel; Cancel stops the start');
const { createAnalysisGate } = await import(abs('src/lib/replay/analysisGate.js'));
const { exportVideo: exportStrings } = await import(abs('src/lib/strings/export.js'));
const waitGate = createAnalysisGate({ timeoutMs: 5000, warn: () => {} });
const held = jobs.holdForAnalysis(waitGate);
await sleep();
// Must-fail: a panel that stays hidden while the job is 'waiting' (the old state) shows no text here.
check('the panel shows the analysis waiting text while the export waits', text().includes(exportStrings.analysisWaiting), text());
check('the waiting state has a Cancel export button', !!cancelBtn());
const waitCancels = jobs.cancelCalls.n;
click(cancelBtn());
await sleep();
check('Cancel during the wait reaches the cancel path once', jobs.cancelCalls.n - waitCancels === 1);
check('Cancel during the wait resolves the hold as not started', (await held) === false);
await sleep();
check('the panel hides after Cancel during the wait', panel() === null, text());
check('the store is idle after Cancel during the wait', storeStatus() === 'idle', storeStatus());
const settledGate = createAnalysisGate({ timeoutMs: 5000, warn: () => {} });
const passing = jobs.holdForAnalysis(settledGate);
settledGate.settle();
check('a settle during the wait lets the export start (the hold resolves true)', (await passing) === true);
check('the panel stays hidden when the hold passes (the start sets the job)', panel() === null);

unmount(app);
if (errors.length) failures += errors.length;
console.log(failures === 0 ? '\nALL PASS' : `\n${failures} FAILURE(S)`);
process.exit(failures === 0 ? 0 : 1);
