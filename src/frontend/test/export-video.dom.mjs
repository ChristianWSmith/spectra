import { freshCache } from './copy-closure.mjs';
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
  'CustomEvent', 'Event', 'WebKitCSSMatrix', 'customElements', 'KeyboardEvent', 'MouseEvent', 'MutationObserver', 'Node',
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

const dir = freshCache('export-video');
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
svelteCompile(readFileSync('src/lib/components/SubTabs.svelte', 'utf8'), 'SubTabs.svelte', join(dir, 'sub-tabs.js'));
svelteCompile(readFileSync('src/lib/components/Popover.svelte', 'utf8'), 'Popover.svelte', join(dir, 'popover.js'));
svelteCompile(
  readFileSync('src/lib/components/InfoPopover.svelte', 'utf8')
    .replace("import Popover from './Popover.svelte';", `import Popover from '${abs(join(dir, 'popover.js'))}';`)
    .replace("from '../strings/index.js'", `from '${abs('src/lib/strings/index.js')}'`),
  'InfoPopover.svelte',
  join(dir, 'info-popover.js'),
);
// The export note reads the map's detail through the services; the harness answers it per case.
writeFileSync(
  join(dir, 'services-stub.js'),
  `export async function tileDetailNote(mapName, resolution) { return (globalThis.__noteFor || (() => ''))(mapName, resolution); }\n`,
);
const evSrc = readFileSync('src/lib/components/ExportVideoDialog.svelte', 'utf8')
  .replace("import { tileDetailNote } from '../services.js';", `import { tileDetailNote } from '${abs(join(dir, 'services-stub.js'))}';`)
  .replace("import Dialog from './Dialog.svelte';", `import Dialog from '${abs(join(dir, 'dialog.js'))}';`)
  .replace("import SoundBucketControl from './SoundBucketControl.svelte';", `import SoundBucketControl from '${abs(join(dir, 'sound-bucket.js'))}';`)
  .replace("import SubTabs from './SubTabs.svelte';", `import SubTabs from '${abs(join(dir, 'sub-tabs.js'))}';`)
  .replace("import InfoPopover from './InfoPopover.svelte';", `import InfoPopover from '${abs(join(dir, 'info-popover.js'))}';`)
  .replace("from '../replay/playercolor.js'", `from '${abs('src/lib/replay/playercolor.js')}'`)
  .replace("from '../strings/index.js'", `from '${abs('src/lib/strings/index.js')}'`)
  .replace("from '../replay/exportSettings.js'", `from '${abs('src/lib/replay/exportSettings.js')}'`)
  .replace("from '../replay/exportCapability.js'", `from '${abs('src/lib/replay/exportCapability.js')}'`)
  .replace("from '../fmt.js'", `from '${abs('src/lib/fmt.js')}'`);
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
  { number: -1, startTick: -300, freezeEndTick: -200, roundEndTick: -250 },
  { number: 1, startTick: 0, freezeEndTick: 100, roundEndTick: 900 },
  { number: 2, startTick: 1000, freezeEndTick: 1100, roundEndTick: 1900 },
  { number: 3, startTick: 2000, freezeEndTick: 2100, roundEndTick: 2900 },
  { number: 4, startTick: 3000, freezeEndTick: 3100, roundEndTick: 3900 },
];
const dlgButton = (label) => $('.ev-body button').find((b) => b.textContent.trim() === label);
// A sound row (the replay's SoundBucketControl) by bucket: its fader and its mute toggle.
const volFader = (b) => document.querySelector(b.startsWith("ev-") ? `#${b}` : `#ev-vol-${b}`);
const volMute = (b) => volFader(b)?.closest('.rp-vol-row')?.querySelector('button') ?? null;
const startBtn = () => dlgButton('Export');
// The Attenuation toggle buttons (the Settings row's markup): On = attenuated, Off = off.
const spatialBtn = (label) => $('[role=group][aria-label="Attenuation"] button').find((b) => b.textContent.trim() === label);
// The Skip freeze time toggle buttons (the same On/Off pair): On = skip, Off = play through freezes.
const skipBtn = (label) => $('[role=group][aria-label="Skip freeze time"] button').find((b) => b.textContent.trim() === label);
// The team visibility group: Show Both Teams, Hide <team> x2 (at most one hidden, stacked).
const visBtn = (label) => $('[role=group][aria-label="Team visibility"] button').find((b) => b.textContent.trim() === label);
const teamGroup = (name) => document.querySelector(`[role=group][aria-label="${name}"]`);
const closeBtn = () => document.querySelector('.ev-close');
const tabBtn = (label) => [...document.querySelectorAll('[role=tab]')].find((b) => b.textContent.trim() === label);
const panelOf = (label) => document.querySelector(`[role=tabpanel][aria-label="${label}"]`);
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
check('the button opens the popup after reading the remembered export choices', replaySrc.includes('onclick={openExport}') && /async function openExport\(\)[\s\S]*?exportOpen = true/.test(replaySrc));
check('the remembered choices are passed to the popup, and saved on Export', /remembered=\{exportRemembered\}/.test(replaySrc) && /onRemember=\{\(choice\) => setPref\(REPLAY_PREF\.exportSettings/.test(replaySrc));
check('the dialog mounts with the match rounds', /<ExportVideoDialog[\s\S]*?\{rounds\}/.test(replaySrc) && !/exportLoopTicks|exportSpanTicks/.test(replaySrc));
check('the sound rows are the shared SoundBucketControl (replay and dialog)', /<SoundBucketControl/.test(replaySrc) && /SoundBucketControl\.svelte/.test(readFileSync('src/lib/components/ExportVideoDialog.svelte', 'utf8')));
check('the Record clip recorder is gone from the view', !/startClip|toggleRecord|CLIP_MIMES|Record clip/.test(replaySrc));

// ---------------------------------------------------------------------------
console.log('B. opening with the match starts from the defaults and the whole match');
showDlg(ROUNDS);
await sleep();
check('dialog opens', isOpen() && !!panel());
check('panel labelled Export video', panel()?.getAttribute('aria-label') === 'Export video', panel()?.getAttribute('aria-label'));
check('fps defaults to 60', field('Frame rate')?.value === '60');
check('the frame rate offers 30, 60 and 90', (() => { const o = field('Frame rate')?.options; return !!o && [...o].map((x) => x.value).join(',') === '30,60,90'; })());
check('bitrate defaults to Standard', field('Bitrate')?.value === 'standard', field('Bitrate')?.value);
check('bitrate sits in Output, with the labels Low (half), Standard, High (double)', (() => { const sel = field('Bitrate'); const grp = sel?.closest('fieldset'); const o = sel ? [...sel.options].map((x) => `${x.value}:${x.textContent.trim()}`).join(',') : ''; return grp?.querySelector('legend')?.textContent === 'Output' && o === 'low:Low (half) · 6.2 Mbps,standard:Standard · 12.4 Mbps,high:High (double) · 24.9 Mbps'; })(), String(field('Bitrate')?.options && [...field('Bitrate').options].map((x) => `${x.value}:${x.textContent.trim()}`)));
check('the label Video quality is gone', !$('.ev-row').some((r) => r.textContent.includes('Video quality')) && !($('select').some((s) => s.getAttribute('aria-label') === 'Video quality')));
check('encoder quality defaults to Best', field('Encoder quality')?.value === 'best', field('Encoder quality')?.value);
check('encoder quality sits in Output, with two options Best and Faster', (() => { const sel = field('Encoder quality'); const grp = sel?.closest('fieldset'); const o = sel ? [...sel.options].map((x) => `${x.value}:${x.textContent.trim()}`).join(',') : ''; return grp?.querySelector('legend')?.textContent === 'Output' && o === 'best:Best,faster:Faster'; })(), String(field('Encoder quality')?.options && [...field('Encoder quality').options].map((x) => `${x.value}:${x.textContent.trim()}`)));
check('resolution defaults to FHD (fhd)', field('Resolution')?.value === 'fhd');
setSelect(field('Frame rate'), 90);
await sleep();
check('at 90 fps the bitrate labels follow the rate (FHD90: 9.3, 18.7, 37.3 Mbps)', (() => { const o = field('Bitrate')?.options; return !!o && [...o].map((x) => x.textContent.trim()).join('|') === 'Low (half) · 9.3 Mbps|Standard · 18.7 Mbps|High (double) · 37.3 Mbps'; })(), String(field('Bitrate')?.options && [...field('Bitrate').options].map((x) => x.textContent.trim())));
setSelect(field('Frame rate'), 60);
await sleep();
check('start round defaults to the first counted round', field('Start round')?.value === '1', field('Start round')?.value);
check('end round defaults to the last counted round', field('End round')?.value === '4', field('End round')?.value);
check('the round lists offer only the counted rounds 1..4', field('Start round')?.options.length === 4 && field('End round')?.options.length === 4);
check('skip freeze defaults off (the On/Off pair, Off pressed)', skipBtn('Off')?.getAttribute('aria-pressed') === 'true' && skipBtn('On')?.getAttribute('aria-pressed') === 'false' && !!$('.ev-row').find((r) => r.textContent.includes('Skip freeze time')) && !check1('Skip freeze time'));
check('player cards default on', check1('Player cards')?.checked === true);
check('score and feed default on', check1('Score and timer')?.checked === true && check1('Kill feed')?.checked === true);
check('chat and trails default off', check1('Chat')?.checked === false && check1('Player trails')?.checked === false);
check('the drop layers default off (the live drop layers default off)', ['Guns', 'Utility', 'Kits'].every((l) => check1(l)?.checked === false));
check('both teams are shown on the map by default (Show Both Teams pressed)', visBtn('Show Both Teams')?.getAttribute('aria-pressed') === 'true' && visBtn('Hide Counter')?.getAttribute('aria-pressed') === 'false' && visBtn('Hide Terror')?.getAttribute('aria-pressed') === 'false');
check('the team and player voice rows start at 80 and unmuted', volFader('ev-team-ct') && volFader('ev-team-ct').value === '80' && volFader('ev-player-111').value === '80' && volMute('ev-player-222')?.getAttribute('aria-pressed') === 'false');
check('footsteps start muted (replay default)', volMute('footsteps')?.getAttribute('aria-pressed') === 'true' && volMute('footsteps')?.classList.contains('warn'));
check('drops start muted (replay default)', volMute('drops')?.getAttribute('aria-pressed') === 'true');
check('voice fader shows 80', volFader('voice')?.value === '80', volFader('voice')?.value);
check('the camera choice is gone (the export always renders smart)', !$('.ev-row').some((r) => r.querySelector('span')?.textContent.trim() === 'Camera mode'));
check('the Cancel button is gone', dlgButton('Cancel') === undefined);
check('the cancel sentence is gone', !panel().textContent.includes('Choose what the export MP4 shows and plays.'));
check('the X button closes the dialog and is top right', !!closeBtn() && closeBtn().getAttribute('aria-label') === 'Close');
check('the Export button carries the export codicon', !!startBtn()?.querySelector('.codicon-export') && startBtn().textContent.trim() === 'Export');
check('the tabs are General, Video and Audio', ['General', 'Video', 'Audio'].every((l) => !!tabBtn(l)));
check('the player cards option sits in the on-screen layers group', check1('Player cards')?.closest('fieldset')?.querySelector('legend')?.textContent === 'On-screen layers');
check('the resolution offers the five choices in order', (() => { const o = field('Resolution')?.options; return !!o && [...o].map((x) => x.value).join(',') === 'sd,hd,fhd,qhd,uhd4k'; })());
check('the resolution labels are the owner labels', (() => { const o = [...(field('Resolution')?.options ?? [])].map((x) => x.textContent.trim()); return o.join('|') === 'SD (720x480)|HD (1280x720)|FHD (1920x1080)|QHD (2560x1440)|4K UHD (3840x2160)'; })());
check('the player cards option is the first on-screen layer (above score)', (() => { const grp = $('fieldset').find((f) => f.querySelector('legend')?.textContent === 'On-screen layers'); const first = grp?.querySelector('.ev-check span'); return first?.textContent.trim() === 'Player cards'; })());
check('the removed texts are gone from the popup', ['Rounds, first to last, both included.', 'Pre-round freeze time does not use up output frames.', 'Draws the team card columns, as theater mode shows them.', 'Hidden teams show on the map only while an enemy can see them.'].every((t) => !panel().textContent.includes(t)));
check('the Drops heading is gone from On-screen layers (the drop checkboxes stay)', !$('.ev-sublabel').some((p) => p.textContent.trim() === 'Drops') && ['Guns', 'Utility', 'Kits'].every((l) => !!check1(l)));
check('spatial audio reads Attenuation with On and Off toggles (the Settings markup)', !!spatialBtn('On') && !!spatialBtn('Off') && spatialBtn('On').getAttribute('aria-pressed') === 'true' && spatialBtn('Off').getAttribute('aria-pressed') === 'false' && !!$('.ev-row').find((r) => r.textContent.includes('Attenuation')));
check('the General tab has no Quality group: Interval and Playback only, and no quality control', (() => {
  const legends = [...panelOf('General').querySelectorAll('fieldset > legend')].map((l) => l.textContent.trim());
  return legends.join('|') === 'Interval|Playback|Notes' && !panel().textContent.includes('Quality') && !document.querySelector('[aria-label="Radar backdrop"]');
})());
const notesBtn = (text) => [...panelOf('General').querySelectorAll('[aria-label="Notes"] button')].find((b) => b.textContent.trim() === text);
check('notes are left out by default, with no duration choice', notesBtn('Leave out')?.getAttribute('aria-pressed') === 'true' && !field('Each note holds for'));
click(notesBtn('Show as callouts'));
await sleep();
check('show as callouts adds the duration choice: 3, 5, 8 and 12 s', [...(field('Each note holds for')?.options ?? [])].map((o) => o.textContent.trim()).join('|') === '3 s|5 s|8 s|12 s');
click(notesBtn('Leave out'));
await sleep();
check('player voice is split into a Counter list (alpha) and a Terror list (bravo), each under its team name', (() => {
  const ct = teamGroup('Counter');
  const t = teamGroup('Terror');
  return !!ct && !!t && !!ct.querySelector('#ev-player-111') && !ct.querySelector('#ev-player-222') && !!t.querySelector('#ev-player-222') && !t.querySelector('#ev-player-111') && [...ct.querySelectorAll('.ev-sublabel')].some((p) => p.textContent === 'Counter');
})());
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
setSelect(field('Frame rate'), 30);
setSelect(field('Resolution'), 'hd');
setSelect(field('Encoder quality'), 'faster');
setSelect(field('Start round'), 2);
setSelect(field('Playback speed'), 2);
click(skipBtn('Off'));
await sleep();
check('skip freeze shows Off pressed after the click', skipBtn('Off')?.getAttribute('aria-pressed') === 'true' && skipBtn('On')?.getAttribute('aria-pressed') === 'false');
setCheck(check1('Chat'), true);
setCheck(check1('Player trails'), true);
setCheck(check1('Player cards'), false);
setCheck(check1('Guns'), true);
setCheck(check1('Kits'), true);
click(visBtn('Hide Counter'));
await sleep();
check('hiding Counter swaps: Counter hidden, Terror shown (one hidden at a time)', visBtn('Hide Counter')?.getAttribute('aria-pressed') === 'true' && visBtn('Hide Terror')?.getAttribute('aria-pressed') === 'false' && visBtn('Show Both Teams')?.getAttribute('aria-pressed') === 'false');
click(visBtn('Hide Terror'));
setNum(volFader('voice'), 35);
click(volMute('guns'));
setNum(volFader('ev-team-ct'), 40);
click(volMute('ev-team-t'));
await sleep();
setNum(volFader('ev-player-111'), 50);
await sleep();
check('a team mute shows its member as muted before any own mute (the live card rule)', volMute('ev-team-t')?.getAttribute('aria-pressed') === 'true' && volMute('ev-player-222')?.getAttribute('aria-pressed') === 'true');
click(volMute('ev-player-222'));
click(spatialBtn('Off'));
await sleep();
click(startBtn());
await sleep();
const got = starts()[starts().length - 1];
check('Start called once', starts().length === before + 1, `count ${starts().length - before}`);
check('fps edit reaches the payload', got?.fps === 30, String(got?.fps));
check('resolution edit reaches the payload', got?.resolution === 'hd');
check('start round edit reaches the payload', got?.interval?.startRound === 2, String(got?.interval?.startRound));
check('end round stays the last round', got?.interval?.endRound === 4);
check('speed edit reaches the payload', got?.speed === 2);
check('skip freeze off reaches the payload', got?.skipFreeze === false);
check('player cards off reaches the payload', got?.playerCards === false);
check('overlay chat and trails reach the payload', got?.overlays?.chat === true && got?.overlays?.trails === true);
check('drop layers reach the payload', got?.overlays?.drops?.guns === true && got?.overlays?.drops?.kits === true && got?.overlays?.drops?.util === false);
check('a hidden team reaches the payload', got?.visibility?.teams?.t === false && got?.visibility?.teams?.ct === true);
check('team voice level 40 and player voice 50 reach the payload', got?.voice?.teams?.ct?.level === 0.4 && got?.voice?.players?.['111']?.level === 0.5);
check('team and player mutes reach the payload', got?.voice?.teams?.t?.muted === true && got?.voice?.players?.['222']?.muted === true);
check('no camera field in the payload', !('camera' in got));
check('voice volume 35 reaches the payload as 0.35', got?.volume?.voice === 0.35, String(got?.volume?.voice));
check('guns mute toggle reaches the payload', got?.muted?.guns === true);
check('spatial audio reaches the payload', got?.spatialAudio === 'off');
check('the Start payload carries bitrate standard by default', got?.bitrate === 'standard', String(got?.bitrate));
check('encoder quality edit reaches the payload as faster', got?.encoderQuality === 'faster', String(got?.encoderQuality));
check('the payload carries no quality key (the radar backdrop is fixed, not a setting)', !('quality' in got));
check('the dialog closes after Start', !isOpen());

// ---------------------------------------------------------------------------
console.log('E. invalid settings block Start and say why');
const n0 = starts().length;
showDlg(ROUNDS);
await sleep();
showDlg(ROUNDS);
await sleep();
setSelect(field('Start round'), 3);
setSelect(field('End round'), 2);
await sleep();
click(startBtn());
await sleep();
check('an end round before the start round blocks Export', starts().length === n0 && isOpen());
check('the order message names the rounds', panel().textContent.includes('Choose an end round that is not before the start round.'));
check('the error is shown above the tabs', !!panel().querySelector('[role=alert]'));
hideDlg();
await sleep();

// ---------------------------------------------------------------------------
console.log('F. each open starts from the defaults, not the previous edit');
showDlg(ROUNDS);
await sleep();
check('fps is back to 60 on reopen', field('Frame rate')?.value === '60');
check('start round is back to the first round', field('Start round')?.value === '1');
check('the voice fader is back to 80', volFader('voice')?.value === '80');
check('guns is unmuted again on reopen', volMute('guns')?.getAttribute('aria-pressed') === 'false');
check('the drop layers are back to off', check1('Guns')?.checked === false);
check('the hidden team is shown again (Show Both Teams pressed)', visBtn('Show Both Teams')?.getAttribute('aria-pressed') === 'true');
check('skip freeze is back off after a reopen', skipBtn('Off')?.getAttribute('aria-pressed') === 'true');

// ---------------------------------------------------------------------------
console.log('G. the X button and Escape close without starting');
const n1 = starts().length;
setSelect(field('Frame rate'), 60);
click(closeBtn());
await sleep();
check('the X button closes', !isOpen());
check('the X button does not start', starts().length === n1);
showDlg(ROUNDS);
await sleep();
key(panel(), 'Escape');
await sleep();
check('Escape closes', !isOpen());
check('Escape does not start', starts().length === n1);
showDlg(ROUNDS);
await sleep();
click(tabBtn('Audio'));
await sleep();
check('the Audio tab shows its panel', !panelOf('Audio').hidden && panelOf('Video').hidden);
click(tabBtn('General'));
await sleep();
check('the General tab shows its panel', !panelOf('General').hidden && panelOf('Audio').hidden);
click(closeBtn());
await sleep();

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
check('the default Start payload carries skipFreeze false', captured?.skipFreeze === false);
check('the default Start payload carries encoderQuality best', captured?.encoderQuality === 'best', String(captured?.encoderQuality));
showDlg(ROUNDS);
await sleep();
setSelect(field('Frame rate'), 30);
await sleep();
check('a later edit does not rewrite an earlier payload', captured.fps === 60);
click(closeBtn());
await sleep();

if (errors.length) failures += errors.length;
globalThis.__noteFor = (map, res) => (map === 'de_dust2' && res === 'uhd4k' ? 'qhd' : '');
const resSelect = () => [...document.querySelectorAll('select')].find((s) => [...s.options].some((o) => o.value === 'uhd4k'));
showDlg(ROUNDS);
await sleep(60);
check('J: no note at the default resolution', !document.querySelector('.ev-note') && resSelect()?.value === 'fhd', resSelect()?.value);
resSelect().value = 'uhd4k';
resSelect().dispatchEvent(new window.Event('change', { bubbles: true }));
await sleep(60);
const note = document.querySelector('.ev-note');
check('J: the note names the resolution the map is rendered in', (note?.textContent || '').includes('The map is rendered in QHD (2560x1440); it may look soft when zoomed in.'), note?.textContent || '');
check('J: the note says where to change it', (note?.textContent || '').includes('under CS2 data in Settings'));
resSelect().value = 'fhd';
resSelect().dispatchEvent(new window.Event('change', { bubbles: true }));
await sleep(60);
check('J: a coarser choice clears it', !document.querySelector('.ev-note'));

// ---------------------------------------------------------------------------
// K. the Video tab asks the web view what it can encode (exportCapability).
// A stub VideoEncoder answers from a rule over the config. No VideoEncoder and a
// check that throws are the two "unknown" cases, where nothing is disabled.
const encoderState = { rule: () => true, throws: false };
class StubVideoEncoder {
  static isConfigSupported(cfg) {
    if (encoderState.throws) return Promise.reject(new TypeError('stub check failed'));
    return Promise.resolve({ supported: encoderState.rule(cfg), config: cfg });
  }
}
const optOf = (sel, v) => [...sel.options].find((o) => o.value === String(v));
const hasNote = (t) => [...document.querySelectorAll('.ev-note')].some((p) => p.textContent === t);
const SIZE_LINE = "Greyed-out sizes are not supported by this PC's video encoder.";
const FPS_LINE = 'Greyed-out frame rates are not supported at this size.';
const NONE_LINE = "This PC's video encoder cannot export at any size.";
const exportBtn = () => dlgButton('Export');
const openVideoTab = async () => {
  click(tabBtn('Video'));
  await sleep(60);
};

globalThis.VideoEncoder = StubVideoEncoder;
encoderState.rule = (cfg) => cfg.width <= 1920;
hideDlg(); // the window from section J is still open: each opening asks the web view afresh
await sleep(20);
console.log('K1. sizes the web view cannot encode are greyed out, with the reason');
showDlg(ROUNDS);
await sleep(60);
await openVideoTab();
check('K1: QHD and 4K are disabled, FHD is not', optOf(resSelect(), 'qhd')?.disabled === true && optOf(resSelect(), 'uhd4k')?.disabled === true && optOf(resSelect(), 'fhd')?.disabled === false);
check('K1: the disabled sizes stay in the list', [...resSelect().options].map((o) => o.value).join(',') === 'sd,hd,fhd,qhd,uhd4k');
check('K1: the size line is shown', hasNote(SIZE_LINE));
check('K1: no frame rate is greyed at FHD, so no frame rate line', [30, 60, 90].every((f) => optOf(field('Frame rate'), f).disabled === false) && !hasNote(FPS_LINE));
check('K1: the window shows FHD 60 and Export is enabled', resSelect().value === 'fhd' && field('Frame rate').value === '60' && exportBtn().disabled === false);
hideDlg();
await sleep(20);

console.log('K2. a rate that fails at a size is greyed, the window shows the nearest rate, and the choice comes back');
encoderState.rule = (cfg) => cfg.width <= 3840 && (cfg.framerate <= 60 || cfg.width <= 1920);
showDlg(ROUNDS);
await sleep(60);
await openVideoTab();
setSelect(field('Frame rate'), 90);
await sleep(20);
setSelect(resSelect(), 'uhd4k');
await sleep(60);
check('K2: 90 fps is greyed out at 4K, 60 is not', optOf(field('Frame rate'), 90).disabled === true && optOf(field('Frame rate'), 60).disabled === false);
check('K2: the frame rate line is shown', hasNote(FPS_LINE));
check('K2: the window shows 60 fps, the nearest one that works', field('Frame rate').value === '60', field('Frame rate').value);
click(exportBtn());
const k2 = starts()[starts().length - 1];
check('K2: the Start payload carries 4K at 60 fps', k2.resolution === 'uhd4k' && k2.fps === 60, `${k2.resolution} ${k2.fps}`);
showDlg(ROUNDS);
await sleep(60);
await openVideoTab();
setSelect(field('Frame rate'), 90);
await sleep(20);
setSelect(resSelect(), 'fhd');
await sleep(60);
check('K2: back at FHD the chosen 90 fps shows again (the choice was not overwritten)', field('Frame rate').value === '90' && !hasNote(FPS_LINE), field('Frame rate').value);

console.log('K3. the chosen rate comes back on a web view that supports it');
encoderState.rule = () => true;
showDlg(ROUNDS);
await sleep(60);
await openVideoTab();
setSelect(resSelect(), 'uhd4k');
await sleep(60);
setSelect(field('Frame rate'), 90);
await sleep(60);
setSelect(field('Bitrate'), 'high');
await sleep(60);
check('K3: with everything supported, 4K shows 90 fps', field('Frame rate').value === '90', field('Frame rate').value);
check('K3: nothing is greyed out', !hasNote(SIZE_LINE) && !hasNote(FPS_LINE));
click(exportBtn());
const k3 = starts()[starts().length - 1];
check('K3: the payload carries 4K at 90 fps with the high bitrate', k3.resolution === 'uhd4k' && k3.fps === 90 && k3.bitrate === 'high', `${k3.resolution} ${k3.fps} ${k3.bitrate}`);
await sleep(20);

console.log('K4. nothing supported: Export is disabled and the window says so');
encoderState.rule = () => false;
showDlg(ROUNDS);
await sleep(60);
await openVideoTab();
check('K4: the one-line notice is shown', hasNote(NONE_LINE));
check('K4: Export is disabled', exportBtn().disabled === true);
const n4 = starts().length;
click(exportBtn());
check('K4: a click on the disabled Export does not start', starts().length === n4);
hideDlg();
await sleep(20);

console.log('K5. no VideoEncoder, or a check that throws: nothing is disabled');
for (const mode of ['none', 'throws']) {
  if (mode === 'none') delete globalThis.VideoEncoder;
  else {
    globalThis.VideoEncoder = StubVideoEncoder;
    encoderState.throws = true;
  }
  showDlg(ROUNDS);
  await sleep(60);
  await openVideoTab();
  check(`K5 ${mode}: every size and rate is enabled`, [...resSelect().options].every((o) => !o.disabled) && [...field('Frame rate').options].every((o) => !o.disabled));
  check(`K5 ${mode}: no greyed-out line, and Export is enabled`, !hasNote(SIZE_LINE) && !hasNote(FPS_LINE) && !hasNote(NONE_LINE) && exportBtn().disabled === false);
  const n5 = starts().length;
  click(exportBtn());
  check(`K5 ${mode}: Export starts with the choice as it is`, starts().length === n5 + 1 && starts()[starts().length - 1].resolution === 'fhd');
  encoderState.throws = false;
  globalThis.VideoEncoder = StubVideoEncoder;
  await sleep(20);
}
delete globalThis.VideoEncoder;

console.log(failures === 0 ? '\nALL PASS' : `\n${failures} FAILURE(S)`);
process.exit(failures === 0 ? 0 : 1);
