// jsdom driver for the export window's progress panel (ExportProgress) and the
// main window's close trap (ExportCloseTrap). The export window shows: the output
// path, the settings line, a full-width bar with the remaining time and the written
// size, then the result (no button). No Cancel button: closing the window asks
// first (the close trap), with the compact confirm. The main window renders no
// export progress at all.
//
// It drives the REAL job store (lib/replay/exportjob.js) and replaces only the
// export host (lib/replay/exportHost.js), the services bus and window bridge
// (lib/services.js) and the confirm dialog with stubs.
//
// jsdom is intentionally not a project dependency; from frontend/ run:
//   npm i --no-save jsdom
//   node test/export-progress.dom.mjs
// (run with frontend/ as the working directory)
import { freshCache } from './copy-closure.mjs';
import { registerHooks } from 'node:module';
import { JSDOM } from 'jsdom';
import { compile } from 'svelte/compiler';
import { readFileSync, writeFileSync, mkdirSync } from 'node:fs';
import { join } from 'node:path';
import { pathToFileURL } from 'node:url';

const abs = (rel) => pathToFileURL(join(process.cwd(), rel)).href;
const dir = freshCache('export-progress');
mkdirSync(dir, { recursive: true });

// Stubs written next to the bundles.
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
// The services bus and the window bridge: the window's close and the main window's
// guard are recorded, so the test can see what the panel asked for.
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
export const bridge = { closes: 0, guards: [], confirms: 0 };
export const exportWindowIO = {
  close: () => {
    bridge.closes++;
    return Promise.resolve();
  },
  setMainCloseGuard: (jobId, on) => {
    bridge.guards.push(on);
    return Promise.resolve();
  },
  confirmMainClose: () => {
    bridge.confirms++;
    return Promise.resolve();
  },
};
`,
);
// The confirm dialog: records each question and answers with the test's answer.
const confirmStub = join(dir, 'confirm-stub.svelte');
writeFileSync(
  confirmStub,
  `<script>
  export function ask(opts) {
    globalThis.__asks.push(opts);
    return Promise.resolve(globalThis.__answer);
  }
</script>
`,
);
// The job module as the panel and the trap see it: the real one, with the exit path
// and the cancel call exposed for the test.
const wrap = join(dir, 'export-job-wrap.js');
writeFileSync(
  wrap,
  `import * as job from ${JSON.stringify(abs('src/lib/replay/exportjob.js'))};
export const exportJob = job.exportJob;
export const startVideoExportJob = job.startVideoExportJob;
export const applyExportProgress = job.applyExportProgress;
export const exitExportWindow = job.exitExportWindow;
export const cancelVideoExport = job.cancelVideoExport;
export const activeJobs = job.activeJobs;
`,
);

// svelte's package exports pick the SERVER build without the `browser` condition.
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
  'CustomEvent', 'Event', 'WebKitCSSMatrix', 'customElements', 'MouseEvent', 'MutationObserver', 'DOMParser',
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
globalThis.__asks = [];
globalThis.__answer = true;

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
const fileUrl = (p) => pathToFileURL(p).href;

const confirmOut = svelteCompile(readFileSync(confirmStub, 'utf8'), 'ConfirmDialog.svelte', join(dir, 'confirm.js'));
const panelOut = svelteCompile(
  rewrite(readFileSync('src/lib/components/ExportProgress.svelte', 'utf8'), [
    ["import { onEvent, exportWindowIO } from '../services.js';", `import { onEvent, exportWindowIO } from '${fileUrl(svcStub)}';`],
    ["import { exportJob, applyExportProgress, exitExportWindow } from '../replay/exportjob.js';", `import { exportJob, applyExportProgress, exitExportWindow } from '${fileUrl(wrap)}';`],
    ["import { exportPixelSize } from '../replay/exportSettings.js';", `import { exportPixelSize } from '${abs('src/lib/replay/exportSettings.js')}';`],
    ["import { EVENT_WINDOW_CLOSE_REQUEST, readExportWindowRequest } from '../replay/exportwindow.js';", `import { EVENT_WINDOW_CLOSE_REQUEST, readExportWindowRequest } from '${abs('src/lib/replay/exportwindow.js')}';`],
    ["import { isExportDestination } from '../replay/exportSettings.js';", `import { isExportDestination } from '${abs('src/lib/replay/exportSettings.js')}';`],
    ["} from '../replay/exportprogress.js';", `} from '${abs('src/lib/replay/exportprogress.js')}';`],
    ["import * as S from '../strings/index.js';", `import * as S from '${abs('src/lib/strings/index.js')}';`],
  ]),
  'ExportProgress.svelte',
  join(dir, 'export-progress-bundle.js'),
);
const trapOut = svelteCompile(
  rewrite(readFileSync('src/lib/components/ExportCloseTrap.svelte', 'utf8'), [
    ["import { onEvent, exportWindowIO } from '../services.js';", `import { onEvent, exportWindowIO } from '${fileUrl(svcStub)}';`],
    ["import { activeJobs, cancelVideoExport } from '../replay/exportjob.js';", `import { activeJobs, cancelVideoExport } from '${fileUrl(wrap)}';`],
    ["import { EVENT_WINDOW_CLOSE_REQUEST } from '../replay/exportwindow.js';", `import { EVENT_WINDOW_CLOSE_REQUEST } from '${abs('src/lib/replay/exportwindow.js')}';`],
    ["import * as S from '../strings/index.js';", `import * as S from '${abs('src/lib/strings/index.js')}';`],
    ["import ConfirmDialog from './ConfirmDialog.svelte';", `import ConfirmDialog from '${fileUrl(confirmOut)}';`],
  ]),
  'ExportCloseTrap.svelte',
  join(dir, 'export-close-trap-bundle.js'),
);
const harnessSrc = (importPath, tag) => `<script>\n  import C from '${importPath}';\n</script>\n\n<${tag} />\n`;
const panelHarness = svelteCompile(harnessSrc(fileUrl(panelOut), 'C'), 'panel-harness.svelte', join(dir, 'panel-harness.js'));
const trapHarness = svelteCompile(harnessSrc(fileUrl(trapOut), 'C'), 'trap-harness.svelte', join(dir, 'trap-harness.js'));

const { mount, unmount } = await import('svelte');
const panelMod = await import(fileUrl(panelHarness));
const trapMod = await import(fileUrl(trapHarness));
const jobs = await import(fileUrl(wrap));
const host = await import(fileUrl(hostStub));
const svc = await import(fileUrl(svcStub));

const target = document.createElement('div');
document.body.appendChild(target);
let app = mount(panelMod.default, { target });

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
const buttons = () => $('section.export-job button');
const bar = () => document.querySelector('section.export-job [role=progressbar]');
const IDLE = { status: 'idle', id: '', jobId: '', frame: 0, frameCount: 0, bytes: 0, chunks: 0, dest: '', error: '', note: '', settings: null, startedAt: 0 };
const setStore = (patch) => jobs.exportJob.set({ ...IDLE, ...patch });
const storeStatus = () => {
  let v;
  jobs.exportJob.subscribe((x) => (v = x))();
  return v.status;
};
const questionShown = () => document.querySelector('section.export-job .export-job-ask') !== null;
const questionButtons = () => $('section.export-job .export-job-ask button');
const keepQuestion = () => click(questionButtons()[0]);
const cancelQuestion = () => click(questionButtons()[1]);
const escapeQuestion = () =>
  document.querySelector('.export-job-ask').dispatchEvent(new dom.window.KeyboardEvent('keydown', { key: 'Escape', bubbles: true }));
const flush = async () => {
  await sleep();
  await sleep();
};
// The Go side sends {target, jobId}; a window with no route request has ownJobId ''.
const closeRequest = (target) => svc.emitEvent('spectra:window-close-request', { target, jobId: '' });
const { exportVideo: S } = await import(abs('src/lib/strings/export.js'));

// ---------------------------------------------------------------------------
console.log('1. the export window panel is hidden while no job runs');
check('no panel while idle', panel() === null);

// ---------------------------------------------------------------------------
console.log('2. a rendering job: path, settings, full bar, remaining time, written size');
setStore({
  status: 'rendering',
  dest: '/home/user/Videos/match.mp4',
  settings: { resolution: 'fhd', fps: 60 },
  frame: 20,
  frameCount: 100,
  startedAt: Date.now() - 10_000,
  bytes: 3 * 1024 * 1024,
});
await flush();
check('the panel shows while rendering', panel() !== null);
check('the output path is shown', text().includes('/home/user/Videos/match.mp4'), text());
check('the settings line reads 1920x1080 at 60 fps', text().includes('1920x1080 at 60 fps'), text());
check('the bar is at 20 percent', bar()?.getAttribute('aria-valuenow') === '20' && bar()?.querySelector('div')?.style.width === '20%');
check('the remaining time shows as an estimate, not the placeholder', /\d+ (s|min) left/.test(text()) && !text().includes(S.jobRemainingEstimating), text());
check('the written size is shown under the bar', text().includes('3.0 MB written'), text());
check('no frame count is shown', !/\d+ of \d+/.test(text()) && !text().includes('Rendering frame'), text());
check('no Cancel button while rendering', buttons().length === 0);

// ---------------------------------------------------------------------------
console.log('3. the remaining time is a placeholder until enough frames exist');
setStore({ status: 'rendering', dest: '/x.mp4', frame: 3, frameCount: 100, startedAt: Date.now() - 1000, bytes: 0 });
await flush();
check('the placeholder shows at 3 frames', text().includes(S.jobRemainingEstimating), text());

// ---------------------------------------------------------------------------
console.log('4. the wait for the analysis shows in the window, with no button');
setStore({ status: 'waiting', jobId: 'j-w', dest: '/x.mp4' });
await flush();
check('the waiting text shows', text().includes(S.analysisWaiting), text());
check('no button while waiting (the close trap cancels the wait)', buttons().length === 0);

// ---------------------------------------------------------------------------
console.log('5. the result screen: success, failure and cancelled, each with a Close button');
setStore({ status: 'done', dest: '/home/user/Videos/match.mp4' });
await flush();
check('success text names the saved path', text().includes('Export saved to /home/user/Videos/match.mp4'), text());
check('a success result has no progress bar', bar() === null);
check('a success result has no button (the window closes with its own control)', buttons().length === 0, String(buttons().length));
check('the result screen has no Close label', !text().includes(S.close));
setStore({ status: 'error', error: 'boom' });
await flush();
check('failure text shows the error', text().includes('Export failed: boom'), text());
check('the failure is marked as a failure', !!document.querySelector('.export-job-failed'));
setStore({ status: 'cancelled' });
await flush();
check('cancelled text shows', text().includes(S.jobCancelled), text());
check('a cancelled result has no button', buttons().length === 0);

// ---------------------------------------------------------------------------
console.log('5b. a queued job (no budget token yet) shows the waiting message, with no button');
setStore({ status: 'queued', jobId: 'j-q', dest: '/x.mp4', settings: { resolution: 'fhd', fps: 60 } });
await flush();
check('the queued text shows', text().includes(S.jobQueued), text());
check('the queued panel has no progress bar fill of a render', !text().includes('written'));
check('no button while queued', buttons().length === 0);

// ---------------------------------------------------------------------------
console.log('5c. a close before the render starts (saving) asks first too');
setStore({ status: 'saving', jobId: 'j-s', dest: '/x.mp4', settings: { resolution: 'fhd', fps: 60 } });
await flush();
closeRequest('export');
await flush();
check('a close while saving is asked in the panel', questionShown(), text());
keepQuestion();
await flush();
check('Keep while saving leaves the job in place', storeStatus() === 'saving' && !questionShown(), storeStatus());

// ---------------------------------------------------------------------------
console.log('6. closing the window during a job asks first; Keep leaves it open; Confirm cancels it');
const { startVideoExportJob } = jobs;
const { promise } = startVideoExportJob({
  transport: { finish: async () => ({}) },
  chooseDest: async () => '/home/user/Videos/match.mp4',
});
await flush();
const run = host.runs[host.runs.length - 1];
// The real driver asks for the destination; the stub host does not, so the test does.
await run.opts.chooseDest('match.mp4');
run.opts.onSession('s-1');
run.opts.onProgress({ frame: 30, frameCount: 100 });
await flush();
check('a rendering job shows the rendering panel', text().includes('/home/user/Videos/match.mp4'), text());

const closesAtAsk = svc.bridge.closes;
closeRequest('export');
await flush();
check('the close during a job is asked in the panel', questionShown(), text());
check('the question names the cancel (not a plain close)', questionButtons()[1]?.textContent.trim() === S.exitConfirm);
check('the question text is the export message', text().includes(S.exitExportMessage));
check('the question is inside the panel the export window shows', !!document.querySelector('section.export-job .export-job-ask'));
check('the question has focus on Keep', document.activeElement === questionButtons()[0]);
check('a second close while asked does not stack a second question', (closeRequest('export'), await flush(), questionShown() && document.querySelectorAll('.export-job-ask').length === 1));
check('Escape keeps exporting', (escapeQuestion(), await flush(), !questionShown()) && run.aborts === 0 && storeStatus() === 'rendering', storeStatus());
check('Keep leaves the window open', svc.bridge.closes === closesAtAsk);

closeRequest('export');
await flush();
check('Enter on the focused Keep keeps exporting', questionShown());
keepQuestion();
await flush();
check('Keep leaves the export running', run.aborts === 0 && storeStatus() === 'rendering', storeStatus());

closeRequest('export');
await flush();
cancelQuestion();
await flush();
check('Confirm cancels the export through the job', run.aborts === 1 && storeStatus() === 'cancelling', `${run.aborts} ${storeStatus()}`);
run.resolve({ state: 'cancelled' });
await promise;
await flush();
check('Confirm closes the export window after the cancel', svc.bridge.closes > closesAtAsk);

// A request for the main window is not this panel's concern.
const asksBeforeMain = globalThis.__asks.length;
const questionsBeforeMain = document.querySelectorAll('.export-job-ask').length;
closeRequest('main');
await flush();
check('a main-window request is ignored by the export panel', document.querySelectorAll('.export-job-ask').length === questionsBeforeMain && globalThis.__asks.length === asksBeforeMain);

// ---------------------------------------------------------------------------
console.log('7. the main window shows no export progress and holds its close while a job runs');
unmount(app);
await flush();
app = mount(trapMod.default, { target });
await flush();
check('the main window renders no export panel while idle', panel() === null && !text().includes(S.jobRegionLabel));
const guardsBefore = svc.bridge.guards.length;
// A real job (not a store poke): the trap claims the job's id from activeJobs.
const { promise: mainJob } = startVideoExportJob({
  transport: { finish: async () => ({}) },
  chooseDest: async () => '/home/user/Videos/match.mp4',
});
await flush();
const mainRun = host.runs[host.runs.length - 1];
await mainRun.opts.chooseDest('match.mp4');
mainRun.opts.onSession('s-main');
mainRun.opts.onProgress({ frame: 10, frameCount: 100 });
await flush();
check('the close trap is armed while the job runs', svc.bridge.guards.slice(guardsBefore).includes(true), JSON.stringify(svc.bridge.guards.slice(guardsBefore)));
check('the main window still shows no export progress while the job runs', panel() === null && !text().includes('/home/user/Videos/match.mp4') && !bar());
globalThis.__asks.length = 0;
globalThis.__answer = false;
closeRequest('main');
await flush();
check('a main-window close during a job is asked', globalThis.__asks.length === 1);
check('the main window keeps the full question, not compact', globalThis.__asks[0]?.compact !== true && globalThis.__asks[0]?.message === S.exitMainMessage);
check('Keep on the main window keeps it open', svc.bridge.confirms === 0);
globalThis.__answer = true;
closeRequest('main');
await flush();
check('Confirm on the main window cancels and closes it', svc.bridge.confirms === 1, String(svc.bridge.confirms));
globalThis.__answer = true;
mainRun.resolve({ state: 'cancelled' });
await mainJob;
await flush();
check('the trap is disarmed when the job ends', svc.bridge.guards[svc.bridge.guards.length - 1] === false);
check('the main window still shows no result', panel() === null);

unmount(app);
if (errors.length) failures += errors.length;
console.log(failures === 0 ? '\nALL PASS' : `\n${failures} FAILURE(S)`);
process.exit(failures === 0 ? 0 : 1);
