import './compile-worker-node.mjs';
// jsdom driver for the map view's Reports tab: MapPanel's tab strip and the
// builtin Reports component mounted over the MAP scope (builtins/map +
// builtins/reports).
//   A. the tab strip lists Overview, Economy, XvY, Positioning and Reports,
//      in that order, and the Reports tab is the last one;
//   A2. a map cell whose read settles no-data draws the YELLOW dot (the
//      canonical ladder), never the grey pending one;
//   B. the Reports tab offers ONLY map templates (a match or career
//      template never reaches the map page), has no covers-this-map note,
//      and gates Save on the page's map as its target;
//   C. Save renders against the page's map — renderReport takes the map
//      name as its fourth argument — and lands the Markdown file;
//   D. the map tab's selection restores under its OWN view-state key and
//      never writes the match Reports' saved pick;
//   E. the tab pick itself survives an unmount and a remount (the map's
//      record in the view registry, keyed by the map);
//   F. the Positioning sub-tabs keep BOTH panes mounted — the map page's
//      radar never tears down on a Heatmaps ↔ Zones switch (the owner's
//      bug: the old {#if} unmounted the inactive pane, so every switch
//      rebuilt the card, re-read the pack — loadMapPack never caches —
//      and the canvas came back blank). The pane nodes, the radar canvas
//      and the pack reads all survive the round trip, and the pick still
//      lands in the map's own sub-tab record.
//
// jsdom is a declared devDependency of frontend/ — a plain `npm ci`
// there provides it (never `npm i --no-save`). From frontend/ run:
//   node test/reports-map.dom.mjs
// (must be run with frontend/ as the working directory)
import { boot } from './profile-harness.mjs';
import { resolve } from 'node:path';
import { pathToFileURL } from 'node:url';

const h = await boot('map-reports');
// jsdom has no layout observers: Svelte's bind:clientWidth (the heatmap radar's
// wrap) creates a ResizeObserver internally, and the app's webview always has
// one — the same no-op stub match-heatmaps mounts.
globalThis.ResizeObserver = class {
  observe() {}
  unobserve() {}
  disconnect() {}
};
// jsdom has no canvas backend: the layer's draw bails on a null context, and
// overriding getContext keeps jsdom's not-implemented note off the run's output.
h.dom.window.HTMLCanvasElement.prototype.getContext = () => null;
const { bindings, escaped, settle } = h;
const dom = h.dom;

// The save goes through the native dialog (save.js → DialogService), recorded
// at the binding as [filename, mime, text] (the reports.dom.mjs shape).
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

// The three builtin scopes in one catalog: only the map one may reach this
// surface. The map page pools stored map statistics: the catalog carries the
// metrics the Overview reads, and the values read returns none — so each cell
// settles NO-DATA (the yellow dot), never a grey pending one (the canonical
// ladder, metricstate.js metricPresentation; before it a settled no-data cell
// drew the pending dot forever).
const TEMPLATES = [
  { id: 'map.md', title: 'Map report', scope: 'map', origin: 'builtin', body: 'map body' },
  { id: 'match.md', title: 'Match report', scope: 'match', origin: 'builtin', body: 'match body' },
  { id: 'profile.md', title: 'Career report', scope: 'profile', origin: 'builtin', body: 'profile body' },
];
bindings.handlers.ListReportTemplates = () => TEMPLATES.map((t) => ({ ...t }));
const OVERVIEW_METRICS = [
  'map_matches',
  'map_rounds',
  'map_avg_round_seconds',
  'map_round_win_pct',
  'map_round_end_reasons',
  'map_bomb_plant_sites',
  'map_bomb_defuse_pct',
];
bindings.handlers.ListMetrics = () =>
  OVERVIEW_METRICS.map((name, i) => ({
    id: 1000 + i,
    name,
    title: name,
    shortName: '',
    doc: '',
    format: 'percent',
    scope: 'map',
    origin: 'builtin',
  }));
bindings.handlers.ListPlayers = () => [];
bindings.handlers.ListMapNames = () => ['de_ancient', 'de_mirage'];
bindings.handlers.GetMetricStatesBatch = () => [];
bindings.handlers.GetMetricValuesForMapBatch = () => [];
const renderCalls = [];
bindings.handlers.RenderReport = (templateId, matchId, steamId, mapName) => {
  renderCalls.push([templateId, matchId, steamId, mapName]);
  return 'MAP REPORT BODY';
};

const { mount, unmount } = await import('svelte');
const mod = await import(pathToFileURL(h.bundle(resolve('test/map-reports.harness.svelte'))).href);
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
const click = (el) => el.dispatchEvent(new dom.window.MouseEvent('click', { bubbles: true }));
// The first strip in the view is the map's own tab strip; a subtab strip sits inside its pane.
const tabs = (root) => [...root.querySelector('.subtabs').querySelectorAll('[role="tab"]')].map((b) => b.textContent.trim());
const tabButton = (root, label) =>
  [...root.querySelectorAll('.subtabs [role="tab"]')].find((b) => b.textContent.trim() === label);
const saveBtn = (root) =>
  [...root.querySelectorAll('button')].find((b) => b.textContent.includes('Save report'));

let root = null;
let inst = null;
async function mountMap() {
  if (inst) {
    await unmount(inst);
    inst = null;
    root.remove();
  }
  root = document.createElement('div');
  document.body.appendChild(root);
  inst = mount(mod.default, { target: root, props: { context: { mapName: 'de_mirage' }, nav: () => {} } });
  await settle(200); // mount + the template read
  return root;
}

viewstate.resetViewState();
const r = await mountMap();

console.log('A. the tab strip lists Overview, Economy, Player Advantage, Positioning and Reports, in that order');
{
  const labels = tabs(r);
  check('the five tabs render in the view order',
    JSON.stringify(labels) === JSON.stringify(['Overview', 'Economy', 'Player Advantage', 'Positioning', 'Communication', 'Reports']),
    JSON.stringify(labels));
  check('Reports is the last tab', labels.at(-1) === 'Reports', JSON.stringify(labels));
  check('Overview is the tab shown first',
    !!r.querySelector('.map-overview') || r.querySelector('[role="tab"].active')?.textContent.trim() === 'Overview',
    r.querySelector('[role="tab"].active')?.textContent.trim());
}

console.log('A2. a settled no-data map cell is the yellow dot, never the grey pending one');
{
  const dots = [...r.querySelectorAll('.map-overview .pending-dot')];
  check('the overview ring cells settled no-data: every dot is the yellow one',
    dots.length > 0 && dots.every((d) => d.classList.contains('pending-dot-nodata')),
    `${dots.length} dots: ${dots.map((d) => d.className).join(' | ')}`);
  check('no grey pulsing dot survives a settled read',
    !r.querySelector('.map-overview .pending-dot-loading'),
    r.querySelector('.map-overview .pending-dot-loading')?.className || 'none');
}

console.log('B. the Reports tab offers only map templates and gates Save on the page map');
{
  click(tabButton(r, 'Reports'));
  await settle(200);
  const tiles = [...r.querySelectorAll('.rep-tpl')];
  check('exactly the map-scope template is offered',
    tiles.length === 1 && tiles[0].querySelector('.rep-tpl-title')?.textContent.trim() === 'Map report',
    tiles.map((t) => t.querySelector('.rep-tpl-title')?.textContent.trim()).join(' | '));
  check('the tile carries its scope and origin chips',
    tiles.length === 1 && [...tiles[0].querySelectorAll('.chip')].map((c) => c.textContent.trim()).join(',') === 'map,builtin',
    tiles.length ? [...tiles[0].querySelectorAll('.chip')].map((c) => c.textContent.trim()).join(',') : 'no tile');
  check('no covers-this-map note (the Map tab drops it, owner 2026-12-13)', !r.textContent.includes('This report covers this map.'),
    r.textContent.slice(0, 200));
  const btn = saveBtn(r);
  check('Save is enabled: the page map is what the report covers', !!btn && btn.disabled === false,
    btn ? `disabled=${btn.disabled}` : 'no save button');
}

console.log('C. Save renders against the page map and lands the Markdown file');
{
  const before = (globalThis.__downloads || []).length;
  const beforeRenders = renderCalls.length;
  click(saveBtn(r));
  await sleep(150);
  const all = globalThis.__downloads || [];
  const dl = all.length > before ? all[before] : null;
  check('renderReport took the map name as its target',
    renderCalls.length === beforeRenders + 1 &&
      JSON.stringify(renderCalls.at(-1)) === JSON.stringify(['map.md', 0, '', 'de_mirage']),
    JSON.stringify(renderCalls.slice(beforeRenders)));
  check('the file name carries the map', !!dl && dl.args[0] === 'map-report-de_mirage.md',
    dl ? dl.args[0] : 'no save');
  check('the file is the rendered Markdown body', !!dl && dl.args[1] === 'text/markdown' && dl.args[2] === 'MAP REPORT BODY',
    dl ? JSON.stringify(dl.args) : 'no save');
}

console.log('D. the selection restores under the map key and never writes the match Reports key');
{
  check('the map tab remembers its pick under reports:map',
    viewstate.seed('reports:map', { tplId: '', steamId: '' }).tplId === 'map.md',
    JSON.stringify(viewstate.seed('reports:map', { tplId: '', steamId: '' })));
  check('the match Reports key is untouched',
    viewstate.seed('reports', { tplId: '', steamId: '' }).tplId === '',
    JSON.stringify(viewstate.seed('reports', { tplId: '', steamId: '' })));
}

console.log('E. the tab pick survives an unmount and a remount (the map record in the view registry)');
{
  click(tabButton(r, 'Player Advantage'));
  await settle(120);
  // A fresh mount of the same map's page — the leave-and-return case a fresh
  // mount would otherwise reset (the pick is the registry's, not the mount's).
  const r2 = await mountMap();
  const active = () => r2.querySelector('[role="tab"].active')?.textContent.trim();
  check('the Player Advantage tab is the shown one after the remount', active() === 'Player Advantage', String(active()));
  check('the map record names the picked tab under the map key',
    viewstate.seed('map:de_mirage:tabs', { tab: 'overview' }).tab === 'xvy',
    JSON.stringify(viewstate.seed('map:de_mirage:tabs', { tab: 'overview' })));
}

console.log('F. the Positioning sub-tabs keep both panes mounted (the radar never tears down)');
{
  const S = (await import(pathToFileURL(h.bundle(resolve('src/lib/strings/index.js'))).href));
  // The pack read: loadMapPack tries both sources, and this harness serves
  // neither, so a switch that rebuilt a pane would show up as fresh meta.json
  // rounds — the blank frame's actual cause (the pack never caches, and the
  // radar image decode follows it).
  const realFetch = globalThis.fetch;
  let packReads = 0;
  globalThis.fetch = (url) => {
    const s = String(url);
    if (s.includes('meta.json')) {
      packReads++;
      return Promise.resolve({ ok: false, json: async () => null });
    }
    try {
      return realFetch(url);
    } catch (e) {
      return Promise.reject(e);
    }
  };

  click(tabButton(root, 'Positioning'));
  await settle(200);
  const heatPane = root.querySelector('.tab-subpane[data-sub="heatmaps"]');
  const zonesPane = root.querySelector('.tab-subpane[data-sub="zones"]');
  const heatCanvas = heatPane?.querySelector('canvas.heat-canvas');
  check(
    'opening Positioning mounts BOTH sub-tab panes: Heatmaps shown, Zones warm-hidden',
    !!heatPane &&
      !!zonesPane &&
      !heatPane.classList.contains('warm-hidden') &&
      zonesPane.classList.contains('warm-hidden'),
    `${!!heatPane}/${!!zonesPane} heat=${heatPane?.className} zones=${zonesPane?.className}`,
  );
  check(
    'exactly one pane is laid out (display: contents on the shown one, never display: none)',
    root.querySelectorAll('.tab-subpane:not(.warm-hidden)').length === 1 &&
      root.querySelectorAll('.tab-subpane[style*="display: none"]').length === 0,
    String(root.querySelectorAll('.tab-subpane:not(.warm-hidden)').length),
  );
  check('the Heatmaps pane holds the radar canvas', !!heatCanvas, heatPane ? heatPane.innerHTML.slice(0, 600) : 'no heat pane');
  check(
    'the Zones pane opens on its no-zone-set note (the note branch, no active set here)',
    !!zonesPane && !!zonesPane.querySelector('p.muted') &&
      zonesPane.textContent.includes(S.fill(S.heatmaps.zoneSetMissing, { map: 'de_mirage' })),
    zonesPane ? zonesPane.textContent.slice(0, 120) : 'no zones pane',
  );

  const readsAtShow = packReads;
  click(tabButton(root, 'Zones'));
  await settle(120);
  check(
    'switching to Zones keeps the Heatmaps pane its OWN node (no remount)',
    !!heatPane &&
      root.querySelector('.tab-subpane[data-sub="heatmaps"]') === heatPane &&
      heatPane.isConnected &&
      heatPane.classList.contains('warm-hidden'),
    String(root.querySelector('.tab-subpane[data-sub="heatmaps"]') === heatPane),
  );
  check(
    'the radar canvas is the same element through the switch',
    !!heatCanvas && root.querySelector('canvas.heat-canvas') === heatCanvas && heatCanvas.isConnected,
    String(root.querySelector('canvas.heat-canvas') === heatCanvas),
  );
  check(
    'switching loads no pack (the blank frame was the refetch)',
    packReads === readsAtShow,
    `${readsAtShow} -> ${packReads}`,
  );
  check(
    'the sub-tab pick is recorded under the map key',
    viewstate.seed('map:de_mirage:subtabs', { positioning: '' }).positioning === 'zones',
    JSON.stringify(viewstate.seed('map:de_mirage:subtabs', { positioning: '' })),
  );

  click(tabButton(root, 'Heatmaps'));
  await settle(120);
  check(
    'switching back keeps the same pane and canvas (the whole round trip)',
    root.querySelector('.tab-subpane[data-sub="heatmaps"]') === heatPane &&
      !!heatCanvas &&
      root.querySelector('canvas.heat-canvas') === heatCanvas &&
      !heatPane.classList.contains('warm-hidden'),
    String(root.querySelector('canvas.heat-canvas') === heatCanvas),
  );
  check(
    'the Zones pane is still mounted, hidden',
    !!zonesPane &&
      root.querySelector('.tab-subpane[data-sub="zones"]') === zonesPane &&
      zonesPane.classList.contains('warm-hidden'),
    String(root.querySelector('.tab-subpane[data-sub="zones"]') === zonesPane),
  );
  check(
    'exactly one radar in the DOM across the round trip (mounted once)',
    root.querySelectorAll('canvas.heat-canvas').length === 1,
    String(root.querySelectorAll('canvas.heat-canvas').length),
  );
  check(
    'still no pack read on the way back',
    packReads === readsAtShow,
    `${readsAtShow} -> ${packReads}`,
  );
  check(
    'the pick persisted back to Heatmaps under the map key',
    viewstate.seed('map:de_mirage:subtabs', { positioning: '' }).positioning === 'heatmaps',
    JSON.stringify(viewstate.seed('map:de_mirage:subtabs', { positioning: '' })),
  );
  globalThis.fetch = realFetch;
}

await unmount(inst);
root.remove();
check('no runtime errors', escaped.length === 0, escaped.join(' | '));

console.log(failures === 0 ? 'ALL PASS' : `${failures} FAILURE(S)`);
if (failures > 0 || escaped.length > 0) process.exit(1);
