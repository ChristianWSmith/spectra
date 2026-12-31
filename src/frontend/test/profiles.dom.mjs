import { freshCache } from './copy-closure.mjs';
import './compile-worker-node.mjs';
// jsdom driver for the Profiles view (Part 1: every column sortable,
// default = matches DESC) and for the honest date labels (Part 2: the
// demo-date ruling — a CS2 demo carries no played-at timestamp, so every
// date shown is the match's IMPORT time and the label says so).
//
// Section coverage:
//   A. the default row order is matches DESC (ties keep the SERVICE
//      order — stable-sort fallback), the bot row never lists, and the
//      four headers are the SortTh set with "Last import" (the Part-2
//      relabel) carrying its honesty tooltip;
//   B. first click on Player → A→Z (NOT Z→A — Library's per-column
//      natural-default map, not Combat's blanket desc:true), second
//      click flips direction + the active arrow, and hopping back to
//      Matches re-applies the map's DESC default;
//   C. sort composes with the search filter: the filter narrows first,
//      the sort orders what survives (and the count line follows);
//   D. the search box's suggestion list keeps the SERVICE order — the
//      sort is view-local and never reorders `players`;
//   E. PlayerProfile's match-history column header reads "Imported"
//      (never "Date"), the career-trend dot tooltip leads with the
//      match's patch (fmtPatch) followed by the honest "Imported" date
//      (read off the trend point's own extractedAt), the x-axis
//      caption names the patch-ordered sequence — the chart must not
//      read as a played-on timeline — and the K/D/A cell composes per
//      half (raw K/D, metric-backed assists, null → the honest dash);
//   I. PlayerProfile's headline block (stored-metrics design §1a/§5,
//      the Career-metrics panel dissolved into it by P1): the
//      profile-scope tile set (the default set; no retired key) reads the
//      STORED career rows through the canonical read — fresh renders the
//      value with its n, a non-fresh state renders the chip and never a
//      number, a match-scope metric never surfaces here, and no
//      rendered output carries a version number.
//   J. inferred-conversion W3a: the profile surface after BOTH card
//      conversions — ONE `.stat-grid.prof-stats` block whose fixed pair
//      (Matches, Win%) LEADS the eleven DEFAULT-pinned metric tiles
//      (the Opening-duels rate and the Clutches count among them) in
//      DEFAULT order over a reversed catalog, and the Profiles list's
//      Matches played column reading the list read's own count (no
//      metric read on that screen; the column sorts on the count).
//   K. PlayerProfile's trend picker: the four-button stat set is gone —
//      the card offers EVERY match-scope metric (never a profile-scope
//      one) through the shared SuggestInput in metricorder sequence,
//      puts the picked metric's TITLE in the field and sends its NAME
//      to the series read (the picker's hint is THE verb hint).
//   O. the header `?` (HelpButton): the shared help affordance the
//      Profiles header carries — the header's LAST element right of the
//      .spacer, the shared labels + question glyph, exactly one per
//      header, opening the guide at the profiles section.
//
// Backend semantics are out of scope here: ListPlayers' ORDER BY
// (last-seen DESC, steam_id ASC) lives in store.ListPlayers
// (internal/store/analytics.go) and GetTrend's patch-ordered seq in
// store.GetTrend — this pins the VIEW's wiring only.
//
// jsdom is a declared devDependency of frontend/ — a plain `npm ci`
// there provides it (never `npm i --no-save`, which makes the next
// `npm ci` prune it). From frontend/ run:
//   node --test test/profiles.dom.mjs
// (must be run with frontend/ as the working directory; the same file
// also runs under `node --conditions browser test/profiles.dom.mjs`)
import { reachesSvelte } from './bundle-reach.mjs';
import { JSDOM } from 'jsdom';
import { compile, compileModule } from 'svelte/compiler';
import { readFileSync, writeFileSync, mkdirSync } from 'node:fs';
import { dirname, join, resolve } from 'node:path';
import { pathToFileURL } from 'node:url';
import { registerHooks } from 'node:module';
import { installEsmDirHook } from './esm-dir-hook.mjs';
import { aliasHelpers } from './helpers-alias.mjs';

installEsmDirHook();

// Same redirection as library.dom.mjs: services.js runs against the
// shared TEST STUBS (no live Wails backend), and 'svelte' is pinned to
// the CLIENT entry so plain `node --test` mounts for real.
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
  'window', 'document', 'navigator', 'HTMLElement', 'HTMLInputElement',
  'HTMLButtonElement', 'HTMLMediaElement', 'HTMLVideoElement', 'HTMLAnchorElement',
  'SVGElement', 'Element', 'Node', 'Text', 'Comment', 'DocumentFragment',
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

// jsdom ships no ResizeObserver: the trend's EChart binds one on mount.
globalThis.ResizeObserver = class {
  observe() {}
  unobserve() {}
  disconnect() {}
};
const errors = [];
// A handled uncaught error must still fail the run: the script stops at it, so
// the natural exit would otherwise be 0 with no summary line.
process.on('uncaughtException', (e) => {
  errors.push(e);
  process.exitCode = 1;
  console.error('UNCAUGHT: ' + (e && e.stack ? e.stack : e));
});
process.on('unhandledRejection', (e) => {
  errors.push(e);
  process.exitCode = 1;
  console.error('REJECTION: ' + (e && e.stack ? e.stack : e));
});

const bindings = await import('./stubs/bindings.mjs');
// The scoped state read answers from the same per-metric states the harness
// sets on GetMetricComputeState, so every player reads the same word here.
bindings.MetricsService.GetMetricStates = (scope, id) => bindings.MetricsService.GetMetricComputeState(scope, id);
// The metric drainer (services.js) reads every view through the BATCHED kinds:
// one GetMetricStatesBatch call per pass (one entry per requested unit, in
// request order) and one GetMetricValuesForPlayerBatch call per pass (one entry
// per requested steam id and metric id). The backend answers a unit or a metric
// with no fresh row as an entry with no values, never as a missing entry, so
// these bridges serve every entry from the same scripts the single reads use.
bindings.MetricsService.GetMetricStatesBatch = async (units) => {
  const out = [];
  for (const u of units) {
    const states = (await bindings.MetricsService.GetMetricComputeState(u.scope, u.id)) || [];
    out.push({ scope: u.scope, id: String(u.id), states });
  }
  return out;
};
// The bridge answers the batch from the single-read script; `batchBridge.active`
// marks those scripted reads so a section that counts per-player calls counts
// only what the views request, never the bridge's own answer.
const batchBridge = { active: 0 };
bindings.MetricsService.GetMetricValuesForPlayerBatch = async (steamIDs, ids) => {
  const out = [];
  for (const steamId of steamIDs) {
    batchBridge.active++;
    let rows;
    try {
      rows = (await bindings.MetricsService.GetMetricValuesForPlayer(steamId, ids)) || [];
    } finally {
      batchBridge.active--;
    }
    for (const metricId of ids) {
      const values = rows.filter((r) => r.metricId === metricId && (r.subjectKey ?? steamId) === steamId);
      out.push({ steamId, metricId, values, error: '' });
    }
  }
  return out;
};

// The history row's stored cells (K/D/A, ADR, KAST) are one metric() read per
// match (a match-bound read of the player's stored value). The sections below
// script the player's match-grain values once, through GetMetricSeries; this
// bridge serves the per-match read from the same script, so both reads agree.
const HISTORY_STEAM = '76561198000000001';
const matchValueReads = []; // [matchId, ids] — one entry per history match read
bindings.MetricsService.GetMetricValuesForMatch = async (matchId, ids) => {
  matchValueReads.push([matchId, ids]);
  const rows = (await bindings.MetricsService.GetMetricSeries(HISTORY_STEAM, ids)) || [];
  return rows
    .filter((r) => r.matchId === matchId && ids.includes(r.metricId))
    .map((r) => ({
      metricId: r.metricId, matchId, subjectKey: HISTORY_STEAM, dim: '',
      value: r.value, valueKey: '', n: r.n,
    }));
};

// The one list read both views consume, in SERVICE order (last-seen
// DESC, steam_id ASC — store.ListPlayers): amy, zoe, bob, dan, plus a
// BOT row (20-digit synthetic id) that listedPlayers must drop. The
// service order is deliberately NOT the matches order, so a table that
// silently rendered the service order (or a filter that reordered
// `players`) fails the checks below.
const PLAYERS = [
  { steamId: '76561198000000001', name: 'amy', matches: 1, lastSeen: '2026-03-03' },
  { steamId: '76561198000000002', name: 'zoe', matches: 5, lastSeen: '2026-03-02' },
  { steamId: '76561198000000003', name: 'bob', matches: 5, lastSeen: '2026-03-01' },
  // No import date at all → the cell renders the '—' fallback and the
  // column's ascending sort puts '' first.
  { steamId: '76561198000000004', name: 'dan', matches: 3, lastSeen: '' },
  // The pre-rule bot shape: 9 matches would win every default sort if
  // the canonical client-side filter (lib/players.js) ever leaked it.
  { steamId: '18374686479671623692', name: 'Crew', matches: 9, lastSeen: '2026-03-04' },
];
bindings.ProfileService.ListPlayers = () => Promise.resolve(PLAYERS);

// PlayerProfile's reads (Part 2): one career trend of two points (the
// sparkline needs ≥2) and a two-row match history, each row carrying an
// extractedAt (an IMPORT time).
bindings.ProfileService.GetProfile = () =>
  Promise.resolve({
    steamId: '76561198000000001',
    name: 'amy',
    matches: 2,
    wins: 1,
    adrAvg: 37.5,
    adrStd: 3.5,
    kd: 1.1,
    hsPct: 40,
    kastPct: 70,
    tradeRate: 30,
    trades: 3,
    tradeOpps: 10,
    clutchWinPct: 100,
    avgEnemiesFlashed: 2.1,
    avgUtilDamage: 45.5,
    sides: [],
    maps: [],
    weapons: [],
    history: [
      {
        matchId: 1, extractedAt: '2026-03-03T10:00:00Z', map: 'de_cache', win: true,
        side: 'ct', scoreCT: 13, scoreT: 8, startSide: 'ct', kills: 10, deaths: 5, assists: 2,
        adr: 40, kastPct: 70,
      },
      {
        // assists: null is W3a's honest gap — the A half of the K/D/A
        // triple is a stored `match_assists` metric row now, and this match
        // carries no fresh one (never a fabricated 0).
        matchId: 2, extractedAt: '2026-03-01T10:00:00Z', map: 'de_mirage', win: false,
        side: 'ct', scoreCT: 10, scoreT: 13, startSide: 't', kills: 5, deaths: 12, assists: null,
        adr: 35, kastPct: 60,
      },
    ],
  });
// The trend points carry their OWN patch + extractedAt (the tooltip
// reads them straight off the point, never the history join): match 1's
// history row above says 2026-03-03 while this point says 2025-07-28 —
// the import time of the 1.40.8.9 patch — so a tooltip showing 2025
// pins the trend point as the date's source. Patches ascend with seq
// (GetTrend's row order); the history table keeps its own import order.
// Every call is recorded as [steamId, metric] — section K asserts the
// picker sends the metric NAME (never a button key or a display title).
const trendCalls = [];
bindings.ProfileService.GetCareerTrend = (sid, metric) => {
  trendCalls.push([sid, metric]);
  return Promise.resolve([
    { matchId: 1, seq: 0, value: 35, patch: 14089, extractedAt: '2025-07-28T09:00:00Z' },
    { matchId: 2, seq: 1, value: 40, patch: 14113, extractedAt: '2026-03-01T10:00:00Z' },
  ]);
};

const dir = freshCache('profiles');
mkdirSync(dir, { recursive: true });
const fileURL = (p) => pathToFileURL(p).href;
const svelteCompile = (src, filename, out) => {
  writeFileSync(out, compile(src, { filename, generate: 'client' }).js.code);
};

// Every .svelte the view reaches (the view, its shell components and the
// builtin Profile panels) is compiled into the cache dir, recursively: a
// relative .svelte import becomes the bundle of that file; every .js import
// resolves to its real module (the shared graph). Same scheme as
// component-context.dom.mjs.
const bundled = new Map();
let bundleSeq = 0;
// A .js module that imports a .svelte file (the builtin panel registry) is
// bundled too: node cannot load a .svelte specifier itself. Every other .js
// stays where it is, so the shared module graph keeps one instance.
const importsSvelte = (file) => reachesSvelte(file);
function bundleSvelte(absPath, outName = null) {
  if (bundled.has(absPath)) return bundled.get(absPath);
  const out = outName
    ? join(dir, outName)
    : join(dir, `${String(++bundleSeq).padStart(3, '0')}-${absPath.split('/').pop()}.js`);
  bundled.set(absPath, out);
  const src = aliasHelpers(readFileSync(absPath, 'utf8'), absPath).replace(/(from |import\()'(\.{1,2}\/[^']+)'/g, (whole, lead, rel) => {
    const target = resolve(dirname(absPath), rel);
    if (target.endsWith('.svelte') || target.endsWith('.svelte.js')) return `${lead}'${fileURL(bundleSvelte(target))}'`;
    if (target.endsWith('.js') && importsSvelte(target)) return `${lead}'${fileURL(bundleSvelte(target))}'`;
    return `${lead}'${fileURL(target)}'`;
  });
  if (absPath.endsWith('.svelte')) svelteCompile(src, absPath, out);
  else if (absPath.endsWith('.svelte.js')) writeFileSync(out, compileModule(src, { filename: absPath, generate: 'client' }).js.code);
  else writeFileSync(out, src);
  return out;
}
bundleSvelte(resolve('src/lib/views/Profiles.svelte'), 'profiles-bundle.js');
bundleSvelte(resolve('src/lib/views/PlayerProfile.svelte'), 'playerprofile-bundle.js');

const { mount, unmount } = await import('svelte');
const profilesMod = await import(pathToFileURL(join(dir, 'profiles-bundle.js')).href);
const profileMod = await import(pathToFileURL(join(dir, 'playerprofile-bundle.js')).href);

// The bundled graph's own view-state registry (bundleSvelte hands the same
// cached copy the panels import), so a driver reset reaches the records the
// profile's sub-tab picks are kept in. Setup resets it: the pins below assert
// default first sub-tabs wherever a fresh mount is the subject.
const viewstate = await import(fileURL(bundleSvelte(resolve('src/lib/viewstate.svelte.js'))));
viewstate.resetViewState();

const sleep = (ms = 40) => new Promise((r) => setTimeout(r, ms));

let failures = 0;
function check(name, cond, detail = '') {
  if (cond) console.log('  ok   ' + name);
  else {
    failures++;
    console.log('  FAIL ' + name + (detail ? ' — ' + detail : ''));
  }
}
const click = (el) => el.dispatchEvent(new dom.window.MouseEvent('click', { bubbles: true }));
const focus = (el) => el.dispatchEvent(new dom.window.FocusEvent('focus', { bubbles: false }));
const type = (el, value) => {
  el.value = value;
  el.dispatchEvent(new dom.window.Event('input', { bubbles: true }));
};

async function renderProfiles() {
  const target = document.createElement('div');
  document.body.appendChild(target);
  mount(profilesMod.default, { target, props: { nav: () => {} } });
  await sleep(100); // mount + the one listPlayers fetch
  return target;
}

const table = (root) => root.querySelector('table.data-table');
const headers = (root) =>
  [...table(root).querySelectorAll('thead th')].map((th) => th.textContent.trim());
const rowNames = (root) =>
  [...table(root).querySelectorAll('tbody tr')].map(
    (tr) => tr.querySelector('.pf-name').textContent.trim(),
  );
const headerBtn = (root, label) =>
  [...table(root).querySelectorAll('thead th')].find((th) =>
    th.textContent.includes(label),
  )?.querySelector('button');
const arrow = (btn) =>
  btn?.querySelector('.codicon-arrow-down') ? 'down' : btn?.querySelector('.codicon-arrow-up') ? 'up' : '';

console.log('A. default order = matches DESC; SortTh headers; the Part-2 "Last import" label');
const root = await renderProfiles();
check(
  'headers are the sortable set with the honest date label',
  JSON.stringify(headers(root)) === JSON.stringify(['Player', 'Matches played', 'Last import']),
  JSON.stringify(headers(root)),
);
check(
  'default rows: matches DESC, ties in service order (zoe before bob)',
  JSON.stringify(rowNames(root)) === JSON.stringify(['zoe', 'bob', 'dan', 'amy']),
  JSON.stringify(rowNames(root)),
);
{
  const bot = [...table(root).querySelectorAll('tbody tr')].find((tr) =>
    tr.textContent.includes('Crew'),
  );
  check('the bot row never lists', !bot, bot ? bot.textContent : '');
}
{
  const playerBtn = headerBtn(root, 'Player');
  check('the Player header starts inactive (the default sort is the Matches column)', !playerBtn.classList.contains('sorted'));
  check(
    'the Matches played cell renders the list count (amy: 1, not an ADR value)',
    [...table(root).querySelectorAll('tbody tr')].find((tr) => tr.querySelector('.pf-name')?.textContent.trim() === 'amy')?.children[1]?.textContent.trim() === '1',
  );
  check(
    'the player avatar sits inside the Player cell, never as a column of its own',
    table(root).querySelectorAll('thead th').length === 3 && table(root).querySelector('tbody tr td .pf-who') !== null,
  );
}
{
  const th = [...table(root).querySelectorAll('thead th')].find((t) =>
    t.textContent.includes('Last import'),
  );
  check(
    'the date header says "import" and explains demos carry no played time',
    /import date/.test(th.getAttribute('title') || '') &&
      /no played time/.test(th.getAttribute('title') || ''),
    th.getAttribute('title'),
  );
}
check('count line reads the full list', root.querySelector('.pf-count').textContent.includes('4 of 4 players'));
// The standard player-search hint (owner ruling): Profiles and Library
// wear the identical byte string, sourced from SuggestInput's
// kind="player" default — pinned here mounted, in library.dom.mjs A for
// the facet, and by source in player-search-hint.dom.mjs for the
// PlayerProfile finder (no harness mounts that view).
check(
  'the search box wears THE standard hint (Search players...)',
  root.querySelector('#pf-search')?.placeholder === 'Search players...',
  root.querySelector('#pf-search')?.placeholder,
);

console.log('B. first click on Player → A→Z (never Z→A); second click flips; the map re-apply');
click(headerBtn(root, 'Player'));
await sleep(20);
{
  const playerBtn = headerBtn(root, 'Player');
  check(
    'FIRST click on Player sorts A→Z',
    JSON.stringify(rowNames(root)) === JSON.stringify(['amy', 'bob', 'dan', 'zoe']),
    JSON.stringify(rowNames(root)),
  );
  check(
    'Player is now active with the ASC arrow',
    playerBtn.classList.contains('sorted') && arrow(playerBtn) === 'up',
    `sorted=${playerBtn.classList.contains('sorted')} arrow=${arrow(playerBtn)}`,
  );
}
click(headerBtn(root, 'Player'));
await sleep(20);
check(
  'second click flips to Z→A with the DESC arrow',
  JSON.stringify(rowNames(root)) === JSON.stringify(['zoe', 'dan', 'bob', 'amy']) &&
    arrow(headerBtn(root, 'Player')) === 'down',
  JSON.stringify(rowNames(root)) + ' arrow=' + arrow(headerBtn(root, 'Player')),
);

console.log('C. sort composes with the search filter (filter first, then sort)');
type(root.querySelector('#pf-search'), 'a');
await sleep(60);
check(
  'the filter narrows to amy + dan…',
  JSON.stringify(rowNames(root)) === JSON.stringify(['dan', 'amy']),
  JSON.stringify(rowNames(root)),
);
check(
  '…and the SURVIVORS are sorted (dan 3 > amy 1 — not the service order)',
  rowNames(root)[0] === 'dan',
  JSON.stringify(rowNames(root)),
);
check('count line follows the filter', root.querySelector('.pf-count').textContent.includes('2 of 4 players'));
type(root.querySelector('#pf-search'), '');
await sleep(60);
check(
  'clearing the query keeps the active Player sort (Z→A) over the full list',
  JSON.stringify(rowNames(root)) === JSON.stringify(['zoe', 'dan', 'bob', 'amy']),
  JSON.stringify(rowNames(root)),
);

console.log('D. the suggestion list keeps the SERVICE order (the sort never touches `players`)');
focus(root.querySelector('#pf-search'));
await sleep(40);
{
  const opts = [...root.querySelectorAll('#pf-search-list .sg-opt')].map((b) =>
    b.querySelector('strong').textContent.trim(),
  );
  check(
    'suggestions list the service order, unsorted',
    JSON.stringify(opts) === JSON.stringify(['amy', 'zoe', 'bob', 'dan']),
    JSON.stringify(opts),
  );
}

console.log('E. PlayerProfile: "Imported" history header + patch-first trend tooltips');
document.body.removeChild(root);
// The read-cache flush the sections below drive (services.invalidate —
// every cachedRead key) — declared HERE because E's series/catalog
// stubs must land before its mount.
const { invalidate } = await import(pathToFileURL(bundleSvelte(resolve('src/lib/services.js'))).href);
// The K/D/A halves read the match-grain SERIES now (the owner ruling of
// 2026-11-17 — the metrics system IS the gameplay-statistics layer), so
// the catalog and the series read must be in place BEFORE this mount:
// sections A–D already cached a null catalog answer, so flush first.
// The series values are deliberately NOT the raw ps.kills / ps.deaths
// columns behind the DTO (10/5 and 5/12): a cell that prints 17/4 is
// proof the seed row — not the stored column — is the source.
// The catalog the later sections keep (no match_kd row: a catalog row would make the
// Career sparks read match_kd and fail the G section's trend read).
const dCatalogBase = [
    { id: 5, name: 'match_kills', title: 'Kills', scope: 'match', format: 'int',
      doc: 'Formula: sum(player_stats.kills)', origin: 'builtin' },
    { id: 6, name: 'match_deaths', title: 'Deaths', scope: 'match', format: 'int',
      doc: 'Formula: sum(player_stats.deaths)', origin: 'builtin' },
    { id: 7, name: 'match_assists', title: 'Assists', scope: 'match', format: 'int',
      doc: 'Formula: sum(player_stats.assists)', origin: 'builtin' },
    // The profile-scope DEFAULT pins' head (unification, 2026-11-18):
    // Matches and Win% are metric entries now (career_matches /
    // win_pct), so a default (absent-key) pins read resolves them
    // through the catalog exactly like every other card — G1/G2's
    // "profile content still renders" checks ride on this.
    { id: 82, name: 'career_matches', title: 'Matches played', scope: 'profile', format: 'int',
      doc: 'Formula: count(player_stats) over the library', origin: 'builtin' },
    { id: 83, name: 'career_win_pct', title: 'Win %', scope: 'profile', format: 'percent',
      doc: 'Formula: sum(player_stats.won) / count()', origin: 'builtin' },
];
// Section D alone also carries the match_kd row (the history K/D cell reads it).
bindings.MetricsService.ListMetrics = () =>
  Promise.resolve([...dCatalogBase, { id: 84, name: 'match_kd', title: 'K/D', scope: 'match', format: 'float2',
    doc: 'Formula: kills / deaths', origin: 'builtin' }]);
bindings.MetricsService.GetMetricSeries = () =>
  Promise.resolve([
    { metricId: 5, matchId: 1, value: 17, n: 24 },
    { metricId: 6, matchId: 1, value: 4, n: 24 },
    { metricId: 7, matchId: 1, value: 2, n: 24 },
    { metricId: 84, matchId: 1, value: 4.25, n: 24 },
    { metricId: 5, matchId: 2, value: 3, n: 22 },
    { metricId: 6, matchId: 2, value: 9, n: 22 },
  ]);
bindings.MetricsService.GetMetricComputeState = () =>
  Promise.resolve([
    { metricId: 5, state: 'fresh' },
    { metricId: 6, state: 'fresh' },
    { metricId: 7, state: 'fresh' },
    { metricId: 84, state: 'fresh' },
  ]);
invalidate();
const pTarget = document.createElement('div');
document.body.appendChild(pTarget);
mount(profileMod.default, {
  target: pTarget,
  props: { steamId: '76561198000000001', nav: () => {}, query: { tab: 'matches' } },
});
await sleep(100); // mount + getProfile + getCareerTrend + listPlayers
{
  // The matches tab's history table: the walk also mounts the other tabs hidden, and Overview's Sides table has a KAST % column too.
  const histTable = [...pTarget.querySelector('.tab-pane[data-tab="matches"]').querySelectorAll('table.data-table')].find((t) =>
    t.textContent.includes('KAST %'),
  );
  const head = [...histTable.querySelectorAll('thead th')].map((th) => th.textContent.trim());
  check(
    'match-history column header reads "Imported", never "Date"',
    head[2] === 'Imported' && !head.includes('Date'),
    JSON.stringify(head),
  );
  check(
    'the header tooltip names the import date + the no-played-time rule',
    /Import date/.test(histTable.querySelectorAll('thead th')[2].getAttribute('title') || '') &&
      /no played time/.test(histTable.querySelectorAll('thead th')[2].getAttribute('title') || ''),
    histTable.querySelectorAll('thead th')[2].getAttribute('title'),
  );
  check(
    'the history cell still renders a date (fmtDate of extractedAt)',
    /2026/.test(histTable.querySelectorAll('tbody tr td')[2].textContent),
    histTable.querySelectorAll('tbody tr td')[2].textContent,
  );
  {
    // The K/D cell is the stored match_kd rate read from the match-grain SERIES
    // (4.25 — the raw ps.kills / ps.deaths columns behind the DTO are 10/5, 2.0,
    // and must never print). The second match has no fresh match_kd row and
    // must render the honest dash (never 0). The three leading cells are the
    // match standard (score line, map, import date), so K/D is the fourth.
    const kd = [...histTable.querySelectorAll('tbody tr')].map(
      (tr) => tr.querySelectorAll('td')[3]?.textContent.trim(),
    );
    check(
      'the K/D cell renders the stored SERIES match_kd rate (never the raw kills / deaths)',
      kd[0] === '4.25',
      JSON.stringify(kd),
    );
    check(
      'a match with no fresh match_kd row renders the yellow no-data dot, never a 0 or a dash',
      kd[1] === '' && !!histTable.querySelectorAll('tbody tr')[1].querySelectorAll('td')[3].querySelector('.pending-dot-nodata'),
      JSON.stringify(kd),
    );
  }

  // The trend is on the Overview tab (PF-02), so it mounts there; the history above is on Matches.
  const trendTarget = document.createElement('div');
  document.body.appendChild(trendTarget);
  mount(profileMod.default, { target: trendTarget, props: { steamId: '76561198000000001', nav: () => {} } });
  await sleep(100);
  // The trend's points are the outcome strip's cells; each cell's title is the
  // point's tooltip text (the chart's tooltip is the same text).
  const dotTitles = [...trendTarget.querySelectorAll('.prof-strip-cell')].map((b) => b.getAttribute('title') || '');
  check('the trend chart rendered its points (one strip cell per point)', trendTarget.querySelectorAll('figure.echart').length === 1 && dotTitles.length === 2, JSON.stringify(dotTitles));
  check(
    'every trend tooltip leads with the patch (fmtPatch), then the honest "Imported" date',
    dotTitles.length === 2 &&
      dotTitles[0].startsWith('1.40.8.9 · Imported ') &&
      dotTitles[1].startsWith('1.41.1.3 · Imported '),
    JSON.stringify(dotTitles),
  );
  check(
    'the tooltip date is the trend point\'s own extractedAt (2025), not the history join (2026-03-03)',
    dotTitles.length === 2 && dotTitles[0].includes('2025'),
    JSON.stringify(dotTitles),
  );
  const caption = trendTarget.querySelector('.prof-trend-axis')?.textContent || '';
  check(
    'the x-axis note is absent from the trend panel (removed on main, T50)',
    trendTarget.querySelector('.prof-trend-axis') === null,
    caption,
  );
}

console.log('F. Profiles: a failed list read gates the empty state and Retries in place');
document.body.removeChild(pTarget);
bindings.MetricsService.ListMetrics = () => Promise.resolve(dCatalogBase);
invalidate();
// Fail the read: the alert must stand INSTEAD of "No players yet" (the
// empty copy is gated on the error), and Retry must actually re-fetch.
// listPlayers is read-cached (services.js cachedRead) — flush first or
// sections A–E's successful read would answer in the stub's place.
bindings.ProfileService.ListPlayers = () => Promise.reject(new Error('players read failed'));
invalidate();
const fTarget = document.createElement('div');
document.body.appendChild(fTarget);
mount(profilesMod.default, { target: fTarget, props: { nav: () => {} } });
await sleep(100);
const fErr = () => fTarget.querySelector('p.error[role="alert"]');
check('error renders in p.error[role="alert"]', !!fErr(), 'no error line');
check(
  'error carries a Retry that re-invokes the list read',
  !!fErr() && [...fErr().querySelectorAll('button')].some((b) => b.textContent.trim() === 'Retry'),
  fErr()?.textContent,
);
check(
  '"No players yet" gated on the error (a failed read is UNKNOWN, not none)',
  !fTarget.textContent.includes('No players yet'),
  fTarget.textContent.replace(/\s+/g, ' ').slice(0, 160),
);
check('the view did not unmount (toolbar still there)', !!fTarget.querySelector('#pf-search'));
// Retry with the read restored: the message clears IN PLACE — same root,
// no remount — and the table renders.
bindings.ProfileService.ListPlayers = () => Promise.resolve(PLAYERS);
click([...fErr().querySelectorAll('button')].find((b) => b.textContent.trim() === 'Retry'));
await sleep(100);
check('error cleared in place', !fErr(), fErr()?.textContent);
check(
  'the table renders in the SAME root after Retry',
  JSON.stringify(rowNames(fTarget)) === JSON.stringify(['zoe', 'bob', 'dan', 'amy']),
  JSON.stringify(fTarget.querySelector('table.data-table') ? rowNames(fTarget) : []),
);
document.body.removeChild(fTarget);

console.log('G. PlayerProfile: profile + trend failures each carry a Retry that clears in place');
const goodGetProfile = bindings.ProfileService.GetProfile;
const goodGetTrend = bindings.ProfileService.GetCareerTrend;

// G1: the profile read fails — the alert stands INSTEAD of a stuck
// "Loading…" (that copy is gated on the error), and Retry re-fetches
// into the same root.
bindings.ProfileService.GetProfile = () => Promise.reject(new Error('profile read failed'));
invalidate(); // both reads are read-cached — flush so the failure lands
const g1 = document.createElement('div');
document.body.appendChild(g1);
mount(profileMod.default, { target: g1, props: { steamId: '76561198000000001', nav: () => {} } });
await sleep(100);
const g1Err = () => g1.querySelector('p.error[role="alert"]');
check('profile alert renders in p.error[role="alert"]', !!g1Err(), 'no error line');
check(
  'profile alert offers Retry that re-invokes getProfile',
  !!g1Err() && [...g1Err().querySelectorAll('button')].some((b) => b.textContent.trim() === 'Retry'),
  g1Err()?.textContent,
);
check(
  'no stuck "Loading…" behind the failure (gated on the error)',
  !g1.textContent.includes('Loading…'),
  g1.textContent.replace(/\s+/g, ' ').slice(0, 160),
);
check('no profile content behind the failure', !g1.querySelector('.stat-grid'));
bindings.ProfileService.GetProfile = goodGetProfile;
click([...g1Err().querySelectorAll('button')].find((b) => b.textContent.trim() === 'Retry'));
await sleep(100);
check('profile error cleared in place (same root, no remount)', !g1Err(), g1Err()?.textContent);
check('profile content rendered after Retry', !!g1.querySelector('.stat-grid'));
document.body.removeChild(g1);

// G2: the trend read fails while the profile is fine — the alert stands
// INSTEAD of the false "No trend data for this stat yet." claim, and
// Retry re-fetches into the same root.
bindings.ProfileService.GetCareerTrend = () => Promise.reject(new Error('trend read failed'));
invalidate();
const g2 = document.createElement('div');
document.body.appendChild(g2);
mount(profileMod.default, { target: g2, props: { steamId: '76561198000000001', nav: () => {} } });
await sleep(100);
const g2Err = () => g2.querySelector('p.error[role="alert"]');
check('trend alert renders in p.error[role="alert"]', !!g2Err(), 'no error line');
check(
  'trend alert offers Retry that re-invokes getCareerTrend',
  !!g2Err() && [...g2Err().querySelectorAll('button')].some((b) => b.textContent.trim() === 'Retry'),
  g2Err()?.textContent,
);
check(
  '"No trend data for this stat yet." gated on the error (a failed read is UNKNOWN)',
  !g2.textContent.includes('No trend data'),
  g2.textContent.replace(/\s+/g, ' ').slice(0, 200),
);
check('the failure is local to the trend — profile content still renders', !!g2.querySelector('.stat-grid'));
bindings.ProfileService.GetCareerTrend = goodGetTrend;
click([...g2Err().querySelectorAll('button')].find((b) => b.textContent.trim() === 'Retry'));
await sleep(100);
check('trend error cleared in place (same root, no remount)', !g2Err(), g2Err()?.textContent);
check(
  'trend sparkline rendered after Retry',
  g2.querySelectorAll('figure.echart').length === 1 && g2.querySelectorAll('.prof-strip-cell').length === 2,
  String(g2.querySelectorAll('.prof-strip-cell').length),
);
document.body.removeChild(g2);

console.log('H. rung-3 loading lines render the canonical block spinner (never a number)');
{
  // The Profiles list read held open: the panel's loading line must be
  // the block spinner with its details text underneath (owner ruling —
  // a bare "Loading…" line converts to a centered spinner + details).
  // The held read is released at the end of this block: the drainer awaits
  // each fetch in its serial loop, so a read that never settles would stall
  // every later metric read in the file.
  const prevListPlayers = bindings.ProfileService.ListPlayers;
  let releaseHeldPlayers = () => {};
  bindings.ProfileService.ListPlayers = () => new Promise((resolve) => { releaseHeldPlayers = () => resolve(PLAYERS); });
  invalidate();
  const hTarget = document.createElement('div');
  document.body.appendChild(hTarget);
  mount(profilesMod.default, { target: hTarget, props: { nav: () => {} } });
  await sleep(80);
  check(
    'Profiles mid-load: the shell draws at once with skeleton rows (no first-load hold), no ring or percent',
    !hTarget.querySelector('.load-box.load-busy') &&
      hTarget.querySelectorAll('.pf-skel-row').length === 5 &&
      !hTarget.querySelector('.chip-ring') &&
      !hTarget.querySelector('.chip-pct'),
    hTarget.querySelector('.load-box')?.outerHTML.slice(0, 160) ?? 'missing',
  );
  document.body.removeChild(hTarget);
  bindings.ProfileService.ListPlayers = prevListPlayers;
  releaseHeldPlayers();
  await sleep(20);
  invalidate();

  // The PlayerProfile read held open: same shape, same honesty (no
  // ring, no percentage — there is no denominator to show).
  const prevGetProfile = bindings.ProfileService.GetProfile;
  let releaseHeldProfile = () => {};
  bindings.ProfileService.GetProfile = () => new Promise((resolve) => { releaseHeldProfile = () => resolve(prevGetProfile()); });
  invalidate();
  const h2 = document.createElement('div');
  document.body.appendChild(h2);
  mount(profileMod.default, {
    target: h2,
    props: { steamId: '76561198000000001', nav: () => {} },
  });
  await sleep(80);
  // The profile page draws its header and its panels while the read is held: each panel draws through its
  // own progressive reads, and nothing holds the frame behind a spinner (one data path), and no percentage.
  check(
    'PlayerProfile mid-load: the page draws its header and panels, not held (no hold; a compile placeholder is allowed), never a %',
    h2.querySelectorAll('.prof-head').length > 0 &&
      h2.querySelectorAll('.cframe').length > 0 &&
      !h2.querySelector('.prof-hold') &&
      !h2.querySelector('.chip-ring') &&
      !h2.querySelector('.chip-pct'),
    h2.innerHTML.slice(0, 160),
  );
  document.body.removeChild(h2);
  bindings.ProfileService.GetProfile = prevGetProfile;
  releaseHeldProfile();
  await sleep(20);
  invalidate();
}

// ---------------------------------------------------------------------------
// The P1 summary (DESIGN 5.5): six stat cells, each reading its stored career
// metrics by name; a cell's sample line reads a count metric. The catalog holds
// every cell part and count metric, one unpinned profile metric and one
// match-scope metric (neither may surface). The rows are the stored career
// values of three players; the Profiles list reads no metric; its Matches column is the list count.
const P1_CATALOG = [
  { id: 57, name: 'career_matches', title: 'Matches played', scope: 'profile', format: 'int', doc: 'Formula: count(player_stats) over the library', origin: 'builtin' },
  { id: 58, name: 'career_win_pct', title: 'Win %', scope: 'profile', format: 'percent', doc: 'Formula: sum(player_stats.won) / count()', origin: 'builtin' },
  { id: 61, name: 'career_adr', title: 'ADR', scope: 'profile', format: 'float1', doc: 'Formula: avg(player_stats.adr)', origin: 'builtin' },
  { id: 63, name: 'career_kd', title: 'K/D', scope: 'profile', format: 'float2', doc: 'Formula: ratio(sum(kills), sum(deaths))', origin: 'builtin' },
  { id: 65, name: 'career_kast', title: 'KAST%', scope: 'profile', format: 'percent', doc: 'Formula: avg(player_round_stats.kast)', origin: 'builtin' },
  { id: 67, name: 'career_clutch_win_rate', title: 'Clutch win %', scope: 'profile', format: 'percent', doc: 'Formula: sum(clutches won) / sum(clutches)', origin: 'builtin' },
  { id: 70, name: 'career_clutches', title: 'Clutches', scope: 'profile', format: 'int', doc: 'Formula: sum(clutches)', origin: 'builtin' },
  { id: 71, name: 'career_opening_rate', title: 'Opening kill tags', scope: 'profile', format: 'percent', doc: 'Formula: sum(entry_kills) / sum(entry_kills + entry_deaths)', origin: 'builtin' },
  { id: 72, name: 'career_kpr', title: 'Kills per round', scope: 'profile', format: 'float2', doc: 'Formula: kills / rounds', origin: 'builtin' },
  { id: 73, name: 'career_dpr', title: 'Deaths per round', scope: 'profile', format: 'float2', doc: 'Formula: deaths / rounds', origin: 'builtin' },
  { id: 74, name: 'career_openings', title: 'Openings', scope: 'profile', format: 'int', doc: 'Formula: sum(entry_kills + entry_deaths)', origin: 'builtin' },
  { id: 60, name: 'career_bonus', title: 'Career bonus', scope: 'profile', format: 'float1', doc: 'Formula: avg(player_stats.score)', origin: 'user' },
  { id: 59, name: 'match_adr', title: 'ADR', scope: 'match', format: 'float1', doc: 'Formula: ratio(sum(total_damage), sum(rounds_played))', origin: 'builtin' },
];
const P1_PROFILE_IDS = P1_CATALOG.filter((m) => m.scope === 'profile' && m.origin === 'builtin').map((m) => m.id);
const P1_FRESH = P1_PROFILE_IDS.map((metricId) => ({ metricId, state: 'fresh' }));
const P1_VALUES = { 57: 7, 58: 0.6, 61: 63.5, 63: 1.42, 65: 0.7, 67: 0.5, 70: 1, 71: 0.5, 72: 0.85, 73: 0.7, 74: 12 };
// amy (…001) carries every value; zoe (…002) and bob (…003) carry career_adr only.
const P1_ROWS = [
  ...Object.entries(P1_VALUES).map(([id, value]) => ({ metricId: Number(id), subjectKey: '76561198000000001', value, n: 42 })),
  { metricId: 60, subjectKey: '76561198000000001', value: 9.9, n: 42 },
  { metricId: 61, subjectKey: '76561198000000002', value: 55, n: 7 },
  { metricId: 61, subjectKey: '76561198000000003', value: 40, n: 9 },
];
// Stub the three metric reads for the profile under test. `states` is the compute state list.
// A metric with no stored row reads as its compute state (a row always wins, design §5),
// so `dropIds` removes the named metrics' rows to show a behind or absent cell.
function stubPlayerMetrics(states = P1_FRESH, dropIds = []) {
  const rows = P1_ROWS.filter((r) => !dropIds.includes(r.metricId));
  bindings.MetricsService.ListMetrics = () => Promise.resolve(P1_CATALOG);
  bindings.MetricsService.GetMetricValuesForPlayer = () => Promise.resolve(rows);
  bindings.MetricsService.GetMetricComputeState = () => Promise.resolve(states);
}
const DASH_TEXT = '\u2014';
// A cell's label text.
const labelText = (el) => el.textContent.trim();
const P1_LABELS = ['Kills per round', 'Deaths per round', 'K/D', 'ADR', 'Win %', 'KAST', 'Opening success %', 'Clutch win %'];

console.log('I. PlayerProfile P1 summary (DESIGN 5.5): the six cells read STORED career rows with state chips');
{
  // The retired pin key (C5d, owner ruling 33): the panel must not read or write any
  // pin key. Spy on the Storage methods for the mount only; a positive control proves
  // the spy sees a pin-key access before the check is trusted.
  stubPlayerMetrics();
  invalidate();
  const w22Target = document.createElement('div');
  document.body.appendChild(w22Target);
  // A stale id-array under the retired key: it must be ignored (seeded before the spy).
  localStorage.setItem('spectra:pinned-profile-metrics', '[51,52]');
  const pinTouches = [];
  const storageProto = Object.getPrototypeOf(localStorage);
  const realGet = storageProto.getItem;
  const realSet = storageProto.setItem;
  const realRemove = storageProto.removeItem;
  const noteKey = (k) => {
    if (String(k).startsWith('spectra:pinned')) pinTouches.push(String(k));
  };
  storageProto.getItem = function (k) { noteKey(k); return realGet.call(this, k); };
  storageProto.setItem = function (k, v) { noteKey(k); return realSet.call(this, k, v); };
  storageProto.removeItem = function (k) { noteKey(k); return realRemove.call(this, k); };
  let w22Control;
  try {
    localStorage.getItem('spectra:pinned-control');
    w22Control = pinTouches.length;
    pinTouches.length = 0;
    mount(profileMod.default, {
      target: w22Target,
      props: { steamId: '76561198000000001', nav: () => {} },
    });
    await sleep(120);
  } finally {
    storageProto.getItem = realGet;
    storageProto.setItem = realSet;
    storageProto.removeItem = realRemove;
  }
  check('w22: the spy sees a pin-key read (positive control)', w22Control === 1, `control=${w22Control}`);
  const w22Cells = w22Target.querySelectorAll('.stat-grid.prof-stats .stat-cell');
  check(
    'w22: a stale id-array under the retired pins key is ignored — the eight P1 cards render',
    w22Cells.length === 8,
    `cells=${w22Cells.length}`,
  );
  check('w22: the panel reads and writes no retired pin key', pinTouches.length === 0, pinTouches.join(' | '));
  document.body.removeChild(w22Target);
  localStorage.removeItem('spectra:pinned-profile-metrics');

  // The stored values, one cell per DESIGN 5.5 cell, the sample line from the count metric.
  stubPlayerMetrics();
  invalidate();
  const iTarget = document.createElement('div');
  document.body.appendChild(iTarget);
  mount(profileMod.default, {
    target: iTarget,
    props: { steamId: '76561198000000001', nav: () => {} },
  });
  await sleep(120);
  const grid = iTarget.querySelector('.stat-grid.prof-stats');
  check('the P1 summary block renders', !!grid, 'no .stat-grid.prof-stats');
  const cells = grid ? [...grid.querySelectorAll('.stat-cell')] : [];
  check('eight stat cards, one per DESIGN 5.5 card, in order', cells.length === 8, `cells=${cells.length}`);
  {
    const kd = cells[2];
    const value = kd?.querySelector('.stat-value');
    check(
      'a fresh card renders the STORED value with no state chip',
      !!value && value.textContent.replace(/\s+/g, ' ').trim() === '1.42' && !value.querySelector('.chip.status'),
      value ? value.textContent.trim() : 'no value',
    );
  }
  check(
    "another player's bucket row never renders on this profile",
    !grid?.textContent.includes('55.0') && !grid?.textContent.includes('40.0'),
    grid?.textContent.replace(/\s+/g, ' ').slice(0, 200),
  );
  {
    const leaks = [];
    const re = /version|\bv\d+\b|\d{4}-\d{2}-\d{2}|rule stamp|computed at/i;
    for (const el of grid ? grid.querySelectorAll('.chip, [title]') : []) {
      const tip = el.getAttribute('title') || '';
      if (re.test(tip)) leaks.push(`title: ${tip}`);
      if (re.test(el.textContent || '')) leaks.push(`text: ${el.textContent.trim()}`);
    }
    check("no version number or timestamp appears in the summary's metric output", leaks.length === 0, leaks.join(' | '));
  }
  document.body.removeChild(iTarget);

  // A behind metric draws no chip (owner ruling, lazy metrics): its value slot is the dash, never a number.
  stubPlayerMetrics(P1_FRESH.map((s) => (s.metricId === 58 ? { metricId: 58, state: 'behind' } : s)), [58]);
  invalidate();
  const bTarget = document.createElement('div');
  document.body.appendChild(bTarget);
  mount(profileMod.default, {
    target: bTarget,
    props: { steamId: '76561198000000001', nav: () => {} },
  });
  await sleep(120);
  {
    const winCell = bTarget.querySelectorAll('.stat-grid.prof-stats .stat-cell')[4];
    const valueSlot = winCell?.querySelector('.stat-value');
    const chip = valueSlot?.querySelector('.chip.status');
    check(
      'behind draws no chip: the value slot is the grey pending dot, never a number',
      !!valueSlot && !chip && valueSlot.textContent.trim() === '' && !!valueSlot.querySelector('.pending-dot:not(.pending-dot-nodata)'),
      valueSlot ? `${chip ? chip.className : 'no chip'} "${valueSlot.textContent.trim()}"` : 'no cell',
    );
  }
  document.body.removeChild(bTarget);
  localStorage.removeItem('spectra:pinned-profile-metrics');
}

console.log(
  'J. inferred W3a: the P1 summary cells are the stored values; the Profiles Matches played column sorts on the list count',
);
{
  // --- J1: the P1 summary: six stat cells over the stored career rows (DESIGN 5.5)
  stubPlayerMetrics();
  invalidate(); // flush section I's stubs (same read-cache keys)
  const j1 = document.createElement('div');
  document.body.appendChild(j1);
  mount(profileMod.default, {
    target: j1,
    props: { steamId: '76561198000000001', nav: () => {} },
  });
  await sleep(140); // mount + getProfile + listMetrics + the career read
  const j1Cells = [...j1.querySelectorAll('.stat-grid.prof-stats .stat-cell')];
  const j1Labels = j1Cells.map((c) => labelText(c.querySelector('.field-label')));
  // Card links (DESIGN 5.5): KPR, DPR, win rate and KAST open the P2 trend; openings and
  // clutch switch to the Combat tab (R-G: Openings and Clutches moved there); K/D and ADR (P9) have no section yet, so they are not buttons.
  check(
    'only the cards whose section exists (KPR, DPR, win, KAST → trend; openings, clutch → combat) are buttons',
    JSON.stringify(j1Cells.map((c) => c.tagName === 'BUTTON')) === JSON.stringify([true, true, false, false, true, true, true, true]),
    JSON.stringify(j1Cells.map((c) => c.tagName)),
  );
  // PF-03: the clutch tile switches the surface to the Combat tab through the tab setter.
  const navCalls = [];
  const jTabTarget = document.createElement('div');
  document.body.appendChild(jTabTarget);
  mount(profileMod.default, {
    target: jTabTarget,
    props: { steamId: '76561198000000001', nav: (h) => navCalls.push(String(h)) },
  });
  await sleep(140);
  const j2Clutch = [...jTabTarget.querySelectorAll('.stat-grid.prof-stats .stat-cell')].find((c) => c.querySelector('.field-label')?.textContent.includes(P1_LABELS[7]));
  j2Clutch?.click();
  check(
    'the clutch tile switches the surface to the Combat tab (tab=combat)',
    navCalls.some((h) => /[?&]tab=combat\b/.test(h)),
    JSON.stringify(navCalls),
  );
  check(
    'the eight cards render in DESIGN 5.5 order (KPR, DPR, K/D, ADR, Win %, KAST, opening, clutch)',
    JSON.stringify(j1Labels) === JSON.stringify(P1_LABELS),
    JSON.stringify(j1Labels),
  );
  const j1Values = j1Cells.map((c) => c.querySelector('.stat-value')?.textContent.replace(/\s+/g, ' ').trim());
  check(
    'each card shows its STORED value (ADR with its sigma)',
    JSON.stringify(j1Values) === JSON.stringify(['0.85', '0.70', '1.42', '63.5', '60%', '70%', '50%', '50%']),
    JSON.stringify(j1Values),
  );
  const j1Samples = j1Cells.map((c) => c.querySelector('.prof-sample')?.textContent.trim());
  check(
    'no match count in the grid header (R1: a count is not shown); the rate cards show no sample; the opening and clutch samples stay on their cards',
    !j1.querySelector('.prof-grid-sample') &&
      j1Samples.slice(0, 6).every((x) => x === undefined) &&
      j1Samples[6] === '12 openings' &&
      j1Samples[7].startsWith('1 clutch'),
    JSON.stringify(j1Samples),
  );
  check(
    'the career cells carry no baseline line (Career is all time, CR-112) and every cell shows its value',
    j1Cells.length > 0 &&
      j1.querySelectorAll('.prof-stats .prof-baseline').length === 0 &&
      j1Values.every((v) => typeof v === 'string' && v.length > 0),
    JSON.stringify(j1Values),
  );
  check(
    'the unpinned profile metric and the match-scope metric never render',
    !j1.querySelector('.stat-grid.prof-stats')?.textContent.includes('Career bonus'),
    j1.querySelector('.stat-grid.prof-stats')?.textContent.replace(/\s+/g, ' ').slice(0, 240) ?? 'no block',
  );
  document.body.removeChild(j1);

  // --- J2: the Profiles Matches played column reads the list's own count; sorts on it
  const j2 = document.createElement('div');
  document.body.appendChild(j2);
  mount(profilesMod.default, { target: j2, props: { nav: () => {} } });
  await sleep(120); // mount + listPlayers (no metric read on this screen)

  const j2Cells = () => {
    const rows = [...j2.querySelectorAll('table.data-table tbody tr')];
    return new Map(
      rows.map((tr) => [
        tr.querySelector('.pf-name')?.textContent.trim(),
        tr.children[1]?.textContent.trim() ?? '',
      ]),
    );
  };
  {
    const cells = j2Cells();
    check(
      'the Matches played cell renders the stored list count (zoe 5, bob 5, dan 3, amy 1)',
      cells.get('zoe') === '5' && cells.get('bob') === '5' && cells.get('dan') === '3' && cells.get('amy') === '1',
      JSON.stringify([...cells]),
    );
  }
  // Matches is the active default sort (DESC); the first click on the active header flips it to ASC, the second back to DESC.
  click(headerBtn(j2, 'Matches played'));
  await sleep(40);
  check(
    'first click on the active Matches played header sorts the counts ASC (ties keep the service order)',
    JSON.stringify(rowNames(j2)) === JSON.stringify(['amy', 'dan', 'zoe', 'bob']),
    JSON.stringify(rowNames(j2)),
  );
  click(headerBtn(j2, 'Matches played'));
  await sleep(40);
  check(
    'second click sorts the counts DESC again',
    JSON.stringify(rowNames(j2)) === JSON.stringify(['zoe', 'bob', 'dan', 'amy']),
    JSON.stringify(rowNames(j2)),
  );
  document.body.removeChild(j2);

  // --- J3: a BEHIND metric renders the plain dash, never a chip or a number -----
  bindings.MetricsService.GetMetricValuesForPlayer = () => Promise.resolve([]);
  // No rows at all → behind wins over the absent row (design §5).
  bindings.MetricsService.GetMetricComputeState = () =>
    Promise.resolve([{ metricId: 61, state: 'behind' }]);
  invalidate();
  const j3 = document.createElement('div');
  document.body.appendChild(j3);
  mount(profilesMod.default, { target: j3, props: { nav: () => {} } });
  await sleep(120);
  {
    const cells = [...j3.querySelectorAll('table.data-table tbody tr')].map(
      (tr) => tr.children[1],
    );
    check(
      'a BEHIND career_adr changes nothing on the list: no chip, and the Matches cells keep their counts',
      cells.length === 4 &&
        cells.every((c) => !c.querySelector('.chip.status')) &&
        cells.every((c) => /^\d+$/.test(c.textContent.trim())),
      JSON.stringify(cells.map((c) => c?.textContent.trim())),
    );
  }
  document.body.removeChild(j3);

  // --- J4: the retired order and hidden prefs are ignored (C5d). The six
  // cells keep the DESIGN order whatever the stored prefs say.
  const mountProfile = async () => {
    const el = document.createElement('div');
    document.body.appendChild(el);
    mount(profileMod.default, {
      target: el,
      props: { steamId: '76561198000000001', nav: () => {} },
    });
    await sleep(140); // mount + getProfile + listMetrics + the career read
    const g = el.querySelector('.stat-grid.prof-stats');
    const labels = g
      ? [...g.querySelectorAll('.stat-cell .field-label')].map((e) => labelText(e))
      : [];
    return { el, labels };
  };
  stubPlayerMetrics();
  bindings.handlers.GetPref = (key) =>
    key === 'metric_order_profile'
      ? ['career_clutch_win_rate', 'career_kast', 'career_win_pct', 'career_kd', 'career_adr', 'career_matches']
      : undefined;
  invalidate();
  const j4 = await mountProfile();
  check(
    'a stored order pref is ignored — the eight cards keep the DESIGN order',
    JSON.stringify(j4.labels) === JSON.stringify(P1_LABELS),
    JSON.stringify(j4.labels),
  );
  document.body.removeChild(j4.el);

  bindings.handlers.GetPref = (key) => (key === 'metric_hidden_profile' ? ['K/D'] : undefined);
  invalidate();
  const j5 = await mountProfile();
  check(
    'a stale hidden key hides nothing — all eight cards render',
    JSON.stringify(j5.labels) === JSON.stringify(P1_LABELS),
    JSON.stringify(j5.labels),
  );
  document.body.removeChild(j5.el);
  delete bindings.handlers.GetPref;
  invalidate();
}

console.log('K. PlayerProfile trend: the picker offers ANY match-scope metric and reads it by NAME');
{
  // A match-scope catalog in a deliberate non-default order, plus a
  // profile-scope metric the trend card must never offer (the series
  // read is match-grain — match_id > 0 only).
  bindings.MetricsService.ListMetrics = () =>
    Promise.resolve([
      {
        id: 81, name: 'match_kast', title: 'KAST%', scope: 'match', format: 'percent',
        doc: 'Formula: avg(player_round_stats.kast)', origin: 'builtin',
      },
      {
        id: 82, name: 'match_hs_pct', title: 'HS%', scope: 'match', format: 'percent',
        doc: 'Formula: ratio(sum(headshots), sum(kills))', origin: 'builtin',
      },
      {
        id: 83, name: 'match_adr', title: 'ADR', scope: 'match', format: 'float1',
        doc: 'Formula: ratio(sum(total_damage), sum(rounds_played))', origin: 'builtin',
      },
      {
        id: 84, name: 'career_kd', title: 'Career K/D', scope: 'profile', format: 'float2',
        doc: 'Formula: ratio(sum(kills), sum(deaths))', origin: 'builtin',
      },
    ]);
  invalidate(); // the trend + catalog reads are read-cached — flush before mounting
  const k = document.createElement('div');
  document.body.appendChild(k);
  mount(profileMod.default, { target: k, props: { steamId: '76561198000000001', nav: () => {} } });
  await sleep(160); // mount + getProfile + listMetrics + getCareerTrend

  // The metric picker is the shared SuggestInput (a searchable combobox, id profile-trend-metric),
  // not a native select. The shown metric is the box's value; the box's typed text is only a filter.
  const picker = k.querySelector('#profile-trend-metric');
  const pickerField = picker?.closest('.scope-field');
  const pickerOpts = () =>
    [...document.querySelectorAll('#profile-trend-metric-list .sg-opt')].map((b) => b.textContent.trim());
  const shownMetric = () => picker?.value;
  check(
    'the trend card offers a searchable metric picker in the scope row',
    !!picker && picker.getAttribute('role') === 'combobox' && !!pickerField && !pickerField.querySelector('select'),
    picker ? `role=${picker.getAttribute('role')}` : 'no #profile-trend-metric input',
  );
  check(
    'the metric picker is labelled "Trend metric"',
    picker?.getAttribute('aria-label') === 'Trend metric',
    picker?.getAttribute('aria-label') ?? 'no input',
  );
  check(
    'the empty metric box keeps the metric search hint as its placeholder',
    picker?.placeholder === 'Search metrics...',
    picker?.placeholder ?? 'no input',
  );
  check(
    'the mount read went out with the default metric NAME',
    trendCalls.some(([sid, m]) => sid === '76561198000000001' && m === 'match_adr'),
    JSON.stringify(trendCalls),
  );

  // Focusing the picker opens its list: the match-scope metrics in metricorder sequence (a profile-scope metric never).
  if (picker) focus(picker);
  await sleep(40);
  {
    const opts = pickerOpts();
    check(
      'the picker lists the match-scope metrics in metricorder sequence (absent pref => default)',
      JSON.stringify(opts) === JSON.stringify(['ADR', 'KAST%', 'HS%']),
      JSON.stringify(opts),
    );
    check('a profile-scope metric is never offered on the trend card', !opts.includes('Career K/D'), JSON.stringify(opts));
    check('the picker box shows the default metric ADR as its value', shownMetric() === 'ADR', shownMetric());
  }
  if (picker) {
    // Typing narrows the list (a filter over the labels), then a click on the option picks the metric.
    type(picker, 'hs');
    await sleep(40);
    check('typing filters the picker list to the matching metric', JSON.stringify(pickerOpts()) === JSON.stringify(['HS%']), JSON.stringify(pickerOpts()));
    click(document.querySelector('#profile-trend-metric-list .sg-opt'));
    await sleep(80);
    check('picking a metric shows it as the picker box value', shownMetric() === 'HS%', shownMetric());
    check('the typed filter is dropped after a pick (the box shows the label, not "hs")', picker.value === 'HS%', picker.value);
    check(
      'the series read goes out with the metric NAME (hs_pct — never the title)',
      trendCalls.some(([, m]) => m === 'match_hs_pct'),
      JSON.stringify(trendCalls),
    );
    check(
      'the trend chart names the picked metric, not a raw name key',
      (k.querySelector('.echart .plot')?.getAttribute('aria-label') || '').startsWith('HS% trend:'),
      k.querySelector('.echart .plot')?.getAttribute('aria-label') ?? 'no chart',
    );
  }
  document.body.removeChild(k);
}

// ---------------------------------------------------------------------------
// Section L: the Matches card's VALUE is the `career_matches`
// seed row (owner ruling, 2026-11-17 — the count seeds' profile twin;
// the card itself became a metric tile in the unification of
// 2026-11-18): fresh → the stored count with the seed's Formula/n
// tooltip, no row → the honest state — NEVER profile.matches behind it
// (the fixture's profile carries matches: 2, so a raw fallback prints 2
// where the seed says 7). The card's sub line keeps the raw wins count
// (R4 of the unification wave: wins has no seed — a residual for the
// docs sync), and the Win% card is the `career_win_pct` SEED tile now (the
// old "no winPct seed" note here was overtaken by the count addendum).
console.log('L. the sample line reads the career_matches seed row (never profile.matches)');
{
  // The profile's stored matches count is 2 (the GetProfile stub); the seed row says 7.
  localStorage.removeItem('spectra:pinned-profile-metrics');
  stubPlayerMetrics();
  invalidate();
  const mountProfile = async () => {
    const target = document.createElement('div');
    document.body.appendChild(target);
    mount(profileMod.default, {
      target,
      props: { steamId: '76561198000000001', nav: () => {} },
    });
    await sleep(140); // mount + getProfile + listMetrics + the career read
    return target;
  };
  const samplesOf = (target) =>
    [...target.querySelectorAll('.stat-grid.prof-stats .stat-cell')].map((c) => c.querySelector('.prof-sample')?.textContent.trim());
  const gridSampleOf = (target) => target.querySelector('.prof-grid-sample')?.textContent.trim();

  const fresh = await mountProfile();
  const freshSamples = samplesOf(fresh);
  check(
    'no grid header count (R1): the stored career_matches value (7) and profile.matches (2) never print',
    gridSampleOf(fresh) === undefined,
    String(gridSampleOf(fresh)),
  );
  document.body.removeChild(fresh);

  // No fresh count row for the subject: the sample line is the honest dash, never the raw number.
  stubPlayerMetrics(P1_FRESH.map((s) => (s.metricId === 57 ? { metricId: 57, state: 'behind' } : s)), [57]);
  invalidate();
  const behind = await mountProfile();
  const behindSamples = samplesOf(behind);
  check(
    'NO raw fallback: without the count row no sample line shows the dash or the raw number (the sample line waits; never profile.matches (2))',
    !behindSamples.includes(DASH_TEXT) && !behindSamples.join('|').includes('2 match'),
    JSON.stringify(behindSamples),
  );
  document.body.removeChild(behind);
  localStorage.removeItem('spectra:pinned-profile-metrics');
}

// ---------------------------------------------------------------------------
// Section M: the two statlines w36 left on raw columns — the list's
// Matches column (owner ruling, 2026-11-17: the metrics system IS the
// gameplay-statistics layer) and the history table's K/D halves. Both
// read their SEED rows through a canonical read (the batched career
// bucket read / the match-grain series read): the raw counts behind
// them (the list read's `matches`, ps.kills / ps.deaths) are the
// characterization these pins prove gone.
console.log('M. the Profiles list shows Matches played from the list read (no metric read); the history K/D halves read their seed rows');
{
  const CATALOG = [
    { id: 61, name: 'career_adr', title: 'ADR', scope: 'profile', format: 'float1',
      doc: 'Formula: avg(player_stats.adr)', origin: 'builtin' },
    { id: 81, name: 'career_matches', title: 'Matches played', scope: 'profile', format: 'int',
      doc: 'Formula: count(player_stats) over the library', origin: 'builtin' },
    { id: 5, name: 'match_kills', title: 'Kills', scope: 'match', format: 'int',
      doc: 'Formula: sum(player_stats.kills)', origin: 'builtin' },
    { id: 6, name: 'match_deaths', title: 'Deaths', scope: 'match', format: 'int',
      doc: 'Formula: sum(player_stats.deaths)', origin: 'builtin' },
    { id: 7, name: 'match_assists', title: 'Assists', scope: 'match', format: 'int',
      doc: 'Formula: sum(player_stats.assists)', origin: 'builtin' },
    { id: 8, name: 'match_kd', title: 'K/D', scope: 'match', format: 'float2',
      doc: 'Formula: kills / deaths', origin: 'builtin' },
  ];
  // amy's seed counts DIFFER from the list read's own `matches` field
  // (amy: seed 7 vs list 1) so a raw fallback prints the wrong number;
  // dan gets NO row — the honest gap (never a fabricated 0).
  const CAREER_ROWS = [
    { metricId: 61, subjectKey: '76561198000000001', value: 63.5, n: 42 },
    { metricId: 81, subjectKey: '76561198000000001', value: 7, n: 7 },
    { metricId: 81, subjectKey: '76561198000000002', value: 5, n: 5 },
    { metricId: 81, subjectKey: '76561198000000003', value: 5, n: 5 },
  ];
  bindings.ProfileService.ListPlayers = () => Promise.resolve(PLAYERS);
  bindings.MetricsService.ListMetrics = () => Promise.resolve(CATALOG);
  let bucketReads = 0; // calls with the WHOLE career bucket (steam "")
  let perPlayerReads = 0; // calls narrowed to ONE player — an N+1 storm
  bindings.MetricsService.GetMetricValuesForPlayer = (steam, ids) => {
    if (steam && !batchBridge.active) perPlayerReads++;
    else if (!steam && (ids || []).includes(61)) bucketReads++;
    return Promise.resolve(CAREER_ROWS);
  };
  bindings.MetricsService.GetMetricComputeState = () =>
    Promise.resolve([
      { metricId: 61, state: 'fresh' },
      { metricId: 81, state: 'fresh' },
      { metricId: 8, state: 'fresh' },
    ]);
  let seriesReads = [];
  bindings.MetricsService.GetMetricSeries = (steam, ids) => {
    seriesReads.push([steam, ids]);
    return Promise.resolve([{ metricId: 8, matchId: 1, value: 4.25, n: 24 }]);
  };
  invalidate(); // flush sections A–L's stubs (same read-cache keys)

  const cellOf = (target, name, idx) => {
    const row = [...target.querySelectorAll('table.data-table tbody tr')].find(
      (tr) => tr.querySelector('.pf-name')?.textContent.trim() === name,
    );
    return row ? row.children[idx] : null;
  };

  // --- M1: the list shows Matches played from the list read; no career-bucket read
  const m1 = document.createElement('div');
  document.body.appendChild(m1);
  mount(profilesMod.default, { target: m1, props: { nav: () => {} } });
  await sleep(160); // mount + listPlayers + the catalog + the ONE career read
  {
    const heads = [...m1.querySelectorAll('table.data-table thead th')].map((th) => th.textContent.trim());
    check(
      'the Profiles list heads are Player / Matches played / Last import (no ADR)',
      JSON.stringify(heads) === JSON.stringify(['Player', 'Matches played', 'Last import']),
      JSON.stringify(heads),
    );
    check(
      'the Matches played cell renders the list count (amy: 1), the first cell after the name',
      cellOf(m1, 'amy', 1)?.textContent.trim() === '1',
      cellOf(m1, 'amy', 1)?.textContent.trim(),
    );
    check(
      'the Profiles list reads no career bucket and no per-player metric (the count is the list read)',
      bucketReads === 0 && perPlayerReads === 0,
      `bucket=${bucketReads} perPlayer=${perPlayerReads}`,
    );
  }
  document.body.removeChild(m1);

  // --- M2: the history table's K/D cell reads the SERIES read ----------
  bindings.MetricsService.GetMetricValuesForPlayer = () => Promise.resolve(CAREER_ROWS);
  bindings.MetricsService.GetMetricComputeState = () =>
    Promise.resolve([
      { metricId: 81, state: 'fresh' },
      { metricId: 8, state: 'fresh' },
    ]);
  seriesReads = [];
  matchValueReads.length = 0;
  invalidate();
  const m2 = document.createElement('div');
  document.body.appendChild(m2);
  mount(profileMod.default, {
    target: m2,
    props: { steamId: '76561198000000001', nav: () => {}, query: { tab: 'matches' } },
  });
  await sleep(180); // mount + getProfile + catalog + the ONE series read
  const histCells = () => {
    const table = [...m2.querySelector('.tab-pane[data-tab="matches"]').querySelectorAll('table.data-table')].find((t) =>
      t.textContent.includes('KAST %'),
    );
    return table ? [...table.querySelectorAll('tbody tr')].map((tr) => tr.children[3]) : [];
  };
  {
    const cells = histCells();
    // S13: the history's stored cells are ONE batched series read for all its
    // matches (metricsByMatch), asking for the match_kd seed id.
    check(
      'the history reads the match_kd seed id for all its matches in one batched series read',
      seriesReads.some(([, ids]) => ids.includes(8)),
      JSON.stringify(seriesReads),
    );
    check(
      'the history K/D cell renders the stored match_kd value (4.25), never the raw kills / deaths',
      cells[0]?.textContent.trim() === '4.25',
      cells[0]?.textContent.trim(),
    );
    check(
      'a match with no fresh series row renders the yellow no-data dot (raw 5/12 never prints)',
      cells[1]?.textContent.trim() === '' && !!cells[1]?.querySelector('.pending-dot-nodata'),
      cells[1]?.textContent.trim(),
    );
    check(
      'a dash cell carries the no-data copy in the title (the state lives in the tooltip)',
      cells[1]?.getAttribute('title') === 'no data for this player',
      cells[1]?.getAttribute('title') ?? '',
    );
  }
  document.body.removeChild(m2);

  // A BEHIND K/D seed: no chip and no word — the plain dash; the raw
  // columns behind the DTO never surface.
  seriesReads = [];
  // The match_kd row is behind: no series row is stored for it.
  bindings.MetricsService.GetMetricSeries = () => Promise.resolve([]);
  bindings.MetricsService.GetMetricComputeState = () =>
    Promise.resolve([
      { metricId: 81, state: 'fresh' },
      { metricId: 8, state: 'behind' },
    ]);
  invalidate();
  const m3 = document.createElement('div');
  document.body.appendChild(m3);
  mount(profileMod.default, {
    target: m3,
    props: { steamId: '76561198000000001', nav: () => {}, query: { tab: 'matches' } },
  });
  await sleep(180);
  {
    const cells = [...m3.querySelector('.tab-pane[data-tab="matches"]').querySelectorAll('table.data-table')]
      .find((t) => t.textContent.includes('KAST %'))
      ?.querySelectorAll('tbody tr');
    const first = cells ? cells[0]?.children[3] : null;
    check(
      'a BEHIND K/D seed renders the grey pending dot (never the raw 10/5, no state word or chip)',
      !!first &&
        first.textContent.trim() === '' &&
        !!first.querySelector('.pending-dot:not(.pending-dot-nodata)') &&
        !first.querySelector('.chip.status'),
      first ? `${first.textContent.trim()}` : 'no cell',
    );
  }
  document.body.removeChild(m3);
}

check('no runtime errors', errors.length === 0, errors.map((e) => e.message).join(' | '));
// ---------------------------------------------------------------------------
// Section N: the split tables' FIVE-STATE cells (ME6 deviation 6, closed
// 2026-11-18) — the Sides/Maps/Weapons tables were the last metric
// surface rendering plain dashes/empty text where the design demands
// state chips. The fixture stages the vocabulary across the tables: fresh
// rows with byte-identical numbers beside behind / processing cells in the
// SAME row. Owner ruling (lazy metrics): only failed draws a chip, so behind
// and processing cells are the plain dash; a failed metric keeps its chip in
// the empty branch and its title keeps the engine error.
console.log('N. the split tables render fresh numbers beside dashes for behind/processing, and failed chips in the empty branches');
{
  localStorage.removeItem('spectra:pinned-profile-metrics');
  const def = (id, name, format) => ({
    id, name, title: name, scope: 'profile', format,
    doc: `Formula: ${name} seed`, origin: 'builtin',
  });
  const CATALOG = [
    def(201, 'career_side_rounds', 'int'),
    def(202, 'career_side_win_pct', 'percent'),
    def(203, 'career_side_adr', 'float1'),
    def(204, 'career_side_kast', 'percent'),
    def(205, 'career_side_kd', 'float2'),
    def(206, 'career_map_matches', 'int'),
    def(208, 'career_map_adr', 'float1'),
    def(209, 'career_weapon_kills', 'int'),
    def(210, 'career_weapon_damage', 'int'),
    def(211, 'career_weapon_headshots', 'int'),
    // The Aim split's Speed sub-tab: the by-weapon times carry the definitions
    // (and one stored row below) so that pane's table renders for the order pin.
    def(236, 'career_aim_ttd_ms_by_weapon', 'int'),
    def(237, 'career_aim_ttk_ms_by_weapon', 'int'),
    // CAREER_SLOTS' one fixed seed — its resolution is what makes the
    // career effect issue the compute-state read the split cells share
    // (an empty id list returns before it).
    def(81, 'career_matches', 'int'),
  ];
  bindings.MetricsService.ListMetrics = () => Promise.resolve(CATALOG);
  bindings.MetricsService.GetMetricValuesForPlayer = () =>
    Promise.resolve([
      { metricId: 81, subjectKey: '76561198000000001', value: 7, n: 7 },
      { metricId: 201, subjectKey: '76561198000000001', dim: 'ct', value: 65, n: 13 },
      { metricId: 201, subjectKey: '76561198000000001', dim: 't', value: 61, n: 12 },
      { metricId: 203, subjectKey: '76561198000000001', dim: 'ct', value: 42.56, n: 13 },
      { metricId: 203, subjectKey: '76561198000000001', dim: 't', value: 38.2, n: 12 },
      { metricId: 236, subjectKey: '76561198000000001', dim: 'ak47', value: 310, n: 20 },
      { metricId: 237, subjectKey: '76561198000000001', dim: 'ak47', value: 420, n: 20 },
    ]);
  bindings.MetricsService.GetMetricComputeState = () =>
    Promise.resolve([
      { metricId: 81, state: 'fresh' },
      { metricId: 201, state: 'fresh' },
      { metricId: 203, state: 'fresh' },
      { metricId: 202, state: 'behind' },
      { metricId: 204, state: 'behind' },
      { metricId: 205, state: 'processing' },
      { metricId: 206, state: 'behind' },
      { metricId: 207, state: 'behind' },
      { metricId: 208, state: 'behind' },
      { metricId: 209, state: 'behind' },
      { metricId: 210, state: 'behind' },
      { metricId: 211, state: 'failed', error: 'engine exploded' },
      { metricId: 236, state: 'fresh' },
      { metricId: 237, state: 'fresh' },
    ]);
  invalidate();
  const target = document.createElement('div');
  document.body.appendChild(target);
  mount(profileMod.default, { target, props: { steamId: '76561198000000001', nav: () => {}, query: { tab: 'overview' } } });
  await sleep(140);
  // Overview shows Career, Trend and Sides together, with no sub-tabs (the Sides table is on the page).
  // Scoped to the visible content: the pre-mounted tabs (.warm-hidden) may already show their own sub-tab strips.
  if ([...target.querySelectorAll('.subtabs')].some((el) => !el.closest('.warm-hidden'))) check('overview: no sub-tabs', false, 'a sub-tab strip is shown');

  // The Weapons panel is an Aim sub-tab (R-G: it moved out of Combat).
  const aimTarget = document.createElement('div');
  document.body.appendChild(aimTarget);
  mount(profileMod.default, { target: aimTarget, props: { steamId: '76561198000000001', nav: () => {}, query: { tab: 'aim' } } });
  await sleep(140);
  // The Aim split (2026-12-12): each sub-tab shows its cards FIRST, then its table —
  // Speed's three speed cards above the by-weapon times, Accuracy's six accuracy cards
  // above the weapons table (counter-strafe rate moved into the accuracy set and spray
  // accuracy left the pile, so six stands). The cards are found by their pile class and
  // the tables by theirs (each pane's pile also draws its centred heading — the
  // sub-tab's own string — which identifies neither table).
  const cardsAbove = (pane, tableSel) => {
    const cards = pane?.querySelector('.prof-aim');
    const table = pane?.querySelector(tableSel);
    return !!cards && !!table && !!(cards.compareDocumentPosition(table) & Node.DOCUMENT_POSITION_FOLLOWING);
  };
  const speedPane = aimTarget.querySelector('.tab-subpane[data-sub="speed"]');
  check(
    'aim Speed: the three speed cards sit above the by-weapon table',
    !!speedPane &&
      speedPane.querySelectorAll('.prof-aim .stat-cell').length === 3 &&
      cardsAbove(speedPane, 'table.prof-aim-weapons'),
    speedPane
      ? `cards=${speedPane.querySelectorAll('.prof-aim .stat-cell').length} table=${!!speedPane.querySelector('table.prof-aim-weapons')} order=${speedPane.querySelector('.prof-aim') && speedPane.querySelector('table.prof-aim-weapons') ? speedPane.querySelector('.prof-aim').compareDocumentPosition(speedPane.querySelector('table.prof-aim-weapons')) : 'n/a'}`
      : 'no speed pane',
  );
  // R-SUB: a profile tab shows one panel per sub-tab. Matches holds History, Maps and Records;
  // History is the default, so Maps mounts only once its own sub-tab is selected.
  const matchesTarget = document.createElement('div');
  document.body.appendChild(matchesTarget);
  mount(profileMod.default, { target: matchesTarget, props: { steamId: '76561198000000001', nav: () => {}, query: { tab: 'matches' } } });
  await sleep(140);
  const clickSub = async (root, label) => {
    [...root.querySelectorAll('[role="tab"]')].find((b) => b.textContent.trim() === label)?.click();
    await sleep(60);
  };
  const tableOf = (needle) =>
    [...target.querySelectorAll('section')].find((s) =>
      (s.querySelector('h2')?.textContent || '').includes(needle),
    )?.querySelector('table');
  const rowWith = (table, text) =>
    [...(table?.querySelectorAll('tbody tr') || [])].find((tr) => tr.textContent.includes(text));

  const sides = tableOf('Sides');
  const sideRow = (code) =>
    [...(sides?.querySelectorAll('tbody tr') || [])].find(
      (tr) => tr.querySelector('.chip.side')?.textContent.trim() === code,
    );
  const ctRow = sideRow('CT');
  const tRow = sideRow('T');
  check(
    'sides: fresh rows still render (ct + t) with byte-identical numbers — rounds 65 raw, ADR 42.6 through fmt1',
    sides?.querySelectorAll('tbody tr').length === 2 &&
      ctRow?.children[1]?.textContent.trim() === '65' &&
      ctRow?.children[3]?.textContent.trim() === '42.6' &&
      tRow?.children[1]?.textContent.trim() === '61',
    `rows=${sides?.querySelectorAll('tbody tr').length} ct=[${[...(ctRow?.children || [])]
      .map((c) => c.textContent.trim())
      .join(',')}]`,
  );
  const behindCell = ctRow?.children[2];
  check(
    'sides: a BEHIND seed in a fresh row is the grey pending dot, no chip (owner ruling)',
    !!behindCell && !behindCell.querySelector('.chip.status') && behindCell.textContent.trim() === '' && !!behindCell.querySelector('.pending-dot:not(.pending-dot-nodata)'),
    behindCell ? `text=${behindCell.textContent.trim()}` : 'no Win% cell',
  );
  const busyCell = ctRow?.children[6];
  check(
    'sides: a PROCESSING seed is the grey pending dot in the K/D cell, no chip (its number is withheld, never stale)',
    !!busyCell && !busyCell.querySelector('.chip.status') && busyCell.textContent.trim() === '' && !!busyCell.querySelector('.pending-dot:not(.pending-dot-nodata)'),
    busyCell ? `text=${busyCell.textContent.trim()}` : 'no K/D cell',
  );
  const kastCell = ctRow?.children[5];
  check(
    'sides: the BEHIND KAST seed is the grey pending dot, no chip',
    !!kastCell && !kastCell.querySelector('.chip.status') && kastCell.textContent.trim() === '' && !!kastCell.querySelector('.pending-dot:not(.pending-dot-nodata)'),
    kastCell ? `text=${kastCell.textContent.trim()}` : 'no KAST cell',
  );

  // The Maps panel draws no heading of its own (the Matches tab's Maps sub-tab is
  // the name), so the sub-tab's pane — not a heading — is what identifies it.
  const subsOf = (root) => [...root.querySelectorAll('.tab-subpane')].map((el) => el.getAttribute('data-sub'));
  check(
    'matches: the default History sub-tab does not mount the Maps panel (Maps is its own sub-tab)',
    !subsOf(matchesTarget).includes('maps'),
    JSON.stringify(subsOf(matchesTarget)),
  );
  await clickSub(matchesTarget, 'Maps');
  check(
    'matches: selecting the Maps sub-tab mounts the Maps panel',
    subsOf(matchesTarget).includes('maps'),
    JSON.stringify(subsOf(matchesTarget)),
  );
  // The pick is the view registry's record under the player's key, not the
  // mount's state: a fresh mount of this player's profile opens the matches
  // tab on the pick it remembers.
  const pickedTarget = document.createElement('div');
  document.body.appendChild(pickedTarget);
  mount(profileMod.default, { target: pickedTarget, props: { steamId: '76561198000000001', nav: () => {}, query: { tab: 'matches' } } });
  await sleep(140);
  check(
    'matches: a fresh mount restores the remembered Maps sub-tab (the registry, not the mount)',
    subsOf(pickedTarget).includes('maps'),
    JSON.stringify(subsOf(pickedTarget)),
  );
  document.body.removeChild(pickedTarget);
  const maps = matchesTarget.querySelector('.tab-subpane[data-sub="maps"] table');
  const mapsCell = maps?.querySelector('tbody tr td');
  check(
    'maps: with nothing stored anywhere (behind) the empty branch shows the plain empty text, no chip',
    maps?.querySelectorAll('tbody tr').length === 1 &&
      !!mapsCell &&
      !mapsCell.querySelector('.chip.status'),
    `rows=${maps?.querySelectorAll('tbody tr').length} cell=${mapsCell?.textContent.trim()}`,
  );

  // The Accuracy sub-tab holds the weapons table. Its pile draws the sub-tab's name
  // as a centred heading (2026-12-12), so the pane is located by the TABLE's class —
  // an h2 in the pane names the pile, not the table.
  await clickSub(aimTarget, 'Accuracy');
  const weapons = aimTarget.querySelector('table.prof-weapons');
  const weaponsCell = weapons?.querySelector('tbody tr td');
  check(
    'weapons: the empty branch shows the red failed dot (no chip), and its title keeps the engine error',
    !!weaponsCell?.querySelector('.pending-dot-failed') &&
      !weaponsCell.querySelector('.chip.status') &&
      (weaponsCell.querySelector('span[title]')?.getAttribute('title') || '') === 'engine exploded',
    weaponsCell ? `cell=${weaponsCell.textContent.trim()} title=${weaponsCell.querySelector('span[title]')?.getAttribute('title')} dot=${weaponsCell.querySelector('.pending-dot')?.className}` : 'no weapons cell',
  );
  const accuracyPane = aimTarget.querySelector('.tab-subpane[data-sub="weapons"]');
  // Six stands after the card changes (owner, 2026-12-12): spray accuracy left the
  // pile and the counter-strafe rate joined it — the same count, different cards.
  check(
    'aim Accuracy: the six accuracy cards sit above the weapons table',
    !!accuracyPane &&
      accuracyPane.querySelectorAll('.prof-aim .stat-cell').length === 6 &&
      cardsAbove(accuracyPane, 'table.prof-weapons'),
    accuracyPane ? `cards=${accuracyPane.querySelectorAll('.prof-aim .stat-cell').length}` : 'no accuracy pane',
  );

  document.body.removeChild(target);
  document.body.removeChild(matchesTarget);
  // Leave the shared stubs for any later section (this is the last):
  bindings.MetricsService.GetMetricComputeState = () => Promise.resolve([]);
  localStorage.removeItem('spectra:pinned-profile-metrics');
}

// Z. an import that completes while a player list is open refreshes it. The
// list is read on mount; the import lands later and emits library-changed.
// Before the fix neither view re-read on that event, so the list stayed empty
// until the app restarted.
{
  console.log('Z. the player list refreshes when an import completes (library-changed)');
  const { fire } = await import(stub('wails-runtime.mjs'));
  let importDone = false;
  bindings.ProfileService.ListPlayers = () => Promise.resolve(importDone ? PLAYERS : []);
  // Mark the read cache stale so the next mount reads the empty (pre-import) list.
  fire('spectra:library-changed');

  const pTarget = document.createElement('div');
  document.body.appendChild(pTarget);
  mount(profileMod.default, { target: pTarget, props: { steamId: '76561198000000001', nav: () => {} } });
  await sleep(120);
  focus(pTarget.querySelector('#prof-q'));
  await sleep(20);
  const optsOf = (root) =>
    [...root.querySelectorAll('#prof-q-list .sg-opt')].map((b) => b.textContent.trim());
  check(
    'picker: empty while the import is still running',
    optsOf(pTarget).length === 0,
    `opts=${optsOf(pTarget).join(',')}`,
  );

  importDone = true;
  fire('spectra:library-changed');
  await sleep(120);
  focus(pTarget.querySelector('#prof-q'));
  await sleep(20);
  check(
    'picker: populated after library-changed (no restart needed)',
    optsOf(pTarget).some((t) => t.includes('amy')) && optsOf(pTarget).length === 4,
    `opts=${optsOf(pTarget).join(',')}`,
  );
  document.body.removeChild(pTarget);

  const lTarget = document.createElement('div');
  document.body.appendChild(lTarget);
  importDone = false;
  fire('spectra:library-changed');
  mount(profilesMod.default, { target: lTarget, props: { nav: () => {} } });
  await sleep(120);
  check(
    'Profiles table: no rows while the import is still running',
    lTarget.querySelectorAll('tbody tr').length === 0,
    `rows=${lTarget.querySelectorAll('tbody tr').length}`,
  );
  importDone = true;
  fire('spectra:library-changed');
  await sleep(120);
  check(
    'Profiles table: rows appear after library-changed (no restart needed)',
    lTarget.querySelectorAll('tbody tr').length === 4,
    `rows=${lTarget.querySelectorAll('tbody tr').length}`,
  );
  document.body.removeChild(lTarget);
  // R-G and R-SUB pins: the Profile tab strip is Overview, Aim, Utility, Positioning, Combat,
  // Economy, Playstyle, Matches, Reports; each tab with more than one panel shows its sub-tabs in order.
  // The Positioning map list (read-cached): answered before the first mount of the tab.
  bindings.handlers.ListMapNames = () => ['de_dust2', 'de_mirage'];
  stubPlayerMetrics();
  invalidate();
  const treeOf = async (tab) => {
    const host = document.createElement('div');
    document.body.appendChild(host);
    mount(profileMod.default, { target: host, props: { steamId: '76561198000000001', nav: () => {}, query: { tab } } });
    await sleep(140);
    const labelsOf = (sel) => [...host.querySelectorAll(sel)].map((b) => b.textContent.trim());
    const top = labelsOf('div.tabs [role="tab"]');
    // The visible tab's sub-tabs: the other tabs are pre-mounted hidden (warm-hidden), not gone.
    const subs = [...host.querySelectorAll('.subtabs [role="tab"]')].filter((b) => !b.closest('.warm-hidden')).map((b) => b.textContent.trim());
    document.body.removeChild(host);
    return { top, subs };
  };
  const TOP = ['Overview', 'Aim', 'Utility', 'Positioning', 'Combat', 'Economy', 'Others', 'Communication', 'Matches', 'Reports'];
  const SUBS_OF = {
    // The Aim tab's Overall sub-tab is gone (the aim split, 2026-12-12): Speed and
    // Accuracy each hold their own cards above their table.
    aim: ['Speed', 'Accuracy'],
    combat: ['Openings', 'Trades', 'Clutches'],
    playstyle: ['Teammates', 'Opponents'],
    matches: ['History', 'Maps', 'Records'],
    positioning: ['Heatmaps', 'Zones'],
  };
  const topOk = JSON.stringify((await treeOf('overview')).top) === JSON.stringify(TOP);
  check('the Profile tab strip is Overview, Aim, Utility, Positioning, Combat, Economy, Others, Communication, Matches, Reports', topOk, JSON.stringify((await treeOf('overview')).top));
  for (const [tab, want] of Object.entries(SUBS_OF)) {
    const got = (await treeOf(tab)).subs;
    check(`the ${tab} tab shows its sub-tabs in order: ${want.join(', ')}`, JSON.stringify(got) === JSON.stringify(want), JSON.stringify(got));
  }
  check('the overview, utility, economy, communication and reports tabs have no sub-tabs', (await treeOf('overview')).subs.length === 0 && (await treeOf('utility')).subs.length === 0 && (await treeOf('communication')).subs.length === 0 && (await treeOf('economy')).subs.length === 0 && (await treeOf('reports')).subs.length === 0);

  // Positioning (the career heatmap): a top-level tab that mounts its one panel with its own map
  // control. Generate is disabled while the map is 'all' and enabled once a map is picked; a
  // Generate then reads the career raster on that map (window and side fixed to 'all').
  const posHost = document.createElement('div');
  document.body.appendChild(posHost);
  mount(profileMod.default, { target: posHost, props: { steamId: '76561198000000001', nav: () => {}, query: { tab: 'positioning' } } });
  await sleep(160);
  const posGenerate = () => posHost.querySelector('.prof-positioning button.heat-generate');
  check('the Positioning tab mounts the career heatmap panel', !!posHost.querySelector('.prof-positioning'));
  check('Positioning: Generate is disabled while the map is all', posGenerate()?.disabled === true);
  const posMap = posHost.querySelector('#prof-pos-map');
  check('Positioning: the map control lists the library map names after All', [...(posMap?.options || [])].map((o) => o.value).join(',') === 'all,de_dust2,de_mirage', [...(posMap?.options || [])].map((o) => o.value).join(','));
  posMap.value = 'de_mirage';
  posMap.dispatchEvent(new window.Event('change', { bubbles: true }));
  await sleep(60);
  check('Positioning: Generate is enabled once a map is picked', posGenerate()?.disabled === false);
  posGenerate().click();
  await sleep(60);
  // K/D is read by its statement pair through the sideloaded read, in the career scope.
  const careerReads = bindings.calls.filter((c) => c.method === 'GetUserHeatmap');
  check(
    'Positioning: Generate reads the career raster on the picked map, window and side all',
    careerReads.length === 1 && careerReads[0].args[0].kind === 'career' && careerReads[0].args[0].steamId === '76561198000000001'
      && careerReads[0].args[0].window === 'all' && careerReads[0].args[0].map === 'de_mirage' && careerReads[0].args[0].side === 'all'
      && careerReads[0].args[1].polar === true,
    JSON.stringify(careerReads.map((c) => c.args.slice(0, 2))),
  );
  document.body.removeChild(posHost);

  check('Z: no runtime errors', errors.length === 0, errors.map((e) => e.message).join(' | '));
}

// --- L. the pre-mount: the other profile tabs mount hidden, one per step, after the overview ---
console.log('L2. PlayerProfile: the other tabs pre-mount hidden, one per step after the overview; unmount stops the stagger');
{
  const LID = '76561198000000001';
  const pause = (ms) => new Promise((r) => setTimeout(r, ms));
  const PROFILE_KEYS = ['overview', 'aim', 'utility', 'positioning', 'combat', 'economy', 'playstyle', 'communication', 'matches', 'reports'];
  stubPlayerMetrics();
  invalidate();
  const host = document.createElement('div');
  document.body.appendChild(host);
  const t0 = Date.now();
  const firstSeen = new Map();
  const inst = mount(profileMod.default, { target: host, props: { steamId: LID, nav: () => {} } });
  for (let i = 0; i < 220; i++) {
    await pause(15);
    for (const p of host.querySelectorAll('.tab-pane[data-tab]')) {
      if (!firstSeen.has(p.dataset.tab)) firstSeen.set(p.dataset.tab, Date.now() - t0);
    }
  }
  const order = [...firstSeen.entries()].sort((a, b) => a[1] - b[1]);
  check('the overview mounts first, then every other profile tab in strip order',
    JSON.stringify(order.map((e) => e[0])) === JSON.stringify(PROFILE_KEYS), JSON.stringify(order.map((e) => e[0])));
  // The gaps between the pre-mounted tabs (the overview's own time is a poll tick, not a step).
  const gaps = order.slice(2).map((e, k) => e[1] - order[k + 1][1]);
  check('each profile tab appears after the previous one, one per adaptive step (lib/warm.js)',
    gaps.length === 8 && gaps.every((g) => g >= 0) && order[1][1] > order[0][1], JSON.stringify(gaps));
  const panes = [...host.querySelectorAll('.tab-pane[data-tab]')];
  const hidden = panes.filter((p) => p.dataset.tab !== 'overview');
  check('the non-overview profile panels are present, hidden with warm-hidden, not display: none',
    hidden.length === 9 && hidden.every((p) => p.classList.contains('warm-hidden') && p.style.display !== 'none'),
    hidden.map((p) => p.dataset.tab + ':' + p.className).join(' | '));
  check('no hidden profile panel sits inside a display: none ancestor',
    hidden.every((p) => !p.closest('[style*="display: none"]')));
  check('the active profile tab (overview) is the only visible panel',
    panes.filter((p) => !p.classList.contains('warm-hidden')).map((p) => p.dataset.tab).join() === 'overview');
  unmount(inst);
  host.remove();

  // The stagger stops on unmount: a profile unmounted mid-stagger reads nothing more.
  invalidate();
  const host2 = document.createElement('div');
  document.body.appendChild(host2);
  const inst2 = mount(profileMod.default, { target: host2, props: { steamId: LID, nav: () => {} } });
  await pause(330);
  const mountedAt = host2.querySelectorAll('.tab-pane[data-tab]').length;
  unmount(inst2);
  host2.remove();
  const callsAtUnmount = bindings.calls.length;
  await pause(600);
  check('an unmount mid-stagger stops the timers: no tab mounts and no read runs after it',
    mountedAt < 9 && callsAtUnmount > 0 && bindings.calls.length === callsAtUnmount,
    `mounted ${mountedAt} at unmount, binding calls ${callsAtUnmount} -> ${bindings.calls.length}`);
}

// --- M2. the sub-tab pre-mount: each sub-tab panel mounts hidden after its tab, one per sub step ---
console.log('M2. PlayerProfile: the sub-tab panels pre-mount hidden after their tab, one per the adaptive warm gap; unmount stops the stagger');
{
  const LID = '76561198000000001';
  const pause = (ms) => new Promise((r) => setTimeout(r, ms));
  // The sub-tab panels that are not a tab's first (the first is shown when its tab mounts).
  const EXTRA = ['aim/weapons', 'positioning/zones', 'combat/trades', 'combat/clutches', 'playstyle/opponents', 'matches/maps', 'matches/records'];
  const FIRST = ['aim/speed', 'positioning/heatmaps', 'combat/openings', 'playstyle/teammates', 'matches/matches'];
  stubPlayerMetrics();
  invalidate();
  // Section N's sub-tab clicks are recorded in the registry (the pick a fresh
  // mount restores above); M2 pins each tab's DEFAULT first sub-tab, so the
  // picks are dropped first — resetViewState is the drivers' isolation hook.
  viewstate.resetViewState();
  const host = document.createElement('div');
  document.body.appendChild(host);
  const t0 = Date.now();
  const firstSeen = new Map();
  const tabSeen = new Map();
  const inst = mount(profileMod.default, { target: host, props: { steamId: LID, nav: () => {} } });
  for (let i = 0; i < 400; i++) {
    await pause(10);
    for (const p of host.querySelectorAll('.tab-pane[data-tab]')) {
      if (!tabSeen.has(p.dataset.tab)) tabSeen.set(p.dataset.tab, Date.now() - t0);
    }
    for (const p of host.querySelectorAll('.tab-subpane[data-sub]')) {
      const key = `${p.closest('[data-tab]').dataset.tab}/${p.dataset.sub}`;
      if (!firstSeen.has(key)) firstSeen.set(key, Date.now() - t0);
    }
  }
  const keys = [...firstSeen.keys()];
  check('every sub-tab panel of every profile tab is pre-mounted (12 panels, the first of each tab with its tab)',
    keys.length === 12 && [...EXTRA, ...FIRST].every((k) => firstSeen.has(k)), keys.join(' '));
  const extraOrder = EXTRA.map((k) => [k, firstSeen.get(k)]).sort((a, b) => a[1] - b[1]);
  const gaps = extraOrder.slice(1).map((e, k) => e[1] - extraOrder[k][1]);
  check('the pre-mounted sub-tab panels appear in order, one per adaptive step (lib/warm.js)',
    gaps.length === EXTRA.length - 1 && gaps.every((g) => g >= 0), JSON.stringify(gaps));
  check('each sub-tab panel mounts after its tab (the tab shows its first panel at once)',
    keys.every((k) => firstSeen.get(k) >= (tabSeen.get(k.split('/')[0]) ?? Infinity) - 10),
    keys.map((k) => `${k}:${firstSeen.get(k)}/${tabSeen.get(k.split('/')[0])}`).join(' '));
  const subs = [...host.querySelectorAll('.tab-subpane[data-sub]')];
  check('the sub-tab panels sit in their hidden tab panes (warm-hidden), not in display: none',
    subs.length === 12 && subs.every((p) => p.closest('.warm-hidden') && !p.closest('[style*="display: none"]')),
    subs.map((p) => p.dataset.sub).join(','));
  unmount(inst);
  host.remove();

  // The stagger stops on unmount: a profile unmounted mid-stagger reads nothing more.
  invalidate();
  const host2 = document.createElement('div');
  document.body.appendChild(host2);
  const inst2 = mount(profileMod.default, { target: host2, props: { steamId: LID, nav: () => {} } });
  await pause(700);
  const subsAtUnmount = host2.querySelectorAll('.tab-subpane[data-sub]').length;
  unmount(inst2);
  host2.remove();
  const callsAtUnmount = bindings.calls.length;
  await pause(900);
  check('an unmount mid-stagger stops the sub-tab timers: no panel mounts and no read runs after it',
    subsAtUnmount > 0 && callsAtUnmount > 0 && bindings.calls.length === callsAtUnmount,
    `sub panels ${subsAtUnmount} at unmount, binding calls ${callsAtUnmount} -> ${bindings.calls.length}`);
}

// --- N. a sub-tab panel stays mounted once shown: switching away and back is a visibility change ---
console.log('N2. PlayerProfile: a sub-tab panel stays mounted once shown; switching back shows the same panel with no pending markers and no new reads');
{
  const LID = '76561198000000001';
  const pause = (ms) => new Promise((r) => setTimeout(r, ms));
  stubPlayerMetrics();
  invalidate();
  const host = document.createElement('div');
  document.body.appendChild(host);
  const inst = mount(profileMod.default, { target: host, props: { steamId: LID, query: { tab: 'combat' }, nav: () => {} } });
  // Let the stagger finish (the tabs and sub-tab panels pre-mount) and the reads settle.
  await pause(4500);
  const pane = host.querySelector('.tab-pane[data-tab="combat"]');
  const subBtns = [...pane.querySelectorAll('.subtabs [role="tab"]')]; // Openings, Trades, Clutches
  const sub = (id) => pane.querySelector(`.tab-subpane[data-sub="${id}"]`);
  const first = sub('openings');
  check('combat opens on Openings: its panel is mounted and visible',
    subBtns.length === 3 && !!first && !first.classList.contains('warm-hidden'), String(subBtns.length));
  subBtns[1].click(); // Trades
  await pause(150);
  subBtns[2].click(); // Clutches
  await pause(150);
  const callsBeforeBack = bindings.calls.length;
  subBtns[0].click(); // back to Openings
  await pause(150);
  const back = sub('openings');
  check('switching back: the Openings panel is the same element, still mounted',
    back === first && first.isConnected, '');
  check('switching back: Openings is the only visible sub-tab panel of the Combat pane',
    !back.classList.contains('warm-hidden') && [...pane.querySelectorAll('.tab-subpane:not(.warm-hidden)')].length === 1,
    [...pane.querySelectorAll('.tab-subpane:not(.warm-hidden)')].map((p) => p.dataset.sub).join(','));
  check('switching back shows no pending markers in the Openings panel (the yellow no-data dots are settled)',
    back.querySelectorAll('.pending-dot:not(.pending-dot-nodata)').length === 0, String(back.querySelectorAll('.pending-dot:not(.pending-dot-nodata)').length));
  check('switching back runs no new reads (the cached panel is not remounted)',
    bindings.calls.length === callsBeforeBack, `${callsBeforeBack} -> ${bindings.calls.length}`);
  unmount(inst);
  host.remove();
}

// --- The header `?` (HelpButton) — the canonical header help affordance ---
// Every top-level view header carries ONE shared `?` (HelpButton.svelte):
// the header's LAST element, right of the .spacer, the shared labels +
// question glyph, opening the guide at the section the view passes.
console.log('O. the Profiles header carries the shared `?`, opening the guide at the profiles section');
{
  const opened = [];
  const target = document.createElement('div');
  document.body.appendChild(target);
  const inst = mount(profilesMod.default, {
    target,
    props: { nav: () => {}, openDocs: (s) => opened.push(s) },
  });
  await sleep(100); // mount + the one listPlayers fetch
  const hdr = target.querySelector('.view-header');
  const help = hdr?.querySelector(':scope > button[aria-label="Help for this view"]');
  check(
    'the ? is the header’s LAST element, right of the .spacer, shared labels + question glyph',
    !!help &&
      hdr.lastElementChild === help &&
      !!hdr.querySelector(':scope > .spacer') &&
      help.getAttribute('title') === 'Help for this view' &&
      help.classList.contains('btn') &&
      !!help.querySelector('.codicon-question'),
    hdr ? [...hdr.children].map((c) => c.className || c.tagName).join(' | ') : 'no header',
  );
  check(
    'exactly one help button in the header (one per view header, primary chrome only)',
    hdr ? hdr.querySelectorAll('button[aria-label="Help for this view"]').length === 1 : false,
    hdr ? String(hdr.querySelectorAll('button[aria-label="Help for this view"]').length) : 'no header',
  );
  if (help) click(help); // a missing button is reported by the checks above, never an abort
  await sleep(20);
  check(
    'clicking it opens the guide at the profiles section (openDocs)',
    opened.length === 1 && opened[0] === 'profiles',
    JSON.stringify(opened),
  );
  unmount(inst);
  target.remove();
}

// --- First paint: the list frame draws at once; the rows and ADR cells fill in ---
// Owner ruling (nothing holds first paint): with the player list read held, the
// frame and skeleton rows draw at once and no empty claim shows; the Matches column's
// reads (catalog, compute states, values) are independent slots, so the
// compute states land without waiting for the catalog, and the rows fill in when
// the list lands.
console.log('First paint: the player list draws at once and fills in');
{
  const prevPlayers = bindings.ProfileService.ListPlayers;
  let releasePlayers;
  const playersHeld = new Promise((res) => (releasePlayers = res));
  bindings.ProfileService.ListPlayers = async () => {
    await playersHeld;
    return PLAYERS;
  };
  invalidate();
  const fpTarget = document.createElement('div');
  document.body.appendChild(fpTarget);
  const fpInst = mount(profilesMod.default, { target: fpTarget, props: { nav: () => {} } });
  await sleep(40);
  const skelRows = () => fpTarget.querySelectorAll('.pf-skel-row').length;
  check(
    'held list: frame and skeleton rows drawn, no empty claim, no busy hold',
    skelRows() === 5 &&
      !fpTarget.querySelector('.load-box.load-busy') &&
      !fpTarget.querySelector('.empty'),
    `skel=${skelRows()}`,
  );
  releasePlayers();
  for (let i = 0; i < 50 && skelRows() > 0; i++) await sleep(20);
  check(
    'list lands: skeleton leaves and the player rows fill in',
    skelRows() === 0 && fpTarget.querySelectorAll('table.data-table tbody tr').length > 0,
    `skel=${skelRows()} rows=${fpTarget.querySelectorAll('table.data-table tbody tr').length}`,
  );
  bindings.ProfileService.ListPlayers = prevPlayers;
  unmount(fpInst);
  fpTarget.remove();
  invalidate();
}

console.log(failures ? `\n${failures} FAILURE(S)` : '\nALL PASS');
process.exit(failures || errors.length ? 1 : 0);
