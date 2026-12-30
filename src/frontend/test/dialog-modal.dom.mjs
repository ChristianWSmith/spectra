import { freshCache } from './copy-closure.mjs';
import './compile-worker-node.mjs';
// jsdom driver for Dialog's keyboard rule. A dialog that cannot be dismissed
// (dismissable false) is modal for the keyboard: a key pressed inside its panel
// never reaches a page-level window handler, a key that starts outside the
// panel is stopped before any handler, and focus that leaves the panel comes
// back to it. A dismissable dialog still closes on Escape.
// (The page listener is added on the first mount only: the harness module is
// evaluated once, so a second mount does not register a second listener.)
//
// jsdom is a declared devDependency; from frontend/ run:
//   node --conditions browser test/dialog-modal.dom.mjs
// (must be run with frontend/ as the working directory)
import { registerHooks } from 'node:module';
import { JSDOM } from 'jsdom';
import { compile } from 'svelte/compiler';
import { readFileSync, writeFileSync, mkdirSync } from 'node:fs';
import { join } from 'node:path';
import { pathToFileURL } from 'node:url';

registerHooks({
  resolve(specifier, context, nextResolve) {
    if (specifier === 'svelte' || specifier.startsWith('svelte/')) {
      return nextResolve(specifier, {
        ...context,
        conditions: ['browser', ...(context.conditions || [])],
      });
    }
    return nextResolve(specifier, context);
  },
});

const dom = new JSDOM('<!doctype html><html><body></body></html>', {
  pretendToBeVisual: true,
  url: 'http://localhost/',
});
for (const k of [
  'window', 'document', 'navigator', 'HTMLElement', 'HTMLButtonElement', 'Element', 'Node', 'Text', 'Comment',
  'DocumentFragment', 'getComputedStyle', 'requestAnimationFrame', 'cancelAnimationFrame', 'CustomEvent', 'Event',
  'KeyboardEvent', 'MouseEvent', 'MutationObserver', 'FocusEvent', 'SVGElement', 'HTMLMediaElement', 'HTMLVideoElement',
  'HTMLAnchorElement', 'DOMParser',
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

const dir = freshCache('dialog-modal');
mkdirSync(dir, { recursive: true });
const compileTo = (file, out, fromDir, local = {}) => {
  let src = readFileSync(file, 'utf8');
  src = src.replace(/from '(\.{1,2}\/[^']+)'/g, (m, spec) =>
    local[spec] ? `from '${local[spec]}'` : `from '${pathToFileURL(join(fromDir, spec)).href}'`,
  );
  writeFileSync(join(dir, out), compile(src, { filename: file, generate: 'client' }).js.code);
};
compileTo('src/lib/components/Dialog.svelte', 'dialog.js', 'src/lib/components');
compileTo('test/dialog-modal.harness.svelte', 'harness.js', 'test', { './Dialog.svelte': './dialog.js' });

const { mount, unmount } = await import('svelte');
const mod = await import(pathToFileURL(join(dir, 'harness.js')).href);

let failures = 0;
let checks = 0;
function check(name, cond, detail = '') {
  checks++;
  if (cond) console.log('  ok   ' + name);
  else {
    failures++;
    console.log('  FAIL ' + name + (detail ? ' — ' + detail : ''));
  }
}
const sleep = (ms = 30) => new Promise((r) => setTimeout(r, ms));
const press = (el, k) =>
  el.dispatchEvent(new dom.window.KeyboardEvent('keydown', { key: k, bubbles: true, cancelable: true }));
const pageKeys = () => window.__pageKeys;

console.log('A. a locked dialog: keys inside its panel never reach the page');
const target = document.createElement('div');
document.body.appendChild(target);
let closed = 0;
let app = mount(mod.default, { target, props: { dismissable: false, onClose: () => closed++ } });
await sleep();
const inside = document.getElementById('inside');
inside.focus();
press(inside, 'ArrowLeft');
press(inside, ' ');
await sleep();
check('no page handler saw the keys pressed in the panel', pageKeys().length === 0, JSON.stringify(pageKeys()));

console.log('B. a key that starts outside the panel is stopped and focus returns to the panel');
const outside = document.getElementById('outside');
press(outside, 'ArrowRight');
check('no page handler saw a key from outside', pageKeys().length === 0, JSON.stringify(pageKeys()));
outside.focus();
await sleep();
check('focus that leaves the panel comes back', document.querySelector('.dlg-panel').contains(document.activeElement), String(document.activeElement && document.activeElement.id));

console.log('C. a locked dialog still ignores Escape');
press(inside, 'Escape');
await sleep();
check('Escape does not close a locked dialog', closed === 0 && document.querySelector('.dlg-back') !== null);
unmount(app);
await sleep();

console.log('D. a dismissable dialog keeps its Escape close');
target.innerHTML = '';
app = mount(mod.default, { target, props: { dismissable: true, onClose: () => closed++ } });
await sleep();
const inside2 = document.getElementById('inside');
inside2.focus();
press(inside2, 'Escape');
await sleep();
check('Escape closes a dismissable dialog', closed === 1, String(closed));
unmount(app);
target.remove();
await sleep();

if (errors.length) failures += errors.length;
console.log(failures === 0 ? `\nALL PASS (${checks} checks)` : `\n${failures} FAILURE(S)`);
process.exit(failures === 0 ? 0 : 1);
