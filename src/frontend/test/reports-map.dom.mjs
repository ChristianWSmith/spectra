import './compile-worker-node.mjs';
// jsdom driver for the map view's Reports tab: MapPanel's tab strip and the
// builtin Reports component mounted over the MAP scope (builtins/map +
// builtins/reports).
//   A. the tab strip lists Overview, Economy, XvY, Positioning and Reports,
//      in that order, and the Reports tab is the last one;
//   B. the Reports tab offers ONLY map templates (a match or career
//      template never reaches the map page), names the page's map as its
//      target, and gates Save on that target;
//   C. Save renders against the page's map — renderReport takes the map
//      name as its fourth argument — and lands the Markdown file;
//   D. the map tab's selection restores under its OWN view-state key and
//      never writes the match Reports' saved pick;
//   E. the tab pick itself survives an unmount and a remount (the map's
//      record in the view registry, keyed by the map).
//
// jsdom is a declared devDependency of frontend/ — a plain `npm ci`
// there provides it (never `npm i --no-save`). From frontend/ run:
//   node test/reports-map.dom.mjs
// (must be run with frontend/ as the working directory)
import { boot } from './profile-harness.mjs';
import { resolve } from 'node:path';
import { pathToFileURL } from 'node:url';

const h = await boot('map-reports');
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
// surface. The map page pools stored map statistics; this fixture scripts no
// metrics, so every panel cell reads as no data.
const TEMPLATES = [
  { id: 'map.md', title: 'Map report', scope: 'map', origin: 'builtin', body: 'map body' },
  { id: 'match.md', title: 'Match report', scope: 'match', origin: 'builtin', body: 'match body' },
  { id: 'profile.md', title: 'Career report', scope: 'profile', origin: 'builtin', body: 'profile body' },
];
bindings.handlers.ListReportTemplates = () => TEMPLATES.map((t) => ({ ...t }));
bindings.handlers.ListMetrics = () => [];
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
const tabs = (root) => [...root.querySelectorAll('.subtabs [role="tab"]')].map((b) => b.textContent.trim());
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

console.log('A. the tab strip lists Overview, Economy, XvY, Positioning and Reports, in that order');
{
  const labels = tabs(r);
  check('the five tabs render in the view order',
    JSON.stringify(labels) === JSON.stringify(['Overview', 'Economy', 'XvY', 'Positioning', 'Reports']),
    JSON.stringify(labels));
  check('Reports is the last tab', labels.at(-1) === 'Reports', JSON.stringify(labels));
  check('Overview is the tab shown first',
    !!r.querySelector('.map-overview') || r.querySelector('[role="tab"].active')?.textContent.trim() === 'Overview',
    r.querySelector('[role="tab"].active')?.textContent.trim());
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
  check('the note names this map as what the report covers', r.textContent.includes('This report covers this map.'),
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
  click(tabButton(r, 'XvY'));
  await settle(120);
  // A fresh mount of the same map's page — the leave-and-return case a fresh
  // mount would otherwise reset (the pick is the registry's, not the mount's).
  const r2 = await mountMap();
  const active = () => r2.querySelector('[role="tab"].active')?.textContent.trim();
  check('the XvY tab is the shown one after the remount', active() === 'XvY', String(active()));
  check('the map record names the picked tab under the map key',
    viewstate.seed('map:de_mirage:tabs', { tab: 'overview' }).tab === 'xvy',
    JSON.stringify(viewstate.seed('map:de_mirage:tabs', { tab: 'overview' })));
}

await unmount(inst);
root.remove();
check('no runtime errors', escaped.length === 0, escaped.join(' | '));

console.log(failures === 0 ? 'ALL PASS' : `${failures} FAILURE(S)`);
if (failures > 0 || escaped.length > 0) process.exit(1);
