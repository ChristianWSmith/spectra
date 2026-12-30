import './compile-worker-node.mjs';
import { copyClosure, freshCache } from './copy-closure.mjs';
// jsdom driver for the Reports builder (views/ReportsBuilder.svelte) —
// the template AUTHORING surface: the list with its origin surfacing,
// the editor's read-only/fork/delete rules, the create flow, the
// preview target gate and the viewstate round-trip.
//   A. mount shape — header + help target, the two-panel grid;
//   B. the list: one row per template carrying title, scope and ORIGIN
//      chips in the served order, and a trash button on user rows only;
//   C. the origin group + title search narrow the list (client-side —
//      the catalog is single-digit), each empty state distinct;
//   D. the editor: field order (Title / Scope / Template body), the scope
//      vocabulary, the monospace power-surface body;
//   E. built-ins are read-only (Save disabled, fields readonly, the
//      chip's title, no delete anywhere) and plugin rows fork on save
//      (payload id "") — the metric editor's rule;
//   F. delete is the user-row control, bottom-LEFT in the actions line
//      while Save stays right (Preview lives in the preview card); every
//      delete asks first (ConfirmDialog) — cancel, Escape and a backdrop
//      click send nothing;
//   G. create flow: New → an empty editor → Save sends id "" and the
//      minted row lands in the list, active;
//   H. preview gating: disabled with no target (never fabricated),
//      enabled by the pickers, renders the DRAFT body through
//      RenderReportDraft, and any edit clears the stale document;
//   I. viewstate round-trip through the process-scoped registry.
//
// services.js runs against the shared TEST STUBS (no live Wails
// backend), 'svelte' is pinned to the CLIENT entry so plain `node --test`
// mounts for real — the reports.dom.mjs harness shape.
// jsdom is a declared devDependency of frontend/ — a plain `npm ci`
// there provides it (never `npm i --no-save`). From frontend/ run:
//   node --test test/reports-builder.dom.mjs
// (must be run with frontend/ as the working directory)
import { JSDOM } from 'jsdom';
import { compile } from 'svelte/compiler';
import { readFileSync, writeFileSync, mkdirSync } from 'node:fs';
import { join } from 'node:path';
import { pathToFileURL } from 'node:url';
import { registerHooks } from 'node:module';
import { installEsmDirHook } from './esm-dir-hook.mjs';

installEsmDirHook();

const stub = (name) => pathToFileURL(join('test', 'stubs', name)).href;
registerHooks({
  resolve(specifier, context, nextResolve) {
    if (specifier.startsWith('svelte/')) {
      return nextResolve(specifier, { ...context, conditions: ['browser', ...(context.conditions || [])] });
    }
    if (specifier === 'svelte') {
      return { url: pathToFileURL('node_modules/svelte/src/index-client.js').href, shortCircuit: true };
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
  'HTMLTextAreaElement', 'HTMLButtonElement', 'HTMLMediaElement', 'HTMLVideoElement',
  'HTMLAnchorElement', 'SVGElement', 'Element', 'Node', 'Text', 'Comment', 'DocumentFragment',
  'getComputedStyle', 'requestAnimationFrame', 'cancelAnimationFrame',
  'CustomEvent', 'Event', 'WebKitCSSMatrix', 'customElements', 'KeyboardEvent', 'MouseEvent', 'MutationObserver',
  'DOMParser', 'localStorage',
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

const bindings = await import('./stubs/bindings.mjs');
const services = await import(pathToFileURL('src/lib/services.js').href);

const fileURL = (p) => pathToFileURL(p).href;
const svelteCompile = (src, filename, out) => {
  // Every compiled file sits beside its closure copies: a src/lib module (../x.js) is the sibling copy.
  const code = compile(src.replace(/from '\.\.\//g, "from './"), { filename, generate: 'client' }).js.code;
  writeFileSync(out, code);
  return out;
};

const dir = freshCache('reports-builder');
// The modules the view reaches are copied by closure (test/copy-closure.mjs); the rewrites below
// name the copies beside this bundle.
copyClosure({
  dir,
  // The picker's career reads go through the same services instance the driver scripts, so the
  // closure's services.js is a re-export of the real module, not the no-op stub.
  skip: new Map([['services.js', `export * from '${fileURL('src/lib/services.js')}';\n`]]),
  entries: [
  'views/ReportsBuilder.svelte',
  'components/MatchPicker.svelte',
  'components/PlayerPicker.svelte',
  'components/HelpButton.svelte',
  'components/LoadBox.svelte',
  'components/SourceEditor.svelte',
  'components/PreviewOverlay.svelte',
  'components/Chip.svelte',
  'editor/templateCompletions.js',
  'components/Dialog.svelte',
  'listnav.js',
  ],
});
mkdirSync(dir, { recursive: true });

// Leaf components (StatusChip, Popover) → local bundles; the pickers
// import fmt + those leaves, so their specifiers are rebased too.
for (const name of ['StatusChip', 'Popover']) {
  svelteCompile(
    readFileSync(`src/lib/components/${name}.svelte`, 'utf8'),
    `${name}.svelte`,
    join(dir, `${name.toLowerCase()}.js`),
  );
}
const matchPickerSrc = readFileSync('src/lib/components/MatchPicker.svelte', 'utf8')
  .replace("from '../listnav.js'", `from '${fileURL('src/lib/listnav.js')}'`)
  .replace("from '../fmt.js'", `from '${fileURL('src/lib/fmt.js')}'`)
  .replace("from './StatusChip.svelte'", "from './statuschip.js'")
  .replace("from './Popover.svelte'", "from './popover.js'")
  .replace("from '../strings/index.js'", `from '${fileURL('src/lib/strings/index.js')}'`);
svelteCompile(matchPickerSrc, 'MatchPicker.svelte', join(dir, 'matchpicker.js'));
const helpButtonSrc = readFileSync('src/lib/components/HelpButton.svelte', 'utf8').replace(
  "from '../strings/index.js'",
  `from '${fileURL('src/lib/strings/index.js')}'`,
);
svelteCompile(helpButtonSrc, 'HelpButton.svelte', join(dir, 'helpbutton.js'));

// The view: plain-ESM imports resolve from their real module locations
// (services → the stubs, players/viewstate absolute), the .svelte
// imports point at the local bundles.
// The loading shell (the templates placeholder), compiled beside the view; its remembered sizes are the real module.
svelteCompile(
  readFileSync('src/lib/components/LoadBox.svelte', 'utf8').replace(
    "from '../componentruntime/sizememory.js'",
    `from '${fileURL('src/lib/componentruntime/sizememory.js')}'`,
  ),
  'LoadBox.svelte',
  join(dir, 'loadbox.js'),
);
// SourceEditor — the source box. Monaco does not load under jsdom, so the
// component falls back to its textarea here (the id and the bound value the
// driver reads are the same either way).
svelteCompile(
  readFileSync('src/lib/components/SourceEditor.svelte', 'utf8').replace(
    "from '../editor/monaco.js'",
    `from '${fileURL('src/lib/editor/monaco.js')}'`,
  ).replace(
    "from '../strings/index.js'",
    `from '${fileURL('src/lib/strings/index.js')}'`,
  ),
  'SourceEditor.svelte',
  join(dir, 'sourceeditor.js'),
);
const { compileModule: compileExpandable } = await import('svelte/compiler');
writeFileSync(join(dir, 'expandable.svelte.js'), compileExpandable(readFileSync('src/lib/expandable.svelte.js', 'utf8').replace("from './strings/index.js'", `from '${fileURL('src/lib/strings/index.js')}'`), { filename: 'expandable.svelte.js', generate: 'client' }).js.code);
svelteCompile(
  readFileSync('src/lib/components/PreviewOverlay.svelte', 'utf8').replace(
    "from '../strings/index.js'",
    `from '${fileURL('src/lib/strings/index.js')}'`,
  ).replace("from '../portal.js'", `from '${fileURL('src/lib/portal.js')}'`),
  'PreviewOverlay.svelte',
  join(dir, 'previewoverlay.js'),
);
svelteCompile(readFileSync('src/lib/components/Chip.svelte', 'utf8'), 'Chip.svelte', join(dir, 'chip.js'));
const rbSrc = readFileSync('src/lib/views/ReportsBuilder.svelte', 'utf8')
  .replace("from '../components/Chip.svelte'", "from './chip.js'")
  .replace("from '../components/PreviewOverlay.svelte'", "from './previewoverlay.js'")
  .replace("from '../components/LoadBox.svelte'", "from './loadbox.js'")
  .replace("from '../components/SourceEditor.svelte'", "from './sourceeditor.js'")
  .replace("from '../editor/templateCompletions.js'", `from '${fileURL('src/lib/editor/templateCompletions.js')}'`)
  .replace("from '../editor/completionSources.js'", `from '${fileURL('src/lib/editor/completionSources.js')}'`)
  .replace("from '../services.js'", `from '${fileURL('src/lib/services.js')}'`)
  .replace("from '../players.js'", `from '${fileURL('src/lib/players.js')}'`)
  .replace("from '../viewstate.svelte.js'", `from '${fileURL('src/lib/viewstate.svelte.js')}'`)
  .replace("from '../components/MatchPicker.svelte'", "from './matchpicker.js'")
  .replace("from '../components/PlayerPicker.svelte'", "from './components/PlayerPicker.js'")
  .replace("from '../components/HelpButton.svelte'", "from './helpbutton.js'")
  .replace("from '../fillheight.js'", `from '${fileURL('src/lib/fillheight.js')}'`)
  .replace("from '../expandable.svelte.js'", `from '${fileURL(join(dir, 'expandable.svelte.js'))}'`)
  .replace("from '../strings/index.js'", `from '${fileURL('src/lib/strings/index.js')}'`);
svelteCompile(rbSrc.replace(/from '\.\.\/components\/(\w+)\.svelte'/g, "from './components/$1.js'").replace(/from '\.\.\//g, "from './"), 'ReportsBuilder.svelte', join(dir, 'reportsbuilder-bundle.js'));

const { mount, unmount } = await import('svelte');
const mod = await import(pathToFileURL(join(dir, 'reportsbuilder-bundle.js')).href);
const viewstate = await import(pathToFileURL('src/lib/viewstate.svelte.js').href);

const sleep = (ms = 50) => new Promise((r) => setTimeout(r, ms));

let failures = 0;
function check(name, cond, detail = '') {
  if (cond) console.log('  ok   ' + name);
  else {
    failures++;
    console.log('  FAIL ' + name + (detail ? ' — ' + detail : ''));
  }
}
const click = (el) => el.dispatchEvent(new dom.window.MouseEvent('click', { bubbles: true }));
const $ = (sel, scope) => [...(scope || root).querySelectorAll(sel)];
const setInput = async (el, value) => {
  el.value = value;
  el.dispatchEvent(new dom.window.Event('input', { bubbles: true }));
  await sleep();
};
const setSelect = async (el, value) => {
  el.value = value;
  el.dispatchEvent(new dom.window.Event('change', { bubbles: true }));
  await sleep();
};
const setCheck = async (el, on) => {
  el.checked = on;
  el.dispatchEvent(new dom.window.Event('change', { bubbles: true }));
  await sleep();
};

// --- The scripted backend ---------------------------------------------------
const BUILTIN = {
  id: 'match.md', title: 'Match report', scope: 'match',
  origin: 'builtin', body: 'builtin body',
};
const USER = {
  id: 'my-summary', title: 'My summary', scope: 'player',
  origin: 'user', body: 'user body',
};
const PLUGIN = {
  id: 'plug-tpl', title: 'Plugin report', scope: 'profile',
  origin: 'plugin', body: 'plugin body',
};
// The served catalog mutates with the mutators, exactly as the store
// would: a create appends, an update replaces, a delete drops.
let TPLS = [BUILTIN, USER, PLUGIN];

const savedPayloads = [];
const deletedIds = [];
const draftCalls = [];
let minted = 0;

bindings.handlers.ListReportTemplates = () => TPLS.map((t) => ({ ...t }));
bindings.handlers.ListMaps = () => [
  { map: 'de_ancient', matchCount: 2, roundCount: 10 },
  { map: 'de_mirage', matchCount: 1, roundCount: 8 },
];
bindings.handlers.ListMatches = () => [
  {
    id: 13, status: 'ready', map: 'de_cache', scoreCT: 13, scoreT: 9,
    realRounds: 22, durationS: 2400, ctName: 'Alpha', tName: 'Beta',
  },
];
bindings.handlers.ListPlayers = () => [
  { steamId: '76561198000000001', name: 'amy', matches: 3, lastSeen: '' },
  { steamId: '76561198000000002', name: 'bot', matches: 1, isBot: true },
];
bindings.handlers.GetRounds = () => [{ number: 1 }, { number: 2 }, { number: 3 }];
bindings.handlers.SaveReportTemplate = (t) => {
  savedPayloads.push({ ...t });
  // The Go side mints a FRESH slug on every create (de-duped against
  // every id in play) — the stub mirrors that with a counter so the
  // keyed list can never see a duplicate id.
  const saved = { ...t, id: t.id || `minted-template-${++minted}`, origin: 'user' };
  TPLS = t.id ? TPLS.map((x) => (x.id === t.id ? saved : x)) : [...TPLS, saved];
  return saved;
};
bindings.handlers.DeleteReportTemplate = (id) => {
  deletedIds.push(id);
  TPLS = TPLS.filter((x) => x.id !== id);
  return null;
};
// The builtin edit and restore (owner ruling 44): the override replaces the
// body of the one served builtin; restore brings its shipped body back.
const builtinCalls = [];
const SHIPPED_BODY = { 'match.md': 'builtin body' };
bindings.handlers.SaveBuiltinReport = (id, body) => {
  builtinCalls.push({ op: 'save', id, body });
  TPLS = TPLS.map((x) => (x.id === id ? { ...x, body, edited: true } : x));
  return { ...TPLS.find((x) => x.id === id) };
};
bindings.handlers.RestoreBuiltinReport = (id) => {
  builtinCalls.push({ op: 'restore', id });
  TPLS = TPLS.map((x) => (x.id === id ? { ...x, body: SHIPPED_BODY[id], edited: false } : x));
  return { ...TPLS.find((x) => x.id === id) };
};
bindings.handlers.RenderReportDraft = (scope, body, matchId, steamId, mapName) => {
  draftCalls.push({ scope, body, matchId, steamId, mapName });
  return `DRAFT ${scope} ${body} ${matchId} ${steamId} ${mapName}`;
};

let root = null;
let inst = null;
async function mountRB() {
  if (inst) {
    await unmount(inst);
    inst = null;
    root.remove();
  }
  root = document.createElement('div');
  document.body.appendChild(root);
  inst = mount(mod.default, {
    target: root,
    props: { openDocs: (s) => (globalThis.__docs = [...(globalThis.__docs || []), s]) },
  });
  await sleep(160); // mount + the template/match/player reads
  return root;
}

viewstate.resetViewState();
const r = await mountRB();

console.log('A. mount shape — header + help target over the two-panel grid');
{
  check('the header names the view and carries the shared head note',
    r.querySelector('.view-header h1')?.textContent.trim() === 'Reports builder' &&
      !!r.querySelector('.rb-head-note'),
    r.querySelector('.view-header h1')?.textContent.trim());
  const hdr = r.querySelector('.view-header');
  const help = hdr?.querySelector(':scope > button[aria-label="Help for this view"]');
  check('the ? is the header’s LAST element right of the .spacer (shared HelpButton)',
    !!help && hdr.lastElementChild === help && !!hdr.querySelector(':scope > .spacer') &&
      !!help.querySelector('.codicon-question'),
    hdr ? [...hdr.children].map((c) => c.className || c.tagName).join(' | ') : 'no header');
  const docs0 = (globalThis.__docs || []).length;
  click(help);
  await sleep();
  check('clicking it opens the guide at the reports-builder section',
    (globalThis.__docs || []).length === docs0 + 1 &&
      (globalThis.__docs || []).at(-1) === 'reports-builder',
    JSON.stringify((globalThis.__docs || []).slice(docs0)));
  check('ONE .rb-grid holds the list panel and a right column of editor + preview',
    !!r.querySelector('.rb-grid > .panel.rb-list') &&
      !!r.querySelector('.rb-grid > .rb-right > section.panel.rb-editor') &&
      !r.querySelector('.rb-preview'),
    r.querySelector('.rb-grid') ? 'shaped' : 'no .rb-grid');
}

console.log('B. the list renders every template with its origin chip, in the served order');
{
  const rows = $('.rb-row');
  check('three rows, one per served template',
    rows.length === 3, `${rows.length} rows`);
  check('titles render in the served order',
    rows.map((x) => x.querySelector('.rb-row-title').textContent.trim()).join('|') ===
      'Match report|My summary|Plugin report',
    rows.map((x) => x.querySelector('.rb-row-title').textContent.trim()).join('|'));
  check('every row carries its scope chip; a built-in or plugin row adds its origin marker, a user row none',
    rows.every((x) => {
      const chips = [...x.querySelectorAll('.rb-row-sub .chip')].map((c) => c.textContent.trim());
      return chips.length >= 1 && chips[0] !== '';
    }),
    rows.map((x) => [...x.querySelectorAll('.rb-row-sub .chip')].map((c) => c.textContent.trim()).join('/')).join(' | '));
  const origins = rows.map((x) => x.querySelectorAll('.rb-row-sub .chip')[1]?.textContent.trim() ?? '');
  check('the origin markers read built-in / plugin; a user row carries none',
    JSON.stringify(origins) === JSON.stringify(['built-in', '', 'plugin']),
    JSON.stringify(origins));
  const withTrash = rows.filter((x) => x.querySelector('.rb-row-acts .codicon-trash'));
  check('only the user row carries a trash button (built-ins and plugins never do)',
    withTrash.length === 1 &&
      withTrash[0].querySelector('.rb-row-title').textContent.trim() === 'My summary',
    `${withTrash.length} trash rows`);
}

console.log('C. the origin group and the title search narrow the list (client-side)');
{
  // The filters live in a popover (efa1cdd): open it, then the Origin group is its first group.
  click(r.querySelector('.codicon-filter').closest('button'));
  await sleep(60);
  const boxes = [...r.querySelectorAll('.bld-filter-pop .bld-filter-group')[0].querySelectorAll('input[type="checkbox"]')];
  check('the Origin group starts UNFILTERED — all three boxes checked',
    boxes.length === 3 && boxes.every((b) => b.checked), `${boxes.length} boxes`);
  const search = $('.rb-list input[type="search"]')[0];
  await setCheck(boxes[0], false); // Built-in off
  check('Built-in off → the two non-built-ins remain',
    $('.rb-row').length === 2 &&
      !r.textContent.includes('Match report'),
    `${$('.rb-row').length} rows`);
  await setCheck(boxes[1], false); // Custom off
  check('Custom off too → only the plugin row',
    $('.rb-row').length === 1 &&
      $('.rb-row')[0].querySelector('.rb-row-title').textContent.trim() === 'Plugin report',
    `${$('.rb-row').length} rows`);
  await setCheck(boxes[2], false); // Plugin off
  check('every box off → the honest empty state, never a blank panel',
    $('.rb-row').length === 0 &&
      r.textContent.includes('No templates to show.'),
    r.querySelector('.rb-list')?.textContent.slice(0, 120));
  await setCheck(boxes[0], true);
  await setCheck(boxes[1], true);
  await setCheck(boxes[2], true);
  check('all three back on → the whole catalog returns',
    $('.rb-row').length === 3, `${$('.rb-row').length} rows`);
  await setInput(search, 'my');
  check('the title search narrows by title',
    $('.rb-row').length === 1 &&
      $('.rb-row')[0].querySelector('.rb-row-title').textContent.trim() === 'My summary',
    `${$('.rb-row').length} rows`);
  await setInput(search, 'zzz');
  check('a search that matches nothing names the query instead of a blank list',
    $('.rb-row').length === 0 && r.textContent.includes('No templates match'),
    r.querySelector('.rb-list')?.textContent.slice(0, 140));
  await setInput(search, '');
}

console.log('D. the editor form — field order and vocabularies');
{
  const labels = $('.rb-fields .field-label').map((l) => l.textContent.trim());
  check('field order is Title, Scope, Template body',
    JSON.stringify(labels) === JSON.stringify(['Title', 'Scope', 'Template body']),
    JSON.stringify(labels));
  const scope = $('#rb-scope')[0];
  // Profile and map are report scopes too (the career document for one
  // player; the map document for one map).
  check('the Scope select offers match / profile / map in that order (player and round are retired)',
    [...scope.options].map((o) => o.value).join(',') === 'match,profile,map',
    [...scope.options].map((o) => o.value).join(','));
  check('no Format select: a report is Markdown, one format',
    $('#rb-format').length === 0);
  const body = $('#rb-body')[0];
  check('the body is a monospace, unspellchecked power surface with no chrome hint',
    body.classList.contains('mono') && body.getAttribute('spellcheck') === 'false' &&
      !body.getAttribute('placeholder'),
    `${body.className} / placeholder=${body.getAttribute('placeholder')}`);
  check('the editor starts on the New template card with an empty user form',
    r.querySelector('.rb-right h2')?.textContent.trim() === 'New template' &&
      $('#rb-title')[0].value === '' && !r.querySelector('.rb-editor .row-between .chip.accent'),
    r.querySelector('.rb-right h2')?.textContent.trim());
}

console.log('E. built-ins edit in place (owner ruling 44); plugin rows fork on save');
{
  // Load the built-in.
  click($('.rb-row')[0].querySelector('.rb-row-main'));
  await sleep();
  // The editor's own chips (the list rows carry their own edited marks).
  const hasChip = (text) => [...r.querySelectorAll('.rb-right .chip')].some((c) => c.textContent.trim() === text);
  check('the built-in loads with its built-in chip, unedited, and Save disabled while clean',
    r.querySelector('.rb-editor .row-between .chip.accent')?.textContent.trim() === 'built-in' &&
      !hasChip('edited') &&
      $('.rb-actions button.primary')[0].disabled === true,
    `${r.querySelector('.rb-editor .row-between .chip.accent')?.textContent.trim()} / disabled=${$('.rb-actions button.primary')[0].disabled}`);
  check('its text is editable; its title and scope stay as shipped (readonly / disabled)',
    $('#rb-body')[0].readOnly === false && $('#rb-title')[0].readOnly === true &&
      $('#rb-scope')[0].disabled === true,
    `body RO=${$('#rb-body')[0].readOnly} title RO=${$('#rb-title')[0].readOnly} scope disabled=${$('#rb-scope')[0].disabled}`);
  check('an unedited built-in offers no restore control',
    [...r.querySelectorAll('.rb-destructive button')].every((b) => b.textContent.trim() !== 'Restore to default'),
    '');
  check('a built-in never offers a delete anywhere',
    $('.rb-actions .codicon-trash').length === 0 &&
      $('.rb-row')[0].querySelector('.codicon-trash') === null,
    `actions=${$('.rb-actions .codicon-trash').length} row0=${!!$('.rb-row')[0].querySelector('.codicon-trash')}`);
  check('a built-in offers no Copy (it is edited in place)',
    ![...r.querySelectorAll('.rb-destructive button')].some((b) => b.textContent.trim() === 'Copy'),
    [...r.querySelectorAll('.rb-destructive button')].map((b) => b.textContent.trim()).join(' | '));

  // Edit the text and save: the edit is stored as the built-in's override.
  const EDIT = 'builtin body\n<!-- my edit -->';
  await setInput($('#rb-body')[0], EDIT);
  check('editing the text enables Save', $('.rb-actions button.primary')[0].disabled === false, '');
  click($('.rb-actions button.primary')[0]);
  await sleep(80);
  const saveCall = builtinCalls.at(-1);
  check('Save stores the edit as the built-in override: SaveBuiltinReport(id, text)',
    saveCall?.op === 'save' && saveCall.id === 'match.md' && saveCall.body === EDIT,
    JSON.stringify(saveCall));
  check('after the save the built-in shows the edited chip, Save is clean, and the list marks it',
    hasChip('edited') && $('.rb-actions button.primary')[0].disabled === true &&
      $('.rb-row')[0].textContent.includes('edited'),
    `edited=${hasChip('edited')} disabled=${$('.rb-actions button.primary')[0].disabled}`);
  check('the edited built-in offers Restore to default beside Save',
    [...r.querySelectorAll('.rb-destructive button')].some((b) => b.textContent.trim() === 'Restore to default'),
    '');

  // Restore to default asks first through the shared ConfirmDialog: cancel,
  // Escape and a backdrop click send no restore and keep the edit; only the
  // Restore button in the prompt restores the shipped text.
  const rcOpen = () => !!document.querySelector('.cf-actions');
  const rcBtn = (label) => {
    const bar = document.querySelector('.cf-actions');
    return bar && [...bar.querySelectorAll('button')].find((b) => b.textContent.trim() === label);
  };
  const restoreControl = () => [...r.querySelectorAll('.rb-destructive button')].find((b) => b.textContent.trim() === 'Restore to default');
  const restoreCalls = () => builtinCalls.filter((c) => c.op === 'restore');
  click(restoreControl());
  await sleep();
  check('Restore to default opens the ConfirmDialog naming the template and the lost changes; nothing is restored yet',
    rcOpen() && document.body.textContent.includes('Restore to default?') &&
      document.body.textContent.includes('"Match report"') &&
      document.body.textContent.includes('Your changes will be lost.') && restoreCalls().length === 0,
    `open=${rcOpen()} calls=${restoreCalls().length}`);
  click(rcBtn('Cancel'));
  await sleep();
  check('cancel dismisses the restore prompt, restores nothing, and keeps the edit',
    !rcOpen() && restoreCalls().length === 0 && !!restoreControl(), `open=${rcOpen()} calls=${restoreCalls().length}`);
  click(restoreControl());
  await sleep();
  document.querySelector('.dlg-panel')?.dispatchEvent(new dom.window.KeyboardEvent('keydown', { key: 'Escape', bubbles: true }));
  await sleep();
  check('Escape dismisses the restore prompt and restores nothing', !rcOpen() && restoreCalls().length === 0, `calls=${restoreCalls().length}`);
  click(restoreControl());
  await sleep();
  click(document.querySelector('.dlg-back'));
  await sleep();
  check('a backdrop click dismisses the restore prompt and restores nothing', !rcOpen() && restoreCalls().length === 0, `calls=${restoreCalls().length}`);
  click(restoreControl());
  await sleep();
  click(rcBtn('Restore'));
  await sleep(80);
  const restoreCall = builtinCalls.at(-1);
  check('Restore to default calls RestoreBuiltinReport and the shipped text is back in the editor',
    restoreCall?.op === 'restore' && restoreCall.id === 'match.md' && $('#rb-body')[0].value === SHIPPED_BODY['match.md'] &&
      !hasChip('edited'),
    `${JSON.stringify(restoreCall)} body=${$('#rb-body')[0].value}`);
  check('the restored built-in is unedited again: Save disabled, no restore control',
    $('.rb-actions button.primary')[0].disabled === true &&
      [...r.querySelectorAll('.rb-destructive button')].every((b) => b.textContent.trim() !== 'Restore to default'),
    '');
  // Load the plugin row (last row).
  click($('.rb-row')[2].querySelector('.rb-row-main'));
  await sleep();
  check('the plugin row wears the read-only source chip and keeps Save live (it forks)',
    r.querySelector('.rb-editor .row-between .chip.accent')?.textContent.trim() === 'read-only source' &&
      r.querySelector('.rb-editor .row-between .chip.accent').getAttribute('title')?.startsWith('Plugin templates are read-only') &&
      $('.rb-actions button.primary')[0].disabled === false,
    `${r.querySelector('.rb-editor .row-between .chip.accent')?.textContent.trim()} / disabled=${$('.rb-actions button.primary')[0].disabled}`);
  const before = savedPayloads.length;
  click($('.rb-actions button.primary')[0]);
  await sleep(80);
  const payload = savedPayloads[before];
  check('saving a plugin row sends id "" — a fork, never a write to the source',
    !!payload && payload.id === '' && payload.origin === 'user',
    JSON.stringify(payload));
  check('the fork lands as your own row — the read-only chip is gone and the editor holds it',
    !!payload && r.querySelector('.rb-editor .row-between .chip.accent') === null &&
      $('.rb-row.active').length === 1,
    `chip=${r.querySelector('.rb-editor .row-between .chip.accent')?.textContent.trim()} active=${$('.rb-row.active').length}`);
}

console.log('F. delete is the user control — bottom-left, positives right');
{
  // Select the original user row (title "My summary" — the fork above
  // appended a fifth row, so find it by title).
  const userRow = $('.rb-row').find(
    (x) => x.querySelector('.rb-row-title').textContent.trim() === 'My summary',
  );
  click(userRow.querySelector('.rb-row-main'));
  await sleep();
  const actions = $('.rb-actions')[0];
  check('the actions line: the destructive slot LEFT; the preview target, Preview and Save RIGHT, in that order',
    actions.firstElementChild.classList.contains('rb-left') &&
      !!actions.firstElementChild.querySelector('.rb-destructive') &&
      !!actions.lastElementChild.classList.contains('toolbar') &&
      !!actions.querySelector('.rb-destructive .codicon-trash') &&
      !!actions.querySelector('.rb-bottom .rb-targets') &&
      !!actions.querySelector('.rb-bottom > button') &&
      !r.querySelector('.rb-target-bar') &&
      (() => { const kids = [...actions.querySelector('.rb-bottom').children]; const ix = (f) => kids.findIndex(f); return ix((c) => c.classList.contains('rb-targets')) < ix((c) => c.classList.contains('primary') === false && c.tagName === 'BUTTON') && ix((c) => c.classList.contains('primary')) === kids.length - 1; })(),
    [...actions.children].map((c) => c.className).join(' | '));
  check('the editor delete names the row it deletes',
    actions.querySelector('.rb-destructive button').getAttribute('aria-label') === 'Delete My summary',
    actions.querySelector('.rb-destructive button').getAttribute('aria-label'));
  {
    const group = [...actions.querySelector('.rb-destructive').children];
    check(
      'Copy is the destructive group’s LAST control, right of Delete (bottom-left of the editor)',
      group.length === 2 &&
        group[1].textContent.trim() === 'Copy' &&
        group[1].getAttribute('aria-label') === 'Copy My summary' &&
        !group[1].querySelector('.codicon-trash'),
      JSON.stringify(group.map((k) => k.className + ':' + k.textContent.trim())),
    );
  }
  check('the user row offers NO read-only chip',
    r.querySelector('.rb-editor .row-between .chip.accent') === null,
    r.querySelector('.rb-editor .row-between .chip.accent')?.textContent.trim());
  // Copy stores a NEW template from the one open and opens it (the
  // copy-naming rule); the original row is re-opened for the delete flow
  // below, which names it in the prompt.
  const copyCtl = () =>
    [...actions.querySelector('.rb-destructive').children].find((k) => k.textContent.trim() === 'Copy');
  const beforeCopy = savedPayloads.length;
  click(copyCtl());
  await sleep(80);
  const copyPayload = savedPayloads[beforeCopy];
  check(
    'Copy stores a NEW template: an empty id, your own origin and the -copy title',
    !!copyPayload && copyPayload.id === '' && copyPayload.origin === 'user' && copyPayload.title === 'My summary-copy',
    JSON.stringify(copyPayload),
  );
  check('the copy opens in the editor under its new title',
    $('#rb-title')[0]?.value === 'My summary-copy',
    $('#rb-title')[0]?.value);
  const copyRow = $('.rb-row').find((x) => x.querySelector('.rb-row-title').textContent.trim() === 'My summary');
  click(copyRow.querySelector('.rb-row-main'));
  await sleep();
  check('re-opening the original leaves Copy offering its own -copy again',
    $('#rb-title')[0]?.value === 'My summary' && !!copyCtl(),
    $('#rb-title')[0]?.value);
  // Every delete asks first through the shared ConfirmDialog (the dialog
  // renders into the document): cancel, Escape and a backdrop click send
  // nothing and the row stays; only the confirm button deletes.
  const cfOpen = () => !!document.querySelector('.cf-actions');
  const cfBtn = (label) => {
    const bar = document.querySelector('.cf-actions');
    return bar && [...bar.querySelectorAll('button')].find((b) => b.textContent.trim() === label);
  };
  const delBtn = () => $('.rb-actions .rb-destructive button')[0];
  const userRowLeft = () => $('.rb-row').some((x) => x.querySelector('.rb-row-title').textContent.trim() === 'My summary');
  const before = deletedIds.length;
  click(delBtn());
  await sleep();
  check('the editor delete opens the ConfirmDialog naming the template; nothing is sent yet',
    cfOpen() && document.body.textContent.includes('Delete template?') &&
      document.body.textContent.includes('"My summary"') && deletedIds.length === before,
    document.body.textContent.slice(0, 160));
  click(cfBtn('Cancel'));
  await sleep();
  check('cancel dismisses the prompt, sends no delete, and the row stays',
    !cfOpen() && deletedIds.length === before && userRowLeft(), `open=${cfOpen()} calls=${deletedIds.length - before}`);
  click(delBtn());
  await sleep();
  document.querySelector('.dlg-panel')?.dispatchEvent(new dom.window.KeyboardEvent('keydown', { key: 'Escape', bubbles: true }));
  await sleep();
  check('Escape dismisses the prompt and sends no delete', !cfOpen() && deletedIds.length === before, `calls=${deletedIds.length - before}`);
  click(delBtn());
  await sleep();
  click(document.querySelector('.dlg-back'));
  await sleep();
  check('a backdrop click dismisses the prompt and sends no delete', !cfOpen() && deletedIds.length === before, `calls=${deletedIds.length - before}`);
  click(delBtn());
  await sleep();
  click(cfBtn('Delete'));
  await sleep(120);
  check('deleting calls DeleteReportTemplate with the row id and the row leaves',
    deletedIds.length === before + 1 && deletedIds[before] === 'my-summary' &&
      !$('.rb-row').some((x) => x.querySelector('.rb-row-title').textContent.trim() === 'My summary'),
    JSON.stringify(deletedIds.slice(before)));
  check('the editor falls back to a fresh New template card after the delete',
    r.querySelector('.rb-right h2')?.textContent.trim() === 'New template',
    r.querySelector('.rb-right h2')?.textContent.trim());
}

console.log('G. create flow — New, the fields, Save sends id "" and the row lands');
{
  click($('.rb-list .row-between button')[0]); // New
  await sleep();
  check('New resets the editor to an empty user form with no chip and no delete',
    r.querySelector('.rb-right h2')?.textContent.trim() === 'New template' &&
      $('#rb-title')[0].value === '' && !r.querySelector('.rb-editor .row-between .chip.accent') &&
      $('.rb-actions .codicon-trash').length === 0,
    `${r.querySelector('.rb-right h2')?.textContent.trim()} trash=${$('.rb-actions .codicon-trash').length}`);
  await setInput($('#rb-title')[0], 'Career recap');
  await setSelect($('#rb-scope')[0], 'profile');
  await setInput($('#rb-body')[0], 'round body {{.Match.Map}}');
  const before = savedPayloads.length;
  click($('.rb-actions button.primary')[0]);
  await sleep(140);
  const payload = savedPayloads[before];
  check('Save sends the whole form with id "" and origin "user" (Go mints the id)',
    !!payload && payload.id === '' && payload.origin === 'user' &&
      payload.title === 'Career recap' && payload.scope === 'profile' &&
      !('format' in payload) && payload.body === 'round body {{.Match.Map}}',
    JSON.stringify(payload));
  check('the minted template lands in the list and the editor holds it',
    !!payload &&
      $('.rb-row').some((x) => x.querySelector('.rb-row-title').textContent.trim() === 'Career recap') &&
      r.querySelector('.rb-right h2')?.textContent.trim() === 'Edit template',
    `${$('.rb-row').length} rows / ${r.querySelector('.rb-right h2')?.textContent.trim()}`);
  check('a clean stored row reads Saved on the button',
    $('.rb-actions button.primary')[0].textContent.includes('Saved'),
    $('.rb-actions button.primary')[0].textContent.trim());
}

console.log('H. preview gating — never a fabricated target, the DRAFT body renders');
{
  viewstate.resetViewState();
  const p = await mountRB();
  const previewBtn = () => $('.rb-bottom > button')[0]; // Play leads Preview
  check('Preview is DISABLED on a fresh mount — no target is chosen for you',
    previewBtn().disabled === true,
    `disabled=${previewBtn().disabled}`);
  check('the preview button leads with the PLAY codicon',
    previewBtn().querySelector('.swap-label .codicon-play') !== null,
    previewBtn().innerHTML.slice(0, 160));
  // A body with no target is still not previewable (never fabricated).
  await setInput($('#rb-body')[0], 'draft body only');
  check('a typed body with no target stays gated',
    previewBtn().disabled === true,
    `disabled=${previewBtn().disabled}`);
  // Pick the match through the canonical MatchPicker.
  click($('.mp-trigger')[0]);
  await sleep(60);
  click($('.mp-opt')[0]);
  await sleep(80);
  check('picking a match enables Preview (still no render yet)',
    previewBtn().disabled === false && $('.rb-doc').length === 0,
    `disabled=${previewBtn().disabled} docs=${$('.rb-doc').length}`);
  const before = draftCalls.length;
  click(previewBtn());
  await sleep(100);
  const call = draftCalls[before];
  check('Preview calls RenderReportDraft with the DRAFT body and the chosen match',
    !!call && call.body === 'draft body only' && call.scope === 'match' && call.matchId === 13,
    JSON.stringify(call));
  check('the composed document renders in the preview panel',
    $('.rb-doc', document.body).length === 1 && $('.rb-doc', document.body)[0].textContent.startsWith('DRAFT match'),
    $('.rb-doc', document.body)[0]?.textContent.slice(0, 60));
  // The render funnel refuses while the target's analysis is behind (the
  // Go side's entry check) with ONE plain-domain copy; the preview shows it
  // in its error slot — the same copy the stored render refuses with.
  {
    const refusal = "this report's data is out of date — the analysis for it is still updating. Try again once it's ready";
    const realDraft = bindings.handlers.RenderReportDraft;
    bindings.handlers.RenderReportDraft = () => Promise.reject(new Error(refusal));
    try {
      click(previewBtn());
      await sleep(100);
      const alert = [...document.querySelectorAll('p.error[role="alert"]')].find((p) => p.textContent.includes('out of date'));
      check('a refused draft preview shows the refusal copy in the error slot',
        !!alert && alert.textContent.trim() === refusal,
        alert ? alert.textContent.trim() : 'no error slot');
    } finally {
      bindings.handlers.RenderReportDraft = realDraft;
    }
  }
  await setInput($('#rb-body')[0], 'edited');
  check('editing the body clears the stale document (never a preview of an older draft)',
    $('.rb-doc', document.body).length === 0 &&
      document.body.textContent.includes('Nothing previewed yet'),
    `${$('.rb-doc', document.body).length} docs`);
  // Profile scope: the player field appears and gates the preview.
  await setSelect($('#rb-scope')[0], 'profile');
  check('profile scope adds a player field and gates Preview until it is chosen',
    !!$('#rb-player')[0] && previewBtn().disabled === true,
    `player=${!!$('#rb-player')[0]} disabled=${previewBtn().disabled}`);
  click($('.pp-trigger')[0]);
  await sleep(60);
  check('the player list offers only humans (the bot row never offers itself)',
    $('.pp-opt').length === 1 && $('.pp-opt')[0].textContent.includes('amy'),
    `${$('.pp-opt').length} options`);
  click($('.pp-opt')[0]);
  await sleep(80);
  check('choosing the player re-enables Preview',
    previewBtn().disabled === false &&
      $('.pp-trigger')[0].textContent.includes('amy'),
    `disabled=${previewBtn().disabled} trigger=${$('.pp-trigger')[0].textContent.trim()}`);
  // The retired round scope has no round field in any scope (owner ruling, 2026-12-03).
  check('no round field: the round scope is retired', !p.querySelector('#rb-round'));

  // The map scope: a map box appears and gates Preview until a map is
  // picked from the library's own map names.
  await setSelect($('#rb-scope')[0], 'map');
  check('map scope adds a map box and gates Preview until it is chosen',
    !!$('#rb-map')[0] && previewBtn().disabled === true,
    `map=${!!$('#rb-map')[0]} disabled=${previewBtn().disabled}`);
  click($('#rb-map')[0]);
  await sleep(60);
  await setInput($('.mp-search')[0], 'ancient');
  await sleep(60);
  check('the map box offers the library maps',
    $('#rb-map-list .mp-opt').length === 1 && $('#rb-map-list .mp-opt')[0].textContent.includes('de_ancient'),
    `${$('#rb-map-list .mp-opt').length} options`);
  click($('#rb-map-list .mp-opt')[0]);
  await sleep(80);
  check('choosing the map re-enables Preview',
    previewBtn().disabled === false && !!$('#rb-map')[0],
    `disabled=${previewBtn().disabled}`);
  const beforeMapPreviews = draftCalls.length;
  click(previewBtn());
  await sleep(100);
  const mapCall = draftCalls[beforeMapPreviews];
  check('the map preview renders the DRAFT body against the chosen map',
    !!mapCall && mapCall.scope === 'map' && mapCall.body === 'edited' && mapCall.mapName === 'de_ancient',
    JSON.stringify(mapCall));
}

console.log('I. viewstate round-trip through the process-scoped registry');
{
  viewstate.resetViewState();
  await mountRB();
  await setInput($('.rb-list input[type="search"]')[0], 'my');
  await setInput($('#rb-title')[0], 'Restored title');
  await setInput($('#rb-body')[0], 'restored body');
  click($('.mp-trigger')[0]);
  await sleep(60);
  click($('.mp-opt')[0]);
  await sleep(80);
  await unmount(inst);
  inst = null;
  root.remove();
  const b = await mountRB(); // same process — the registry survives
  check('the search text, the form and the preview target all restore',
    $('.rb-list input[type="search"]')[0].value === 'my' &&
      $('#rb-title')[0].value === 'Restored title' &&
      $('#rb-body')[0].value === 'restored body' &&
      !!b.querySelector('.mp-trigger-map'),
    `query=${$('.rb-list input[type="search"]')[0].value} title=${$('#rb-title')[0].value}`);
  check('the restored target keeps Preview live (nothing was fabricated in between)',
    $('.rb-bottom > button')[0].disabled === false,
    `disabled=${$('.rb-bottom > button')[0].disabled}`);
  viewstate.resetViewState();
  await mountRB();
  check('resetViewState() → a fresh mount starts empty with no target',
    $('.rb-list input[type="search"]')[0].value === '' &&
      $('#rb-title')[0].value === '' &&
      $('.rb-bottom > button')[0].disabled === true,
    `query=${$('.rb-list input[type="search"]')[0].value} title=${$('#rb-title')[0].value}`);
}

console.log('J. the editor card owns the expand toggle; the body box has none');
{
  const card = root.querySelector('.rb-editor');
  const tg = card?.querySelector('.card-expand');
  check('the editor card carries the expand toggle, and the body box has none',
    !!tg && !card.querySelector('#rb-body')?.closest('.source-wrap')?.querySelector('.source-expand'));
  click(tg);
  await sleep();
  check('the toggle expands the whole editor card', !!card?.classList.contains('editor-expanded'));
  card?.dispatchEvent(new dom.window.KeyboardEvent('keydown', { key: 'Escape', bubbles: true }));
  await sleep();
  check('Escape collapses the expanded editor card', !card?.classList.contains('editor-expanded'));
}

// --- Import refresh: a first-run import fills the target lists ----------------
// The builder stays mounted in the warm panes and reads its player and map lists
// once per mount. A first run mounts while the library is empty (the cache keeps
// those empty reads); the demo import then lands, and its job-done event must
// refill the map and player targets without a restart. No services.invalidate().
console.log('Import refresh: the map and player targets fill when a first-run import lands');
{
  const { fire } = await import(pathToFileURL('test/stubs/wails-runtime.mjs').href);
  const prevMaps = bindings.handlers.ListMaps;
  const prevPlayers = bindings.handlers.ListPlayers;
  const prevMatches = bindings.handlers.ListMatches;
  bindings.handlers.ListMaps = () => [];
  bindings.handlers.ListPlayers = () => [];
  bindings.handlers.ListMatches = () => [];
  fire('spectra:job-done', { jobId: 1 }); // the cache from earlier mounts is stale
  await mountRB();
  bindings.handlers.ListMaps = () => [{ map: 'de_imported', matchCount: 1, roundCount: 9 }];
  bindings.handlers.ListPlayers = () => [{ steamId: '76561198000000009', name: 'imported', matches: 1, lastSeen: '' }];
  bindings.handlers.ListMatches = () => [
    { id: 21, status: 'ready', map: 'de_imported', scoreCT: 5, scoreT: 4, realRounds: 9, durationS: 900, ctName: 'Gamma', tName: 'Delta' },
  ];
  fire('spectra:job-done', { jobId: 2 });
  await sleep(100);
  await setSelect($('#rb-scope')[0], 'map');
  click($('#rb-map')[0]);
  await sleep(60);
  await setInput($('.mp-search')[0], 'imp');
  await sleep(60);
  check('after the import the map target offers the imported map',
    $('#rb-map-list .mp-opt').length === 1 && $('#rb-map-list .mp-opt')[0].textContent.includes('de_imported'),
    `${$('#rb-map-list .mp-opt').length} options`);
  await setSelect($('#rb-scope')[0], 'match');
  click($('#rb-match')[0]);
  await sleep(60);
  check('after the import the match target lists the imported match',
    !!$('#mp-opt-21')[0] && $('.mp-opt').length === 1,
    $('.mp-opt').map((e) => e.id).join(','));
  await setSelect($('#rb-scope')[0], 'profile');
  await sleep(60);
  click($('#rb-player')[0]);
  await sleep(60);
  check('after the import the player target lists the imported player',
    $('[id^="pp-opt-"]').length === 1 && !!$('#pp-opt-76561198000000009')[0],
    $('[id^="pp-opt-"]').map((e) => e.id).join(','));
  bindings.handlers.ListMaps = prevMaps;
  bindings.handlers.ListPlayers = prevPlayers;
  bindings.handlers.ListMatches = prevMatches;
  fire('spectra:job-done', { jobId: 3 }); // leave the cache matching the restored stubs
}

// --- First paint (owner ruling: nothing holds first paint) --------------------
// With the template list read held, the frame draws at once with skeleton rows
// (no rb-hold body, no empty claim), and the rows fill in when the read lands.
console.log('First paint: the template list draws at once and fills in');
if (inst) {
  await unmount(inst);
  inst = null;
  root.remove();
}
services.invalidate();
const prevTplHandler = bindings.handlers.ListReportTemplates;
let releaseTpl;
const tplHeld = new Promise((res) => (releaseTpl = res));
bindings.handlers.ListReportTemplates = async () => {
  await tplHeld;
  return TPLS.map((t) => ({ ...t }));
};
root = document.createElement('div');
document.body.appendChild(root);
inst = mount(mod.default, { target: root, props: { openDocs: () => {} } });
await sleep(40);
const skelTpl = () => root.querySelectorAll('.rb-skel-row').length;
check(
  'held template list: skeleton rows drawn, no empty claim',
  skelTpl() === 5 && !root.querySelector('.rb-rows .rb-row') && !root.querySelector('[role="status"]'),
  `skel=${skelTpl()}`,
);
releaseTpl();
await sleep(120);
check(
  'template list lands: skeleton leaves and the rows fill in',
  skelTpl() === 0 && root.querySelectorAll('.rb-row').length > 0,
  `skel=${skelTpl()} rows=${root.querySelectorAll('.rb-row').length}`,
);
bindings.handlers.ListReportTemplates = prevTplHandler;

console.log('K. switching documents asks first only when the editor holds unsaved edits (owner ruling)');
{
  viewstate.resetViewState();
  const rr = await mountRB();
  const cfOpen = () => !!document.querySelector('.cf-actions');
  const cfBtn = (label) => {
    const bar = document.querySelector('.cf-actions');
    return bar && [...bar.querySelectorAll('button')].find((b) => b.textContent.trim() === label);
  };
  const titleOf = () => $('#rb-title')[0]?.value;
  const bodyOf = () => $('#rb-body')[0]?.value;
  const headingOf = () => rr.querySelector('.rb-right h2')?.textContent.trim();
  const rowByTitle = (t) =>
    $('.rb-row').find((x) => x.querySelector('.rb-row-title').textContent.trim() === t);
  const rowMain = (t) => rowByTitle(t)?.querySelector('.rb-row-main');

  // A fresh editor reads CLEAN (the baseline is the fresh form's own
  // snapshot): loading a template asks nothing.
  click(rowMain('Match report'));
  await sleep();
  check(
    'a fresh editor reads clean: clicking another template switches with no prompt',
    !cfOpen() && headingOf() === 'Edit template' && titleOf() === 'Match report',
    `open=${cfOpen()} heading=${headingOf()} title=${titleOf()}`,
  );
  click($('.rb-list .row-between button')[0]); // New
  await sleep();
  check(
    'a fresh editor reads clean: New switches with no prompt',
    !cfOpen() && headingOf() === 'New template' && titleOf() === '',
    `open=${cfOpen()} heading=${headingOf()} title=${titleOf()}`,
  );

  // Load a template of your own and edit it: the editor is dirty.
  click(rowMain('Career recap'));
  await sleep();
  await setInput($('#rb-body')[0], 'unsaved draft body');

  // Switching away asks first; nothing is replaced until the confirm.
  click(rowMain('Match report'));
  await sleep();
  check(
    'with unsaved edits, clicking another template opens the ConfirmDialog and switches nothing yet',
    cfOpen() &&
      document.body.textContent.includes('Discard unsaved changes?') &&
      document.body.textContent.includes('Your changes to this template will be lost.') &&
      headingOf() === 'Edit template' &&
      titleOf() === 'Career recap' &&
      bodyOf() === 'unsaved draft body',
    `open=${cfOpen()} heading=${headingOf()} title=${titleOf()} body=${bodyOf()}`,
  );

  // Cancel keeps the document and the edits.
  if (cfBtn('Cancel')) click(cfBtn('Cancel'));
  await sleep();
  check(
    'cancel keeps the same template and its unsaved edits',
    !cfOpen() && headingOf() === 'Edit template' && titleOf() === 'Career recap' && bodyOf() === 'unsaved draft body',
    `open=${cfOpen()} title=${titleOf()} body=${bodyOf()}`,
  );

  // A confirmed switch proceeds and the edits are gone.
  click(rowMain('Match report'));
  await sleep();
  if (cfBtn('Discard')) click(cfBtn('Discard'));
  await sleep(80);
  check(
    'a confirmed switch loads the other template and the unsaved edits are gone',
    !cfOpen() && headingOf() === 'Edit template' && titleOf() === 'Match report' && bodyOf() === SHIPPED_BODY['match.md'],
    `open=${cfOpen()} title=${titleOf()} body=${bodyOf()}`,
  );

  // The document already open: never a prompt, never a reload over the
  // edits in progress.
  await setInput($('#rb-body')[0], 'builtin edit in flight');
  click(rowMain('Match report'));
  await sleep();
  check(
    'clicking the template already open never prompts and keeps the edits',
    !cfOpen() && headingOf() === 'Edit template' && titleOf() === 'Match report' && bodyOf() === 'builtin edit in flight',
    `open=${cfOpen()} title=${titleOf()} body=${bodyOf()}`,
  );

  // New is exempt from the switch guard (owner ruling): its label already
  // means the edits go, so it switches at once even while the editor
  // holds the edit above — no ConfirmDialog.
  click($('.rb-list .row-between button')[0]); // New
  await sleep();
  check(
    'with unsaved edits, New switches immediately with no dialog (the edits go)',
    !cfOpen() && headingOf() === 'New template' && titleOf() === '' && bodyOf() === '',
    `open=${cfOpen()} heading=${headingOf()} title=${titleOf()} body=${bodyOf()}`,
  );
  await unmount(inst);
  inst = null;
  root.remove();
  root = null;
}

check('no runtime errors', errors.length === 0, errors.map((e) => e.message).join(' | '));
if (inst) await unmount(inst);
console.log(failures ? `\n${failures} FAILURE(S)` : '\nALL PASS');
process.exit(failures || errors.length ? 1 : 0);
