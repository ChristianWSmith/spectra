// jsdom driver for the replay's notes panel (src/lib/components/AnnotationSidebar.svelte) over its
// real store (notesstore.svelte.js) and the record service stub (test/stubs/bindings.mjs, the
// AnnotationService namespace). Checks: the list's order and states, select seeks and pauses, the
// resting note shows its full text, add / edit / cancel / delete, the nickname ask and retry, the
// draft kept across a remount, marks passed through an edit, and the change event refreshing the list.
// The replay's own wiring (the toggle, the resting marks, the scrubber markers) is pinned by
// replay.dom.mjs. jsdom is a declared devDependency; from frontend/ run:
//   node --conditions browser test/annotation-sidebar.dom.mjs
import { registerHooks } from 'node:module';
import { JSDOM } from 'jsdom';
import { compile, compileModule } from 'svelte/compiler';
import { readFileSync, writeFileSync, mkdirSync, rmSync } from 'node:fs';
import { join, dirname, resolve as resolvePath } from 'node:path';
import { pathToFileURL } from 'node:url';

const stub = (name) => pathToFileURL(join('test', 'stubs', name)).href;
registerHooks({
  resolve(specifier, context, nextResolve) {
    if (specifier === 'svelte' || specifier.startsWith('svelte/')) {
      return nextResolve(specifier, { ...context, conditions: ['browser', ...(context.conditions || [])] });
    }
    if (specifier === '@wailsio/runtime') return { url: stub('wails-runtime.mjs'), shortCircuit: true };
    if (specifier.includes('bindings/github.com')) return { url: stub('bindings.mjs'), shortCircuit: true };
    return nextResolve(specifier, context);
  },
});

const dom = new JSDOM('<!doctype html><html><body></body></html>', { pretendToBeVisual: true, url: 'http://localhost/' });
for (const k of [
  'window', 'document', 'navigator', 'HTMLElement', 'HTMLButtonElement', 'HTMLInputElement', 'HTMLTextAreaElement',
  'HTMLMediaElement', 'HTMLVideoElement', 'HTMLAnchorElement', 'SVGElement', 'Element', 'Node', 'Text', 'Comment',
  'DocumentFragment', 'getComputedStyle', 'requestAnimationFrame', 'cancelAnimationFrame', 'CustomEvent', 'Event',
  'customElements', 'KeyboardEvent', 'MouseEvent', 'MutationObserver', 'DOMParser',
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
globalThis.ResizeObserver = class { observe() {} unobserve() {} disconnect() {} };

const errors = [];
process.on('uncaughtException', (e) => {
  errors.push(e);
  console.error('UNCAUGHT: ' + (e && e.stack ? e.stack : e));
});
process.on('unhandledRejection', (e) => {
  errors.push(e);
  console.error('REJECTION: ' + (e && e.stack ? e.stack : e));
});

// The cache: every .svelte and .svelte.js the harness reaches under src/lib (and the harness) is
// compiled into one folder; relative imports of those are rewritten to the compiled copies, and
// relative imports of plain .js modules load straight from src (as their own file URLs).
const dir = join('.dom-cache', 'annotation-sidebar');
rmSync(dir, { recursive: true, force: true });
mkdirSync(dir, { recursive: true });
const built = new Map();
function outName(file) {
  return file.replace(/\\/g, '/').split('/').pop().replace(/\.svelte(\.js)?$/, '') + '.compiled.js';
}
function build(file) {
  if (built.has(file)) return built.get(file);
  const out = join(dir, outName(file));
  built.set(file, out);
  const src = readFileSync(file, 'utf8').replace(/from '(\.{1,2}\/[^']+)'/g, (m, spec) => {
    const target = resolvePath(dirname(file), spec);
    if (/\.svelte(\.js)?$/.test(target)) return `from '${pathToFileURL(build(target)).href}'`;
    return `from '${pathToFileURL(target).href}'`;
  });
  const code = file.endsWith('.svelte.js')
    ? compileModule(src, { filename: file, generate: 'client' }).js.code
    : compile(src, { filename: file, generate: 'client' }).js.code;
  writeFileSync(out, code);
  return out;
}
const harness = build(join('test', 'annotation-sidebar.harness.svelte'));
const bindings = await import('./stubs/bindings.mjs');
const { fire } = await import('./stubs/wails-runtime.mjs');
const { mount, unmount } = await import('svelte');
const { draftOf } = await import(pathToFileURL(resolvePath('src/lib/annotations/drafts.js')).href);
const { encodeMarks } = await import(pathToFileURL(resolvePath('src/lib/annotations/marks.js')).href);
const mod = await import(pathToFileURL(harness).href);

// The record service: one in-memory list, with the nickname gate the Go side enforces.
const ID1 = '0190a1b2-0000-7000-8000-000000000001';
const ID2 = '0190a1b2-0000-7000-8000-000000000002';
const ID3 = '0190a1b2-0000-7000-8000-000000000003';
const ID4 = '0190a1b2-0000-7000-8000-000000000004';
const CIRCLE = encodeMarks([{ id: '0190a1b2-0000-7000-8000-0000000000aa', kind: 'circle', layer: 'default', color: 'c1', center: [1, 2], radius: 5 }]);
let records = [];
// others: the other annotators' sets on the match (bundles imported from other installs), read-only.
let others = [];
let nickname = '';
let matchError = null;
bindings.handlers.GetMatchAnnotations = () => {
  if (matchError) throw new Error(matchError);
  return { document: null, records: records.map((r) => ({ ...r })), others: others.map((s) => ({ document: { ...s.document }, records: s.records.map((r) => ({ ...r })) })) };
};
bindings.handlers.DeleteOtherAnnotationDocument = (matchId, uuid) => {
  others = others.filter((s) => s.document.annotatorUuid !== uuid);
};
bindings.handlers.GetAnnotatorIdentity = () => ({ uuid: 'u', nickname });
bindings.handlers.SetAnnotatorNickname = (name) => {
  nickname = String(name).trim();
  return nickname;
};
bindings.handlers.SaveAnnotationRecord = (matchId, id, tick, commentary, marksJSON, images = [], audio = []) => {
  if (!nickname) throw new Error('nickname_required');
  const at = new Date().toISOString();
  const pics = images.map((sha256) => ({ sha256, mime: 'image/png', width: 8, height: 6 }));
  const voices = audio.map((sha256) => ({ sha256, mime: 'audio/wav', width: 0, height: 0 }));
  if (id) {
    records = records.map((r) => (r.id === id ? { ...r, tick, commentary, marks: marksJSON, images: pics, audio: voices } : r));
    return records.find((r) => r.id === id);
  }
  const rec = { id: `new-${records.length + 1}`, tick, commentary, marks: marksJSON, images: pics, audio: voices, createdAt: at, updatedAt: at };
  records = [...records, rec];
  return rec;
};
bindings.handlers.DeleteAnnotationRecord = (matchId, id) => {
  records = records.filter((r) => r.id !== id);
};
// The bundle write: the native dialog picks the path (empty = cancel); a refusal is the Go text.
let exportRefusal = null;
let picked = '/out/notes.spectra-annot';
bindings.DialogService.SaveFile = (name, exts) => {
  bindings.calls.push({ method: 'SaveFile', args: [name, exts] });
  return picked;
};
let importPicked = '';
let importPreview = null;
let importRefusal = null;
bindings.handlers.OpenBundle = () => importPicked;
bindings.handlers.PreviewBundleImport = (matchId, path) => {
  if (importRefusal) throw new Error(importRefusal);
  return importPreview ?? { matchHash: 'h', annotator: { uuid: 'u2', nickname: 'Bo' }, ownAnnotator: false, exportedAt: '2026-12-30T10:00:00Z', recordCount: 2, pictureCount: 0, voiceCount: 0, localUpdatedAt: null, decision: 'new' };
};
bindings.handlers.CommitBundleImport = () => null;
bindings.handlers.CancelBundleImport = () => null;
bindings.handlers.ExportBundle = (matchId, path) => {
  if (exportRefusal) throw new Error(exportRefusal);
  return undefined;
};

const sleep = (ms = 30) => new Promise((r) => setTimeout(r, ms));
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
const keydown = (el, init) => el.dispatchEvent(new dom.window.KeyboardEvent('keydown', { bubbles: true, cancelable: true, ...init }));
const setText = (el, text) => {
  el.value = text;
  el.dispatchEvent(new dom.window.Event('input', { bubbles: true }));
};
const rows = () => $('.note-item');
// cssRule(selector): the body of the first style.css rule whose selector list is exactly this one ('' when none).
const cssRule = (sel) => {
  const css = readFileSync(join(process.cwd(), 'public', 'style.css'), 'utf8');
  const esc = sel.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');
  const m = new RegExp('(^|\\}|\\*/)\\s*' + esc + '\\s*\\{([^}]*)\\}', 'm').exec(css);
  return m ? m[2] : '';
};
const buttonByText = (text) => $('button').find((b) => b.textContent.trim() === text);
// A toolbar button is named by its aria-label (the tool grid and the icon-only actions).
const toolByName = (name) => $('.draw-bar button').find((b) => b.getAttribute('aria-label') === name);
const callsOf = (method) => bindings.calls.filter((c) => c.method === method);
const flush = async () => {
  await sleep();
  await sleep();
};

async function mountPanel() {
  const target = document.createElement('div');
  document.body.appendChild(target);
  const app = mount(mod.default, { target });
  await flush();
  return { app, target };
}
async function unmountPanel({ app, target }) {
  unmount(app);
  target.remove();
  await flush();
}

const ROUND_TICK = (n) => 1500 + n;

console.log('A. states: loading, unidentified, error, empty');
{
  // the match cannot hold notes: the unidentified copy, Add disabled
  matchError = 'match_unidentified';
  const p = await mountPanel();
  check('unidentified copy shows', $('.note-amber')[0]?.textContent.includes('Re-parse it in the Library.'), $('.note-amber')[0]?.textContent);
  check('Add is disabled when the match cannot hold notes', buttonByText('Add note')?.disabled === true);
  await unmountPanel(p);
  matchError = 'boom';
  const q = await mountPanel();
  check('a load failure shows the load copy', $('.error')[0]?.textContent === "Couldn't load the notes.", $('.error')[0]?.textContent);
  await unmountPanel(q);
  matchError = null;
  records = [];
  const r = await mountPanel();
  check('empty copy when there are no notes', $('.notes-body')[0]?.textContent.includes('Pause on a moment and press Add note'));
  await unmountPanel(r);
}

console.log('B. list order, rows, marks-only rows');
nickname = 'Ann';
records = [
  { id: ID3, tick: 1800, commentary: 'third line\nsecond', marks: '[]', createdAt: '2026-12-30T10:02:00Z' },
  { id: ID1, tick: 1500, commentary: 'first', marks: CIRCLE, createdAt: '2026-12-30T10:00:00Z' },
  { id: ID2, tick: 1500, commentary: '', marks: CIRCLE, createdAt: '2026-12-30T10:01:00Z' },
];
const mounted = await mountPanel();
{
  const ids = rows().map((r) => r.dataset.noteId);
  check('rows in tick order, then creation', JSON.stringify(ids) === JSON.stringify([ID1, ID2, ID3]), JSON.stringify(ids));
  check('a row shows the moment in the replay copy', rows()[0].querySelector('.note-moment').textContent === 'Round 1 · 00:08', rows()[0].querySelector('.note-moment').textContent);
  check('a marks-only moment says so', rows()[1].querySelector('.note-preview').textContent === 'Marks only');
  check('a row shows its marks count', rows()[0].querySelector('.note-marks')?.textContent.trim() === '1');
  check('an unselected note shows its first line only', rows()[2].querySelector('.note-preview').textContent === 'third line');
  check('no row is active while the replay plays', $('.note-item.active').length === 0);
}

console.log('C. select seeks to the note and pauses');
{
  const before = globalThis.__calls.seeks.length;
  rows()[2].querySelector('.note-select').click();
  await flush();
  check('onSeek got the note tick', globalThis.__calls.seeks.at(-1) === 1800, String(globalThis.__calls.seeks.at(-1)));
  check('select called once', globalThis.__calls.seeks.length === before + 1);
}

console.log('D. the resting note shows its full text and is highlighted');
{
  globalThis.__ctl.frame = globalThis.__frameOf(1800);
  globalThis.__ctl.playing = false;
  await flush();
  const active = $('.note-item.active');
  check('one row is active', active.length === 1, String(active.length));
  check('the active row shows its full text', active[0]?.querySelector('.note-full')?.textContent === 'third line\nsecond', active[0]?.querySelector('.note-full')?.textContent);
  check('the active row is the resting note', active[0]?.dataset.noteId === ID3);
  globalThis.__ctl.frame = globalThis.__frameOf(1500);
  await flush();
  check('two notes on one moment both rest', $('.note-item.active').length === 2, String($('.note-item.active').length));
  globalThis.__ctl.playing = true;
  await flush();
  check('playing rests on nothing', $('.note-item.active').length === 0);
  globalThis.__ctl.playing = false;
  globalThis.__ctl.frame = globalThis.__frameOf(1900);
  await flush();
  check('a frame with no note rests on nothing', $('.note-item.active').length === 0);
}

console.log('E. add at a moment with no note: pauses, editor, save');
{
  const pausesBefore = globalThis.__calls.pauses;
  globalThis.__ctl.frame = globalThis.__frameOf(2100);
  await flush();
  buttonByText('Add note').click();
  await flush();
  check('add pauses the replay', globalThis.__calls.pauses === pausesBefore + 1);
  const ta = document.querySelector('.notes-editor textarea');
  check('the editor opens', !!ta);
  check('the editor names its moment', document.querySelector('.notes-moment')?.textContent.includes('Round 1 · 00:') || document.querySelector('.notes-moment')?.textContent.includes('Round 1'), document.querySelector('.notes-moment')?.textContent);
  setText(ta, 'Smoke\r\n\tcheck');
  await flush();
  buttonByText('Save').click();
  await flush();
  const saves = callsOf('SaveAnnotationRecord');
  const last = saves.at(-1)?.args;
  check('save sends the tick and CRLF and tab normalised', last?.[2] === 2100 && last?.[3] === 'Smoke\n check', JSON.stringify(last));
  check('a new note has no marks', last?.[4] === '[]', String(last?.[4]));
  check('the editor closes after save', !document.querySelector('.notes-editor'), document.querySelector('.notes-editor')?.outerHTML.slice(0, 300));
}

console.log('F. the moment already has a note: choice, then a second note');
{
  globalThis.__ctl.frame = globalThis.__frameOf(1500);
  await flush();
  buttonByText('Add note').click();
  await flush();
  check('the choice line shows', $('.notes-choice').length === 1);
  buttonByText('Add another note here').click();
  await flush();
  check('another note opens an editor', !!document.querySelector('.notes-editor textarea'));
  buttonByText('Cancel').click();
  await flush();
  check('cancel closes the editor', !document.querySelector('.notes-editor'));
  check('cancel clears the draft', draftOf(7) === null);
}

console.log('G. edit keeps marks, normalises the text, Ctrl+Enter saves');
{
  const editBtn = rows()[0].querySelector('[aria-label="Edit note"]');
  editBtn.click();
  await flush();
  const ta = document.querySelector('.notes-editor textarea');
  check('the editor holds the note text', ta?.value === 'first', ta?.value);
  setText(ta, 'first\tedited\r\nline');
  keydown(ta, { key: 'Enter', ctrlKey: true });
  await flush();
  const last = callsOf('SaveAnnotationRecord').at(-1)?.args;
  check('edit passes its id and tick', last?.[1] === ID1 && last?.[2] === 1500, JSON.stringify(last?.slice(0, 3)));
  check('edit normalises the text', last?.[3] === 'first edited\nline', JSON.stringify(last?.[3]));
  check('edit passes the marks through unchanged', last?.[4] === CIRCLE, String(last?.[4]));
}

console.log('H0. the editor stays on its own moment while the playhead moves');
{
  globalThis.__ctl.frame = globalThis.__frameOf(2600);
  await flush();
  buttonByText('Add note').click();
  await flush();
  const ta0 = document.querySelector('.notes-editor textarea');
  setText(ta0, 'bound text');
  const moment0 = document.querySelector('.notes-moment').textContent;
  globalThis.__ctl.frame = globalThis.__frameOf(1700);
  await flush();
  check('moving the playhead keeps the text', document.querySelector('.notes-editor textarea')?.value === 'bound text');
  check('moving the playhead keeps the moment it names', document.querySelector('.notes-moment').textContent === moment0, document.querySelector('.notes-moment').textContent);
  buttonByText('Save').click();
  await flush();
  const saved = callsOf('SaveAnnotationRecord').at(-1)?.args;
  check('the save uses the editor moment, not the playhead', saved?.[2] === 2600 && saved?.[3] === 'bound text', JSON.stringify(saved?.slice(2, 4)));
}

console.log('H. escape cancels the editor');
{
  rows()[1].querySelector('[aria-label="Edit note"]').click();
  await flush();
  keydown(document.querySelector('.notes-editor textarea'), { key: 'Escape' });
  await flush();
  check('escape closes', !document.querySelector('.notes-editor'));
}

let live = null;
console.log('I. the draft survives a remount');
{
  globalThis.__ctl.frame = globalThis.__frameOf(2300);
  await flush();
  buttonByText('Add note').click();
  await flush();
  setText(document.querySelector('.notes-editor textarea'), 'kept text');
  await flush();
  await unmountPanel(mounted);
  const again = await mountPanel();
  check('the draft comes back', document.querySelector('.notes-editor textarea')?.value === 'kept text', document.querySelector('.notes-editor textarea')?.value);
  buttonByText('Cancel').click();
  await flush();
  live = again;
}

console.log('J. delete asks first, then deletes');
{
  rows()[0].querySelector('[aria-label="Delete note"]').click();
  await flush();
  const dialog = $('.dlg-panel')[0];
  check('the confirm dialog opens', !!dialog);
  const delBefore = callsOf('DeleteAnnotationRecord').length;
  buttonByText('Cancel')?.click();
  await flush();
  check('cancel deletes nothing', callsOf('DeleteAnnotationRecord').length === delBefore);
  rows()[0].querySelector('[aria-label="Delete note"]').click();
  await flush();
  buttonByText('Delete').click();
  await flush();
  check('confirm deletes that note', callsOf('DeleteAnnotationRecord').at(-1)?.args[1] === ID1);
  check('the row leaves the list', !$('.note-item').some((r) => r.dataset.noteId === ID1));
}

console.log('K. the change event refreshes the list');
{
  const n = callsOf('GetMatchAnnotations').length;
  records = [...records, { id: ID1, tick: 1600, commentary: 'added elsewhere', marks: '[]', createdAt: '2026-12-30T10:09:00Z' }];
  fire('spectra:annotations-changed', { matchIds: [9] });
  await flush();
  check('another match does not refresh', callsOf('GetMatchAnnotations').length === n);
  fire('spectra:annotations-changed', { matchIds: [7] });
  await flush();
  check('this match refreshes', callsOf('GetMatchAnnotations').length === n + 1);
  check('the new row shows', $('.note-item').some((r) => r.textContent.includes('added elsewhere')));
}

console.log('L. nickname asked once, stored, the save retried');
{
  nickname = '';
  globalThis.__ctl.frame = globalThis.__frameOf(2400);
  await flush();
  buttonByText('Add note').click();
  await flush();
  setText(document.querySelector('.notes-editor textarea'), 'needs a name');
  buttonByText('Save').click();
  await flush();
  check('the nickname ask shows', document.body.textContent.includes('Your nickname signs the notes you write.'));
  const input = document.querySelector('.notes-editor input[type=text]');
  setText(input, 'Ann');
  buttonByText('Use this nickname').click();
  await flush();
  check('the nickname is stored', callsOf('SetAnnotatorNickname').at(-1)?.args[0] === 'Ann');
  check('the save is retried and the editor closes', !document.querySelector('.notes-editor') && records.some((r) => r.commentary === 'needs a name'));
}

console.log('M. an empty nickname is refused inline');
{
  nickname = '';
  globalThis.__ctl.frame = globalThis.__frameOf(2500);
  await flush();
  buttonByText('Add note').click();
  await flush();
  setText(document.querySelector('.notes-editor textarea'), 'another');
  buttonByText('Save').click();
  await flush();
  setText(document.querySelector('.notes-editor input[type=text]'), '   ');
  buttonByText('Use this nickname').click();
  await flush();
  check('an empty nickname is refused inline', $('.notes-editor [role=alert]')[0]?.textContent === 'Enter a nickname.', $('.notes-editor [role=alert]')[0]?.textContent);
  buttonByText('Cancel').click();
  await flush();
}

console.log('N1. a note between two frames rests on the frame it lands on; Add sees it there');
{
  records = [...records, { id: ID4, tick: 1850, commentary: 'between', marks: '[]', createdAt: '2026-12-30T10:20:00Z' }];
  fire('spectra:annotations-changed', { matchIds: [7] });
  await flush();
  globalThis.__ctl.frame = globalThis.__frameOf(1800);
  await flush();
  check('not on the frame before it', !$('.note-item.active').some((r) => r.dataset.noteId === ID4));
  globalThis.__ctl.frame = globalThis.__frameOf(1850);
  await flush();
  check('rests on the frame at or after 1850', $('.note-item.active').some((r) => r.dataset.noteId === ID4));
  buttonByText('Add note').click();
  await flush();
  check('Add on that frame offers the existing note', !!$('.notes-choice')[0]);
  buttonByText('Edit note').click();
  await flush();
  check('Edit note opens the note between the frames', document.querySelector('.notes-editor textarea')?.value === 'between', document.querySelector('.notes-editor textarea')?.value);
  buttonByText('Cancel').click();
  await flush();
}

console.log('N2. Edit is disabled while an editor is open; Add is too');
{
  globalThis.__ctl.frame = globalThis.__frameOf(2000);
  await flush();
  buttonByText('Add note').click();
  await flush();
  const edits = $('[aria-label="Edit note"]');
  check('the row Edit buttons are disabled while editing', edits.length > 0 && edits.every((b) => b.disabled), String(edits.length));
  check('Add stays disabled while editing', buttonByText('Add note').disabled === true);
  buttonByText('Cancel').click();
  await flush();
  check('Edit is enabled again once the editor closes', $('[aria-label="Edit note"]').every((b) => !b.disabled));
}

console.log('N3. a save held open locks the editor; the save clears its draft when it lands');
{
  nickname = 'Ann';
  const baseSave = bindings.handlers.SaveAnnotationRecord;
  let release = null;
  bindings.handlers.SaveAnnotationRecord = (...args) =>
    new Promise((resolve) => {
      release = () => resolve(baseSave(...args));
    });
  globalThis.__ctl.frame = globalThis.__frameOf(2200);
  await flush();
  buttonByText('Add note').click();
  await flush();
  setText(document.querySelector('.notes-editor textarea'), 'held text');
  buttonByText('Save').click();
  await flush();
  const ta = document.querySelector('.notes-editor textarea');
  check('the textarea is locked while saving', ta?.disabled === true);
  check('Cancel is locked while saving', buttonByText('Cancel')?.disabled === true);
  keydown(ta, { key: 'Escape' });
  await flush();
  check('Escape does not drop the text while saving', !!document.querySelector('.notes-editor') && document.querySelector('.notes-editor textarea').value === 'held text');
  check('the draft is marked saving', draftOf(7)?.saving === true);
  release();
  await flush();
  check('the editor closes when the save lands', !document.querySelector('.notes-editor'));
  check('the draft is gone once saved', draftOf(7) === null);
  check('the saved note is in the list', records.some((r) => r.commentary === 'held text'));
  bindings.handlers.SaveAnnotationRecord = baseSave;
}

console.log('N4. unmount during a save, then remount: the saved text is not offered again');
{
  const baseSave = bindings.handlers.SaveAnnotationRecord;
  let release = null;
  bindings.handlers.SaveAnnotationRecord = (...args) =>
    new Promise((resolve) => {
      release = () => resolve(baseSave(...args));
    });
  globalThis.__ctl.frame = globalThis.__frameOf(2300);
  await flush();
  buttonByText('Add note').click();
  await flush();
  setText(document.querySelector('.notes-editor textarea'), 'mid save');
  buttonByText('Save').click();
  await flush();
  await unmountPanel(live);
  live = null;
  const again = await mountPanel();
  live = again;
  const restored = document.querySelector('.notes-editor textarea');
  check('a remount during the save shows the text locked', restored?.value === 'mid save' && restored.disabled === true, restored?.value);
  release();
  await flush();
  check('after the save lands the remounted panel shows no editor', !document.querySelector('.notes-editor'));
  check('the saved text is not offered again', draftOf(7) === null && records.filter((r) => r.commentary === 'mid save').length === 1);
  bindings.handlers.SaveAnnotationRecord = baseSave;
}

console.log('N5. unmount during a save that fails: the draft comes back, unlocked');
{
  const baseSave = bindings.handlers.SaveAnnotationRecord;
  let fail = null;
  bindings.handlers.SaveAnnotationRecord = () =>
    new Promise((_, reject) => {
      fail = () => reject(new Error('the writer is busy'));
    });
  globalThis.__ctl.frame = globalThis.__frameOf(2700);
  await flush();
  buttonByText('Add note').click();
  await flush();
  setText(document.querySelector('.notes-editor textarea'), 'keep me');
  buttonByText('Save').click();
  await flush();
  await unmountPanel(live);
  live = null;
  fail();
  await flush();
  const again = await mountPanel();
  live = again;
  const back = document.querySelector('.notes-editor textarea');
  check('a failed save keeps the draft on remount', back?.value === 'keep me');
  check('the remounted draft is unlocked', back?.disabled === false);
  buttonByText('Cancel').click();
  await flush();
  bindings.handlers.SaveAnnotationRecord = baseSave;
}

console.log('N6. nickname errors read as our sentences, never the store text');
{
  const baseNick = bindings.handlers.SetAnnotatorNickname;
  nickname = '';
  globalThis.__ctl.frame = globalThis.__frameOf(2900);
  await flush();
  buttonByText('Add note').click();
  await flush();
  setText(document.querySelector('.notes-editor textarea'), 'nick test');
  buttonByText('Save').click();
  await flush();
  setText(document.querySelector('.notes-editor input[type=text]'), 'Ann');
  bindings.handlers.SetAnnotatorNickname = () => {
    throw new Error('couldn\'t save the nickname: write /home/x/prefs: permission denied');
  };
  buttonByText('Use this nickname').click();
  await flush();
  const shown = $('.notes-editor [role=alert]')[0]?.textContent ?? '';
  check('a storage failure shows our plain sentence', shown === "Couldn't save the nickname.", shown);
  check('the internal error text is not shown', !document.body.textContent.includes('permission denied'));
  bindings.handlers.SetAnnotatorNickname = () => {
    throw new Error('A nickname cannot contain control characters.');
  };
  buttonByText('Use this nickname').click();
  await flush();
  const ctl = $('.notes-editor [role=alert]')[0]?.textContent ?? '';
  check('a control-character refusal reads as our sentence', ctl === "A nickname can't contain control characters.", ctl);
  bindings.handlers.SetAnnotatorNickname = baseNick;
  buttonByText('Cancel').click();
  await flush();
}

console.log('O. images: add, paste, refuse, limit, remove, save lock, draft, edit, resting, large view');
{
  if (live) await unmountPanel(live);
  live = null;
  const realFetch = globalThis.fetch;
  const uploads = [];
  let hold = null;
  // A picture's hash is its content in hex, padded to 64 digits: the same content is the same hash.
  // "SVG" content is refused as the server does.
  const digest = (d) => Buffer.from('PNG-' + d).toString('hex').padEnd(64, '0').slice(0, 64);
  globalThis.fetch = async (url, init) => {
    if (!String(url).startsWith('/api/annotation-media/')) return realFetch(url, init);
    uploads.push(init.body);
    if (hold) await hold;
    const text = await new Response(init.body).text();
    if (text.startsWith('SVG')) return new Response('image_unsupported\n', { status: 422 });
    return new Response(JSON.stringify({ sha256: Buffer.from(text).toString('hex').padEnd(64, '0').slice(0, 64), mime: 'image/png', width: 8, height: 6 }), { status: 201 });
  };
  const file = (name) => new Blob([`PNG-${name}`], { type: 'image/png' });
  const pickFiles = (files) => {
    const input = document.querySelector('.notes-editor input[type=file]');
    Object.defineProperty(input, 'files', { value: files, configurable: true });
    input.dispatchEvent(new dom.window.Event('change', { bubbles: true }));
  };
  const paste = (blob) => {
    const ev = new dom.window.Event('paste', { bubbles: true, cancelable: true });
    Object.defineProperty(ev, 'clipboardData', { value: { items: [{ kind: 'file', type: blob.type, getAsFile: () => blob }] } });
    document.querySelector('.notes-editor textarea').dispatchEvent(ev);
  };
  const thumbs = () => $('.note-thumb-edit img');
  const alertText = () => $('.notes-editor [role=alert]')[0]?.textContent ?? '';

  records = [];
  nickname = 'Ann';
  globalThis.__ctl.playing = false;
  globalThis.__ctl.frame = globalThis.__frameOf(2900);
  let p = await mountPanel();
  buttonByText('Add note').click();
  await flush();
  pickFiles([file('1')]);
  await flush();
  check('a picked image shows as a thumbnail', thumbs().length === 1);
  check('its alt text names its place', thumbs()[0]?.alt === 'Image 1 of 1', thumbs()[0]?.alt);
  paste(file('2'));
  await flush();
  check('a pasted image joins the list', thumbs().length === 2 && thumbs()[1].alt === 'Image 2 of 2');
  pickFiles([new Blob(['SVG'], { type: 'image/svg+xml' })]);
  await flush();
  check('a refused image says why and adds nothing', thumbs().length === 2 && alertText() === 'Only PNG, JPEG and WebP images can be added.', alertText());
  pickFiles([file('3'), file('4')]);
  await flush();
  check('four images fill the note', thumbs().length === 4);
  check('Add image stays on with four images', buttonByText('Add image').disabled === false);
  paste(file('5'));
  await flush();
  check('a fifth image is accepted: a note has no image limit', thumbs().length === 5 && alertText() === '', String(thumbs().length));
  $('.note-thumb-x')[4].click();
  await flush();
  check('remove drops the image just added', thumbs().length === 4);
  $('.note-thumb-x')[0].click();
  await flush();
  check('remove drops that image', thumbs().length === 3);

  let release;
  hold = new Promise((r) => (release = r));
  pickFiles([file('6')]);
  await flush();
  check('Save is locked while an image is added', buttonByText('Save').disabled === true && buttonByText('Adding image…') !== undefined);
  release();
  hold = null;
  await flush();
  check('Save unlocks when the image is in', buttonByText('Save').disabled === false);

  await unmountPanel(p);
  p = await mountPanel();
  check('the draft keeps its images on remount', thumbs().length === 4, String(thumbs().length));
  buttonByText('Save').click();
  await flush();
  const sent = callsOf('SaveAnnotationRecord').at(-1)?.args ?? [];
  check('save sends the images in order', JSON.stringify(sent[5]) === JSON.stringify([digest('2'), digest('3'), digest('4'), digest('6')]), JSON.stringify(sent[5]));
  const row = rows()[0];
  check('the list row counts its images', row?.querySelector('.note-images')?.textContent.trim() === '4', row?.querySelector('.note-images')?.textContent);
  check('a resting note shows its images', $('.note-pictures .note-thumb img').length === 4);

  row.querySelector('button[aria-label="Edit note"]').click();
  await flush();
  check('edit opens with the note\'s images', thumbs().length === 4);
  buttonByText('Save').click();
  await flush();
  const resent = callsOf('SaveAnnotationRecord').at(-1)?.args ?? [];
  check('an edit keeps the images unless removed', JSON.stringify(resent[5]) === JSON.stringify([digest('2'), digest('3'), digest('4'), digest('6')]), JSON.stringify(resent[5]));

  row.querySelector('button[aria-label="Edit note"]').click();
  await flush();
  $('.note-thumb-x')[3].click();
  await flush();
  buttonByText('Save').click();
  await flush();
  const trimmed = callsOf('SaveAnnotationRecord').at(-1)?.args ?? [];
  check('an edit that removes an image sends the rest', JSON.stringify(trimmed[5]) === JSON.stringify([digest('2'), digest('3'), digest('4')]), JSON.stringify(trimmed[5]));

  $('.note-pictures .note-thumb')[1].click();
  await flush();
  check('a click opens the image large, on its own', $('.preview-overlay .note-lightbox-img').length === 1 && $('.preview-overlay .preview-close').length === 1);
  check('the large view names the image', $('.preview-overlay .note-lightbox-img')[0]?.alt === 'Image 2 of 3', $('.preview-overlay .note-lightbox-img')[0]?.alt);
  $('.note-item button[aria-label="Edit note"]')[0].click();
  await flush();
  $('.note-pictures .note-thumb')[0].click();
  await flush();
  keydown(document.querySelector('.preview-overlay'), { key: 'Escape' });
  await flush();
  check('Escape closes the large view only', $('.preview-overlay').length === 0 && document.querySelector('.notes-editor') !== null);
  check('the list stays after Escape', rows().length === 1);
  buttonByText('Cancel').click();
  await flush();

  globalThis.fetch = realFetch;
  await unmountPanel(p);
}

console.log('P. a note of 30 images: add in one go, save, reload in order, remove one in the middle');
{
  if (live) await unmountPanel(live);
  live = null;
  const realFetch = globalThis.fetch;
  const digestOf = (d) => Buffer.from('PNG-' + d).toString('hex').padEnd(64, '0').slice(0, 64);
  globalThis.fetch = async (url, init) => {
    if (!String(url).startsWith('/api/annotation-media/')) return realFetch(url, init);
    const text = await new Response(init.body).text();
    return new Response(JSON.stringify({ sha256: Buffer.from(text).toString('hex').padEnd(64, '0').slice(0, 64), mime: 'image/png', width: 8, height: 6 }), { status: 201 });
  };
  // Names p1 … p29, and p1 again as the thirtieth: the same picture twice is kept twice.
  const names = [...Array.from({ length: 29 }, (_, i) => `p${i + 1}`), 'p1'];
  const expected = names.map(digestOf);
  records = [];
  nickname = 'Ann';
  globalThis.__ctl.playing = false;
  globalThis.__ctl.frame = globalThis.__frameOf(2900);
  let p = await mountPanel();
  buttonByText('Add note').click();
  await flush();
  const input = document.querySelector('.notes-editor input[type=file]');
  Object.defineProperty(input, 'files', { value: names.map((n) => new Blob(['PNG-' + n], { type: 'image/png' })), configurable: true });
  input.dispatchEvent(new dom.window.Event('change', { bubbles: true }));
  await sleep(600);
  const thumbsNow = () => $('.note-thumb-edit img');
  check('thirty images are in the editor', thumbsNow().length === 30, String(thumbsNow().length));
  check('the last one is named as thirtieth', thumbsNow()[29]?.alt === 'Image 30 of 30', thumbsNow()[29]?.alt);
  check('thumbnails load lazily with their size reserved', thumbsNow()[0]?.getAttribute('loading') === 'lazy' && thumbsNow()[0]?.getAttribute('width') === '8');
  buttonByText('Save').click();
  await sleep(100);
  const sent = callsOf('SaveAnnotationRecord').at(-1)?.args ?? [];
  check('save sends all thirty in order, the duplicate kept', JSON.stringify(sent[5]) === JSON.stringify(expected), String(sent[5]?.length));
  await unmountPanel(p);
  p = await mountPanel();
  await sleep(100);
  const reloaded = () => $('.note-pictures img').map((i) => i.getAttribute('src'));
  check('a reload shows thirty pictures in order', reloaded().length === 30 && JSON.stringify(reloaded()) === JSON.stringify(expected.map((h) => '/api/annotation-media/' + h)), String(reloaded().length));
  rows()[0].querySelector('button[aria-label="Edit note"]').click();
  await flush();
  check('edit opens with all thirty', thumbsNow().length === 30);
  $('.note-thumb-x')[14].click();
  await flush();
  check('removing the one in the middle leaves twenty-nine', thumbsNow().length === 29);
  buttonByText('Save').click();
  await sleep(100);
  const after = callsOf('SaveAnnotationRecord').at(-1)?.args ?? [];
  const without = expected.filter((_, i) => i !== 14);
  check('the save keeps the rest in order', JSON.stringify(after[5]) === JSON.stringify(without), String(after[5]?.length));
  globalThis.fetch = realFetch;
  await unmountPanel(p);
}

console.log('Q. draw mode: the Draw button, the toolbar, marks in the draft, undo, colour, save, leaving');
{
  const world = (x, y) => ({ id: 'default', x, y });
  globalThis.__world = world;
  const qp = await mountPanel();
  const draw = globalThis.__draw;
  globalThis.__ctl.playing = false;
  globalThis.__ctl.frame = globalThis.__frameOf(1200);
  await flush();
  buttonByText('Add note').click();
  await flush();
  const drawBtn = () => buttonByText('Draw on the map');
  check('Draw is offered in the open editor', !!drawBtn() && !drawBtn().disabled, String(drawBtn()?.disabled));
  drawBtn().click();
  await flush();
  check('Draw turns the mode on', draw.on === true && !!document.querySelector('.draw-bar'));
  check('the toolbar names its tools', !!toolByName('Number') && !!toolByName('Letter') && !!toolByName('Circle') && !!buttonByText('Delete mark'));
  check('the tool grid has eight square tools, and no curves', $('.draw-grid button').length === 8 && !toolByName('Curved line') && !toolByName('Curved arrow'));
  check('the icon-only actions are named', !!toolByName('Undo') && !!toolByName('Redo') && !!toolByName('Clear marks'));
  check('the selected swatch is marked by a check, not only its colour', !!document.querySelector('.swatch.selected .codicon-check') && document.querySelectorAll('.swatch').length === 6);
  toolByName('Line').click();
  await flush();
  check('a tool is pressed', toolByName('Line').getAttribute('aria-pressed') === 'true');
  draw.down(10, 10);
  draw.move(50, 20);
  draw.up(50, 20);
  await flush();
  check('a drag makes one mark in the draft', draw.marks.length === 1 && draw.marks[0].kind === 'line', String(draw.marks.length));
  check('the mark takes the colour in use (c1)', draw.marks[0]?.color === 'c1');
  check('undo is offered after a mark', !toolByName('Undo').disabled);
  toolByName('Undo').click();
  await flush();
  check('undo takes the mark out of the draft', draw.marks.length === 0);
  toolByName('Redo').click();
  await flush();
  check('redo puts it back', draw.marks.length === 1);
  document.querySelector('button[aria-label="Red"]').click();
  await flush();
  toolByName('Circle').click();
  draw.down(100, 100);
  draw.move(110, 100);
  draw.up(110, 100);
  await flush();
  check('a second mark takes the swatch picked (c5)', draw.marks.length === 2 && draw.marks[1].color === 'c5' && draw.marks[1].kind === 'circle');
  draw.down(20, 20);
  check('a tap that does not drag makes no mark', draw.marks.length === 2 && draw.preview === null);
  toolByName('Number').click();
  draw.down(200, 200);
  await flush();
  check('a number label takes the next unused number', draw.marks[2]?.kind === 'label' && draw.marks[2]?.text === '1');
  buttonByText('Delete mark').click();
  draw.down(50, 20);
  await flush();
  check('delete removes the mark under the pointer', draw.marks.length === 2 && !draw.marks.some((m) => m.kind === 'line'), String(draw.marks.length));
  buttonByText('Save').click();
  await flush();
  const saved = callsOf('SaveAnnotationRecord').at(-1)?.args ?? [];
  check('Save writes the marks with the text', JSON.parse(saved[4] || '[]').length === 2, String(saved[4]));
  check('the mode ends when the draft is saved', draw.on === false && !document.querySelector('.draw-bar'));
  await unmountPanel(qp);
}

console.log('Q2. draw mode: Escape leaves the mode and keeps the editor; play and moving off the moment leave it too');
{
  const qp = await mountPanel();
  const draw = globalThis.__draw;
  globalThis.__ctl.frame = globalThis.__frameOf(1400);
  await flush();
  buttonByText('Add note').click();
  await flush();
  buttonByText('Draw on the map').click();
  await flush();
  check('draw mode is on', draw.on === true);
  keydown(document.querySelector('.notes-editor textarea'), { key: 'Escape' });
  await flush();
  check('Escape leaves draw mode', draw.on === false);
  check('Escape in draw mode keeps the editor open', !!document.querySelector('.notes-editor textarea'));
  buttonByText('Draw on the map').click();
  await flush();
  globalThis.__ctl.playing = true;
  await flush();
  check('play leaves draw mode', draw.on === false && !document.querySelector('.draw-bar'));
  globalThis.__ctl.playing = false;
  await flush();
  buttonByText('Draw on the map').click();
  await flush();
  check('draw mode comes back on the moment', draw.on === true);
  globalThis.__ctl.frame = globalThis.__frameOf(1500);
  await flush();
  check('moving off the draft moment leaves draw mode', draw.on === false);
  check('the draft is kept when draw mode leaves', !!document.querySelector('.notes-editor textarea'));
  buttonByText('Cancel').click();
  await flush();
  check('cancel discards the draft marks', draw.marks.length === 0 && draw.draft === null);
  await unmountPanel(qp);
}

console.log('Q3. draw mode: Draw while playing pauses, seeks to the moment and enters; a note takes many marks; a save ends draw mode');
{
  globalThis.__world = (x, y) => ({ id: 'default', x, y });
  const qp = await mountPanel();
  const draw = globalThis.__draw;
  globalThis.__ctl.frame = globalThis.__frameOf(1400);
  await flush();
  buttonByText('Add note').click();
  await flush();
  globalThis.__ctl.frame = globalThis.__frameOf(1700);
  globalThis.__ctl.playing = true;
  await flush();
  check('Draw is enabled while playing', !buttonByText('Draw on the map')?.disabled);
  buttonByText('Draw on the map').click();
  await flush();
  check('Draw while playing pauses', globalThis.__ctl.playing === false);
  check('Draw while playing seeks back to the note moment and enters draw mode', globalThis.__ctl.frame === globalThis.__frameOf(1400) && draw.on === true, String(globalThis.__ctl.frame));
  toolByName('Number').click();
  for (let i = 0; i < 55; i++) draw.down(300 + i, 300);
  await flush();
  check('a note takes any number of marks', draw.marks.length === 55, String(draw.marks.length));
  buttonByText('Save').click();
  await flush();
  check('save ends draw mode', draw.on === false && !document.querySelector('.draw-bar'));
  await unmountPanel(qp);
}


console.log('I. import a notes file into the loaded match: preview, confirm, refusal writes nothing');
{
  records = [];
  importPicked = '/in/notes.spectra-annot';
  const mounted = await mountPanel();
  const loadedId = callsOf('GetMatchAnnotations').at(-1)?.args[0];
  check('Import is enabled with the match loaded', buttonByText('Import')?.disabled === false);

  click(buttonByText('Import'));
  await flush();
  check('the file is previewed for the loaded match', callsOf('PreviewBundleImport').at(-1)?.args[0] === loadedId, JSON.stringify(callsOf('PreviewBundleImport').at(-1)?.args));
  check('the preview names the annotator and the counts', $('.notes-import p')[0]?.textContent.includes('From Bo'), $('.notes-import p')[0]?.textContent);
  check('a new file offers Import', $('.notes-import button').some((b) => b.textContent.trim() === 'Import'));

  const commitsBefore = callsOf('CommitBundleImport').length;
  click($('.notes-import button').find((b) => b.textContent.trim() === 'Import'));
  await flush();
  check('confirm commits to the loaded match', callsOf('CommitBundleImport').at(-1)?.args[0] === loadedId && callsOf('CommitBundleImport').length === commitsBefore + 1);
  check('a finished import says so', $('[role="status"]').some((el) => el.textContent === 'Notes imported.'));
  check('the preview closes after the import', $('.notes-import').length === 0);

  importPreview = { matchHash: 'h', annotator: { uuid: 'u2', nickname: 'Bo' }, ownAnnotator: false, exportedAt: '2026-12-30T10:00:00Z', recordCount: 1, pictureCount: 0, voiceCount: 0, localUpdatedAt: '2026-12-31T10:00:00Z', decision: 'older' };
  click(buttonByText('Import'));
  await flush();
  check('an older file is shown and refused: no Import to confirm', $('.notes-import').length === 1 && !$('.notes-import button').some((b) => b.textContent.trim() === 'Import'));
  click($('.notes-import button').find((b) => b.textContent.trim() === 'Close'));
  await flush();
  importPreview = null;

  importRefusal = 'bundle_other_match';
  const refusedBefore = callsOf('CommitBundleImport').length;
  click(buttonByText('Import'));
  await flush();
  check('a file of another match is refused in plain words', $('[role="alert"]').some((el) => el.textContent === 'These notes belong to another match. Nothing was imported.'), $('[role="alert"]').map((el) => el.textContent).join(' | '));
  check('a refused file writes nothing', callsOf('CommitBundleImport').length === refusedBefore && $('.notes-import').length === 0);
  importRefusal = null;
  await unmountPanel(mounted);
  records = [];
}

console.log('L. the editor stacks: text, drawing, add buttons, attachments, then Cancel and Save');
{
  records = [];
  nickname = 'Ann';
  const laid = await mountPanel();
  click(buttonByText('Add note'));
  await flush();
  const ed = document.querySelector('.notes-editor');
  const before = (a, b) => !!a && !!b && (a.compareDocumentPosition(b) & Node.DOCUMENT_POSITION_FOLLOWING) !== 0;
  const text = ed?.querySelector('textarea');
  const drawBtn = ed?.querySelector('.draw-open .draw-toggle');
  const addRow = ed?.querySelector('.notes-editor-add');
  const foot = ed?.querySelector('.notes-editor-foot');
  check('the drawing start/stop button is full width inside the drawing section', !!drawBtn && drawBtn.closest('.draw-open') !== null);
  check('the order is text, drawing, add buttons, footer', before(text, drawBtn) && before(drawBtn, addRow) && before(addRow, foot));
  check('the add row holds the image and voice buttons', !!addRow && addRow.textContent.includes('Add image') && addRow.textContent.includes('Voice note'));
  check('the footer holds Cancel and Save, each with a codicon', foot?.querySelector('.codicon-close') && foot?.querySelector('.codicon-check') && [...foot.querySelectorAll('button')].map((b) => b.textContent.trim()).join('|') === 'Cancel|Save', foot?.textContent);
  check('the drawing tools are hidden until the drawing section is opened', !ed?.querySelector('.draw-bar'));
  click(drawBtn);
  await flush();
  check('the drawing tools show below the drawing button', !!ed?.querySelector('.draw-bar') && before(drawBtn, ed.querySelector('.draw-bar')));
  check('the drawing tools sit above the add buttons', before(ed.querySelector('.draw-bar'), addRow));
  click(buttonByText('Cancel') ?? ed.querySelector('.notes-editor-foot button'));
  await flush();
  await unmountPanel(laid);
  records = [];
}

console.log('S. a save that fails shows its sentence and the raw text; Save stays usable');
{
  records = [];
  nickname = 'Ann';
  const base = bindings.handlers.SaveAnnotationRecord;
  bindings.handlers.SaveAnnotationRecord = () => { throw new Error('boom: disk full'); };
  const failing = await mountPanel();
  click(buttonByText('Add note'));
  await flush();
  click($('.notes-editor-foot button').find((b) => b.textContent.trim() === 'Save'));
  await flush();
  check('a failed save says so in plain words', $('[role="alert"]').some((el) => el.textContent === "Couldn't save the note."), $('[role="alert"]').map((el) => el.textContent).join(' | '));
  check('the raw error text is shown in small print', $('.note-error-detail')[0]?.textContent === 'boom: disk full');
  check('Save is usable again after the failure', $('.notes-editor-foot button').find((b) => b.textContent.trim() === 'Save')?.disabled === false);
  bindings.handlers.SaveAnnotationRecord = base;
  await unmountPanel(failing);
  records = [];
}

console.log('X. export the notes to one bundle');
{
  records = [];
  const none = await mountPanel();
  const off = buttonByText('Export notes');
  check('export is disabled with no notes', off?.disabled === true);
  check('export sits in the foot of the panel, which lays it out to the bottom right', !!off?.closest('.notes-foot') && /justify-content:\s*flex-end/.test(cssRule('.notes-foot')));
  check('export is outlined like Import and Add note (btn small, not ghost)', !!off && off.classList.contains('btn') && off.classList.contains('small') && !off.classList.contains('ghost'), off?.className);
  await unmountPanel(none);

  records = [{ id: ID1, tick: 1500, commentary: 'first', marks: CIRCLE, images: [], createdAt: '2026-12-30T10:00:00Z', updatedAt: '2026-12-30T10:00:00Z' }];
  const some = await mountPanel();
  check('export is enabled with notes', buttonByText('Export notes')?.disabled === false);
  const before = callsOf('ExportBundle').length;
  click(buttonByText('Export notes'));
  await flush();
  const asked = callsOf('SaveFile').at(-1);
  check('export asks for a file with the bundle extension', asked && asked.args[1].join(',') === 'spectra-annot', JSON.stringify(asked));
  check('export writes to the picked path', callsOf('ExportBundle').at(-1)?.args[1] === '/out/notes.spectra-annot');
  check('a finished export says so', $('[role="status"]').some((el) => el.textContent === 'Notes exported.'));

  picked = '';
  click(buttonByText('Export notes'));
  await flush();
  check('a cancelled dialog writes nothing', callsOf('ExportBundle').length === before + 1);
  picked = '/out/notes.spectra-annot';

  exportRefusal = 'boom';
  click(buttonByText('Export notes'));
  await flush();
  check('a failed export shows its sentence', $('[role="alert"]').some((el) => el.textContent === "Couldn't export the notes."));
  exportRefusal = null;
  await unmountPanel(some);
  records = [];
}

console.log('Y. another annotator\'s notes: read only, labelled, one set removed');
{
  nickname = 'Ann';
  const at = '2026-12-30T10:00:00Z';
  records = [{ id: ID1, tick: 1500, commentary: 'mine', marks: '[]', createdAt: at }];
  // Two bundles from two installs that share the nickname Bea: two sets, two heads.
  others = [
    { document: { annotatorUuid: 'uuid-bea', annotatorNickname: 'Bea', matchLabel: 'm', createdAt: at, updatedAt: at },
      records: [{ id: ID2, tick: 1600, commentary: 'theirs', marks: CIRCLE, images: [], createdAt: at, updatedAt: at }] },
    { document: { annotatorUuid: 'uuid-bea-2', annotatorNickname: 'Bea', matchLabel: 'm', createdAt: at, updatedAt: at },
      records: [{ id: ID3, tick: 1700, commentary: 'second Bea', marks: '[]', images: [], createdAt: at, updatedAt: at }] },
  ];
  const p = await mountPanel();
  const row = (id) => $('.note-item').find((r) => r.dataset.noteId === id);
  check('their row is labelled with the nickname', row(ID2)?.textContent.includes('From Bea'), row(ID2)?.textContent);
  check('their row has no edit or delete', !row(ID2)?.querySelector('[aria-label="Edit note"]') && !row(ID2)?.querySelector('[aria-label="Delete note"]'));
  check('our row keeps edit and delete', !!row(ID1)?.querySelector('[aria-label="Edit note"]') && !!row(ID1)?.querySelector('[aria-label="Delete note"]'));
  check('all annotators are in one tick order', $('.note-item').map((r) => r.dataset.noteId).join() === [ID1, ID2, ID3].join());
  check('two sets with one nickname are two heads', $('.notes-other').length === 2);
  check('the head names the nickname as read only', $('.notes-other')[0]?.textContent.includes('Notes from Bea (read only)'));
  const seeksBefore = globalThis.__calls.seeks.length;
  click(row(ID2).querySelector('.note-select'));
  await flush();
  check('a note of theirs still seeks', globalThis.__calls.seeks.at(-1) === 1600 && globalThis.__calls.seeks.length === seeksBefore + 1);
  $('.notes-other')[1].querySelector('[aria-label="Delete these notes"]').click();
  await flush();
  check('the set delete asks first', !!$('.dlg-panel')[0]);
  buttonByText('Delete these notes')?.click();
  await flush();
  check('the set delete names its own annotator only', callsOf('DeleteOtherAnnotationDocument').at(-1)?.args[1] === 'uuid-bea-2');
  check('the other set stays', !!row(ID2) && !row(ID3));
  check('our note stays', !!row(ID1));
  await unmountPanel(p);
  others = [];
  records = [];
}

console.log('V. voice notes: record, stop, discard, play, read-only playback, device loss');
{
  // The recorder's calls: a start names the device, the status is polled while it runs, stop stores a
  // note (its sha and whether the device was lost), discard drops the take.
  const VOICE = 'a'.repeat(64);
  const VOICE2 = 'b'.repeat(64);
  let started = 0;
  let statusReply = { recording: false, elapsedMs: 0, level: 0, error: '' };
  let stopReply = { sha256: VOICE, mime: 'audio/wav', lost: false, seconds: 7 };
  let startError = null;
  let startReply = { device: 'Mic', fellBack: false };
  bindings.handlers.StartVoiceNote = () => {
    if (startError) throw new Error(startError);
    started += 1;
    return startReply;
  };
  bindings.handlers.Status = () => statusReply;
  bindings.handlers.StopVoiceNote = () => stopReply;
  bindings.handlers.DiscardRecording = () => {};
  nickname = 'Ann';
  records = [];
  const p = await mountPanel();
  const voiceBtn = () => $('.notes-editor button').find((b) => b.getAttribute('aria-label') === 'Voice note');
  const stopBtn = () => $('.voice-rec button').find((b) => b.getAttribute('aria-label') === 'Stop recording');
  const discardBtn = () => $('.voice-rec button').find((b) => b.getAttribute('aria-label') === 'Discard recording');
  buttonByText('Add note').click();
  await flush();
  check('the editor has a voice note button', !!voiceBtn());
  check('no recording row before a voice note starts', !$('.voice-rec')[0]);
  click(voiceBtn());
  await flush();
  check('a voice note starts one recording', started === 1 && callsOf('StartVoiceNote').length === 1);
  statusReply = { recording: true, elapsedMs: 65000, level: 0.5, error: '' };
  await sleep(250);
  check('the recording row shows the clock', $('.voice-rec')[0]?.textContent.includes('1:05'), $('.voice-rec')[0]?.textContent);
  check('the recording row has a level meter', !!$('.voice-rec [role="meter"]')[0]);
  check('Stop and Discard are offered while recording', !!stopBtn() && !!discardBtn());
  check('the voice note button is off while recording', voiceBtn()?.disabled === true);
  check('Save is locked while recording', buttonByText('Save')?.disabled === true);
  statusReply = { recording: true, elapsedMs: 70000, level: 0.2, error: 'Microphone disconnected. Press Stop to keep what was recorded.' };
  await sleep(250);
  check('a lost device shows its message while recording', $('.notes-editor .error')[0]?.textContent.includes('Microphone disconnected'));
  statusReply = { recording: true, elapsedMs: 70000, level: 0.2, error: '' };
  click(stopBtn());
  await flush();
  check('Stop stores the note in the editor', $('.voice-clip').length === 1);
  check('Stop calls the service once', callsOf('StopVoiceNote').length === 1);
  check('the recording row goes away after Stop', !$('.voice-rec')[0]);
  check('an ordinary stop says nothing lost', !$('[role="status"]').some((n) => n.textContent.includes('The part recorded before that is kept.')));
  check('the note has its play button', !!$('.voice-clip [aria-label="Play voice note"]')[0]);
  check('the editor clip shows its length before it plays', $('.voice-clip-time')[0]?.textContent === '00:00 / 00:07', $('.voice-clip-time')[0]?.textContent);
  click(voiceBtn());
  await flush();
  check('a second voice note records again', started === 2);
  statusReply = { recording: true, elapsedMs: 900, level: 0.1, error: '' };
  stopReply = { sha256: VOICE2, mime: 'audio/wav', lost: true };
  await sleep(250);
  click(stopBtn());
  await flush();
  check('a lost take is kept and the editor says so', $('.voice-clip').length === 2 && $('[role="status"]').some((n) => n.textContent.includes('The part recorded before that is kept.')));
  stopReply = { sha256: VOICE, mime: 'audio/wav', lost: false };
  click(voiceBtn());
  await flush();
  statusReply = { recording: true, elapsedMs: 1000, level: 0.1, error: '' };
  await sleep(250);
  click(discardBtn());
  await flush();
  check('Discard drops the take and releases the device', callsOf('DiscardRecording').length >= 1 && !$('.voice-rec')[0]);
  check('a discard keeps the stored notes', $('.voice-clip').length === 2);
  statusReply = { recording: false, elapsedMs: 0, level: 0, error: '' };
  startError = 'recording is not available';
  click(voiceBtn());
  await flush();
  check('a platform without recording says so', $('.notes-editor .error').some((n) => n.textContent === 'Recording is not available on this computer.'));
  startError = null;
  setText($('.notes-editor textarea')[0], 'with sound');
  await flush();
  buttonByText('Save')?.click();
  await flush();
  const saved = callsOf('SaveAnnotationRecord').at(-1);
  check('the save carries the voice notes in order', saved?.args[6]?.join() === [VOICE, VOICE2].join(), String(saved?.args[6]));
  check('the saved note lists its voice notes', !!$('.note-item')[0]?.querySelector('.note-voices'));
  check('a note with only a voice note is kept', rows().length === 1);
  const playBtn = $('.note-item .note-voices-play button')[0];
  check('a resting note shows its play button', !!playBtn);
  click(playBtn);
  await flush();
  await sleep(60);
  check('a failed playback is said beside the list', $('.error').some((n) => n.textContent === "Couldn't play that voice note."));
  await unmountPanel(p);

  // Another annotator's voice note: read only, playable, no edit or delete.
  others = [{ document: { annotatorUuid: 'uuid-cal', annotatorNickname: 'Cal', matchLabel: '', createdAt: new Date().toISOString(), updatedAt: new Date().toISOString() },
    records: [{ id: ID4, tick: 2100, commentary: 'theirs', marks: '[]', images: [], audio: [{ sha256: VOICE2, mime: 'audio/wav', width: 0, height: 0 }], createdAt: new Date().toISOString(), updatedAt: new Date().toISOString() }] }];
  records = [];
  const q = await mountPanel();
  const theirs = $('.note-item').find((r) => r.dataset.noteId === ID4);
  check('their voice note has a play button', !!theirs?.querySelector('.note-voices-play button'));
  check('their voice note has no edit or delete', !theirs?.querySelector('[aria-label="Edit note"]') && !theirs?.querySelector('[aria-label="Delete note"]'));
  await unmountPanel(q);
  others = [];
  bindings.handlers.StartVoiceNote = () => { started += 1; return startReply; };
}

console.log('P. a selected note: pictures, then voice clips (length, attribution, progress); the actions stay put');
{
  const PIC = 'd'.repeat(64);
  const CLIP = 'e'.repeat(64);
  const before = (a, b) => !!a && !!b && (a.compareDocumentPosition(b) & Node.DOCUMENT_POSITION_FOLLOWING) !== 0;
  // A fake WebAudio context and byte fetch: the clock is the test's own, set by hand.
  const realCtx = globalThis.AudioContext;
  const realFetch = globalThis.fetch;
  const fake = { ctx: null, starts: [] };
  globalThis.fetch = async () => ({ ok: true, arrayBuffer: async () => new ArrayBuffer(8) });
  globalThis.AudioContext = class {
    constructor() {
      this.currentTime = 0;
      this.state = 'running';
      this.destination = {};
      fake.ctx = this;
    }
    async decodeAudioData() {
      return { duration: 7 };
    }
    createBufferSource() {
      return { buffer: null, onended: null, connect() {}, start(when, offset) { fake.starts.push(offset); }, stop() {} };
    }
  };
  records = [{ id: ID1, tick: 1500, commentary: 'first line\nsecond line', marks: CIRCLE, images: [{ sha256: PIC, mime: 'image/png', width: 10, height: 10 }],
    audio: [{ sha256: CLIP, mime: 'audio/wav', width: 0, height: 0, seconds: 7 }], createdAt: '2026-12-30T10:00:00Z', updatedAt: '2026-12-30T10:00:00Z' }];
  nickname = 'Ann';
  const p = await mountPanel();
  globalThis.__ctl.frame = globalThis.__frameOf(1500);
  globalThis.__ctl.playing = false;
  await flush();
  const row = rows()[0];
  check('the note is selected', row.classList.contains('active'));
  const select = row.querySelector('.note-select');
  check('the counts sit inside the text, on a line under it', !!select?.querySelector('.note-counts .note-marks') && !!select?.querySelector('.note-counts .note-images') && !!select?.querySelector('.note-counts .note-voices'));
  check('the pictures come before the voice clips', before(row.querySelector('.note-pictures'), row.querySelector('.voice-clips')));
  check('the voice clips are below the text', before(select, row.querySelector('.voice-clips')));
  const clip = row.querySelector('.voice-clip');
  check('a clip shows 00:00 / 00:07 before it plays', clip?.querySelector('.voice-clip-time').textContent === '00:00 / 00:07', clip?.textContent);
  check('a clip is attributed to the nickname', clip?.querySelector('.voice-clip-by').textContent === 'Ann');
  const actions = row.querySelector('.note-actions');
  check('the actions are beside the text, not inside it', !!actions && actions.parentElement === row);
  const buttons = [...actions.querySelectorAll('button')];
  check('edit and trash sit side by side, trash last', buttons.length === 2 && buttons[0].getAttribute('aria-label') === 'Edit note' && buttons[1].getAttribute('aria-label') === 'Delete note');
  check('trash is the danger colour', buttons[1].classList.contains('danger'));
  click(clip.querySelector('.voice-clip-play'));
  await flush();
  await sleep(60);
  check('a played clip shows pause', row.querySelector('.voice-clip-play').getAttribute('aria-label') === 'Pause voice note');
  fake.ctx.currentTime = 1;
  await sleep(320);
  check('progress reads 00:01 / 00:07 one second in', row.querySelector('.voice-clip-time').textContent === '00:01 / 00:07', row.querySelector('.voice-clip-time').textContent);
  fake.ctx.currentTime = 3;
  await sleep(320);
  check('progress advances while the clip plays', row.querySelector('.voice-clip-time').textContent === '00:03 / 00:07');
  click(row.querySelector('.voice-clip-play'));
  await flush();
  check('pause stops the clock where it is', row.querySelector('.voice-clip-time').textContent === '00:03 / 00:07');
  check('a paused clip shows play', row.querySelector('.voice-clip-play').getAttribute('aria-label') === 'Play voice note');
  fake.ctx.currentTime = 6;
  await sleep(320);
  check('a paused clip does not advance', row.querySelector('.voice-clip-time').textContent === '00:03 / 00:07');
  await unmountPanel(p);

  // The same clips in the editor: the remove control is in the clip row, and a new clip shows its length.
  globalThis.AudioContext = realCtx;
  globalThis.fetch = realFetch;
  records = [];
}

console.log('L2. the note editor: Add image / Voice note and Cancel / Save share two equal columns');
{
  records = [];
  nickname = 'Ann';
  const laid = await mountPanel();
  click(buttonByText('Add note'));
  await flush();
  const addRow = document.querySelector('.notes-editor .notes-editor-add');
  const foot = document.querySelector('.notes-editor .notes-editor-foot');
  check('the add row and the footer are the same two-column grid', !!addRow && !!foot && addRow.classList.contains('notes-pair') && foot.classList.contains('notes-pair'));
  check('the add row holds two buttons, Add image and Voice note', addRow.querySelectorAll('.btn').length === 2 && addRow.textContent.includes('Add image') && addRow.textContent.includes('Voice note'));
  check('the footer holds two buttons, Cancel and Save, and no spacer', foot.querySelectorAll('button').length === 2 && foot.querySelector('.spacer') === null);
  check('the grid gives both rows two equal columns', cssRule('.notes-pair').includes('grid-template-columns: minmax(0, 1fr) minmax(0, 1fr)'));
  click(foot.querySelector('button'));
  await flush();
  await unmountPanel(laid);
  records = [];
}

console.log('L3. layout rules of a note row (by class: no CSS engine here)');
{
  const note = cssRule('.note-item');
  check('a note row is two columns: the text, then the actions (which stay put when selected)', /grid-template-columns:\s*minmax\(0,\s*1fr\)\s*auto/.test(note));
  const preview = cssRule('.note-preview');
  check('an unselected note shows one line, cut with an ellipsis', /white-space:\s*nowrap/.test(preview) && /overflow:\s*hidden/.test(preview) && /text-overflow:\s*ellipsis/.test(preview));
  check('the trash button uses the danger colour token', /color:\s*var\(--danger\)/.test(cssRule('.btn.danger')));
}

if (live) await unmountPanel(live);

if (errors.length) failures += errors.length;
console.log(failures === 0 ? '\nALL PASS' : `\n${failures} FAILURE(S)`);
process.exit(failures === 0 ? 0 : 1);
