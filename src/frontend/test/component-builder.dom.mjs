import { freshCache } from './copy-closure.mjs';
import './compile-worker-node.mjs';
// jsdom driver for the Component builder (views/ComponentBuilder.svelte) —
// the component AUTHORING surface, run against the real view, the real
// save gate (componentruntime/savegate.js → compile.js), the real
// ComponentFrame boundary and the shared service stubs (no Wails backend).
//   A. mount shape: the header and its help target, the three panels;
//   B. the list: the built-in first (chip, read-only), then yours; an empty
//      "Yours" says so; a failed list read shows its error with Try again;
//   C. a built-in is edited in place (owner ruling 43): Save stores an
//      override by its id, a refused edit keeps Save off, Restore to default
//      deletes the override and loads the shipped source;
//   C3. use as my view: one placement per surface, Reset removes it;
//   D. save gating: a refused source shows its line and keeps Save off;
//      the save path refuses the same source before any write happens;
//      a checked source saves, and the saved name is loaded;
//   E. error display: a refused source's line; a preview that fails while
//      it runs shows its failure inside the preview's own frame;
//   F. delete: every delete asks through the ConfirmDialog — cancel, Escape
//      and a backdrop click send nothing; a confirmed refused delete shows its
//      reason in the page's error slot (dismissible); a confirmed delete that
//      succeeds clears the editor;
//   G. viewstate round-trip: the open component survives a remount.
//
// Run (from frontend/):  node test/component-builder.dom.mjs
// jsdom is a declared devDependency (a plain `npm ci` provides it).
import { registerHooks } from 'node:module';
import { JSDOM } from 'jsdom';
import { compile, compileModule } from 'svelte/compiler';
import { readFileSync, writeFileSync, mkdirSync } from 'node:fs';
import { dirname, join, resolve } from 'node:path';
import { pathToFileURL } from 'node:url';
import { installEsmDirHook } from './esm-dir-hook.mjs';
import { reachesSvelte } from './bundle-reach.mjs';
import { aliasHelpers } from './helpers-alias.mjs';

installEsmDirHook();

const stub = (name) => pathToFileURL(join('test', 'stubs', name)).href;
// svelte resolves to its CLIENT build (the browser condition), the same
// instance the runtime compiler loads (component-frame.dom.mjs shape).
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

const dom = new JSDOM('<!doctype html><html><body></body></html>', {
  pretendToBeVisual: true,
  url: 'http://localhost/',
});
for (const k of [
  'window', 'document', 'navigator', 'HTMLElement', 'HTMLInputElement', 'HTMLSelectElement',
  'HTMLTextAreaElement', 'HTMLButtonElement', 'HTMLMediaElement', 'HTMLVideoElement', 'HTMLAnchorElement',
  'SVGElement', 'Element', 'Node', 'Text', 'Comment',
  'DocumentFragment', 'getComputedStyle', 'requestAnimationFrame', 'cancelAnimationFrame',
  'CustomEvent', 'Event', 'WebKitCSSMatrix', 'customElements', 'KeyboardEvent', 'MouseEvent', 'MutationObserver', 'localStorage',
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

const escaped = [];
// An escaped error is printed at once: the handler would otherwise end the run
// silently with exit 0 (the silent-exit-0 failure mode the sweep gates on).
process.on('uncaughtException', (e) => { escaped.push('uncaught: ' + (e && e.message)); console.log('  FAIL UNCAUGHT ' + String(e && (e.stack || e.message || e))); });
process.on('unhandledRejection', (e) => { escaped.push('rejection: ' + (e && e.message)); console.log('  FAIL UNCAUGHT rejection ' + String(e && (e.stack || e.message || e))); });

// --- bundling -----------------------------------------------------------------
// Every .svelte the view reaches is compiled into the cache dir; every .js
// stays where it is (imported by absolute URL), so the plain modules
// (services, the save gate, the registries) are the real ones.
const cacheDir = freshCache('component-builder');
mkdirSync(cacheDir, { recursive: true });
const compiled = new Map(); // absolute .svelte path -> bundle path
let seq = 0;
function bundle(absPath) {
  if (compiled.has(absPath)) return compiled.get(absPath);
  const out = join(cacheDir, `${String(++seq).padStart(2, '0')}-${absPath.split('/').pop()}.js`);
  compiled.set(absPath, out);
  const src = aliasHelpers(readFileSync(absPath, 'utf8'), absPath).replace(/(from |import\()'(\.{1,2}\/[^']+)'/g, (whole, lead, rel) => {
    const target = resolve(dirname(absPath), rel);
    if (target.endsWith('.svelte.js')) return `${lead}'${pathToFileURL(bundle(target)).href}'`;
    if (target.endsWith('.svelte')) return `${lead}'${pathToFileURL(bundle(target)).href}'`;
    // A .js module that imports a .svelte file (the builtin panel registry) is
    // bundled too; every other .js stays where it is.
    // A .js that reaches a .svelte through its own imports (resolve.js → builtins/panels.js)
    // is rewritten like its importer; every other .js stays where it is.
    if (target.endsWith('.js') && reachesSvelte(target)) {
      return `${lead}'${pathToFileURL(bundle(target)).href}'`;
    }
    return `${lead}'${pathToFileURL(target).href}'`;
  });
  if (absPath.endsWith('.svelte')) writeFileSync(out, compile(src, { filename: absPath, generate: 'client' }).js.code);
  else if (/\.svelte\.js$/.test(absPath)) writeFileSync(out, compileModule(src, { filename: absPath, generate: 'client' }).js.code);
  else writeFileSync(out, src);
  return out;
}
const viewBundle = bundle(resolve('src/lib/views/ComponentBuilder.svelte'));

const { mount, unmount, flushSync } = await import('svelte');
const bindings = await import('./stubs/bindings.mjs');
const services = await import(pathToFileURL(bundle(resolve('src/lib/services.js'))).href);
const S = await import(pathToFileURL(resolve('src/lib/strings/index.js')).href);
const { builtinShippedSource } = await import(pathToFileURL(resolve('src/lib/componentbuiltins.js')).href);
const { formatComponentSource } = await import(pathToFileURL(resolve('src/lib/format/format.js')).href);
const View = (await import(pathToFileURL(viewBundle).href)).default;

// --- the scripted backend -----------------------------------------------------
let COMPONENTS = [];
const saveCalls = [];
const deleteCalls = [];
bindings.handlers.ListComponents = () => COMPONENTS.map((c) => ({ ...c }));
bindings.handlers.ListMatches = () => [];
bindings.handlers.ListPlayers = () => [];
bindings.handlers.ListMaps = () => [];
bindings.handlers.SaveComponent = (original, name, source) => {
  saveCalls.push({ original, name, source });
  const saved = { name, source };
  COMPONENTS = COMPONENTS.filter((c) => c.name !== original && c.name !== name).concat(saved);
  return { ...saved };
};
bindings.handlers.DeleteComponent = (name) => {
  deleteCalls.push(name);
  return null;
};

// Edited builtins and the surfaces' placements (owner ruling 43, C5f).
let OVERRIDES = [];
let PLACEMENTS = {};
const overrideCalls = [];
const overrideDeleteCalls = [];
const setCalls = [];
const resetCalls = [];
const PLACEHOLDER_ID = 'match-overview';
bindings.handlers.ListBuiltinOverrides = () => OVERRIDES.map((o) => ({ ...o }));
bindings.handlers.SaveBuiltinOverride = (id, source) => {
  overrideCalls.push({ id, source });
  OVERRIDES = OVERRIDES.filter((o) => o.id !== id).concat({ id, source });
  return { id, source };
};
bindings.handlers.DeleteBuiltinOverride = (id) => {
  overrideDeleteCalls.push(id);
  OVERRIDES = OVERRIDES.filter((o) => o.id !== id);
  return null;
};
bindings.handlers.ListPlacements = (surface) => (PLACEMENTS[surface] || []).map((r) => ({ ...r }));
bindings.handlers.SetPlacements = (surface, rows) => {
  setCalls.push({ surface, rows });
  PLACEMENTS[surface] = rows.map((r) => ({ ...r }));
  return null;
};
bindings.handlers.ResetPlacements = (surface) => {
  resetCalls.push(surface);
  delete PLACEMENTS[surface];
  return null;
};

// Already in the form the save writes (the save formats it: a blank line after </script>, a final newline).
const OK_EDIT_SOURCE = `<script>
  let { spectra } = $props();
</script>

<p class="edit-ok">EDITED BUILTIN</p>
`;
const OK_SOURCE = `<script>
  let { spectra } = $props();
</script>
<p class="mine-ok">ok</p>`;
const BROKEN_SOURCE = `<script>
  let x = ;
</script>`;
const RENDER_BOOM_SOURCE = `<script>
  if (globalThis.__cbBoom) throw new Error('preview boom');
</script>
<p class="mine-ok">fine</p>`;

// --- helpers -------------------------------------------------------------------
const sleep = (ms = 30) => new Promise((r) => setTimeout(r, ms));
const settle = async (rounds = 6) => {
  for (let i = 0; i < rounds; i++) {
    await sleep(30);
    flushSync();
  }
};
const click = (el) => el.dispatchEvent(new dom.window.MouseEvent('click', { bubbles: true, cancelable: true }));
const setText = async (el, value) => {
  el.value = value;
  el.dispatchEvent(new dom.window.Event('input', { bubbles: true }));
  flushSync();
  await sleep(320); // the live check's debounce (CHECK_DEBOUNCE_MS = 250)
  // The check compiles in the worker, which loads the compiler on its first
  // use: wait for the check to leave its pending state.
  for (let i = 0; i < 1000; i++) {
    flushSync();
    if (!q('.cb-check')?.textContent.includes(S.componentbuilder.checking)) break;
    await sleep(10);
  }
  flushSync();
};

let failures = 0;
function check(name, cond, detail = '') {
  if (cond) console.log('  ok   ' + name);
  else {
    failures++;
    console.log('  FAIL ' + name + (detail ? ' — ' + detail : ''));
  }
}

let target = null;
let instance = null;
const opened = [];
let root = null;
const mounted = async () => {
  target = document.createElement('div');
  document.body.appendChild(target);
  instance = mount(View, { target, props: { openDocs: (id) => opened.push(id) } });
  root = target;
  await settle();
};
const unmounted = () => {
  if (instance) unmount(instance);
  instance = null;
  if (target) target.remove();
  target = null;
};

const q = (sel) => root.querySelector(sel);
const qa = (sel) => [...root.querySelectorAll(sel)];
const rowNamed = (label, group) => qa(`${group} .cb-row-main`).find((b) => b.textContent.includes(label));
const buttonByText = (text) => qa('button').find((b) => b.textContent.trim().includes(text));
// The Preview control sits on the editor card; activating it opens the results full screen.
const pvBtn = () => qa('.cb-editor button').find((b) => b.textContent.trim().includes(S.componentbuilder.previewHeading));
const openPreview = async () => {
  click(pvBtn());
  await settle(4);
};
const alertIn = (sel) => {
  // The preview stage is portalled to document.body (PreviewOverlay), so a stage is read from the document.
  const el = (sel.startsWith('.cb-stage') ? document : root).querySelector(sel);
  const a = el && (el.matches('[role="alert"]') ? el : el.querySelector('[role="alert"]'));
  if (!a) return '';
  const copy = a.cloneNode(true);
  for (const b of copy.querySelectorAll('button')) b.remove();
  return copy.textContent.trim();
};

// --- A. mount shape ------------------------------------------------------------
console.log('A. mount shape');
await mounted();
check('the page heading is the Component builder title', q('h1')?.textContent.trim() === S.componentbuilder.heading);
// The header's ? opens the component-builder guide section (HelpButton →
// openDocs(section)); the probe records what the view asked for.
const help = q('.view-header button[aria-label]');
check('the header carries the help target', !!help, help && help.outerHTML);
click(help);
check('the help target opens the component-builder guide section', opened.join() === 'component-builder', opened.join());
check('two panels: the list and the editor card (the preview is no longer a card)', !!q('.cb-list') && !!q('.cb-editor') && !q('.cb-preview'));
// The Preview control on the editor card opens the results full screen; the X and Escape close them.
{
  check('no overlay until Preview is activated', !document.querySelector('.preview-overlay'));
  check('Preview is disabled until a source passes the check', !!pvBtn() && pvBtn().disabled === true);
}

check('no error alert on a clean mount', !q('.view-header + p.error') && !q('[role="alert"]'));

// --- B. the list ---------------------------------------------------------------
console.log('B. the list');
const builtinRow = rowNamed(PLACEHOLDER_ID, '.cb-builtins');
check('the sample built-in is listed in the Built-in group', !!builtinRow);
check('the built-in row carries the built-in chip', builtinRow && builtinRow.textContent.includes(S.common.chipBuiltin));
check('an empty Yours list says so', q('.cb-list')?.textContent.includes(S.componentbuilder.noUserComponents));
check('no delete control on a built-in row', !builtinRow.parentElement.querySelector('.cb-row-acts'));
// Owner 2026-12-21: the origin section headers (Built-in / Yours / Plugins) are gone;
// the rows stay. The list has no field-label header, and its row titles are bold
// (the weight is pinned in the component's own style block, read from its source).
check('the list has no origin section header', qa('.cb-list .field-label').length === 0);
check('the list keeps its rows under the origin groups', qa('.cb-builtins .cb-row-main').length > 0);
{
  const cbSrc = readFileSync(resolve('src/lib/views/ComponentBuilder.svelte'), 'utf8');
  check(
    'the component builder list titles are bold (.cb-row-title font-weight 600)',
    /\.cb-row-title\s*\{[^}]*font-weight:\s*600/s.test(cbSrc),
    'no .cb-row-title { font-weight: 600 } rule',
  );
}
// The Profile view and its six panels are listed (the registry, builtins/panels.js).
const PROFILE_BUILTINS = [
  'profile',
  'profile-career',
  'profile-trend',
  'profile-sides',
  'profile-maps',
  'profile-weapons',
  'profile-history',
  'profile-aim',
  'profile-aim-byweapon',
  'profile-openings',
  'profile-openings-bymatch',
  'profile-clutches',
  'profile-clutches-situations',
  'profile-utility',
  'profile-trades',
  'profile-economy',
  'profile-teammates',
  'profile-opponents',
  'profile-records',
  'profile-positioning',
  'profile-zones',
];
for (const id of PROFILE_BUILTINS) {
  const label = id;
  check(`the Profile list shows ${label} in the Built-in group`, !!rowNamed(label, '.cb-builtins'));
}
unmounted();

// Restore to default asks first through the shared ConfirmDialog (its panel
// renders into the document, so the lookups go through document).
const rcOpen = () => !!document.querySelector('.cf-actions');
const rcBtn = (label) => {
  const bar = document.querySelector('.cf-actions');
  return bar && [...bar.querySelectorAll('button')].find((b) => b.textContent.trim() === label);
};
// --- C. a built-in edited in place (owner ruling 43) ---------------------------
console.log('C. built-in edited in place; restore to default');
COMPONENTS = [];
OVERRIDES = [];
await mounted();
check(
  'a built-in with no override shows no Edited chip in the list',
  !!rowNamed(PLACEHOLDER_ID, '.cb-builtins') &&
    !rowNamed(PLACEHOLDER_ID, '.cb-builtins').textContent.includes(S.common.chipEdited),
);
click(rowNamed(PLACEHOLDER_ID, '.cb-builtins'));
await settle();
check('the built-in name field is read-only', q('#cb-name')?.readOnly === true);
check('the built-in source is editable', q('#cb-source')?.readOnly === false);
check('Save is disabled until the built-in is edited', q('.cb-save')?.disabled === true);
check('a built-in shows no Delete control', !q('.cb-delete'));
check('a built-in offers no copy action (edit in place instead)', !q('.cb-duplicate') && !q('.cb-copy') && !buttonByText('Duplicate') && !buttonByText('Copy'));
check('Restore to default is disabled with no edit', q('.cb-restore')?.disabled === true);
check('the built-in source is in the editor', q('#cb-source')?.value.includes('<script>'));
await setText(q('#cb-source'), OK_EDIT_SOURCE);
await settle(10);
check('an edit that checks out enables Save', q('.cb-save')?.disabled === false, q('.cb-check')?.textContent);
const beforeOv = overrideCalls.length;
click(q('.cb-save'));
await settle(10);
check('Save stores one override of the built-in, by its id', overrideCalls.length === beforeOv + 1);
const ovCall = overrideCalls[overrideCalls.length - 1];
check(
  'the override names the built-in and carries the edited source',
  ovCall && ovCall.id === PLACEHOLDER_ID && ovCall.source === OK_EDIT_SOURCE,
  JSON.stringify(ovCall),
);
check('the built-in row shows the edited chip', rowNamed(PLACEHOLDER_ID, '.cb-builtins')?.textContent.includes(S.common.chipEdited));
check('Restore to default is enabled once edited', q('.cb-restore')?.disabled === false);
check('no user component was written by an edit', saveCalls.length === 0);
click(q('.cb-restore'));
await settle(10);
check(
  'restore asks first: the ConfirmDialog names the built-in and the lost changes; nothing is deleted yet',
  rcOpen() && document.body.textContent.includes('Restore to default?') &&
    document.body.textContent.includes(`"${PLACEHOLDER_ID}"`) &&
    document.body.textContent.includes('Your changes will be lost.') && overrideDeleteCalls.length === 0,
  `open=${rcOpen()} calls=${overrideDeleteCalls.length}`,
);
click(rcBtn('Cancel'));
await settle(10);
check('cancel dismisses the restore prompt, deletes nothing, and keeps the edit', !rcOpen() && overrideDeleteCalls.length === 0 && !!q('.cb-restore') && q('.cb-restore').disabled === false, `open=${rcOpen()} calls=${overrideDeleteCalls.length}`);
click(q('.cb-restore'));
await settle(10);
document.querySelector('.dlg-panel')?.dispatchEvent(new dom.window.KeyboardEvent('keydown', { key: 'Escape', bubbles: true }));
await settle(10);
check('Escape dismisses the restore prompt and deletes nothing', !rcOpen() && overrideDeleteCalls.length === 0, `open=${rcOpen()} calls=${overrideDeleteCalls.length}`);
click(q('.cb-restore'));
await settle(10);
click(document.querySelector('.dlg-back'));
await settle(10);
check('a backdrop click dismisses the restore prompt and deletes nothing', !rcOpen() && overrideDeleteCalls.length === 0, `open=${rcOpen()} calls=${overrideDeleteCalls.length}`);
click(q('.cb-restore'));
await settle(10);
click(rcBtn('Restore'));
await settle(10);
check('Restore to default deletes the override', overrideDeleteCalls.length === 1 && overrideDeleteCalls[0] === PLACEHOLDER_ID);
check('Restore to default brings back the shipped source', q('#cb-source')?.value.includes('<script>') && !q('#cb-source')?.value.includes('EDITED BUILTIN'));
check(
  'after restore the built-in row is still listed and carries no Edited chip',
  !!rowNamed(PLACEHOLDER_ID, '.cb-builtins') &&
    !rowNamed(PLACEHOLDER_ID, '.cb-builtins').textContent.includes(S.common.chipEdited),
);
unmounted();

// --- C1. a Profile panel edited in place, then restored (owner ruling 43) ------
console.log('C1. a profile panel edited in place; restore to default');
COMPONENTS = [];
OVERRIDES = [];
overrideCalls.length = 0;
overrideDeleteCalls.length = 0;
const CAREER_ID = 'profile-career';
const careerLabel = CAREER_ID;
await mounted();
click(rowNamed(careerLabel, '.cb-builtins'));
await settle();
// The editor opens every component in its canonical layout (ComponentBuilder load() runs
// formatComponentSource), so the shipped source it shows is the formatted shipped text.
const careerShipped = await formatComponentSource(builtinShippedSource(CAREER_ID));
check('the Career panel opens at its shipped source', q('#cb-source')?.value === careerShipped);
await setText(q('#cb-source'), OK_EDIT_SOURCE);
await settle(10);
check('an edit of the Career panel that checks out enables Save', q('.cb-save')?.disabled === false, q('.cb-check')?.textContent);
click(q('.cb-save'));
await settle(10);
const careerOv = overrideCalls[overrideCalls.length - 1];
check(
  'Save stores an override of the Career panel by its id',
  overrideCalls.length === 1 && careerOv && careerOv.id === CAREER_ID && careerOv.source === OK_EDIT_SOURCE,
  JSON.stringify(careerOv),
);
check('the Career row shows the edited chip', rowNamed(careerLabel, '.cb-builtins')?.textContent.includes(S.common.chipEdited));
click(q('.cb-restore'));
await settle(10);
click(rcBtn('Restore'));
await settle(10);
check('Restore to default deletes the Career override', overrideDeleteCalls.length === 1 && overrideDeleteCalls[0] === CAREER_ID);
check('Restore to default brings the Career shipped source back', q('#cb-source')?.value === careerShipped);
check('the Career row carries no edited chip after restore', !rowNamed(careerLabel, '.cb-builtins')?.textContent.includes(S.common.chipEdited));
unmounted();

// --- C2. a refused edit of a built-in ------------------------------------------
console.log('C2. a refused edit of a built-in');
COMPONENTS = [];
OVERRIDES = [];
overrideCalls.length = 0;
await mounted();
click(rowNamed(PLACEHOLDER_ID, '.cb-builtins'));
await settle();
await setText(q('#cb-source'), BROKEN_SOURCE);
check('a refused edit names its line', alertIn('.cb-check').startsWith('Line 2:'), alertIn('.cb-check'));
check('Save stays disabled for a refused edit', q('.cb-save')?.disabled === true);
check('no override is written for a refused edit', overrideCalls.length === 0);
unmounted();

// --- C3. use as my view -------------------------------------------------------
console.log('C3. use as my view');
COMPONENTS = [];
OVERRIDES = [];
PLACEMENTS = {};
await mounted();
click(rowNamed(PLACEHOLDER_ID, '.cb-builtins'));
await settle();
const useAsBtn = () => q('.cb-use-view');
const menuItems = () => qa('.cb-use-pop [role="menuitem"]');
const itemFor = (label) => menuItems().find((b) => b.textContent.trim().startsWith(label));
check('the open built-in offers one Use as my... button', !!useAsBtn() && useAsBtn().textContent.trim() === S.componentbuilder.useAsView);
check('the popover is closed until the button opens it', !q('.cb-use-pop'));
click(useAsBtn());
await settle(10);
check('the popover offers Match, Profile and Maps View', menuItems().length === 3 && !!itemFor(S.componentbuilder.surfaceMatch) && !!itemFor(S.componentbuilder.surfaceProfile) && !!itemFor(S.componentbuilder.surfaceMaps));
const beforeSet = setCalls.length;
click(itemFor(S.componentbuilder.surfaceMatch));
await settle(10);
check('choosing Match View writes exactly one placement for the match surface', setCalls.length === beforeSet + 1);
const setCall = setCalls[setCalls.length - 1];
check(
  'the placement points at the open component',
  setCall && setCall.surface === 'match-view' && setCall.rows.length === 1 && setCall.rows[0].component === PLACEHOLDER_ID,
  JSON.stringify(setCall),
);
check('the open component carries a Match View chip', !!q('.cb-editor .chip') && q('.cb-editor').textContent.includes(S.common.chipViewMatch));
check('the list row carries the same chip', rowNamed(PLACEHOLDER_ID, '.cb-builtins').textContent.includes(S.common.chipViewMatch));
click(useAsBtn());
await settle(10);
check('a placed view is marked in the popover', (itemFor(S.componentbuilder.surfaceMatch)?.textContent || '').includes('✓'));
click(itemFor(S.componentbuilder.surfaceMatch));
await settle(10);
check('choosing the placed view again gives it back to the default', resetCalls.length === 1 && resetCalls[0] === 'match-view');
check('the chip goes with it', !q('.cb-editor') || !q('.cb-editor').textContent.includes(S.common.chipViewMatch));
unmounted();

// An unsaved user component has no view to place yet.
COMPONENTS = [];
await mounted();
// The refused edit of C2 travelled with the view-local registry, so the
// editor is dirty here: New is the switch the guard exempts (owner
// ruling: the button's label already says the edits go), so it replaces
// the edits at once with no ConfirmDialog.
const cfBarAtNew = () => document.querySelector('.cf-actions');
const sourceBeforeNew = q('#cb-source')?.value;
click(buttonByText(S.componentbuilder.newLabel));
await settle();
check(
  'New with unsaved edits switches immediately with no dialog (the edits go)',
  !!sourceBeforeNew && !cfBarAtNew() && q('#cb-source')?.value === '',
  `before=${String(sourceBeforeNew).slice(0, 20)} open=${!!cfBarAtNew()} after=${q('#cb-source')?.value}`,
);
check('an unsaved component offers no Use as my... button', !q('.cb-use-view'));
unmounted();

// --- D. save gating -------------------------------------------------------------
console.log('D. save gating');
COMPONENTS = [];
saveCalls.length = 0;
await mounted();
check('Save is disabled with nothing typed', q('.cb-save')?.disabled === true);
click(buttonByText(S.componentbuilder.newLabel));
await settle();
await setText(q('#cb-name'), 'Mine');
await setText(q('#cb-source'), BROKEN_SOURCE);
check('a refused source names its line', alertIn('.cb-check').startsWith('Line 2:'), alertIn('.cb-check'));
check('Save stays disabled while the source is refused', q('.cb-save')?.disabled === true);
check('the refused Save title says why', q('.cb-save')?.title === S.componentbuilder.saveBlockedTitle, q('.cb-save')?.title);
// The save path refuses the same source before any write.
let refused = null;
try {
  await services.saveComponent('', 'Mine', BROKEN_SOURCE);
} catch (e) {
  refused = e;
}
check('the save path refuses a refused source', refused instanceof Error && refused.message.startsWith('Line 2:'), refused && refused.message);
check('the refused source reaches no write', saveCalls.length === 0, JSON.stringify(saveCalls));
await setText(q('#cb-source'), OK_SOURCE);
check('a sound source reads Ready to save', q('.cb-check')?.textContent.includes(S.componentbuilder.checkOk));
check('Save is enabled once the source passes and a name is set', q('.cb-save')?.disabled === false);
click(q('.cb-save'));
await settle(10);
check('Save writes once, under the typed name', saveCalls.length === 1 && saveCalls[0].name === 'Mine' && saveCalls[0].original === '', JSON.stringify(saveCalls));
check('the saved name is now the open component', q('#cb-name')?.value === 'Mine');
check('the saved button reads Saved', q('.cb-save')?.textContent.trim() === S.componentbuilder.saved, q('.cb-save')?.textContent.trim());
check('the new component appears under Yours', !!rowNamed('Mine', '.cb-yours'));

// --- E. preview error display ----------------------------------------------------
console.log('E. preview error display');
globalThis.__cbBoom = true;
await setText(q('#cb-source'), RENDER_BOOM_SOURCE);
await settle(10);
await openPreview();
check('Preview opens the results full screen over the view', !!document.querySelector('.preview-overlay') && !!document.querySelector('.preview-overlay .cb-stage'));
check('the preview shows its failure inside its own frame', alertIn('.cb-stage').includes('preview boom'), alertIn('.cb-stage'));
check('the editor stays usable under a failing preview', !!q('#cb-source') && q('#cb-source').readOnly === false);
check('the X in the overlay header closes the preview', !!document.querySelector('.preview-overlay .preview-close'));
click(document.querySelector('.preview-overlay .preview-close'));
await settle(2);
check('the X dismisses the overlay', !document.querySelector('.preview-overlay'));
await openPreview();
dom.window.dispatchEvent(new dom.window.KeyboardEvent('keydown', { key: 'Escape', bubbles: true }));
await settle(2);
check('Escape dismisses the overlay too', !document.querySelector('.preview-overlay'));
globalThis.__cbBoom = false;
unmounted();

// --- F. delete -----------------------------------------------------------------
console.log('F. delete');
// Every delete asks first through the shared ConfirmDialog (its panel
// renders into the document, so the lookups go through document).
const cfOpen = () => !!document.querySelector('.cf-actions');
const cfBtn = (label) => {
  const bar = document.querySelector('.cf-actions');
  return bar && [...bar.querySelectorAll('button')].find((b) => b.textContent.trim() === label);
};
COMPONENTS = [{ name: 'Mine', source: OK_SOURCE }];
bindings.handlers.DeleteComponent = (name) => {
  deleteCalls.push(name);
  return Promise.reject(new Error('can\'t delete "Mine" while it is placed on the Match view'));
};
await mounted();
click(rowNamed('Mine', '.cb-yours'));
await settle(10);
{
  const left = q('.cb-actions .toolbar');
  const kids = left ? [...left.children] : [];
  const last = kids[kids.length - 1];
  check(
    'a saved component’s Copy is the last control of the left group (bottom-left of the editor)',
    kids.length > 0 && last?.textContent.trim() === 'Copy' && last.classList.contains('cb-copy') &&
      !!last.getAttribute('aria-label')?.startsWith('Copy ') && !last.querySelector('.codicon-trash'),
    JSON.stringify(kids.map((k) => k.className + ':' + k.textContent.trim())),
  );
}
click(q('.cb-delete'));
await settle(10);
check(
  'delete asks first: the ConfirmDialog names the component and sends nothing yet',
  cfOpen() && document.body.textContent.includes('Delete component?') && document.body.textContent.includes('"Mine"') && deleteCalls.length === 0,
  document.body.textContent.slice(0, 200),
);
click(cfBtn('Cancel'));
await settle(10);
check('cancel dismisses the prompt, sends no delete, and keeps the editor', !cfOpen() && deleteCalls.length === 0 && q('#cb-name')?.value === 'Mine', `open=${cfOpen()} calls=${deleteCalls.length}`);
click(q('.cb-delete'));
await settle(10);
const cfPanel = document.querySelector('.dlg-panel');
cfPanel?.dispatchEvent(new dom.window.KeyboardEvent('keydown', { key: 'Escape', bubbles: true }));
await settle(10);
check('Escape dismisses the prompt and sends no delete', !cfOpen() && deleteCalls.length === 0 && q('#cb-name')?.value === 'Mine', `open=${cfOpen()} calls=${deleteCalls.length}`);
click(q('.cb-delete'));
await settle(10);
click(document.querySelector('.dlg-back'));
await settle(10);
check('a backdrop click dismisses the prompt and sends no delete', !cfOpen() && deleteCalls.length === 0, `open=${cfOpen()} calls=${deleteCalls.length}`);
click(q('.cb-delete'));
await settle(10);
click(cfBtn('Delete'));
await settle(10);
check('a refused delete names the placement', alertIn('.cb-action-error').includes('placed on the Match view'), alertIn('.cb-action-error'));
check('the refused component stays open', q('#cb-name')?.value === 'Mine');
click(q('.cb-action-error button'));
flushSync();
check('the refusal dismisses in place', !q('.cb-action-error'));
bindings.handlers.DeleteComponent = (name) => {
  deleteCalls.push(name);
  COMPONENTS = COMPONENTS.filter((c) => c.name !== name);
  return null;
};
deleteCalls.length = 0;
click(q('.cb-delete'));
await settle(10);
click(cfBtn('Delete'));
await settle(10);
check('a confirmed delete that succeeds sends the name', deleteCalls.at(-1) === 'Mine' && deleteCalls.length === 1, JSON.stringify(deleteCalls));
check('the editor clears after a delete', q('#cb-name')?.value === '');
check('the deleted component leaves the list', !rowNamed('Mine', '.cb-yours'));
check('the confirm prompt is gone after a confirmed delete', !cfOpen());
unmounted();

// --- F2. Copy stores a new component of your own --------------------------------
console.log('F2. Copy stores a new component of your own and opens it');
COMPONENTS = [{ name: 'Mine', source: OK_SOURCE }];
await mounted();
click(rowNamed('Mine', '.cb-yours'));
await settle(10);
{
  const writesBefore = saveCalls.length;
  click(q('.cb-copy'));
  await settle(10);
  check(
    'Copy stores a NEW component: no original, the -copy name, your own source',
    saveCalls.length === writesBefore + 1 &&
      saveCalls[saveCalls.length - 1].original === '' &&
      saveCalls[saveCalls.length - 1].name === 'Mine-copy' &&
      saveCalls[saveCalls.length - 1].source.includes('mine-ok'),
    JSON.stringify(saveCalls.slice(writesBefore)),
  );
  check('the copy opens in the editor under its new name', q('#cb-name')?.value === 'Mine-copy', q('#cb-name')?.value);
  check('the copy lists under Yours', !!rowNamed('Mine-copy', '.cb-yours'), '');
  // Copying the copy increments the suffix — never Mine-copy-copy.
  const again = saveCalls.length;
  click(q('.cb-copy'));
  await settle(10);
  check(
    'copying the copy increments the suffix — Mine-copy-2, never Mine-copy-copy',
    saveCalls.length === again + 1 && saveCalls[saveCalls.length - 1].name === 'Mine-copy-2',
    JSON.stringify(saveCalls.slice(again)),
  );
}
unmounted();

// --- G. viewstate round-trip -------------------------------------------------------
console.log('G. viewstate round-trip');
COMPONENTS = [{ name: 'Mine', source: OK_SOURCE }];
bindings.handlers.DeleteComponent = () => null;
await mounted();
click(rowNamed('Mine', '.cb-yours'));
await settle(10);
unmounted();
await mounted();
await settle(10);
check('the open component is restored after a remount', q('#cb-name')?.value === 'Mine', q('#cb-name')?.value);
unmounted();

// --- H. a failed list read --------------------------------------------------------
console.log('H. a failed list read');
bindings.handlers.ListComponents = () => Promise.reject(new Error('couldn\'t load your components'));
await mounted();
check('a failed list read shows its message', (q('.error')?.textContent || '').includes("couldn't load your components"), q('.error')?.textContent);
check('the failed list offers Try again', !!buttonByText(S.componentbuilder.retry));
bindings.handlers.ListComponents = () => COMPONENTS.map((c) => ({ ...c }));
click(buttonByText(S.componentbuilder.retry));
await settle(10);
check('Try again reloads the list and clears the error', !q('.error'));
unmounted();

// --- I0. a first-run import fills the target lists ------------------------------
// The views stay mounted in the warm panes, so the player and map lists read
// once at mount stay empty after a first-run demo import until a restart. The
// mount here reads empty lists (the services cache keeps them); the stubs then
// return rows and the import's job-done event lands: both targets must refill.
console.log('I0. a first-run import fills the target lists');
const { fire } = await import(pathToFileURL(resolve('test/stubs/wails-runtime.mjs')).href);
COMPONENTS = [];
bindings.handlers.ListMatches = () => [];
await mounted();
bindings.handlers.ListMaps = () => [{ map: 'de_imported', matchCount: 3, roundCount: 40 }];
bindings.handlers.ListPlayers = () => [{ steamId: '1234', name: 'Imported Player', isBot: false }];
bindings.handlers.ListMatches = () => [{ id: 21, map: 'de_imported', scoreCT: 5, scoreT: 4, realRounds: 9, status: 'ready' }];
fire('spectra:job-done', { jobId: 7 });
await settle(10);
const importedSelect = q('#cb-context');
importedSelect.value = 'player';
importedSelect.dispatchEvent(new dom.window.Event('change', { bubbles: true }));
flushSync();
await settle(4);
click(q('#cb-player'));
await settle(4);
check('after the import the player target lists the imported player', !!q('#pp-opt-1234'), qa('[id^="pp-opt-"]').map((e) => e.id).join(','));
importedSelect.value = 'map';
importedSelect.dispatchEvent(new dom.window.Event('change', { bubbles: true }));
flushSync();
await settle(4);
click(q('#cb-map'));
await settle(4);
check('after the import the map target lists the imported map', !!q('#cb-map-list-opt-0'), qa('[id^="cb-map-list-opt-"]').map((e) => e.id).join(','));
// The context choice is remembered across mounts: put it back to the match target.
importedSelect.value = 'match';
importedSelect.dispatchEvent(new dom.window.Event('change', { bubbles: true }));
flushSync();
await settle(4);
click(q('#cb-match'));
await settle(4);
check('after the import the match target lists the imported match', !!q('#mp-opt-21'), qa('[id^="mp-opt-"]').map((e) => e.id).join(','));
unmounted();
bindings.handlers.ListPlayers = () => [];
bindings.handlers.ListMaps = () => [];
bindings.handlers.ListMatches = () => [];

// --- I. the preview's context ----------------------------------------------------
console.log('I. the preview context');
const CONTEXT_SOURCE = `<script>
  let { context } = $props();
</script>
<p class="ctx-match">{context.matchId ?? 'none'}</p>
<p class="ctx-map">{context.mapName ?? 'none'}</p>`;
bindings.handlers.ListMatches = () => [{ id: 42, map: 'de_ctx', scoreCT: 1, scoreT: 0, realRounds: 1, status: 'ready' }];
bindings.handlers.ListMaps = () => [
  { map: 'de_ctx_map', matchCount: 2, roundCount: 30 },
  { map: 'de_other', matchCount: 1, roundCount: 12 },
];
COMPONENTS = [];
// A library change lands before this mount, so the cached reads are stale and
// this mount reads the stubs above.
const { fire: fireLibrary } = await import(pathToFileURL(resolve('test/stubs/wails-runtime.mjs')).href);
fireLibrary('spectra:job-done', { jobId: 8 });
await mounted();
await setText(q('#cb-source'), CONTEXT_SOURCE);
await settle(10);
await openPreview();
check('with no match chosen the preview context carries no matchId', document.querySelector('.cb-stage .ctx-match')?.textContent.trim() === 'none', document.querySelector('.cb-stage')?.textContent);
click(q('#cb-match'));
await settle(4);
check('the match picker lists the ready match', !!q('#mp-opt-42'), qa('[id^="mp-opt-"]').map((e) => e.id).join(','));
if (q('#mp-opt-42')) click(q('#mp-opt-42'));
await settle(10);
check('a chosen match is the preview context (context.matchId)', document.querySelector('.cb-stage .ctx-match')?.textContent.trim() === '42', document.querySelector('.cb-stage .ctx-match')?.textContent);
check('the match target leaves context.mapName null', document.querySelector('.cb-stage .ctx-map')?.textContent.trim() === 'none', document.querySelector('.cb-stage .ctx-map')?.textContent);
// The Map target: pick the option, then a map from the suggestion list.
const contextSelect = q('#cb-context');
contextSelect.value = 'map';
contextSelect.dispatchEvent(new dom.window.Event('change', { bubbles: true }));
flushSync();
await settle(4);
check('the Map option shows the map picker', !!q('#cb-map') && !q('#cb-match'), qa('[id^="cb-"]').map((e) => e.id).join(','));
// Placement: a trigger near the window's bottom edge opens the list UPWARD (popOpensAbove).
q('#cb-map').getBoundingClientRect = () => ({ top: window.innerHeight - 60, bottom: window.innerHeight - 40 });
click(q('#cb-map'));
await settle(4);
check('a map list with no room below opens upward', !!q('.mp-pop.up'), q('.mp-pop')?.className);
check('the map picker lists the library maps', !!q('#cb-map-list-opt-0') && !!q('#cb-map-list-opt-1'), qa('[id^="cb-map-list-opt-"]').map((e) => e.id).join(','));
check('a map option shows its match count', (q('#cb-map-list-opt-0')?.textContent || '').includes('2 matches'), q('#cb-map-list-opt-0')?.textContent);
if (q('#cb-map-list-opt-0')) click(q('#cb-map-list-opt-0'));
await settle(10);
check('a chosen map is the preview context (context.mapName)', document.querySelector('.cb-stage .ctx-map')?.textContent.trim() === 'de_ctx_map', document.querySelector('.cb-stage .ctx-map')?.textContent);
check('the map target leaves context.matchId and steamId null', document.querySelector('.cb-stage .ctx-match')?.textContent.trim() === 'none', document.querySelector('.cb-stage .ctx-match')?.textContent);
unmounted();

check('nothing escaped the view', escaped.length === 0, escaped.join(' | '));
// --- K. the compile worker, the floater and Cancel (owner ruling 47) ------------
console.log('K. compile worker, floater, Cancel');
const workstate = await import(pathToFileURL(bundle(resolve('src/lib/workstate.svelte.js'))).href); // the view's copy: one instance, so one compile tracker
const seam = await import(pathToFileURL(resolve('test/compile-worker-node.mjs')).href);
// A large generated component: the compile must take long enough to observe.
const bigSource = (n) => {
  const rows = [];
  for (let i = 0; i < n; i++) rows.push(`<p class="r${i % 7}">{n + ${i}}</p>`);
  return `<script>\n  let n = $state(0);\n</script>\n${rows.join('\n')}`;
};
// Poll (flushing Svelte) until cond holds or ms elapses.
const until = async (cond, ms = 15000) => {
  const end = Date.now() + ms;
  while (Date.now() < end) {
    flushSync();
    if (cond()) return true;
    await sleep(10);
  }
  flushSync();
  return cond();
};
const cancelBtn = () => buttonByText(S.componentbuilder.cancelCompile);
const works = [];
const unwork = workstate.subscribeWork((s) => works.push(s));
const lastWork = () => works[works.length - 1];
const actionErrorText = () => alertIn('.cb-action-error');

COMPONENTS = [];
await mounted();
// The preview section left an unsaved edit in the registry (its source
// text), and New is the switch the guard exempts (owner ruling): the
// inherited edit goes with it, so the section starts from a fresh editor
// and no prompt.
const cfBarAtK = document.querySelector('.cf-actions');
const sourceBeforeNewK = q('#cb-source')?.value;
click(buttonByText(S.componentbuilder.newLabel));
await settle();
check(
  'the compile section starts from a fresh editor with no dialog (the inherited edit went with New)',
  !!sourceBeforeNewK && !cfBarAtK && q('#cb-source')?.value === '',
  `before=${String(sourceBeforeNewK).slice(0, 20)} open=${!!cfBarAtK} after=${q('#cb-source')?.value}`,
);
await setText(q('#cb-name'), 'Big');
check('(c) no Cancel while nothing compiles', !cancelBtn());

// (a) a valid component compiles through the worker and mounts in the preview.
await setText(q('#cb-source'), OK_SOURCE);
check('(a) a valid component passes the check through the worker', q('.cb-check')?.textContent.includes(S.componentbuilder.checkOk), alertIn('.cb-check'));
await openPreview();
check('(a) the valid component mounts in the preview', await until(() => !!document.querySelector('.cb-stage .mine-ok')));

// (b) a syntax error comes back from the worker with its line; nothing is written.
const writesBeforeBroken = saveCalls.length;
await setText(q('#cb-source'), BROKEN_SOURCE);
check('(b) a syntax error is reported with its line from the worker', alertIn('.cb-check').startsWith('Line 2:'), alertIn('.cb-check'));
let brokenSave = null;
try {
  await services.saveComponent('', 'Big', BROKEN_SOURCE);
} catch (e) {
  brokenSave = e;
}
check('(b) the save path refuses it at its line and writes nothing', !!brokenSave && brokenSave.message.startsWith('Line 2:') && saveCalls.length === writesBeforeBroken);

// (c) + (f): a large check compiles in the worker. While it runs, Cancel shows
// and the floater carries it; the main thread keeps ticking throughout.
const ticks = { n: 0 };
const ticker = setInterval(() => ticks.n++, 5);
const bigEl = q('#cb-source');
bigEl.value = bigSource(4000);
bigEl.dispatchEvent(new dom.window.Event('input', { bubbles: true }));
flushSync();
const cancelShown = await until(() => !!cancelBtn(), 5000);
check('(c) Cancel shows while the check compiles', cancelShown);
check('(c) the compile shows in the floater through runWork', !!lastWork() && lastWork().visible === true && lastWork().status === 'running', JSON.stringify(lastWork()));
const bigDone = await until(() => !cancelBtn(), 60000);
clearInterval(ticker);
check('(c) Cancel is gone once the compile finishes', bigDone);
check('(c) the big source passes the check', q('.cb-check')?.textContent.includes(S.componentbuilder.checkOk), alertIn('.cb-check'));
check('(f) the event loop kept ticking during the 4000-block compile', ticks.n >= 5, `ticks=${ticks.n}`);

// (d) Cancel during a save: the worker is terminated, the save reports the
// cancel through the error path, and nothing is written.
check('(d) Save is enabled for the checked big source', q('.cb-save')?.disabled === false);
const writesBeforeCancel = saveCalls.length;
const componentsBeforeCancel = JSON.stringify(COMPONENTS);
click(q('.cb-save'));
const midSave = await until(() => !!cancelBtn(), 5000);
check('(d) Cancel shows while the save compiles', midSave);
click(cancelBtn());
const reported = await until(() => actionErrorText() === S.components.compileCancelled, 5000);
check('(d) the save reports the cancel through the error path', reported, actionErrorText());
check('(d) the database is unchanged: no write reached the service', saveCalls.length === writesBeforeCancel && JSON.stringify(COMPONENTS) === componentsBeforeCancel);
check('(d) Cancel is gone once the cancel lands', !cancelBtn());

// (e) the compile after a cancel starts a fresh worker and succeeds.
const createdBeforeNext = seam.created.count;
click(q('.cb-save'));
const saved = await until(() => saveCalls.length === writesBeforeCancel + 1, 60000);
check('(e) the next save starts a fresh worker and succeeds', saved && seam.created.count === createdBeforeNext + 1, `created +${seam.created.count - createdBeforeNext}`);

// --- L. plugin components -----------------------------------------------------------
// A plugin's component lists under Plugins, opens read-only, and saves only as a copy of your own
// under a new name. The Origin Plugin box in the Filters dropdown hides it.
console.log('L. plugin components');
COMPONENTS = [{ name: 'Shared', source: OK_SOURCE, origin: 'plugin', pluginId: 'acme' }];
saveCalls.length = 0;
await mounted();
const pluginRow = rowNamed('Shared', '.cb-plugins');
check('a plugin component lists under Plugins', !!pluginRow);
check('it is not listed under Yours', !rowNamed('Shared', '.cb-yours'));
click(pluginRow);
await settle(10);
check('it opens read-only', q('#cb-source')?.readOnly === true, String(q('#cb-source')?.readOnly));
check('its name is shown as the open component', q('#cb-name')?.value === 'Shared');
await setText(q('#cb-name'), 'Shared copy');
// The opened source checks quietly; Save enables once it reads ok.
const copyReady = await until(() => !!q('.cb-save') && !q('.cb-save').disabled, 5000);
check('the copy checks out and Save enables', copyReady);
click(q('.cb-save'));
await until(() => saveCalls.length === 1, 60000);
await settle(10);
check('saving under a new name writes a copy of your own, with no original', saveCalls.length === 1 && saveCalls[0].original === '' && saveCalls[0].name === 'Shared copy', JSON.stringify(saveCalls));
check('the copy is editable', q('#cb-source')?.readOnly === false);
check('the copy lists under Yours', !!rowNamed('Shared copy', '.cb-yours'));
unmounted();

// The Origin group has the three boxes the metric and report builders have: Built-in, Custom, Plugin.
// Unticking Plugin hides every plugin component; the box is there whether or not a plugin ships one.
COMPONENTS = [{ name: 'Shared', source: OK_SOURCE, origin: 'plugin', pluginId: 'acme' }];
await mounted();
check('the plugin component shows before the filter', !!rowNamed('Shared', '.cb-plugins'));
click(q('.bld-filter-btn'));
await settle(10);
const originBoxes = qa('.bld-filter-pop .bld-filter-group')[0].querySelectorAll('input[type="checkbox"]');
const originLabels = qa('.bld-filter-pop .bld-filter-group')[0].querySelectorAll('label.filt-check');
check('the Origin group has three boxes: Built-in, Custom, Plugin',
  originBoxes.length === 3 && [...originLabels].map((l) => l.textContent.trim()).join('|') === 'Built-in|Custom|Plugin',
  [...originLabels].map((l) => l.textContent.trim()).join('|'));
originBoxes[2].click();
await settle(10);
check('unticking Plugin hides the plugin components', !rowNamed('Shared', '.cb-plugins'));
unmounted();

// --- J. first paint: the list draws at once, then fills in -----------------------
// Owner ruling (nothing holds first paint): with the components read held, the
// frame and skeleton rows draw at once with no body hold; the list leaves the
// skeleton when it lands, and the overrides/placements never gate it.
console.log('J. first paint: the list draws at once and fills in as its read lands');
let releaseComponents;
const componentsHeld = new Promise((res) => (releaseComponents = res));
const prevComponentsHandler = bindings.handlers.ListComponents;
bindings.handlers.ListComponents = async () => {
  await componentsHeld;
  return prevComponentsHandler();
};
services.invalidate();
target = document.createElement('div');
document.body.appendChild(target);
instance = mount(View, { target, props: { openDocs: (id) => opened.push(id) } });
root = target;
await sleep(40);
check(
  'held list: frame drawn with skeleton rows, no body hold',
  qa('.cb-skel-row').length === 4 && !q('.cb-yours-body.load-busy'),
  `skel=${qa('.cb-skel-row').length}`,
);
releaseComponents();
await settle(10);
check(
  'list lands: skeleton leaves and the list settles (rows, or its empty copy)',
  qa('.cb-skel-row').length === 0 &&
    (qa('.cb-row-main').length > 0 || !!q('.cb-yours-body [role="status"]')),
  `skel=${qa('.cb-skel-row').length}`,
);
bindings.handlers.ListComponents = prevComponentsHandler;
unmounted();

// --- M. switching documents asks first only when the editor holds unsaved edits -
console.log('M. switching documents asks first only when the editor holds unsaved edits (owner ruling)');
COMPONENTS = [{ name: 'Mine', source: OK_SOURCE }, { name: 'Other', source: OK_SOURCE }];
await mounted();
const cfM = () => document.querySelector('.cf-actions');
const cfBtnM = (label) => {
  const bar = cfM();
  return bar && [...bar.querySelectorAll('button')].find((b) => b.textContent.trim() === label);
};
const nameOfM = () => q('#cb-name')?.value;
const activeOfM = () =>
  qa('.cb-row.active .cb-row-title').map((b) => b.textContent.trim()).join('|');
const rowM = (name) => rowNamed(name, '.cb-yours');

// A fresh editor reads CLEAN (its baseline is the fresh form's own
// snapshot): New opens the empty editor with no prompt...
click(rowM('Mine'));
await settle(10);
click(buttonByText(S.componentbuilder.newLabel));
await settle();
check(
  'a fresh editor reads clean: New opens the empty editor with no prompt',
  !cfM() && nameOfM() === '' && activeOfM() === '',
  `open=${!!cfM()} name=${nameOfM()} active=${activeOfM()}`,
);
// ...and clicking a component out of it switches with no prompt.
click(rowM('Mine'));
await settle(10);
check(
  'a fresh editor switches to another component with no prompt',
  !cfM() && nameOfM() === 'Mine' && activeOfM() === 'Mine',
  `open=${!!cfM()} name=${nameOfM()} active=${activeOfM()}`,
);

// An edit makes the editor dirty (Save turns on for the loaded change).
await setText(q('#cb-name'), 'Mine edited');
check(
  'the loaded component reads clean until it is edited: Save turns on with the edit',
  !!q('.cb-save') && q('.cb-save').disabled === false,
  `disabled=${q('.cb-save')?.disabled}`,
);

// Switching away asks first and replaces nothing.
click(rowM('Other'));
await settle(10);
check(
  'with unsaved edits, clicking another component opens the ConfirmDialog and switches nothing yet',
  !!cfM() &&
    document.body.textContent.includes('Discard unsaved changes?') &&
    document.body.textContent.includes('Your changes to this component will be lost.') &&
    nameOfM() === 'Mine edited' &&
    activeOfM() === 'Mine',
  `open=${!!cfM()} name=${nameOfM()} active=${activeOfM()}`,
);

// Cancel keeps the document and the edits.
if (cfBtnM('Cancel')) click(cfBtnM('Cancel'));
await settle(10);
check(
  'cancel keeps the same component and its unsaved edits',
  !cfM() && nameOfM() === 'Mine edited' && activeOfM() === 'Mine',
  `open=${!!cfM()} name=${nameOfM()} active=${activeOfM()}`,
);

// A confirmed switch proceeds and the edits are gone.
click(rowM('Other'));
await settle(10);
if (cfBtnM('Discard')) click(cfBtnM('Discard'));
await settle(10);
check(
  'a confirmed switch loads the other component and the unsaved edits are gone',
  !cfM() && nameOfM() === 'Other' && activeOfM() === 'Other',
  `open=${!!cfM()} name=${nameOfM()} active=${activeOfM()}`,
);

// The component already open: never a prompt, never a reload over the
// edits in progress.
await setText(q('#cb-name'), 'Other edited');
click(rowM('Other'));
await settle(10);
check(
  'clicking the component already open never prompts and keeps the edits',
  !cfM() && nameOfM() === 'Other edited' && activeOfM() === 'Other',
  `open=${!!cfM()} name=${nameOfM()} active=${activeOfM()}`,
);
unmounted();

unwork();
unmounted();

console.log(failures ? `\n${failures} FAILURE(S)` : '\nALL PASS');
process.exit(failures ? 1 : 0);
