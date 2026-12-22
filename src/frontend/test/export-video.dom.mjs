import './compile-worker-node.mjs';
// jsdom driver for ExportVideoDialog (the "Export video" settings popup):
// the button's wiring in the replay view, the defaults each open starts
// from, that editing a control changes the object Start hands over, that
// invalid settings block Start, that Cancel/Escape close without starting,
// and that the dialog itself starts no rendering (no rAF loop, no canvas).
//
// jsdom is intentionally not a project dependency; from frontend/ run:
//   npm i --no-save jsdom
//   node --conditions browser test/export-video.dom.mjs
// (run with frontend/ as the working directory)
import { registerHooks } from 'node:module';
import { JSDOM } from 'jsdom';
import { compile } from 'svelte/compiler';
import { readFileSync, writeFileSync, mkdirSync } from 'node:fs';
import { join } from 'node:path';
import { pathToFileURL } from 'node:url';

// svelte's package exports pick the SERVER build without the `browser`
// condition, so the driver adds it for every svelte specifier (the same hook
// confirm-dialog.dom.mjs installs).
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
  'window', 'document', 'navigator', 'HTMLElement', 'HTMLButtonElement', 'HTMLInputElement', 'HTMLSelectElement',
  'HTMLMediaElement', 'HTMLVideoElement', 'HTMLAnchorElement', 'HTMLCanvasElement',
  'SVGElement', 'Element', 'Node', 'Text', 'Comment', 'DocumentFragment',
  'getComputedStyle', 'requestAnimationFrame', 'cancelAnimationFrame',
  'CustomEvent', 'Event', 'KeyboardEvent', 'MouseEvent', 'MutationObserver', 'Node',
  'DOMParser',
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

const dir = join('.dom-cache', 'export-video');
mkdirSync(dir, { recursive: true });

const svelteCompile = (src, filename, out) => {
  const code = compile(src, { filename, generate: 'client' }).js.code;
  writeFileSync(out, code);
  return out;
};

// Dialog (no imports) → local bundle. The dialog's own imports (Dialog,
// the strings barrel, the settings model) are rewritten to absolute file
// URLs so the bundle resolves the real modules.
svelteCompile(readFileSync('src/lib/components/Dialog.svelte', 'utf8'), 'Dialog.svelte', join(dir, 'dialog.js'));
const abs = (rel) => pathToFileURL(rel).href;
const evSrc = readFileSync('src/lib/components/ExportVideoDialog.svelte', 'utf8')
  .replace("import Dialog from './Dialog.svelte';", `import Dialog from '${abs(join(dir, 'dialog.js'))}';`)
  .replace("from '../strings/index.js'", `from '${abs('src/lib/strings/index.js')}'`)
  .replace("from '../replay/exportSettings.js'", `from '${abs('src/lib/replay/exportSettings.js')}'`);
svelteCompile(evSrc, 'ExportVideoDialog.svelte', join(dir, 'export-video-bundle.js'));
svelteCompile(readFileSync('test/export-video.harness.svelte', 'utf8'), 'harness.svelte', join(dir, 'harness.js'));

const { mount } = await import('svelte');
const mod = await import(pathToFileURL(join(dir, 'harness.js')).href);

// Count rendering starts: any rAF request or canvas context from here on.
let rafCalls = 0;
let canvasCalls = 0;
const realRaf = window.requestAnimationFrame;
window.requestAnimationFrame = (cb) => {
  rafCalls++;
  return realRaf ? realRaf(cb) : setTimeout(() => cb(0), 0);
};
dom.window.HTMLCanvasElement.prototype.getContext = function () {
  canvasCalls++;
  return null;
};

const target = document.createElement('div');
document.body.appendChild(target);
mount(mod.default, { target });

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
const ev = (el, type, init = {}) => el.dispatchEvent(new dom.window.Event(type, { bubbles: true, ...init }));
const click = (el) => el.dispatchEvent(new dom.window.MouseEvent('click', { bubbles: true }));
const key = (el, k) => el.dispatchEvent(new dom.window.KeyboardEvent('keydown', { key: k, bubbles: true, cancelable: true }));
const panel = () => $('.dlg-panel')[0];
const isOpen = () => $('.dlg-back').length > 0;
const dlgButton = (label) => $('.ev-body button').find((b) => b.textContent.trim() === label);
const startBtn = () => dlgButton('Start export');
const cancelBtn = () => dlgButton('Cancel');
const field = (labelText) => {
  const row = $('.ev-row').find((r) => r.querySelector('span')?.textContent.trim() === labelText);
  return row ? row.querySelector('input,select') : null;
};
const check1 = (labelText) =>
  $('.ev-check').find((r) => r.querySelector('span')?.textContent.trim() === labelText)?.querySelector('input');
const setSelect = (el, v) => {
  el.value = String(v);
  ev(el, 'change');
};
const setNum = (el, v) => {
  el.value = String(v);
  ev(el, 'input');
};
const setCheck = (el, v) => {
  el.checked = v;
  ev(el, 'change');
};
const starts = () => mod.default && globalThis.__ev.starts;
const showDlg = (loop, span) => globalThis.__ev.show(loop, span);
const hideDlg = () => globalThis.__ev.hide();

// ---------------------------------------------------------------------------
console.log('A. the replay button and its wiring (source pins)');
const replaySrc = readFileSync('src/lib/views/Replay.svelte', 'utf8');
check('button carries the export id and the catalog label', replaySrc.includes('id="rp-export"') && replaySrc.includes('aria-label={S.exportVideo.buttonAria}'));
check('the button opens the popup (exportOpen = true)', replaySrc.includes('onclick={() => (exportOpen = true)}'));
check('the dialog mounts with the view-derived loop and span', /<ExportVideoDialog[\s\S]*?loop=\{exportLoopTicks\}[\s\S]*?span=\{exportSpanTicks\}/.test(replaySrc));
check('the Record clip recorder is gone from the view', !/startClip|toggleRecord|CLIP_MIMES|Record clip/.test(replaySrc));

// ---------------------------------------------------------------------------
console.log('B. opening with a loop range starts from the defaults and the loop interval');
showDlg({ startTick: 1000, endTick: 4000 }, { startTick: 0, endTick: 9000 });
await sleep();
check('dialog opens', isOpen() && !!panel());
check('panel labelled Export video', panel()?.getAttribute('aria-label') === 'Export video', panel()?.getAttribute('aria-label'));
check('fps defaults to 30', field('Frame rate')?.value === '30');
check('resolution defaults to 1080p', field('Resolution')?.value === '1080p');
check('interval start is the loop start', field('Start tick')?.value === '1000', field('Start tick')?.value);
check('interval end is the loop end', field('End tick')?.value === '4000', field('End tick')?.value);
check('skip freeze defaults on', check1('Skip freeze time')?.checked === true);
check('player cards default on', check1('Player cards')?.checked === true);
check('camera defaults to Smart', field('Camera mode')?.value === 'smart');
check('score and feed default on', check1('Score and timer')?.checked === true && check1('Kill feed')?.checked === true);
check('chat and trails default off', check1('Chat')?.checked === false && check1('Player trails')?.checked === false);
check('footsteps start muted (replay default)', $('.ev-bucket').find((r) => r.textContent.includes('Footsteps')).querySelector('input[type=checkbox]').checked === true);
check('voice volume shows 80', $('.ev-vol')[0].value === '80', $('.ev-vol')[0].value);
check('no follow slot field while smart', field('Player slot (0–9)') === null);
hideDlg();
await sleep();

// ---------------------------------------------------------------------------
console.log('C. without a loop the interval is the round span; with neither it is unset');
showDlg(null, { startTick: 200, endTick: 7200 });
await sleep();
check('span fallback start', field('Start tick')?.value === '200');
check('span fallback end', field('End tick')?.value === '7200');
hideDlg();
await sleep();
showDlg(null, null);
await sleep();
check('no loop and no span leaves the interval empty', field('Start tick')?.value === '' && field('End tick')?.value === '');
check('Start with an empty interval does not call onStart', (() => { click(startBtn()); return starts().length === 0; })());
await sleep();
check('an interval error is shown', !!panel().querySelector('[role=alert]') && panel().textContent.includes('Set both a start and an end tick.'));
hideDlg();
await sleep();

// ---------------------------------------------------------------------------
console.log('D. editing a control changes the object Start hands over');
const before = starts().length;
showDlg({ startTick: 1000, endTick: 4000 }, null);
await sleep();
setSelect(field('Frame rate'), 60);
setSelect(field('Resolution'), '720p');
setNum(field('Start tick'), 1500);
setSelect(field('Playback speed'), 2);
setCheck(check1('Skip freeze time'), false);
setCheck(check1('Chat'), true);
setCheck(check1('Player trails'), true);
setCheck(check1('Player cards'), false);
setSelect(field('Camera mode'), 'follow');
await sleep();
setNum(field('Player slot (0–9)'), 3);
setNum($('.ev-vol')[0], 35);
setCheck($('.ev-bucket').find((r) => r.textContent.includes('Guns')).querySelector('input[type=checkbox]'), true);
setSelect(field('Spatial audio'), 'off');
await sleep();
click(startBtn());
await sleep();
const got = starts()[starts().length - 1];
check('Start called once', starts().length === before + 1, `count ${starts().length - before}`);
check('fps edit reaches the payload', got?.fps === 60, String(got?.fps));
check('resolution edit reaches the payload', got?.resolution === '720p');
check('interval start edit reaches the payload', got?.interval?.startTick === 1500, String(got?.interval?.startTick));
check('interval end stays the loop end', got?.interval?.endTick === 4000);
check('speed edit reaches the payload', got?.speed === 2);
check('skip freeze off reaches the payload', got?.skipFreeze === false);
check('player cards off reaches the payload', got?.playerCards === false);
check('overlay chat and trails reach the payload', got?.overlays?.chat === true && got?.overlays?.trails === true);
check('camera follow and slot reach the payload', got?.camera?.mode === 'follow' && got?.camera?.followSlot === 3, JSON.stringify(got?.camera));
check('voice volume 35 reaches the payload as 0.35', got?.volume?.voice === 0.35, String(got?.volume?.voice));
check('guns mute reaches the payload', got?.muted?.guns === true);
check('spatial audio reaches the payload', got?.spatialAudio === 'off');
check('the dialog closes after Start', !isOpen());

// ---------------------------------------------------------------------------
console.log('E. invalid settings block Start and say why');
const n0 = starts().length;
showDlg({ startTick: 1000, endTick: 4000 }, null);
await sleep();
setSelect(field('Camera mode'), 'follow');
await sleep();
setNum(field('Player slot (0–9)'), '');
await sleep();
click(startBtn());
await sleep();
check('no start on a missing follow slot', starts().length === n0);
check('the follow-slot message names the slot', panel().textContent.includes('Choose a player slot between 0 and 9 to follow.'));
check('dialog stays open on a validation error', isOpen());
setNum(field('Player slot (0–9)'), 12);
await sleep();
click(startBtn());
await sleep();
check('an out-of-range slot also blocks Start', starts().length === n0 && isOpen());
setNum(field('Player slot (0–9)'), 0);
await sleep();
click(startBtn());
await sleep();
check('a slot of 0 is valid and starts', starts().length === n0 + 1);

// ---------------------------------------------------------------------------
console.log('F. each open starts from the defaults, not the previous edit');
showDlg({ startTick: 50, endTick: 600 }, null);
await sleep();
check('fps is back to 30 on reopen', field('Frame rate')?.value === '30');
check('interval is the new loop, not the old', field('Start tick')?.value === '50');
check('camera is back to Smart', field('Camera mode')?.value === 'smart');

// ---------------------------------------------------------------------------
console.log('G. Cancel and Escape close without starting');
const n1 = starts().length;
setSelect(field('Frame rate'), 60);
click(cancelBtn());
await sleep();
check('Cancel closes', !isOpen());
check('Cancel does not start', starts().length === n1);
showDlg({ startTick: 50, endTick: 600 }, null);
await sleep();
key(panel(), 'Escape');
await sleep();
check('Escape closes', !isOpen());
check('Escape does not start', starts().length === n1);

// ---------------------------------------------------------------------------
console.log('H. the dialog starts no rendering itself');
check('no animation frame was requested across open, edit and start', rafCalls === 0, `rAF calls ${rafCalls}`);
check('no canvas context was requested', canvasCalls === 0, `getContext calls ${canvasCalls}`);
check('the dialog renders no canvas element', $('.dlg-panel canvas').length === 0);

// ---------------------------------------------------------------------------
console.log('I. the Start payload is a detached copy');
showDlg({ startTick: 10, endTick: 20 }, null);
await sleep();
click(startBtn());
await sleep();
const captured = starts()[starts().length - 1];
showDlg({ startTick: 10, endTick: 20 }, null);
await sleep();
setSelect(field('Frame rate'), 60);
await sleep();
check('a later edit does not rewrite an earlier payload', captured.fps === 30);
click(cancelBtn());
await sleep();

if (errors.length) failures += errors.length;
console.log(failures === 0 ? '\nALL PASS' : `\n${failures} FAILURE(S)`);
process.exit(failures === 0 ? 0 : 1);
