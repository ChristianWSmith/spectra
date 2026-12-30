import { freshCache } from './copy-closure.mjs';
import './compile-worker-node.mjs';
// jsdom driver for SavingDialog: the shutdown "Saving" popup over the quit
// gate's two events (spectra:saving, spectra:saving-error — emitted by Go
// once the quit gate lands; here fired through the wails-runtime stub).
// The Quit anyway button calls AppService.QuitAnyway (recorded by the
// bindings stub). Checks: what opens the dialog, the spinner state with no
// close control, that Escape and the backdrop click never dismiss it
// (Dialog's dismissable={false}), the error state's message and button,
// that the button calls QuitAnyway, and that a rejected call surfaces
// through errText in the same error line instead of vanishing.
//
// jsdom is a declared devDependency; from frontend/ run:
//   node --conditions browser test/saving-dialog.dom.mjs
// (must be run with frontend/ as the working directory)
import { registerHooks } from 'node:module';
import { JSDOM } from 'jsdom';
import { compile } from 'svelte/compiler';
import { readFileSync, writeFileSync, mkdirSync } from 'node:fs';
import { join, dirname } from 'node:path';
import { pathToFileURL } from 'node:url';

// svelte's package exports pick the SERVER build without the `browser`
// condition, so the driver adds it for every svelte specifier (as
// update-dialog.dom.mjs does). The stubs stand in for the Wails runtime and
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

const dir = freshCache('saving-dialog');
mkdirSync(dir, { recursive: true });

// Compile a component to a local bundle. Its relative imports are rewritten
// to absolute file URLs (so the bundle loads from the cache directory), except
// the one component compiled alongside it.
const LOCAL = { './Dialog.svelte': './dialog.js' };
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
compileTo('src/lib/components/SavingDialog.svelte', 'savingdialog-bundle.js');
compileTo('test/saving-dialog.harness.svelte', 'harness.js', 'test');

const bindings = await import('./stubs/bindings.mjs');
const { fire } = await import('./stubs/wails-runtime.mjs');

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
const buttons = () => $('.sv-actions button');
const labels = () => buttons().map((b) => b.textContent.trim());
const isOpen = () => $('.dlg-back').length > 0;
const errorLine = () => $('.sv-error')[0]?.textContent ?? '';
const callsOf = (method) => bindings.calls.filter((c) => c.method === method).length;

console.log('A. closed on mount — no dialog until an event says otherwise');
check('closed on mount', !isOpen());

console.log('B. spectra:saving opens the modal with the spinner state');
fire('spectra:saving');
await sleep();
check('opens', isOpen());
check('panel labelled Saving', panel()?.getAttribute('aria-label') === 'Saving', panel()?.getAttribute('aria-label'));
check('spinner shows', $('.chip-spin').length === 1, String($('.chip-spin').length));
check('the word Saving shows', $('.sv-text')[0]?.textContent === 'Saving', $('.sv-text')[0]?.textContent);
check('no close control and no cancel button', buttons().length === 0, String(buttons().length));

console.log('C. Escape and the backdrop click never dismiss it');
key(backdrop(), 'Escape');
await sleep();
check('Escape does not close', isOpen());
click(backdrop());
await sleep();
check('a backdrop click does not close', isOpen());

console.log('D. spectra:saving-error switches to the halted-writer error state');
fire('spectra:saving-error', { message: 'journal write failed' });
await sleep();
check('shows the message', errorLine() === 'journal write failed', errorLine());
check('the spinner is gone', $('.chip-spin').length === 0, String($('.chip-spin').length));
check('button: Quit anyway', JSON.stringify(labels()) === JSON.stringify(['Quit anyway']), JSON.stringify(labels()));
check('still cannot be dismissed', (key(backdrop(), 'Escape'), isOpen()));

console.log('E. Quit anyway calls AppService.QuitAnyway');
const quitBefore = callsOf('QuitAnyway');
click(buttons()[0]);
await sleep();
check('calls QuitAnyway once', callsOf('QuitAnyway') === quitBefore + 1, String(callsOf('QuitAnyway') - quitBefore));

console.log('F. a rejected Quit anyway surfaces through errText in the error line');
bindings.handlers.QuitAnyway = () => {
  throw new Error('the writer is halted');
};
click(buttons()[0]);
await sleep();
check('the rejection shows', errorLine() === 'the writer is halted', errorLine());
check('the dialog stays up', isOpen());

unmount(app);
target.remove();
await sleep();

if (errors.length) failures += errors.length;
console.log(failures === 0 ? '\nALL PASS' : `\n${failures} FAILURE(S)`);
process.exit(failures === 0 ? 0 : 1);
