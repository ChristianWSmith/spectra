import { freshCache } from './copy-closure.mjs';
import './compile-worker-node.mjs';
// jsdom driver for UpdateDialog: the in-app update dialog over the Go
// update state. Snapshots arrive on spectra:update-state (fired here through
// the wails-runtime stub); the buttons call the AppService bindings
// (recorded by the bindings stub). Checks: what opens and closes it, the
// button set per phase, the bindings each button calls, the setupActive
// gate, and that release notes are sanitized.
//
// jsdom is intentionally not a project dependency; from frontend/ run:
//   npm i --no-save jsdom
//   node --conditions browser test/update-dialog.dom.mjs
// (must be run with frontend/ as the working directory)
import { registerHooks } from 'node:module';
import { JSDOM } from 'jsdom';
import { compile } from 'svelte/compiler';
import { readFileSync, writeFileSync, mkdirSync } from 'node:fs';
import { join, dirname } from 'node:path';
import { pathToFileURL } from 'node:url';

// svelte's package exports pick the SERVER build without the `browser`
// condition, so the driver adds it for every svelte specifier (as
// confirm-dialog.dom.mjs does). The stubs stand in for the Wails runtime and
// the generated bindings, which services.js imports.
const stub = (name) => pathToFileURL(join('test', 'stubs', name)).href;
registerHooks({
  resolve(specifier, context, nextResolve) {
    if (specifier === 'svelte' || specifier.startsWith('svelte/')) {
      return nextResolve(specifier, {
        ...context,
        conditions: ['browser', ...(context.conditions || [])],
      });
    }
    if (specifier === '@wailsio/runtime') return { url: stub('wails-runtime.mjs'), shortCircuit: true };
    if (specifier.includes('bindings/github.com')) return { url: stub('bindings.mjs'), shortCircuit: true };
    return nextResolve(specifier, context);
  },
});

const dom = new JSDOM('<!doctype html><html><body></body></html>', {
  pretendToBeVisual: true,
  url: 'http://localhost/',
});
for (const k of [
  'window', 'document', 'navigator', 'HTMLElement', 'HTMLButtonElement', 'HTMLMediaElement', 'HTMLVideoElement', 'HTMLAnchorElement',
  'SVGElement', 'Element', 'Node', 'Text', 'Comment', 'DocumentFragment',
  'getComputedStyle', 'requestAnimationFrame', 'cancelAnimationFrame',
  'CustomEvent', 'Event', 'WebKitCSSMatrix', 'customElements', 'KeyboardEvent', 'MouseEvent', 'MutationObserver',
  'DOMParser',
]) {
  if (!(k in dom.window)) continue;
  try {
    globalThis[k] = dom.window[k];
  } catch {
    Object.defineProperty(globalThis, k, {
      value: dom.window[k],
      configurable: true,
      writable: true,
    });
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

const dir = freshCache('update-dialog');
mkdirSync(dir, { recursive: true });

// Compile a component to a local bundle. Its relative imports are rewritten
// to absolute file URLs (so the bundle loads from the cache directory), except
// the two components compiled alongside it.
const LOCAL = { './Dialog.svelte': './dialog.js', './StatusChip.svelte': './statuschip.js' };
const rewriteImports = (src, fromDir) =>
  src.replace(/from '(\.{1,2}\/[^']+)'/g, (m, spec) => {
    if (LOCAL[spec]) return `from '${LOCAL[spec]}'`;
    return `from '${pathToFileURL(join(fromDir, spec)).href}'`;
  });
const compileTo = (file, out, fromDir = dirname(file)) => {
  const src = rewriteImports(readFileSync(file, 'utf8'), fromDir);
  const code = compile(src, { filename: file, generate: 'client' }).js.code;
  writeFileSync(join(dir, out), code);
};
compileTo('src/lib/components/Dialog.svelte', 'dialog.js');
compileTo('src/lib/components/StatusChip.svelte', 'statuschip.js');
compileTo('src/lib/components/UpdateDialog.svelte', 'updatedialog-bundle.js');
compileTo('test/update-dialog.harness.svelte', 'harness.js', 'test');

const bindings = await import('./stubs/bindings.mjs');
const { fire } = await import('./stubs/wails-runtime.mjs');
// The mount-time read: idle, so nothing is open until a snapshot arrives.
bindings.AppService.GetUpdateState = () => Promise.resolve({ phase: 'idle', current: '1.0.0' });

const { mount, unmount } = await import('svelte');
const mod = await import(pathToFileURL(join(dir, 'harness.js')).href);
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
const key = (el, k) =>
  el.dispatchEvent(new dom.window.KeyboardEvent('keydown', { key: k, bubbles: true, cancelable: true }));
const panel = () => $('.dlg-panel')[0];
const backdrop = () => $('.dlg-back')[0];
const buttons = () => $('.up-actions button');
const labels = () => buttons().map((b) => b.textContent.trim());
const isOpen = () => $('.dlg-back').length > 0;
const heading = () => $('.up-title')[0]?.textContent.trim() || '';
const callsOf = (method) => bindings.calls.filter((c) => c.method === method).length;
const publish = async (snap) => {
  fire('spectra:update-state', snap);
  await sleep();
};
const base = { current: '1.0.0', get seq() { return seq; } };
// Go numbers each manual check (Seq); the driver does the same for its checks.
let seq = 0;

console.log('A. the mount-time read is idle: nothing opens');
check('closed on mount', !isOpen());

console.log('B. a found release opens the dialog (launch check)');
const notes = [
  '## What is new',
  '',
  'Faster parsing.',
  '',
  '<img src="x" onerror="window.__xss = 1"> <script>window.__xss = 2</script>',
  '',
  '[docs](javascript:window.__xss=3)',
].join('\n');
seq++;
await publish({ ...base, phase: 'available', version: '1.1.0', notes });
check('opens', isOpen());
check('panel labelled Software update', panel()?.getAttribute('aria-label') === 'Software update', panel()?.getAttribute('aria-label'));
check('heading names the version', heading() === 'Update 1.1.0 is available', heading());
check('buttons: Install, Skip this version, Later', JSON.stringify(labels()) === JSON.stringify(['Install', 'Skip this version', 'Later']), JSON.stringify(labels()));
check('notes render as markdown (the heading is a element, not raw ##)', $('.up-notes h4')[0]?.textContent === 'What is new' && !$('.up-notes')[0].textContent.includes('##'));
check('notes: no script element', $('.up-notes script').length === 0);
check('notes: no event-handler attribute survives', $('.up-notes [onerror]').length === 0);
check('notes: no javascript: link', $('.up-notes a[href^="javascript:"]').length === 0);
check('notes: no script ran', globalThis.window.__xss === undefined, String(globalThis.window.__xss));

console.log('C. Later closes; the same release does not reopen by itself');
click(buttons()[2]);
await sleep();
check('closed', !isOpen());
await publish({ ...base, phase: 'available', version: '1.1.0', notes });
check('still closed after a repeat snapshot', !isOpen());

console.log('D. Escape and the backdrop close an available release');
await publish({ ...base, seq: ++seq, phase: 'checking' });
check('a manual check reopens it', isOpen());
key(backdrop(), 'Escape');
await sleep();
check('Escape closes', !isOpen());
await publish({ ...base, seq: ++seq, phase: 'checking' });
check('reopened again', isOpen());
click(backdrop());
await sleep();
check('a backdrop click closes', !isOpen());
await publish({ ...base, phase: 'upToDate' });
check('the rest of a dismissed check stays closed', !isOpen());

console.log('E. Install calls InstallUpdate; downloading shows progress with Cancel only');
seq++;
await publish({ ...base, phase: 'available', version: '1.1.0', notes });
const installBefore = callsOf('InstallUpdate');
click(buttons()[0]);
check('Install calls InstallUpdate', callsOf('InstallUpdate') === installBefore + 1);
await publish({ ...base, phase: 'downloading', version: '1.1.0', written: 5e6, total: 10e6, rate: 2e6 });
check('downloading shows Cancel only', JSON.stringify(labels()) === JSON.stringify(['Cancel']), JSON.stringify(labels()));
check('progress names the bytes', $('.cf-body, .up-body')[0]?.textContent.includes('5.0 MB of 10.0 MB'));
check('download cannot be dismissed with Escape', (key(backdrop(), 'Escape'), isOpen()));
check('nor by a backdrop click', (click(backdrop()), isOpen()));
const cancelBefore = callsOf('CancelUpdate');
click(buttons()[0]);
check('Cancel calls CancelUpdate', callsOf('CancelUpdate') === cancelBefore + 1);

console.log('F. verifying and installing show no buttons and cannot be dismissed');
await publish({ ...base, phase: 'verifying', version: '1.1.0' });
check('verifying heading', heading() === 'Verifying 1.1.0', heading());
check('verifying: no buttons', buttons().length === 0);
check('verifying: Escape does not close', (key(backdrop(), 'Escape'), isOpen()));
await publish({ ...base, phase: 'installing', version: '1.1.0' });
check('installing heading', heading() === 'Installing 1.1.0', heading());
check('installing: no buttons', buttons().length === 0);

console.log('G. ready offers Restart now and Later');
await publish({ ...base, phase: 'ready', version: '1.1.0' });
check('buttons: Restart now, Later', JSON.stringify(labels()) === JSON.stringify(['Restart now', 'Later']), JSON.stringify(labels()));
const restartBefore = callsOf('RestartForUpdate');
click(buttons()[0]);
check('Restart now calls RestartForUpdate', callsOf('RestartForUpdate') === restartBefore + 1);
click(buttons()[1]);
await sleep();
check('Later closes a ready update', !isOpen());

console.log('H. Skip this version calls SkipUpdateVersion and closes on the idle snapshot');
seq++;
await publish({ ...base, phase: 'available', version: '1.1.0', notes });
const skipBefore = callsOf('SkipUpdateVersion');
click(buttons()[1]);
check('calls SkipUpdateVersion', callsOf('SkipUpdateVersion') === skipBefore + 1);
await publish({ ...base, phase: 'idle' });
check('closed', !isOpen());

console.log('I. an error retries the install when a release is pending, the check otherwise');
seq++;
await publish({ ...base, phase: 'error', version: '1.1.0', reason: 'checksum' });
check('says why in plain words', $('.up-msg')[0]?.textContent === 'The file does not match its published checksum. Nothing was changed.', $('.up-msg')[0]?.textContent);
check('buttons: Try again, Close', JSON.stringify(labels()) === JSON.stringify(['Try again', 'Close']), JSON.stringify(labels()));
const installBefore2 = callsOf('InstallUpdate');
click(buttons()[0]);
check('Try again installs', callsOf('InstallUpdate') === installBefore2 + 1);
await publish({ ...base, phase: 'error', reason: 'other' });
const checkBefore = callsOf('CheckForUpdateNow');
click(buttons()[0]);
check('Try again without a release checks again', callsOf('CheckForUpdateNow') === checkBefore + 1);
click(buttons()[1]);
await sleep();
check('Close closes', !isOpen());

console.log('J. up to date and development builds: a Close button only');
seq++;
await publish({ ...base, phase: 'upToDate' });
check('up to date: heading', heading() === 'Spectra is up to date', heading());
check('up to date: body names the version', $('.up-msg')[0]?.textContent === 'Version 1.0.0 is the latest release.');
check('up to date: Close only', JSON.stringify(labels()) === JSON.stringify(['Close']));
click(buttons()[0]);
await sleep();
seq++;
await publish({ ...base, current: 'dev', phase: 'dev' });
check('dev: heading', heading() === 'Development build', heading());
check('dev: Close only', JSON.stringify(labels()) === JSON.stringify(['Close']));
click(buttons()[0]);
await sleep();

console.log('K. the CS2 data screen holds the dialog back until it closes');
globalThis.__setBlocked(true);
await sleep();
seq++;
await publish({ ...base, phase: 'available', version: '1.2.0', notes: 'x' });
check('blocked: nothing shows', !isOpen());
globalThis.__setBlocked(false);
await sleep();
check('unblocked: the held release shows', isOpen() && heading() === 'Update 1.2.0 is available', heading());

console.log('L. a release found before the dialog mounted opens it from the mount-time read');
unmount(app);
target.remove();
await sleep();
bindings.AppService.GetUpdateState = () =>
  Promise.resolve({ phase: 'available', current: '1.0.0', version: '2.0.0', notes: 'Early.', seq: 0 });
const target2 = document.createElement('div');
document.body.appendChild(target2);
mount(mod.default, { target: target2 });
await sleep();
check('opens on mount', isOpen() && heading() === 'Update 2.0.0 is available', heading());

if (errors.length) failures += errors.length;
console.log(failures === 0 ? '\nALL PASS' : `\n${failures} FAILURE(S)`);
process.exit(failures === 0 ? 0 : 1);
