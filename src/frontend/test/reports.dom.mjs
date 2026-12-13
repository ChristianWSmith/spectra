import './compile-worker-node.mjs';
// jsdom driver for the Reports view (views/Reports.svelte, the builtin Reports
// component). The stats appendix is retired (owner ruling, 2026-12-03): the
// view offers the templates and Save, and the saved file is the rendered
// Markdown body alone.
//   A. the template grid (scope and origin chips, no format chip), no
//      appendix surface, and Save writes the Markdown body as a .md file;
//   H (retired, 2026-12-03): the player picker's statline section pinned
//      the player scope, which is gone; the picker's compound-per-half
//      rule is pinned by the match document now (report_test.go);
//   I. the header `?` opens the guide at the reports section;
//   J. origin surfacing: builtin + user + plugin cards render, select, and a
//      stale tplId heals;
//   K. a render that refuses (its data is out of date) puts the copy in the
//      error banner and saves nothing;
//   First paint: the template grid draws at once and fills in.
//
// services.js runs against the shared TEST STUBS (no live Wails
// backend), 'svelte' is pinned to the CLIENT entry so plain `node --test`
// mounts for real — the builder.dom.mjs harness shape.
// jsdom is a declared devDependency of frontend/ — a plain `npm ci`
// there provides it (never `npm i --no-save`). From frontend/ run:
//   node --test test/reports.dom.mjs
// (must be run with frontend/ as the working directory)
import { boot } from './profile-harness.mjs';
import { join, resolve } from 'node:path';
import { pathToFileURL } from 'node:url';

// The shared harness (test/profile-harness.mjs) owns the jsdom setup, the Wails
// stub and the bundler; this driver mounts the standalone Reports surface
// (views/Reports.svelte), which mounts the builtin Reports component (C5c).
const h = await boot('reports');
const { bindings, services, escaped } = h;
const { fire } = await import(pathToFileURL(join('test', 'stubs', 'wails-runtime.mjs')).href);
const dom = h.dom;
const errors = escaped;

// The save goes through the native dialog (save.js → DialogService). Record it
// at the binding as [filename, mime, text], the shape the old download stub
// recorded: SaveFile names the file, WriteFile carries its base64 bytes.
bindings.DialogService.SaveFile = (name) => {
  globalThis.__pendingSave = name;
  return Promise.resolve('/dev/null/' + name);
};
bindings.DialogService.WriteFile = (path, b64) => {
  const name = globalThis.__pendingSave || path;
  const mime = 'text/markdown';
  const text = Buffer.from(b64, 'base64').toString('utf8');
  globalThis.__downloads = (globalThis.__downloads || []).concat({ kind: 'text', args: [name, mime, text] });
  return Promise.resolve(null);
};

const { mount, unmount } = await import('svelte');
const mod = await import(pathToFileURL(h.bundle(resolve('src/lib/views/Reports.svelte'))).href);
const viewstate = await import(pathToFileURL(h.bundle(resolve('src/lib/viewstate.svelte.js'))).href); // the panels' copy: one instance

const sleep = (ms = 40) => new Promise((r) => setTimeout(r, ms));

let failures = 0;
function check(name, cond, detail = '') {
  if (cond) console.log('  ok   ' + name);
  else {
    failures++;
    console.log('  FAIL ' + name + (detail ? ' — ' + detail : ''));
  }
}

// --- The token field ---------------------------------------------------------
// TokenSelect renders the selection as chips INSIDE the field (.tk-tok,
// each with its .tk-x remove button) and the suggestions as .tk-opt rows
// in the panel that focus/typing opens. The pick lives in the set, so a
// stat is found by its chip's text (an input's value never lands in
// textContent) and a readout line by the stat name it leads with.
const tokens = (root) => [...root.querySelectorAll('.tk-tok')];
const tokenNames = (root) => tokens(root).map((c) => c.textContent.trim());
const removeBtn = (root, name) => {
  const tok = tokens(root).find((c) => c.textContent.trim() === name);
  return tok ? tok.querySelector('.tk-x') : null;
};
const readout = (root, name) =>
  [...root.querySelectorAll('.rep-metric')].find(
    (el) => (el.querySelector('strong')?.textContent || '').trim() === name,
  ) || null;
const click = (el) => el.dispatchEvent(new dom.window.MouseEvent('click', { bubbles: true }));
// Focus opens the suggestion panel (TokenSelect's onfocus → open), so
// the options are readable once the panel paints.
const openBox = async (root) => {
  root.querySelector('#rep-stats').dispatchEvent(
    new dom.window.FocusEvent('focus', { bubbles: false }),
  );
  await sleep(60);
  return [...root.querySelectorAll('.tk-opt')];
};
const optLabels = (opts) => opts.map((o) => o.textContent.trim());
// The raw recorded-value items in their fixed-block order (N5) —
// they LEAD the universe (metricorder.composedSequence's fixed
// positions), so every option-list pin below composes with them.
// W13b (2026-11-16): the raw items carry the label table's FULL names
// (the appendix chips and the exported headings read the full name),
// never the bare scoreboard shorts.
// w13d (2026-11-16): KDA left with @KDA — the scoreboard's KDA column
// is the seeded `match_kda` metric now, so it offers through the metric
// catalog instead (this fixture scripts no `match_kda` metric).
// UNIFICATION (owner, 2026-11-18): the five count stats left with their
// seed metrics — Kills/Deaths/Damage/Utility damage/MVPs offer through
// the metric catalog beside their (now merged) entity, so the raw offer
// is EXACTLY Score (the one seedless recorded column).
const RAW_LABELS = ['Score'];

// --- The save ----------------------------------------------------------------
// The Generate/Save button (its busy shape — {#if rendering}Generating…
// {:else}… — is pinned by progress-presentation.dom.mjs) and the
// recorded downloadText call: [filename, mime, text].
const saveBtn = (root) =>
  [...root.querySelectorAll('button')].find((b) => b.textContent.includes('Save report'));
const saveReport = async (root) => {
  const before = (globalThis.__downloads || []).length;
  click(saveBtn(root));
  await sleep(120);
  const all = globalThis.__downloads || [];
  return all.length > before ? all[all.length - 1] : null;
};
const savedText = (dl) => (dl ? dl.args[2] : '');

// --- The scripted backend ---------------------------------------------------
// One match-scope metric (picked → stored rows) and one profile-scope
// metric (must never appear in this per-match appendix).
const MATCH_METRIC = {
  id: 1, name: 'match_stat', title: 'Match stat', scope: 'match',
  format: '', doc: 'Formula: count()', origin: 'user', expr: 'from events: count()',
  shortName: '', denominator: '', pluginId: '',
};
const PROFILE_METRIC = {
  id: 2, name: 'career_stat', title: 'Career stat', scope: 'profile',
  format: '', doc: 'Formula: avg', origin: 'user', expr: 'from events: count()',
  shortName: '', denominator: '', pluginId: '',
};
const BEHIND_METRIC = {
  id: 3, name: 'behind_stat', title: 'Behind stat', scope: 'match',
  format: '', doc: 'Formula: sum', origin: 'user', expr: 'from events: sum(dmg)',
  shortName: '', denominator: '', pluginId: '',
};

bindings.handlers.ListReportTemplates = () => [
  { id: 't1', title: 'Match summary', scope: 'match', origin: 'builtin' },
];
bindings.handlers.ListMatches = () => [
  { id: 13, status: 'ready', map: 'de_cache', scoreCT: 13, scoreT: 9 },
];
bindings.handlers.ListPlayers = () => [];
bindings.handlers.GetRounds = () => [];
bindings.handlers.ListMetrics = () => [MATCH_METRIC, PROFILE_METRIC, BEHIND_METRIC];
bindings.handlers.GetPlayerRefs = () => [
  { steamId: '76561198000000001', name: 'amy', side: 'ct', isBot: false },
];
bindings.handlers.RenderReport = () => 'REPORT BODY';
bindings.handlers.GetMetricComputeState = () => [
  { metricId: 1, state: 'fresh' },
  { metricId: 2, state: 'fresh' },
  { metricId: 3, state: 'behind' },
];
// The recorded-value read (N5): scripted with the other backend reads
// so ANY section's raw pick finds it (it is a cachedRead, so the
// player-target effect below shares this one backend call). Section H
// re-scripts it for the player scope. `roundsPlayed` is the per-row N
// the raw appendix line reports — the STORED round count, never a
// formula's sample size.
bindings.handlers.GetScoreboard = () => [
  {
    steamId: '76561198000000001', name: 'amy', side: 'ct', isBot: false,
    kills: 20, deaths: 5, totalDamage: 1750, utilityDamage: 120,
    mvps: 3, score: 48, roundsPlayed: 24,
  },
];

// The canonical stored-value read — recorded so the checks can pin the
// args (design §5: no per-toggle query-time run, no PreviewMetric).
const storedCalls = [];
bindings.handlers.GetMetricValuesForMatch = (matchID, metricIDs) => {
  storedCalls.push([matchID, metricIDs]);
  const out = [];
  for (const id of metricIDs || []) {
    if (id === 1) {
      out.push({ metricId: 1, subjectKey: '76561198000000001', value: 4.25, n: 7 });
    }
    // id 3 (behind) deliberately has NO stored row.
  }
  return out;
};
// The drainer's match kind reads the batch method: one entry per metric id, served from whichever
// single-read script is current (the sections below re-script the single read).
bindings.handlers.GetMetricValuesForMatchBatch = (matchID, metricIDs) => {
  const rows = bindings.handlers.GetMetricValuesForMatch(matchID, metricIDs) || [];
  return (metricIDs || []).map((metricId) => ({ metricId, values: rows.filter((r) => r.metricId === metricId), error: '' }));
};
// The drainer's state kind reads the states batch: one entry per requested unit, from the current compute-state script.
bindings.handlers.GetMetricStatesBatch = (units) =>
  (units || []).map((u) => ({
    scope: u.scope,
    id: String(u.id),
    states: bindings.handlers.GetMetricComputeState(u.scope, u.id) || [],
  }));

let root = null;
let inst = null;
async function mountReports() {
  if (inst) {
    await unmount(inst);
    inst = null;
    root.remove();
  }
  root = document.createElement('div');
  document.body.appendChild(root);
  inst = mount(mod.default, { target: root, props: { nav: () => {}, openDocs: (s) => (globalThis.__docs = [...(globalThis.__docs || []), s]) } });
  await sleep(120); // mount + the template/match/metrics reads
  return root;
}

viewstate.resetViewState();
const r = await mountReports();

console.log('A. the template grid offers the match report; Save writes its Markdown body, with no stats appendix');
{
  viewstate.resetViewState();
  const a = await mountReports();
  const tiles = [...a.querySelectorAll('.rep-tpl')];
  check('the match template is offered as one tile', tiles.length === 1, tiles.map((t) => t.textContent.trim()).join(' | '));
  check('a template tile carries its scope and origin chips only (no format chip)',
    tiles.length === 1 && [...tiles[0].querySelectorAll('.chip')].map((c) => c.textContent.trim()).join(',') === 'match,builtin',
    tiles.length ? [...tiles[0].querySelectorAll('.chip')].map((c) => c.textContent.trim()).join(',') : 'no tile');
  check('no stats appendix: no picker, no appendix heading', !a.querySelector('#rep-stats') && !a.textContent.includes('Stats appendix'));
  const before = (globalThis.__downloads || []).length;
  const saveBtnA = [...a.querySelectorAll('button')].find((b) => b.textContent.includes('Save report'));
  saveBtnA.dispatchEvent(new dom.window.MouseEvent('click', { bubbles: true }));
  await sleep(120);
  const all = globalThis.__downloads || [];
  const dl = all.length > before ? all[all.length - 1] : null;
  check('Save lands one file named .md', !!dl && dl.args[0].endsWith('.md'), dl ? dl.args[0] : 'no save');
  check('the file is the rendered body alone (no appendix)', !!dl && dl.args[2] === 'REPORT BODY', dl ? JSON.stringify(dl.args[2]) : 'no save');
  check('the file is Markdown', !!dl && dl.args[1] === 'text/markdown', dl ? dl.args[1] : 'no save');
  await unmount(a);
  a.remove();
  inst = null;
}

console.log('I. the header `?` opens the guide at the reports section (standalone header only)');
{
  // help-buttons wave (2026-11-15): the shared HelpButton is the
  // standalone header's LAST element, right of the .spacer; embedded
  // (Match's Reports tab) the header does not render at all — Match's
  // own header `?` covers that tab.
  viewstate.resetViewState();
  const rr = await mountReports();
  const hdr = rr.querySelector('.view-header');
  const help = hdr?.querySelector(':scope > button[aria-label="Help for this view"]');
  check(
    'the ? is the standalone header’s LAST element, right of the .spacer, shared labels + question glyph',
    !!help && hdr.lastElementChild === help &&
      !!hdr.querySelector(':scope > .spacer') &&
      help.getAttribute('title') === 'Help for this view' &&
      help.classList.contains('btn') && !!help.querySelector('.codicon-question'),
    hdr ? [...hdr.children].map((c) => c.className || c.tagName).join(' | ') : 'no header',
  );
  const docs0 = (globalThis.__docs || []).length;
  click(help);
  await sleep();
  check(
    'clicking it opens the guide at the reports section (openDocs)',
    (globalThis.__docs || []).length === docs0 + 1 && (globalThis.__docs || []).at(-1) === 'reports',
    JSON.stringify((globalThis.__docs || []).slice(docs0)),
  );
}

// W21 (reports-builder, 2026-11-16): the template CARDS' origin
// surfacing — the Reports builder added user templates to the catalog
// this view consumes, so every origin must show on its card, a card must
// be selectable by click (the save below then renders THAT id), and a
// stored selection naming a template that no longer exists must heal to
// a live one instead of leaving no template at all.
console.log('J. origin surfacing: builtin + user + plugin cards render, select, and a stale tplId heals');
{
  bindings.handlers.ListReportTemplates = () => [
    { id: 'j-builtin', title: 'J builtin', scope: 'match', origin: 'builtin', body: 'builtin body' },
    { id: 'j-user', title: 'J user', scope: 'player', origin: 'user', body: 'user body' },
    { id: 'j-plugin', title: 'J plugin', scope: 'round', origin: 'plugin', body: 'plugin body' },
  ];
  viewstate.resetViewState();
  const jj = await mountReports();
  const cards = [...jj.querySelectorAll('.rep-tpl')];
  check(
    'one card per origin renders (builtin + user + plugin)',
    cards.length === 3,
    `${cards.length} cards: ${cards.map((c) => c.querySelector('.rep-tpl-title')?.textContent.trim()).join(', ')}`,
  );
  const origins = cards.map((c) => c.querySelector('.chip.flag')?.textContent.trim());
  check(
    'every card carries its origin chip — builtin / user / plugin',
    JSON.stringify(origins) === JSON.stringify(['builtin', 'user', 'plugin']),
    JSON.stringify(origins),
  );
  check(
    'every card also states its scope beside the origin (a report has no format)',
    cards.every((c) => c.querySelectorAll('.rep-tpl-meta .chip').length === 2),
    cards.map((c) => [...c.querySelectorAll('.rep-tpl-meta .chip')].map((x) => x.textContent.trim()).join('/')).join(' | '),
  );
  const pluginCard = cards.find(
    (c) => c.querySelector('.chip.flag')?.textContent.trim() === 'plugin',
  );
  click(pluginCard);
  await sleep(60);
  check(
    'clicking the plugin card selects it',
    pluginCard.getAttribute('aria-pressed') === 'true' && pluginCard.classList.contains('active'),
    `pressed=${pluginCard.getAttribute('aria-pressed')} active=${pluginCard.classList.contains('active')}`,
  );
  const beforeRenders = bindings.calls.filter((c) => c.method === 'RenderReport').length;
  const dl = await saveReport(jj);
  const renders = bindings.calls.filter((c) => c.method === 'RenderReport');
  check(
    'Save renders THAT selected id (the plugin template) and lands the document',
    renders.length === beforeRenders + 1 && renders.at(-1).args[0] === 'j-plugin' && !!dl,
    JSON.stringify(renders.slice(beforeRenders).map((c) => c.args[0])),
  );

  // A stored selection naming a template that no longer exists (a
  // deleted row, an uninstalled plugin) self-heals to a live one —
  // Reports.svelte's loadTemplates guard, pinned here with the
  // three-origin catalog.
  viewstate.resetViewState();
  viewstate.remember('reports', { tplId: 'vanished-template' });
  const j2 = await mountReports();
  const active2 = [...j2.querySelectorAll('.rep-tpl')].find((c) => c.classList.contains('active'));
  check(
    'a stale stored tplId naming a vanished template self-heals to a live one',
    !!active2 && active2.querySelector('.chip.flag')?.textContent.trim() === 'builtin' &&
      !j2.textContent.includes('vanished-template'),
    active2 ? active2.querySelector('.rep-tpl-title')?.textContent.trim() : 'no active card',
  );
}

console.log('K. a refused render shows its copy in the error banner and saves nothing');
// The Go render funnel refuses while the target's analysis is behind
// (renderTemplateDoc's entry) with one plain-domain copy; the view shows
// whatever comes back in its ONE error slot, so pinning the copy here pins
// the whole path from refusal to banner. The stub plays the Go side.
{
  viewstate.resetViewState();
  const k = await mountReports();
  const refusal = "This report's data is out of date — the analysis for it is still updating. Try again once it's ready.";
  const before = (globalThis.__downloads || []).length;
  bindings.handlers.RenderReport = () => Promise.reject(new Error(refusal));
  try {
    click(saveBtn(k));
    await sleep(120);
    const banner = k.querySelector('p.error[role="alert"]');
    check(
      'the refusal copy reaches the error banner verbatim',
      !!banner && banner.textContent.trim() === refusal,
      banner ? banner.textContent.trim() : 'no banner',
    );
    check(
      'a refused render saves nothing',
      (globalThis.__downloads || []).length === before,
      String((globalThis.__downloads || []).length - before),
    );
  } finally {
    bindings.handlers.RenderReport = () => 'REPORT BODY';
  }
  await unmount(k);
  k.remove();
  inst = null;
}

check('no runtime errors', errors.length === 0, errors.map((e) => e.message).join(' | '));
if (inst) await unmount(inst);
// --- First paint (owner ruling: nothing holds first paint) -----------------------
// With the template list and the metric catalog held on deferreds, the frame and
// the template grid draw at once (skeleton tiles, no empty claim, no body hold);
// the grid fills in when its read lands, without waiting on the catalog.
console.log('First paint: the template grid draws at once and fills in, independent of the catalog');
{
  if (inst) {
    await unmount(inst);
    inst = null;
    root.remove();
  }
  services.invalidate();
  const prevTplRead = bindings.handlers.ListReportTemplates;
  const prevMetricRead = bindings.handlers.ListMetrics;
  let releaseTplRead;
  let releaseMetricRead;
  const tplHeld = new Promise((res) => (releaseTplRead = res));
  const metricHeld = new Promise((res) => (releaseMetricRead = res));
  bindings.handlers.ListReportTemplates = async () => {
    await tplHeld;
    return prevTplRead();
  };
  bindings.handlers.ListMetrics = async () => {
    await metricHeld;
    return prevMetricRead();
  };
  root = document.createElement('div');
  document.body.appendChild(root);
  inst = mount(mod.default, { target: root, props: { nav: () => {}, openDocs: () => {} } });
  await sleep(40);
  const skelTiles = () => root.querySelectorAll('.rep-skel').length;
  const gridText = () => root.querySelector('.rep-tpl-grid')?.textContent.trim() ?? 'missing';
  check(
    'held template read: the grid draws skeleton tiles, no body hold, no empty claim',
    skelTiles() === 3 && gridText() === '' && !root.querySelector('.load-busy'),
    `skel=${skelTiles()} grid="${gridText()}" busy=${root.querySelector('.load-busy')?.outerHTML.slice(0, 220) ?? 'none'}`,
  );
  releaseTplRead();
  for (let i = 0; i < 50 && skelTiles() > 0; i++) await sleep(20);
  check(
    'template read lands (catalog still held): skeleton leaves and the tiles fill in',
    skelTiles() === 0 && root.querySelectorAll('.rep-tpl-grid .rep-tpl').length > 0,
    `skel=${skelTiles()} tiles=${root.querySelectorAll('.rep-tpl-grid .rep-tpl').length}`,
  );
  releaseMetricRead();
  await sleep(120);
  bindings.handlers.ListReportTemplates = prevTplRead;
  bindings.handlers.ListMetrics = prevMetricRead;
  await unmount(inst);
  inst = null;
  root.remove();
}

console.log(failures ? `\n${failures} FAILURE(S)` : '\nALL PASS');
process.exit(failures || errors.length ? 1 : 0);
