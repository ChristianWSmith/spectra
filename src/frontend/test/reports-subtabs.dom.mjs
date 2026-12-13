import './compile-worker-node.mjs';
// jsdom driver for the Reports tabs: the Match, Profile and Map tabs each
// mount the one Reports builtin (builtins/reports) with their surface.
//   A. each surface lists EXACTLY the compatible report types from the
//      registry: the builtin and the user template of its scope, in the
//      registry's order. A template of another scope, and a plugin template
//      of a scope no surface renders, never appear; a user template added to
//      the registry later appears with no code change;
//   B. no tab draws a panel header (one view, no header: owner ruling,
//      2026-12-13);
//   C. the Match tab drops the "This report covers this match." note;
//   D. the Save button sits in the floating bottom-right cluster (the heatmap
//      card's .heat-foot / .heat-float arrangement), not in the flow;
//   E. an unknown or missing surface draws nothing and warns on the console;
//   F. the origin chips show on the cards, a card selects by click, Save
//      renders the selected id, and a stored pick naming a vanished template
//      heals to a live one.
// jsdom is a declared devDependency of frontend/ — a plain `npm ci`
// there provides it. From frontend/ run:
//   node test/reports-subtabs.dom.mjs
import { boot } from './profile-harness.mjs';
import { resolve } from 'node:path';
import { pathToFileURL } from 'node:url';

const h = await boot('reports-subtabs');
// jsdom has no layout observers; the frame's bind:clientWidth needs one.
globalThis.ResizeObserver = class {
  observe() {}
  unobserve() {}
  disconnect() {}
};
const { bindings, escaped, settle } = h;
const dom = h.dom;

bindings.DialogService.SaveFile = (name) => {
  globalThis.__pendingSave = name;
  return Promise.resolve('/dev/null/' + name);
};
bindings.DialogService.WriteFile = () => Promise.resolve(null);

// The registry: the builtins, a user template per compatible scope, and a
// plugin template of a scope no surface renders. Order is the registry's.
const REGISTRY = [
  { id: 'match.md', title: 'Match report', scope: 'match', origin: 'builtin', body: 'm' },
  { id: 'profile.md', title: 'Career report', scope: 'profile', origin: 'builtin', body: 'p' },
  { id: 'map.md', title: 'Map report', scope: 'map', origin: 'builtin', body: 'x' },
  { id: 'user-match', title: 'User match', scope: 'match', origin: 'user', body: 'u' },
  { id: 'user-profile', title: 'User career', scope: 'profile', origin: 'user', body: 'u' },
  { id: 'user-map', title: 'User map', scope: 'map', origin: 'user', body: 'u' },
  { id: 'plugin-round', title: 'Plugin round', scope: 'round', origin: 'plugin', body: 'r' },
];
let registry = REGISTRY.map((t) => ({ ...t }));
bindings.handlers.ListReportTemplates = () => registry.map((t) => ({ ...t }));
bindings.handlers.ListMetrics = () => [];
bindings.handlers.ListPlayers = () => [];
bindings.handlers.ListMapNames = () => ['de_ancient', 'de_mirage'];
bindings.handlers.GetMetricStatesBatch = () => [];
bindings.handlers.GetMetricValuesForMapBatch = () => [];
bindings.handlers.RenderReport = () => 'BODY';

const { mount, unmount } = await import('svelte');
const mod = await import(pathToFileURL(h.bundle(resolve('test/reports-subtabs.harness.svelte'))).href);
const viewstate = await import(pathToFileURL(h.bundle(resolve('src/lib/viewstate.svelte.js'))).href);

let failures = 0;
function check(name, cond, detail = '') {
  if (cond) console.log('  ok   ' + name);
  else {
    failures++;
    console.log('  FAIL ' + name + (detail ? ' — ' + detail : ''));
  }
}

let root = null;
let inst = null;
async function mountSurface(context, props) {
  if (inst) {
    await unmount(inst);
    inst = null;
    root.remove();
  }
  root = document.createElement('div');
  document.body.appendChild(root);
  inst = mount(mod.default, { target: root, props: { context, props, nav: () => {} } });
  await settle(200);
  return root;
}
const titles = (r) => [...r.querySelectorAll('.rep-tpl-title')].map((t) => t.textContent.trim());
const saveBtn = (r) => [...r.querySelectorAll('button')].find((b) => b.textContent.includes('Save report'));

viewstate.resetViewState();

const SURFACES = [
  { name: 'Match tab', surface: 'match', context: { matchId: 7, steamId: '', mapName: '' }, want: ['Match report', 'User match'] },
  { name: 'Profile tab', surface: 'profile', context: { matchId: 0, steamId: '765', mapName: '' }, want: ['Career report', 'User career'] },
  { name: 'Map tab', surface: 'map', context: { matchId: 0, steamId: '', mapName: 'de_mirage' }, want: ['Map report', 'User map'] },
];

for (const s of SURFACES) {
  console.log(`A/B/D. ${s.name}: the compatible types, no header, the floating save`);
  const r = await mountSurface(s.context, { surface: s.surface });
  check('lists exactly the compatible registry types, in registry order',
    JSON.stringify(titles(r)) === JSON.stringify(s.want), JSON.stringify(titles(r)));
  check('no panel header draws (no h2)', r.querySelector('h2') === null,
    r.querySelector('h2')?.textContent.trim());
  const btn = saveBtn(r);
  check('the save button sits in the floating bottom-right cluster',
    !!btn && !!btn.closest('.heat-foot') && !!btn.closest('.heat-float'),
    btn ? btn.parentElement?.className : 'no save button');
  check('the floating cluster is the Reports view\'s last child', !!r.querySelector('.rep-view > .heat-foot'));
}

// A user template created later: the registry grows, and the next mount offers it.
registry = registry.concat({ id: 'user-match-2', title: 'Later match', scope: 'match', origin: 'user', body: 'u' });
{
  console.log('A. a template added to the registry later appears with no code change');
  const r = await mountSurface(SURFACES[0].context, { surface: 'match' });
  check('the Match tab offers the new user match template', titles(r).includes('Later match'), JSON.stringify(titles(r)));
  check('an unknown-scope plugin template never appears on the Match tab', !titles(r).includes('Plugin round'));
  await mountSurface(SURFACES[1].context, { surface: 'profile' });
  check('an unknown-scope plugin template never appears on the Profile tab', !titles(root).includes('Plugin round'));
  await mountSurface(SURFACES[2].context, { surface: 'map' });
  check('an unknown-scope plugin template never appears on the Map tab', !titles(root).includes('Plugin round'));
}
registry = REGISTRY.map((t) => ({ ...t }));

{
  console.log('C. the Match tab drops the covers-this-match note');
  const r = await mountSurface(SURFACES[0].context, { surface: 'match' });
  click(r.querySelector('.rep-tpl'));
  await settle(50);
  check('no "This report covers this match." text', !r.textContent.includes('This report covers this match.'));
}

{
  console.log('E. an unknown or missing surface draws nothing and warns');
  const warns = [];
  const orig = console.warn;
  console.warn = (...a) => warns.push(a.join(' '));
  try {
    const r = await mountSurface(SURFACES[0].context, { surface: 'standalone' });
    check('an unknown surface draws no Reports view', r.querySelector('.rep-view') === null);
    check('an unknown surface warns on the console', warns.some((w) => w.includes('unknown surface')), warns.join(' | '));
    const r2 = await mountSurface(SURFACES[0].context, {});
    check('a missing surface draws no Reports view', r2.querySelector('.rep-view') === null);
  } finally {
    console.warn = orig;
  }
}

{
  console.log('F. origin chips, selection, Save of the selected id, and a stale pick heals');
  const r = await mountSurface(SURFACES[0].context, { surface: 'match' });
  const cards = [...r.querySelectorAll('.rep-tpl')];
  const origins = cards.map((c) => c.querySelector('.chip.flag')?.textContent.trim());
  check('every card carries its origin chip (builtin / user)', JSON.stringify(origins) === JSON.stringify(['builtin', 'user']), JSON.stringify(origins));
  const userCard = cards.find((c) => c.querySelector('.chip.flag')?.textContent.trim() === 'user');
  click(userCard);
  await settle(60);
  check('clicking the user card selects it', userCard.getAttribute('aria-pressed') === 'true');
  const before = bindings.calls.filter((c) => c.method === 'RenderReport').length;
  saveBtn(r).click();
  await settle(120);
  const renders = bindings.calls.filter((c) => c.method === 'RenderReport');
  check('Save renders the selected id', renders.length === before + 1 && renders.at(-1).args[0] === 'user-match',
    JSON.stringify(renders.slice(before).map((c) => c.args[0])));
  viewstate.resetViewState();
  viewstate.remember('reports', { tplId: 'vanished-template' });
  const healed = await mountSurface(SURFACES[0].context, { surface: 'match' });
  check('a stored pick naming a vanished template heals to the first live one',
    healed.querySelector('.rep-tpl.active')?.querySelector('.rep-tpl-title')?.textContent.trim() === 'Match report');
  viewstate.resetViewState();
}

await unmount(inst);
root.remove();
check('no runtime errors', escaped.length === 0, escaped.map((e) => e.message).join(' | '));

function click(el) {
  el.dispatchEvent(new dom.window.MouseEvent('click', { bubbles: true }));
}

console.log(failures === 0 ? 'ALL PASS' : `${failures} FAILURE(S)`);
if (failures > 0 || escaped.length > 0) process.exit(1);
