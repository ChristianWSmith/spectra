import './compile-worker-node.mjs';
// jsdom driver for ExportVideoDialog (the "Export video" settings popup):
// the button's wiring in the replay view, the defaults each open starts
// from (the whole match, by round), that the sound rows are the replay's
// SoundBucketControl, that editing a control changes the object Start hands
// over, that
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
svelteCompile(readFileSync('src/lib/components/SoundBucketControl.svelte', 'utf8'), 'SoundBucketControl.svelte', join(dir, 'sound-bucket.js'));
const evSrc = readFileSync('src/lib/components/ExportVideoDialog.svelte', 'utf8')
  .replace("import Dialog from './Dialog.svelte';", `import Dialog from '${abs(join(dir, 'dialog.js'))}';`)
  .replace("import SoundBucketControl from './SoundBucketControl.svelte';", `import SoundBucketControl from '${abs(join(dir, 'sound-bucket.js'))}';`)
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
// The four-round match the dialog defaults to (whole match: rounds 1..4).
const ROUNDS = [
  { number: -1, startTick: -300, freezeEndTick: -200, endTick: -250 },
  { number: 1, startTick: 0, freezeEndTick: 100, endTick: 900 },
  { number: 2, startTick: 1000, freezeEndTick: 1100, endTick: 1900 },
  { number: 3, startTick: 2000, freezeEndTick: 2100, endTick: 2900 },
  { number: 4, startTick: 3000, freezeEndTick: 3100, endTick: 3900 },
];
const dlgButton = (label) => $('.ev-body button').find((b) => b.textContent.trim() === label);
// A sound row (the replay's SoundBucketControl) by bucket: its fader and its mute toggle.
const volFader = (b) => document.querySelector(`#ev-vol-${b}`);
const volMute = (b) => volFader(b)?.closest('.rp-vol-row')?.querySelector('button') ?? null;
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
const showDlg = (r) => globalThis.__ev.show(r);
const hideDlg = () => globalThis.__ev.hide();

// ---------------------------------------------------------------------------
console.log('A. the replay button and its wiring (source pins)');
const replaySrc = readFileSync('src/lib/views/Replay.svelte', 'utf8');
check('button carries the export id and the catalog label', replaySrc.includes('id="rp-export"') && replaySrc.includes('aria-label={S.exportVideo.buttonAria}'));
check('the button opens the popup (exportOpen = true)', replaySrc.includes('onclick={() => (exportOpen = true)}'));
check('the dialog mounts with the match rounds', /<ExportVideoDialog[\s\S]*?\{rounds\}/.test(replaySrc) && !/exportLoopTicks|exportSpanTicks/.test(replaySrc));
check('the sound rows are the shared SoundBucketControl (replay and dialog)', /<SoundBucketControl/.test(replaySrc) && /SoundBucketControl\.svelte/.test(readFileSync('src/lib/components/ExportVideoDialog.svelte', 'utf8')));
check('the Record clip recorder is gone from the view', !/startClip|toggleRecord|CLIP_MIMES|Record clip/.test(replaySrc));

// ---------------------------------------------------------------------------
console.log('B. opening with the match starts from the defaults and the whole match');
showDlg(ROUNDS);
await sleep();
check('dialog opens', isOpen() && !!panel());
check('panel labelled Export video', panel()?.getAttribute('aria-label') === 'Export video', panel()?.getAttribute('aria-label'));
check('fps defaults to 30', field('Frame rate')?.value === '30');
check('resolution defaults to 1080p', field('Resolution')?.value === '1080p');
check('start round defaults to the first counted round', field('Start round')?.value === '1', field('Start round')?.value);
check('end round defaults to the last counted round', field('End round')?.value === '4', field('End round')?.value);
check('the round lists offer only the counted rounds 1..4', field('Start round')?.options.length === 4 && field('End round')?.options.length === 4);
check('skip freeze defaults on', check1('Skip freeze time')?.checked === true);
check('player cards default on', check1('Player cards')?.checked === true);
check('camera defaults to Smart', field('Camera mode')?.value === 'smart');
check('score and feed default on', check1('Score and timer')?.checked === true && check1('Kill feed')?.checked === true);
check('chat and trails default off', check1('Chat')?.checked === false && check1('Player trails')?.checked === false);
check('footsteps start muted (replay default)', volMute('footsteps')?.getAttribute('aria-pressed') === 'true' && volMute('footsteps')?.classList.contains('warn'));
check('drops start muted (replay default)', volMute('drops')?.getAttribute('aria-pressed') === 'true');
check('voice fader shows 80', volFader('voice')?.value === '80', volFader('voice')?.value);
check('no follow slot field while smart', field('Player slot (0–9)') === null);
check('sound rows are labelled as the replay labels them', volFader('guns')?.getAttribute('aria-label') === 'Guns volume' && volMute('guns')?.getAttribute('aria-label') === 'Mute guns');
check('no number fields remain for the volumes', $('.ev-vol').length === 0 && $('.ev-bucket').length === 0);
hideDlg();
await sleep();

// ---------------------------------------------------------------------------
console.log('C. no counted rounds leaves the interval unset');
showDlg([]);
await sleep();
check('no rounds leaves the start and end empty', field('Start round')?.value === undefined || field('Start round')?.value === '', `start=${field('Start round')?.value}`);
check('Start with an empty interval does not call onStart', (() => { click(startBtn()); return starts().length === 0; })());
await sleep();
check('an interval error is shown', !!panel().querySelector('[role=alert]') && panel().textContent.includes('Choose a start round and an end round.'));
hideDlg();
await sleep();

// ---------------------------------------------------------------------------
console.log('D. editing a control changes the object Start hands over');
const before = starts().length;
showDlg(ROUNDS);
await sleep();
setSelect(field('Frame rate'), 60);
setSelect(field('Resolution'), '720p');
setSelect(field('Start round'), 2);
setSelect(field('Playback speed'), 2);
setCheck(check1('Skip freeze time'), false);
setCheck(check1('Chat'), true);
setCheck(check1('Player trails'), true);
setCheck(check1('Player cards'), false);
setSelect(field('Camera mode'), 'follow');
await sleep();
setNum(field('Player slot (0–9)'), 3);
setNum(volFader('voice'), 35);
click(volMute('guns'));
setSelect(field('Spatial audio'), 'off');
await sleep();
click(startBtn());
await sleep();
const got = starts()[starts().length - 1];
check('Start called once', starts().length === before + 1, `count ${starts().length - before}`);
check('fps edit reaches the payload', got?.fps === 60, String(got?.fps));
check('resolution edit reaches the payload', got?.resolution === '720p');
check('start round edit reaches the payload', got?.interval?.startRound === 2, String(got?.interval?.startRound));
check('end round stays the last round', got?.interval?.endRound === 4);
check('speed edit reaches the payload', got?.speed === 2);
check('skip freeze off reaches the payload', got?.skipFreeze === false);
check('player cards off reaches the payload', got?.playerCards === false);
check('overlay chat and trails reach the payload', got?.overlays?.chat === true && got?.overlays?.trails === true);
check('camera follow and slot reach the payload', got?.camera?.mode === 'follow' && got?.camera?.followSlot === 3, JSON.stringify(got?.camera));
check('voice volume 35 reaches the payload as 0.35', got?.volume?.voice === 0.35, String(got?.volume?.voice));
check('guns mute toggle reaches the payload', got?.muted?.guns === true);
check('spatial audio reaches the payload', got?.spatialAudio === 'off');
check('the dialog closes after Start', !isOpen());

// ---------------------------------------------------------------------------
console.log('E. invalid settings block Start and say why');
const n0 = starts().length;
showDlg(ROUNDS);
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
showDlg(ROUNDS);
await sleep();
setSelect(field('Start round'), 3);
setSelect(field('End round'), 2);
await sleep();
click(startBtn());
await sleep();
check('an end round before the start round blocks Start', starts().length === n0 + 1 && isOpen());
check('the order message names the rounds', panel().textContent.includes('Choose an end round that is not before the start round.'));
hideDlg();
await sleep();

// ---------------------------------------------------------------------------
console.log('F. each open starts from the defaults, not the previous edit');
showDlg(ROUNDS);
await sleep();
check('fps is back to 30 on reopen', field('Frame rate')?.value === '30');
check('start round is back to the first round', field('Start round')?.value === '1');
check('the voice fader is back to 80', volFader('voice')?.value === '80');
check('guns is unmuted again on reopen', volMute('guns')?.getAttribute('aria-pressed') === 'false');
check('camera is back to Smart', field('Camera mode')?.value === 'smart');

// ---------------------------------------------------------------------------
console.log('G. Cancel and Escape close without starting');
const n1 = starts().length;
setSelect(field('Frame rate'), 60);
click(cancelBtn());
await sleep();
check('Cancel closes', !isOpen());
check('Cancel does not start', starts().length === n1);
showDlg(ROUNDS);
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
showDlg(ROUNDS);
await sleep();
click(startBtn());
await sleep();
const captured = starts()[starts().length - 1];
showDlg(ROUNDS);
await sleep();
setSelect(field('Frame rate'), 60);
await sleep();
check('a later edit does not rewrite an earlier payload', captured.fps === 30);
click(cancelBtn());
await sleep();

if (errors.length) failures += errors.length;
console.log(failures === 0 ? '\nALL PASS' : `\n${failures} FAILURE(S)`);
process.exit(failures === 0 ? 0 : 1);
