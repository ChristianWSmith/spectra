import './compile-worker-node.mjs';
import { aliasHelpers } from './helpers-alias.mjs';
import { copyClosure, fillServiceStub, freshCache } from './copy-closure.mjs';
// jsdom driver for the Heatmaps tab's card, mounted with a FIXED context
// { matchId: 7 } the way the Heatmaps builtin mounts it. The services are
// scripted (no Wails backend): the match, the roster, the rounds and the
// heatmap binding. Checks: the card reads the context's match (every read
// carries 7), the controls render from the roster and rounds, Generate fires
// one heatmap read with the chosen kind, the legend shows the stored grid's
// samples, size and maximum, and a control change marks the raster stale.
//
// Run: node test/match-heatmaps.dom.mjs   (from frontend/)
import { registerHooks } from 'node:module';

const { JSDOM } = await import('jsdom');
const { compile, compileModule } = await import('svelte/compiler');
const { readFileSync, writeFileSync, mkdirSync } = await import('node:fs');
const { join } = await import('node:path');
const { pathToFileURL } = await import('node:url');

// The bindings import is the test stub (every service namespace exported).
const BINDINGS_STUB = pathToFileURL(join('test', 'stubs', 'bindings.mjs')).href;
const STRINGS = pathToFileURL(join('src', 'lib', 'strings', 'index.js')).href;
// svelte's package exports pick the SERVER build without the `browser`
// condition (mount() then throws "lifecycle_function_unavailable"), so the
// driver adds it for every svelte specifier.
registerHooks({
  resolve(specifier, context, next) {
    if (specifier.includes('bindings/github.com')) return { url: BINDINGS_STUB, shortCircuit: true };
    if (specifier === 'svelte' || specifier.startsWith('svelte/')) {
      return next(specifier, { ...context, conditions: ['browser', ...(context.conditions || [])] });
    }
    return next(specifier, context);
  },
});

const dom = new JSDOM('<!doctype html><html><body></body></html>', {
  pretendToBeVisual: true,
  url: 'http://localhost/',
});
for (const k of [
  'window', 'document', 'navigator', 'HTMLElement', 'HTMLInputElement', 'HTMLSelectElement',
  'HTMLButtonElement', 'HTMLCanvasElement', 'HTMLMediaElement', 'HTMLVideoElement',
  'HTMLAnchorElement', 'SVGElement', 'Element', 'Node', 'Text', 'Comment',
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

// The canvas is not drawn here: a recording no-op 2d context keeps the layer's
// draw path running without a raster backend.
const noopCtx = new Proxy(function () {}, {
  get: (_t, p) => (p === 'canvas' ? null : noopCtx),
  apply: () => noopCtx,
  set: () => true,
});
dom.window.HTMLCanvasElement.prototype.getContext = () => noopCtx;
dom.window.HTMLCanvasElement.prototype.toDataURL = () => '';
// jsdom has no layout observers: the layer binds its element size through one.
globalThis.ResizeObserver = class {
  observe() {}
  unobserve() {}
  disconnect() {}
};

const errors = [];
process.on('uncaughtException', (e) => {
  errors.push(e);
  console.error('UNCAUGHT: ' + (e && e.stack ? e.stack : e));
});
process.on('unhandledRejection', (e) => {
  errors.push(e);
  console.error('REJECTION: ' + (e && e.stack ? e.stack : e));
});

const dir = freshCache('match-heatmaps');
// The modules the components reach are copied by closure (test/copy-closure.mjs). The harness's own
// compiles below overwrite the entries it customizes, so its rewrites still win.
copyClosure({
  dir,
  entries: [
  'builtins/match/HeatmapsPanel.svelte',
  'builtins/map/MapHeatmaps.svelte',
  'components/HeatmapLayer.svelte',
  'components/StatusChip.svelte',
  ],
});
mkdirSync(join(dir, 'builtins', 'match'), { recursive: true });
mkdirSync(join(dir, 'components'), { recursive: true });
mkdirSync(join(dir, 'replay'), { recursive: true });

const compileTo = (src, filename, out) => writeFileSync(out, compile(src, { filename, generate: 'client' }).js.code);
const strip = (src) => src.replace(/from '(?:\.\.\/)+strings\/index\.js'/g, `from '${STRINGS}'`);

// Plain-ESM deps copied verbatim, at the layout the panel's ../../ imports expect.
for (const rel of [
  'heatramp.js', 'heatkinds.js', 'heatselect.js', 'rounds.js', 'teams.js',
  'definitions.js', 'fmt.js', 'nav.js', 'router.js', 'players.js', 'viewstate.svelte.js',
  'download.js', 'save.js', 'workstate.svelte.js', 'replay/landmarks.js', 'components/mapxform.js',
  'components/radartiles.js', 'components/radarsurface.js',
]) {
  const src = readFileSync(join('src', 'lib', rel), 'utf8');
  const out = join(dir, rel);
  if (rel === 'workstate.svelte.js') {
    // workstate is a runes module (lib/workstate.svelte.js): compile it as one.
    // Its compile client stays the real module (the shared worker seam).
    const clientUrl = pathToFileURL(join('src', 'lib', 'componentruntime', 'compileclient.js')).href;
    writeFileSync(out, compileModule(src.replace("from './componentruntime/compileclient.js'", `from '${clientUrl}'`), { filename: rel, generate: 'client' }).js.code);
  } else {
    writeFileSync(out, src.replace(/from '(\.\.\/)*strings\/index\.js'/g, `from '${STRINGS}'`));
  }
}

// The rest of the layer and the chips: compiled, with their strings path set.
for (const name of ['HeatmapLayer', 'StatusChip']) {
  compileTo(strip(readFileSync(join('src', 'lib', 'components', `${name}.svelte`), 'utf8')), `${name}.svelte`, join(dir, 'components', `${name}.js`));
}

// The services the panel and its helpers read: scripted by the driver.
// globalThis.__heat holds the roster, rounds, match and grid; every heatmap
// and match read is recorded in globalThis.__calls.
writeFileSync(
  join(dir, 'services.js'),
  fillServiceStub(`const d = () => globalThis.__heat || {};
globalThis.__calls = globalThis.__calls || [];
const rec = (name, args) => globalThis.__calls.push({ name, args });
export const getMatch = (id) => { rec('getMatch', [id]); return Promise.resolve(d().match || null); };
export const getScoreboard = (id) => { rec('getScoreboard', [id]); return Promise.resolve(d().scoreboard || []); };
export const getRounds = (id) => { rec('getRounds', [id]); return Promise.resolve(d().rounds || []); };
export const getActiveZoneSet = (map) => { rec('getActiveZoneSet', [map]); if (globalThis.__zoneReadFails > 0) { globalThis.__zoneReadFails--; return Promise.reject(new Error('scripted zone read failure')); } return Promise.resolve(d().zoneSet || null); };
export const getHeatmap = (id, kind, filter) => { rec('getHeatmap', [id, kind, filter]); return Promise.resolve(d().grid); };
export const getHeatmapKD = (id, filter) => { rec('getHeatmapKD', [id, filter]); return Promise.resolve(d().grid); };
export const getUserHeatmap = (scope, def, filter) => { rec('getUserHeatmap', [scope, def, filter]); return Promise.resolve(d().grid); };
export const getUserZoneValues = (scope, def) => { rec('getUserZoneValues', [scope, def]); return Promise.resolve([]); };
export const errText = (e) => (e == null ? 'unknown error' : String((e && e.message) || e));
// onEvent is a real registry: activezones.svelte.js subscribes to spectra:zone-sets-changed at
// module load, and the driver fires the event through globalThis.__ev.
globalThis.__ev = globalThis.__ev || {};
export const onEvent = (name, cb) => {
  const l = globalThis.__ev;
  (l[name] = l[name] || []).push(cb);
  return () => { const a = l[name] || []; const i = a.indexOf(cb); if (i >= 0) a.splice(i, 1); };
};
// The region list reads: every call is recorded (the card re-fetches an open list on a
// zone-set change), and __listStaleFirst makes the FIRST call reject late, to pin the
// listSeq supersession (a superseded response must not land).
globalThis.__listCalls = globalThis.__listCalls || [];
const recordList = (scope, args) => {
  globalThis.__listCalls.push({ scope, args });
  if (globalThis.__listStaleFirst && !globalThis.__listStaleUsed) {
    globalThis.__listStaleUsed = true;
    return new Promise((_, rej) => setTimeout(() => rej(new Error('stale list read')), 120));
  }
  return Promise.resolve({ rows: [], total: 0, truncated: false, limit: 500 });
};
export const getCareerHeatmapEvents = (...args) => recordList('career', args);
export const getMapHeatmapEvents = (...args) => recordList('map', args);
// The Match view's region list (a drag or click on the match card, and a zone click): its own
// record, so the Maps and Profile counts above stay as they are. The rows are scripted by the
// driver through __heat.matchRows.
globalThis.__matchListCalls = globalThis.__matchListCalls || [];
export const getMatchHeatmapEvents = (...args) => {
  globalThis.__matchListCalls.push({ args });
  const rows = d().matchRows || [];
  return Promise.resolve({ rows, rosters: {}, total: rows.length, truncated: false, limit: 50, offset: 0 });
};
// onAssetsChanged is a real registry (the shape services.js keeps): HeatmapCard re-loads
// its map pack on the extraction announcement, and the driver fires it through
// globalThis.__assets.
globalThis.__assets = globalThis.__assets || [];
export const onAssetsChanged = (cb) => {
  globalThis.__assets.push(cb);
  return () => {
    const i = globalThis.__assets.indexOf(cb);
    if (i >= 0) globalThis.__assets.splice(i, 1);
  };
};
export const subscribeJobProgress = () => () => {};
export const subscribeMetricProgress = () => () => {};
export const onMetricDone = () => () => {};
export const saveFile = async () => '';
export const writeFile = async () => {};
export const saveExport = async () => '';
`, readFileSync('src/lib/services.js', 'utf8')),
);

// The panel itself, compiled from the real source with its imports rewritten.
const panelAbs = join('src', 'lib', 'builtins', 'match', 'HeatmapsPanel.svelte');
const panelSrc = aliasHelpers(readFileSync(panelAbs, 'utf8'), panelAbs)
  .replace(/from '\.\.\/\.\.\/components\/(\w+)\.svelte'/g, "from '../../components/$1.js'")
  .replace(/from '\.\.\/\.\.\/\.\.\/\.\.\/bindings\/github\.com\/ChristianWSmith\/spectra'/, `from '${BINDINGS_STUB}'`);
compileTo(strip(panelSrc), 'HeatmapsPanel.svelte', join(dir, 'builtins', 'match', 'HeatmapsPanel.js'));

// The harness mounts the card with a fixed context, as the Heatmaps builtin does.
const harnessSrc = `<script>
  import HeatmapsPanel from './builtins/match/HeatmapsPanel.js';
  let { spectra, context } = $props();
</script>
<HeatmapsPanel {spectra} {context} />`;
compileTo(harnessSrc, 'harness.svelte', join(dir, 'harness.js'));

// The same card mounted DIRECTLY with a listScope (the Profile/Maps shape): a drag or click
// lists the region's events in a popup instead of navigating.
const harnessListSrc = `<script>
  import HeatmapCard from './components/HeatmapCard.js';
  let { spectra, listScope, registryKey, generate } = $props();
</script>
<HeatmapCard {spectra} {listScope} {registryKey} {generate} map="zonefixture" players={[]} roster={[]} rounds={[]} teamLabels={{ ct: 'CT', t: 'T' }} showMap={true} showTeam={false} showPlayer={false} showRoundRange={false} defaultKind="kills" />`;
compileTo(strip(harnessListSrc), 'harness-list.svelte', join(dir, 'harness-list.js'));

// A component's own kinds (extraKinds): the card mounted with its configuration, the way a
// user component mounts it.
const harnessExtraSrc = `<script>
  import HeatmapCard from './components/HeatmapCard.js';
  let { spectra, generate, kinds } = $props();
</script>
<HeatmapCard {spectra} {generate} {kinds} kindsLabel="Mine" registryKey="heat-extra" map="zonefixture" players={[]} roster={[]} rounds={[]} teamLabels={{ ct: 'CT', t: 'T' }} showMap={true} showTeam={false} showPlayer={false} showRoundRange={false} />`;
compileTo(strip(harnessExtraSrc), 'harness-extra.svelte', join(dir, 'harness-extra.js'));

// A custom view: the component's own selector (an extraControls snippet) feeds kindParams, so its
// value reaches the kind's SQL as a named bind, and the card lists only the component's own kind.
const harnessCustomSrc = `<script>
  import HeatmapCard from './components/HeatmapCard.js';
  let { spectra, generate } = $props();
  let chosen = $state('kill');
</script>
{#snippet mySelector()}
  <div class="heat-field"><select id="my-sel" class="input" bind:value={chosen}><option value="kill">Kills</option><option value="death">Deaths</option></select></div>
{/snippet}
<HeatmapCard {spectra} {generate} kindGroups={[]} kindsLabel="Mine" kinds={[{ id: 'mine', label: 'Mine', kind: 'heatmap', sql: 'SELECT 1' }]} defaultKind="user:mine" kindParams={{ kind: chosen }} extraControls={mySelector} registryKey="heat-custom" map="zonefixture" players={[]} roster={[]} rounds={[]} teamLabels={{ ct: 'CT', t: 'T' }} showMap={true} showTeam={false} showPlayer={false} showRoundRange={false} />`;
compileTo(strip(harnessCustomSrc), 'harness-custom.svelte', join(dir, 'harness-custom.js'));

// The control group alone (the composition route): a zones config listed under its own group.
const harnessControlsSrc = `<script>
  import HeatControls from './components/HeatControls.js';
  let { kinds } = $props();
  let kind = $state('kd');
</script>
<HeatControls bind:kind {kinds} kindsLabel="Mine" kindGroups={[]} showTeam={false} showPlayer={false} showRoundRange={false} />`;
compileTo(strip(harnessControlsSrc), 'harness-controls.svelte', join(dir, 'harness-controls.js'));

// The Maps heatmaps surface (builtins/map/MapHeatmaps.svelte): the third host of
// the same card, mounted through its own panel so the zones-toggle default can be
// read off it too (the three-surface pin).
const harnessMapSrc = `<script>
  import MapHeatmaps from './builtins/map/MapHeatmaps.js';
  let { spectra, context } = $props();
</script>
<MapHeatmaps {spectra} {context} />`;
compileTo(harnessMapSrc, 'harness-map.svelte', join(dir, 'harness-map.js'));

// A custom view on the Profile or the Map: the component's own heatmap kind, listed under its
// group, on the card with the view's list scope (the drill's scope). The scope and the view's map
// are the view's props, so one harness serves both surfaces.
const harnessViewSrc = `<script>
  import HeatmapCard from './components/HeatmapCard.js';
  let { spectra, generate, listScope, map } = $props();
</script>
<HeatmapCard {spectra} {generate} {map} {listScope} registryKey={'heat-view-' + (listScope ? listScope.kind : 'none')} kindGroups={[]} kindsLabel="Mine" kinds={[{ id: 'mine', label: 'Mine', kind: 'heatmap', sql: 'SELECT 1 AS x' }]} defaultKind="user:mine" showMap={true} showTeam={false} showPlayer={false} showRoundRange={false} />`;
compileTo(strip(harnessViewSrc), 'harness-view.svelte', join(dir, 'harness-view.js'));

const { mount, unmount, flushSync } = await import('svelte');
const { default: HarnessView } = await import(pathToFileURL(join(dir, 'harness-view.js')).href);
const { default: Harness } = await import(pathToFileURL(join(dir, 'harness.js')).href);
const { default: HarnessList } = await import(pathToFileURL(join(dir, 'harness-list.js')).href);
const { default: HarnessExtra } = await import(pathToFileURL(join(dir, 'harness-extra.js')).href);
const { default: HarnessCustom } = await import(pathToFileURL(join(dir, 'harness-custom.js')).href);
const { default: HarnessControls } = await import(pathToFileURL(join(dir, 'harness-controls.js')).href);
const { default: HarnessMap } = await import(pathToFileURL(join(dir, 'harness-map.js')).href);
const viewstate = await import(pathToFileURL(join(dir, 'viewstate.svelte.js')).href);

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
const text = (el) => (el ? el.textContent.replace(/\s+/g, ' ').trim() : '');

// The fixture: two human players and one bot (filtered out of the picker), two
// counted rounds, and a 4×4 K/D raster with a maximum of 5 over 100 samples —
// K/D because that is the card's default kind (the first Generate), so the
// legend this grid feeds describes the raster the default read produces.
const GRID = {
  kind: 'kd',
  w: 4,
  h: 4,
  max: 5,
  samples: 100,
  pad: 450,
  minX: -50,
  maxX: 50,
  minY: -50,
  maxY: 50,
  cells: Array.from({ length: 16 }, (_, i) => (i === 5 ? 5 : 0)),
};
globalThis.__heat = {
  match: { id: 7, map: '', sideSwitches: 0, tickRate: 64 },
  scoreboard: [
    { steamId: '76561198000000001', name: 'Alpha', side: 'ct', isBot: false },
    { steamId: '76561198000000002', name: 'Bravo', side: 't', isBot: false },
    { steamId: 'BOT-1', name: 'Bot', side: 't', isBot: true },
  ],
  rounds: [
    { number: 1, winner: 'ct', ctScore: 1, tScore: 0 },
    { number: 2, winner: 't', ctScore: 1, tScore: 1 },
  ],
  grid: GRID,
};

const target = document.createElement('div');
document.body.appendChild(target);
const navs = [];
// track: the generate run is wrapped by the frame's busy tracker; the stub passes the promise through.
// readMetrics: the zone table's stored reads (match_zone_kd, match_zone_share); this fixture stores none.
// stateful: the whole-record reads as state slots, the way the read API builds them (readapi.js stateful:
// stateOf over the raw read), over the scripted services above.
const { stateOf } = await import(pathToFileURL(join('src', 'lib', 'componentruntime', 'readstate.js')).href);
const scripted = await import(pathToFileURL(join(dir, 'services.js')).href);
const slotOf = (name) => (...args) => stateOf(scripted[name](...args), { name });
const stateful = Object.freeze({
  getMatch: slotOf('getMatch'),
  getScoreboard: slotOf('getScoreboard'),
  getRounds: slotOf('getRounds'),
  getHeatmap: slotOf('getHeatmap'),
  getHeatmapKD: slotOf('getHeatmapKD'),
  getUserHeatmap: slotOf('getUserHeatmap'),
  getUserZoneValues: slotOf('getUserZoneValues'),
});
const spectra = Object.freeze({
  navigate: (h) => navs.push(h),
  track: (p) => p,
  readMetricsAsReady: (names, onRead) => Promise.all(names.map((n) => onRead(n, { state: 'fresh', error: '', doc: '', value: null, rows: [] }))),
  readMetrics: async (names) => new Map(names.map((n) => [n, { state: 'fresh', error: '', doc: '', rows: [] }])),
  stateful,
});
viewstate.resetViewState();
mount(Harness, { target, props: { spectra, context: { matchId: 7, steamId: null, round: null } } });
for (let i = 0; i < 10; i++) {
  await sleep(10);
  flushSync();
}

console.log('A. the card mounts with the fixed context (matchId 7)');
{
  const calls = globalThis.__calls.filter((c) => c.name === 'getMatch' || c.name === 'getScoreboard' || c.name === 'getRounds');
  check('the match, roster and rounds are read for the context match only', calls.length >= 3 && calls.every((c) => c.args[0] === 7), JSON.stringify(calls.map((c) => c.args)));
  const kind = target.querySelector('#heat-kind');
  check('the kind selector defaults to K/D', !!kind && kind.value === 'kd', kind ? kind.value : 'no #heat-kind');
  const players = target.querySelector('#heat-player');
  const names = players ? [...players.options].map((o) => o.textContent.trim()) : [];
  check('the player picker lists the humans only (the bot is filtered)', names.join('|') === '|Alpha|Bravo' || (names.includes('Alpha') && names.includes('Bravo') && !names.includes('Bot')), names.join('|'));
  const from = target.querySelector('#heat-from');
  check('the round range starts at All rounds and lists the counted rounds', !!from && from.value === '-1' && from.options.length === 3, from ? String(from.options.length) : 'none');
  const note = text(target.querySelector('[role="status"].note-amber'));
  check('no map name: the pack note says the overlay is unavailable', note.includes('map name unknown'), note);
  check('no map pack, so no zone table (its rows come from the pack zone list)', !target.querySelector('.heat-zone-table'));
  const gen = target.querySelector('.heat-generate');
  check('Generate is offered before any raster', !!gen && text(gen) === 'Generate', gen ? text(gen) : 'none');
  // The legend row used to be reserved (always rendered, fixed height) so it kept its
  // band before and after a raster — an empty ~22px band above the radar on a card with
  // no title. The owner asked for that space back (2026-12-11), so the row now exists
  // only while there is a grid to describe: this pin is deliberately inverted from
  // "the legend row is reserved" to "no legend row exists before a raster".
  check('no legend row before a raster: the title-less card opens with no empty reserved band',
    target.querySelector('.heat-legend') === null,
    target.querySelector('.heat-legend') ? target.querySelector('.heat-legend').textContent : 'absent');
}

console.log('B. Generate fires one heatmap read for the context match and draws its legend');
{
  globalThis.__calls.length = 0;
  click(target.querySelector('.heat-generate'));
  for (let i = 0; i < 10; i++) {
    await sleep(10);
    flushSync();
  }
  // K/D is a built-in kind read by its statement pair (HEAT_BUILTIN_SQL.kd): the default read is
  // pinned by WHICH binding fired — getUserHeatmap with the polar definition for match 7 — with
  // getHeatmap and the retired getHeatmapKD silent beside it.
  const reads = globalThis.__calls.filter((c) => c.name === 'getUserHeatmap');
  check('exactly one heatmap read, for match 7, the K/D statement pair',
    reads.length === 1 && reads[0].args[0].matchId === 7 && reads[0].args[1].polar === true
      && globalThis.__calls.filter((c) => c.name === 'getHeatmap' || c.name === 'getHeatmapKD').length === 0,
    JSON.stringify(globalThis.__calls.map((c) => [c.name, ...(c.args || []).slice(0, 2)])));
  const legend = text(target.querySelector('.heat-legend'));
  // T31: the "N plotted points · WxH grid · scale" summary is gone from the legend.
  check('the legend no longer carries the plotted-points summary', !legend.includes('plotted points') && !legend.includes('4×4'), legend);
  check('the legend is the K/D one: the signed maximum around the diverging ramp', legend.includes('−5') && legend.includes('+5'), legend);
  const gen = target.querySelector('.heat-generate');
  check('Generate becomes Regenerate once a raster exists', !!gen && text(gen) === 'Regenerate', gen ? text(gen) : 'none');
  check('the raster is current: no stale banner yet', !target.querySelector('.heat-stale'));
}

console.log('C. a control change marks the raster stale; no read fires until Regenerate');
{
  globalThis.__calls.length = 0;
  const kind = target.querySelector('#heat-kind');
  kind.value = 'kills';
  kind.dispatchEvent(new dom.window.Event('change', { bubbles: true }));
  for (let i = 0; i < 6; i++) {
    await sleep(10);
    flushSync();
  }
  check('the stale banner shows after a control change', !!target.querySelector('.heat-stale'));
  check('a control change alone reads no heatmap', globalThis.__calls.filter((c) => c.name === 'getHeatmap').length === 0);
}

console.log('E. the team filter: final-side teams, independent of Side and Player');
{
  const teamSel = target.querySelector('#heat-team');
  const opts = teamSel ? [...teamSel.options].map((o) => [o.value, o.textContent.trim()]) : [];
  check('the team selector lists All teams and the two roster team names', opts.map((o) => o[1]).join('|') === 'All teams|team_Alpha|team_Bravo', JSON.stringify(opts));
  check('the team selector defaults to All teams', !!teamSel && teamSel.value === '');
  const setSel = (el, v) => {
    el.value = v;
    el.dispatchEvent(new dom.window.Event('change', { bubbles: true }));
  };
  const generate = async () => {
    globalThis.__calls.length = 0;
    click(target.querySelector('.heat-generate'));
    for (let i = 0; i < 10; i++) {
      await sleep(10);
      flushSync();
    }
    return globalThis.__calls.filter((c) => c.name === 'getHeatmap' || c.name === 'getUserHeatmap').map((c) => c.args[2]);
  };
  // CT team: the final-side CT roster (Alpha); Side stays at Both and the
  // generate payload keeps the side key empty.
  setSel(teamSel, 'ct');
  let [f] = await generate();
  check('team CT sends the steamIds of its final-side roster (Alpha only)', !!f && JSON.stringify(f.steamIds) === '["76561198000000001"]', f ? JSON.stringify(f.steamIds) : 'no read');
  check('team CT leaves the side-at-round key empty', !!f && f.team === '');
  // T team: the roster on final side T includes the bot (the team's presence is not humans-only).
  setSel(teamSel, 't');
  [f] = await generate();
  check('team T includes the bot on its final side', !!f && JSON.stringify(f.steamIds) === '["76561198000000002","BOT-1"]', f ? JSON.stringify(f.steamIds) : 'no read');
  // Side and Team are independent: Side CT restricts rounds, the team still sends its roster.
  setSel(target.querySelector('#heat-side'), 'ct');
  [f] = await generate();
  check('Side and Team compose: side key CT and team roster both sent', !!f && f.team === 'ct' && JSON.stringify(f.steamIds) === '["76561198000000002","BOT-1"]', f ? JSON.stringify(f) : 'no read');
  setSel(target.querySelector('#heat-side'), '');
  // Player still applies alongside the team filter.
  setSel(target.querySelector('#heat-player'), '76561198000000002');
  [f] = await generate();
  check('Player is still sent next to the team list', !!f && f.steamId === '76561198000000002' && JSON.stringify(f.steamIds) === '["76561198000000002","BOT-1"]', f ? JSON.stringify(f) : 'no read');
  setSel(target.querySelector('#heat-player'), '');
  // All teams: no list on the wire.
  setSel(teamSel, '');
  [f] = await generate();
  check('All teams sends no steamIds list', !!f && f.steamIds === undefined && f.steamId === '', f ? JSON.stringify(f) : 'no read');
  // A team change is a pending control: the stale banner shows until Regenerate.
  setSel(teamSel, 'ct');
  for (let i = 0; i < 4; i++) {
    await sleep(10);
    flushSync();
  }
  check('a team change marks the raster stale', !!target.querySelector('.heat-stale'));
}

// The navigation count before the drill section: mount and generate must not navigate.
const navsBeforeDrill = navs.length;

console.log('F. a region drill lists the match events in the results popup, and does not navigate');
{
  // Give the canvas a box so the press maps to world space (jsdom lays nothing out).
  dom.window.HTMLCanvasElement.prototype.getBoundingClientRect = () => ({
    left: 0, top: 0, right: 200, bottom: 200, width: 200, height: 200, x: 0, y: 0,
  });
  // One kill row for the popup to list (the match list read returns these rows).
  globalThis.__heat.matchRows = [
    {
      eventId: 1, matchId: 7, kind: 'kills', round: 1, tick: 10, tickRate: 64, weapon: 'AK-47',
      attacker: { steamId: '76561198000000001', name: 'Alpha', side: 'ct' },
      victim: { steamId: '76561198000000002', name: 'Bravo', side: 't' },
    },
  ];
  const popupOpen = () => !!document.querySelector('.preview-overlay');
  const matchCalls = () => globalThis.__matchListCalls;
  const lastMatchCall = () => matchCalls()[matchCalls().length - 1];
  const settleFew = async () => {
    for (let i = 0; i < 10; i++) {
      await sleep(10);
      flushSync();
    }
  };
  const teamSel = target.querySelector('#heat-team');
  const drill = async () => {
    const canvas = target.querySelector('canvas.heat-canvas');
    const press = (type) => canvas.dispatchEvent(new dom.window.MouseEvent(type, { bubbles: true, clientX: 60, clientY: 60 }));
    press('pointerdown');
    press('pointerup');
    await settleFew();
  };
  teamSel.value = 'ct';
  teamSel.dispatchEvent(new dom.window.Event('change', { bubbles: true }));
  click(target.querySelector('.heat-generate'));
  await settleFew();
  const before = matchCalls().length;
  await drill();
  const call = lastMatchCall();
  check('the drill reads the match list once, for match 7', matchCalls().length === before + 1 && !!call && call.args[0] === 7,
    JSON.stringify(matchCalls().map((c) => c.args[0])));
  check('the match list read gets the kind, the box and the arrival filter',
    !!call && typeof call.args[1] === 'string' && call.args[1] !== '' && !!call.args[2] && typeof call.args[3] === 'object' && typeof call.args[3].minX === 'number',
    call ? JSON.stringify(call.args.slice(1, 4)) : 'no read');
  check('the arrival filter carries the CT roster (the generating team list)',
    !!call && JSON.stringify(call.args[2].steamIds) === '["76561198000000001"]', call ? JSON.stringify(call.args[2]) : 'no read');
  check('the full-screen results popup opens with the match rows', popupOpen() && text(document.querySelector('.preview-overlay')).includes('Bravo'),
    text(document.querySelector('.preview-overlay')).slice(0, 160));
  check('the drill does not navigate (the replay is not opened)', navs.length === navsBeforeDrill, navs.slice(navsBeforeDrill).join(' | '));
  click(document.querySelector('.preview-close'));
  flushSync();
  check('closing the popup leaves no overlay open', !popupOpen());

  // All teams: a fresh raster with no team list drills without a steamIds list, and still lists.
  teamSel.value = '';
  teamSel.dispatchEvent(new dom.window.Event('change', { bubbles: true }));
  click(target.querySelector('.heat-generate'));
  await settleFew();
  await drill();
  const all = lastMatchCall();
  check('All teams drill carries no steamIds list and still opens the popup',
    !!all && all.args[2].steamIds === undefined && popupOpen(), all ? JSON.stringify(all.args[2]) : 'no read');
  check('the All teams drill does not navigate either', navs.length === navsBeforeDrill, navs.slice(navsBeforeDrill).join(' | '));
  click(document.querySelector('.preview-close'));
  flushSync();
  globalThis.__heat.matchRows = [];
}

console.log('D. the panel navigates through the read API only');
check('no navigation happened on mount or generate', navsBeforeDrill === 0, String(navsBeforeDrill));

console.log('H. Clear drops the generated raster back to the pre-generate state, and sits left of Save; the drag box starts in Match');
{
  dom.window.HTMLCanvasElement.prototype.getBoundingClientRect = () => ({
    left: 0, top: 0, right: 200, bottom: 200, width: 200, height: 200, x: 0, y: 0,
  });
  click(target.querySelector('.heat-generate'));
  for (let i = 0; i < 10; i++) {
    await sleep(10);
    flushSync();
  }
  const clr = target.querySelector('.heat-clear');
  const sav = target.querySelector('.heat-save');
  check('Clear is shown once a raster is generated', !!clr && text(clr) === 'Clear', clr ? text(clr) : 'no .heat-clear');
  check('Clear sits to the left of Save', !!clr && !!sav && (clr.compareDocumentPosition(sav) & dom.window.Node.DOCUMENT_POSITION_FOLLOWING) !== 0);
  // Positive control: the Match card's drag starts a box (the Profile test checks the same gesture does not).
  const cv = target.querySelector('canvas.heat-canvas');
  cv.dispatchEvent(new dom.window.MouseEvent('pointerdown', { bubbles: true, clientX: 20, clientY: 20 }));
  cv.dispatchEvent(new dom.window.MouseEvent('pointermove', { bubbles: true, clientX: 150, clientY: 150 }));
  flushSync();
  check('the Match card drag box starts on a drag', !!target.querySelector('.heat-selbox'));
  cv.dispatchEvent(new dom.window.MouseEvent('pointerup', { bubbles: true, clientX: 150, clientY: 150 }));
  flushSync();
  // The drag lists the box's events in the results popup; close it so the later sections start clean.
  check('the Match card drag opens the results popup', !!document.querySelector('.preview-overlay'));
  click(document.querySelector('.preview-close'));
  flushSync();
  click(clr);
  for (let i = 0; i < 4; i++) {
    await sleep(10);
    flushSync();
  }
  check('clicking Clear removes the raster: no Clear and no Save', !target.querySelector('.heat-clear') && !target.querySelector('.heat-save'));
  check('back to the pre-generate state: Generate is offered again', text(target.querySelector('.heat-generate')) === 'Generate', text(target.querySelector('.heat-generate')));
  check('the legend row is gone with the raster (no empty band left behind the Generate button)', target.querySelector('.heat-legend') === null, target.querySelector('.heat-legend') ? target.querySelector('.heat-legend').textContent : 'absent');
}

console.log('G. the zones: OFF on a fresh mount, and the Zones toggle paints the names on the layer canvas');
{
  // The Save button exports the layer's own canvas (HeatmapCard saveRaster -> onCanvas), so the zone
  // names drawn on that canvas are the ones a saved image carries. A recording 2d context logs the
  // text and fill calls of every canvas, so the test reads what the layer paints.
  const zoneCalls = [];
  const method = (name) =>
    new Proxy(function () {}, {
      apply: (_t, _this, args) => {
        // The label placer measures each name: a plain width (the recording context has no text metrics).
        if (name === 'measureText') return { width: 6 * String(args[0]).length };
        zoneCalls.push([name, args]);
        return recCtx;
      },
      get: (_t, p) => (p === 'canvas' ? null : recCtx),
      set: () => true,
    });
  const recCtx = new Proxy(function () {}, {
    get: (_t, p) => (p === 'canvas' ? null : method(String(p))),
    set: () => true,
    apply: () => recCtx,
  });
  dom.window.HTMLCanvasElement.prototype.getContext = () => recCtx;
  globalThis.__zoneCalls = zoneCalls;
  // A second mount, with a map pack: loadMapPack reads meta.json over fetch, so the
  // driver answers that one URL. The zone values come from the stored zone reads.
  const META = {
    radar: { width: 1024, height: 1024 },
    transform: { pos_x: -1000, pos_y: 1000, scale: 2 },
    places: [
      { name: 'a_site', label: 'A Site', centroid: [-500, 500, 0], footprint: [[-600, 400], [-400, 400], [-400, 600], [-600, 600]] },
      { name: 'a_site', label: 'A Site', centroid: [-300, 500, 0], footprint: [[-320, 400], [-280, 400], [-280, 600], [-320, 600]] },
      { name: 'mid', label: 'Mid', centroid: [0, 0, 0], footprint: [[-100, -100], [100, -100], [100, 100], [-100, 100]] },
    ],
  };
  const realFetch = globalThis.fetch;
  // The layer decodes the radar image: no image decoder under jsdom here, so a fake resolves at once.
  const realImage = globalThis.Image;
  // Every image the layer sets a src on, in order: the radar is the last one.
  const imgSrcs = [];
  globalThis.Image = class {
    set src(v) {
      this._src = v;
      imgSrcs.push(String(v));
    }
    get src() {
      return this._src;
    }
    decode() {
      return Promise.resolve(this);
    }
  };
  globalThis.fetch = async (url) =>
    String(url).endsWith('/meta.json') && String(url).includes('/zonefixture/')
      ? { ok: true, json: async () => META }
      : { ok: false };
  // The map's ACTIVE zone set (getActiveZoneSet): the same zones as the pack's places, as a stored set.
  const ZONE_SET = { zones: META.places.map((p) => ({ name: p.name, label: p.label, polygon: p.footprint, centroid: p.centroid })) };
  globalThis.__heat = { ...globalThis.__heat, match: { ...globalThis.__heat.match, map: 'zonefixture' }, zoneSet: ZONE_SET };
  const ALPHA = '76561198000000001';
  const ZONE_KD = [
    { subject: ALPHA, dim: 'A Site', value: 1.5 },
    { subject: ALPHA, dim: 'Mid', value: 0.75 },
    { subject: '76561198000000002', dim: 'A Site', value: 3 },
  ];
  const ZONE_SHARE = [
    { subject: ALPHA, dim: 'A Site', value: 0.25 },
    { subject: ALPHA, dim: 'Mid', value: 0.4 },
    { subject: '76561198000000002', dim: 'A Site', value: 0.9 },
  ];
  const zoneSpectra = Object.freeze({
    navigate: (h) => navs.push(h),
    track: (p) => p,
    report: (e) => errors.push(e),
    stateful,
    readMetricsAsReady: (names, onRead) => Promise.all(names.map((n) => onRead(n, { state: 'fresh', error: '', doc: '', value: null, rows: [] }))),
    readMetrics: async (names) =>
      new Map(
        names.map((n) => [
          n,
          { state: 'fresh', error: '', doc: '', rows: n === 'match_zone_kd' ? ZONE_KD : n === 'match_zone_share' ? ZONE_SHARE : [] },
        ]),
      ),
  });
  viewstate.resetViewState();
  const zoneTarget = document.createElement('div');
  document.body.appendChild(zoneTarget);
  const zoneApp = mount(Harness, { target: zoneTarget, props: { spectra: zoneSpectra, context: { matchId: 7, steamId: null, round: null } } });
  const settle = async (n = 20) => {
    for (let i = 0; i < n; i++) {
      await sleep(10);
      flushSync();
    }
  };
  await settle();
  // T27/T28: the Match panel has NO zone table; its zone K/D is drawn on the radar.
  const rowsOf = () => [...zoneTarget.querySelectorAll('.heat-zone-table tbody tr')].map((tr) => [...tr.children].map(text));
  const hintText = () => [...zoneTarget.querySelectorAll('.heat-hint, .heat-legend')].map(text).join(' | ');

  check('T27: the Match zone table is gone (no .heat-zone-table, zones are on the radar)', rowsOf().length === 0 && !zoneTarget.querySelector('.heat-zone-table'), JSON.stringify(rowsOf()));
  check('T53: the Match card has no Profile map select (#prof-pos-map) and no reserved radar frame', !zoneTarget.querySelector('#prof-pos-map') && !zoneTarget.querySelector('.heat-radar-reserve'), zoneTarget.innerHTML.length + '');
  // The hidden map select (owner decision): in the DOM, hidden, its value the match's map, and the radar loads that map.
  const mapSel = zoneTarget.querySelector('#heat-match-map');
  check('the map select is in the DOM and hidden (its wrapper carries the hidden attribute)', !!mapSel && mapSel.parentElement.hidden === true, mapSel ? String(mapSel.parentElement.hidden) : 'no #heat-match-map');
  check('the map select value is the match map (zonefixture)', !!mapSel && mapSel.value === 'zonefixture', mapSel ? mapSel.value : 'none');
  check('no radar image is requested: the map has no picture file, its frame is the plain backdrop', !imgSrcs.some((s) => s.endsWith('.png')), imgSrcs.join(' | '));
  check('zones carry no statistic: no pick-a-player hint with no player selected', !hintText().includes('Choose a player'), hintText());
  const playerSel = zoneTarget.querySelector('#heat-player');
  playerSel.value = ALPHA;
  playerSel.dispatchEvent(new dom.window.Event('change', { bubbles: true }));
  await settle();
  check('T27: Alpha selected: still no zone table', !zoneTarget.querySelector('.heat-zone-table'), JSON.stringify(rowsOf()));

  const labelsPainted = () => zoneCalls.filter(([name]) => name === 'fillText').map(([, args]) => String(args[0]));
  // A Site (two pieces that touch) is one area, so each paint names it once: as many A Site as Mid labels.
  const countOf = (t) => labelsPainted().filter((x) => x === t).length;
  const zonesBox = zoneTarget.querySelector('#heat-zones');
  // Zones are OFF by default on every heatmap surface (owner, 2026-12-12): a
  // fresh mount reads the toggle unchecked and paints no zone name — the
  // overlay is a viewing choice the user makes, never the opening state.
  check(
    'fresh mount: the zones toggle reads OFF and no zone name is painted',
    !!zonesBox && zonesBox.checked === false && labelsPainted().length === 0,
    `${zonesBox ? String(zonesBox.checked) : 'missing toggle'} / ${labelsPainted().join(',')}`,
  );
  zoneCalls.length = 0;
  zonesBox.checked = true;
  zonesBox.dispatchEvent(new dom.window.Event('change', { bubbles: true }));
  await settle(5);
  check(
    'Zones on: each zone name is painted on the radar canvas (A Site once per paint, as Mid)',
    zoneCalls.length > 0 && countOf('A Site') > 0 && countOf('A Site') === countOf('Mid'),
    labelsPainted().join(','),
  );
  zoneCalls.length = 0;
  zonesBox.checked = false;
  zonesBox.dispatchEvent(new dom.window.Event('change', { bubbles: true }));
  await settle(5);
  check('Zones off: the radar canvas is repainted with no zone name', zoneCalls.length > 0 && labelsPainted().length === 0, labelsPainted().join(','));
  unmount(zoneApp);
  globalThis.fetch = realFetch;
  globalThis.Image = realImage;
}

// --- I. an open region list re-runs when a zone set changes --------------------------------
// The list popup's rows carry their stored zone labels (Go's fillHeatEventZones re-links them
// from event_zones ON READ), so an OPEN list must be re-fetched when spectra:zone-sets-changed
// lands: the re-link only reaches the reader through that refetch, and the refetch only
// produces new labels because of the re-link — neither half may be "simplified" away.
// The guard: a CHANGED delivery AND the popup open AND a list box AND a listScope — a card
// without a listScope (the Match card) never fetches.
console.log('I. a zone-set change re-runs the open region list exactly once; a card without listScope fetches nothing');
{
  const fireZoneChange = () => {
    for (const cb of [...(globalThis.__ev['spectra:zone-sets-changed'] || [])]) cb({});
  };
  const listCalls = () => globalThis.__listCalls;
  const META = {
    radar: { width: 1024, height: 1024 },
    transform: { pos_x: -1000, pos_y: 1000, scale: 2 },
    places: [
      { name: 'a_site', label: 'A Site', centroid: [-500, 500, 0], footprint: [[-600, 400], [-400, 400], [-400, 600], [-600, 600]] },
      { name: 'mid', label: 'Mid', centroid: [0, 0, 0], footprint: [[-100, -100], [100, -100], [100, 100], [-100, 100]] },
    ],
  };
  const realFetch = globalThis.fetch;
  const realImage = globalThis.Image;
  const realRect = dom.window.HTMLCanvasElement.prototype.getBoundingClientRect;
  globalThis.Image = class {
    set src(v) { this._src = v; }
    get src() { return this._src; }
    decode() { return Promise.resolve(this); }
  };
  globalThis.fetch = async (url) =>
    String(url).endsWith('/meta.json') && String(url).includes('/zonefixture/')
      ? { ok: true, json: async () => META }
      : { ok: false };
  dom.window.HTMLCanvasElement.prototype.getBoundingClientRect = () => ({
    left: 0, top: 0, right: 200, bottom: 200, width: 200, height: 200, x: 0, y: 0,
  });

  const listSpectra = Object.freeze({
    navigate: () => {},
    track: (p) => p,
    report: (e) => errors.push(e),
    readMetricsAsReady: (names, onRead) => Promise.all(names.map((n) => onRead(n, { state: 'fresh', error: '', doc: '', value: null, rows: [] }))),
    readMetrics: async (names) => new Map(names.map((n) => [n, { state: 'fresh', error: '', doc: '', rows: [] }])),
    stateful,
  });
  const gen = async () => GRID;
  viewstate.resetViewState();
  // Two cards over the same map: one with the listScope, one without it (the Match shape).
  const noListTarget = document.createElement('div');
  const listBoxTarget = document.createElement('div');
  document.body.appendChild(noListTarget);
  document.body.appendChild(listBoxTarget);
  const noListApp = mount(HarnessList, {
    target: noListTarget,
    props: { spectra: listSpectra, listScope: null, registryKey: 'heat-list-none', generate: gen },
  });
  const listBoxApp = mount(HarnessList, {
    target: listBoxTarget,
    props: {
      spectra: listSpectra,
      registryKey: 'heat-list',
      generate: gen,
      listScope: { kind: 'career', steamId: '76561198000000001', window: 'all', map: 'zonefixture', side: '' },
    },
  });
  const settle = async (n = 15) => {
    for (let i = 0; i < n; i++) {
      await sleep(10);
      flushSync();
    }
  };
  await settle();

  // Generate a raster on the listScope card, then drag a box: the popup opens and lists it.
  click(listBoxTarget.querySelector('.heat-generate'));
  await settle();
  const canvas = listBoxTarget.querySelector('canvas.heat-canvas');
  const press = (type) => canvas.dispatchEvent(new dom.window.MouseEvent(type, { bubbles: true, clientX: 40, clientY: 40 }));
  press('pointerdown');
  press('pointermove');
  press('pointerup');
  await settle();
  // The popup portals to document.body (PreviewOverlay's use:portal), so it is queried there.
  const popupOpen = () => !!document.querySelector('.preview-overlay');
  check('the drag on a listScope card opens the region list (one read)',
    listCalls().length === 1 && popupOpen(),
    JSON.stringify(listCalls().map((c) => c.scope)));

  const zoneReadsBefore = globalThis.__calls.filter((c) => c.name === 'getActiveZoneSet').length;
  fireZoneChange();
  await settle();
  check('a zone-set change re-fetches the open list exactly once',
    listCalls().length === 2, `${listCalls().length} list reads`);
  check('the card without a listScope fetches nothing (its delivery still re-read the set)',
    globalThis.__calls.filter((c) => c.name === 'getActiveZoneSet').length > zoneReadsBefore,
    `${zoneReadsBefore} zone reads before the event`);
  check('the popup stays open across the re-fetch',
    popupOpen() && text(document.body).includes('no events inside this selection'),
    text(document.body).slice(0, 160));

  // Supersession: the first read rejects LATE while a second change starts another one;
  // listSeq must drop the superseded response (its error never reaches the popup).
  globalThis.__listStaleFirst = true;
  globalThis.__listStaleUsed = false;
  fireZoneChange();
  await settle(4); // the stale read is still in flight (it fails at 120ms)
  fireZoneChange();
  await settle(30); // long past the late failure
  check('a superseded list read is dropped: the late failure never reaches the open popup',
    listCalls().length === 4 &&
      popupOpen() &&
      text(document.body).includes('no events inside this selection') &&
      !text(document.body).includes('stale list read'),
    `${listCalls().length} reads / ${text(document.body).slice(0, 160)}`);
  globalThis.__listStaleFirst = false;

  // A closed popup stays closed: the guard fails on listOpen, so no read fires.
  document.querySelector('.preview-close').click();
  await settle();
  const beforeClosed = listCalls().length;
  fireZoneChange();
  await settle();
  check('a closed popup stays closed and reads nothing on the change',
    listCalls().length === beforeClosed && !popupOpen(),
    `${listCalls().length} reads (was ${beforeClosed})`);

  // A FAILED first meta read: zoneMeta stays null, so the delivery guard sees no held set —
  // only the epoch can tell this change apart from the subscription's own first delivery.
  // Two failing reads: one to drop the meta the earlier checks cached, one for the card below.
  globalThis.__zoneReadFails = 1;
  fireZoneChange();
  await settle();
  globalThis.__zoneReadFails = 1;
  const zoneReadsBeforeMount = globalThis.__calls.filter((c) => c.name === 'getActiveZoneSet').length;
  unmount(listBoxApp);
  const failedFirstApp = mount(HarnessList, {
    target: listBoxTarget,
    props: {
      spectra: listSpectra,
      registryKey: 'heat-list-failed-first',
      generate: gen,
      listScope: { kind: 'career', steamId: '76561198000000001', window: 'all', map: 'zonefixture', side: '' },
    },
  });
  await settle();
  const zoneReadsAtMount = globalThis.__calls.filter((c) => c.name === 'getActiveZoneSet').length;
  check('the card mounts on a FAILED zone read (one read, no meta cached for it)',
    zoneReadsAtMount === zoneReadsBeforeMount + 1 && !popupOpen(),
    `${zoneReadsBeforeMount} -> ${zoneReadsAtMount} zone reads`);
  click(listBoxTarget.querySelector('.heat-generate'));
  await settle();
  const failedCanvas = listBoxTarget.querySelector('canvas.heat-canvas');
  for (const type of ['pointerdown', 'pointermove', 'pointerup']) {
    failedCanvas.dispatchEvent(new dom.window.MouseEvent(type, { bubbles: true, clientX: 40, clientY: 40 }));
  }
  await settle();
  const beforeFailed = listCalls().length;
  fireZoneChange();
  await settle();
  check('a change after a FAILED first zone read still re-runs the open list',
    listCalls().length === beforeFailed + 1 && popupOpen(),
    `${beforeFailed} -> ${listCalls().length} list reads`);
  globalThis.__zoneReadFails = 0;
  unmount(failedFirstApp);

  unmount(noListApp);
  noListTarget.remove();
  listBoxTarget.remove();
  globalThis.fetch = realFetch;
  globalThis.Image = realImage;
  dom.window.HTMLCanvasElement.prototype.getBoundingClientRect = realRect;
}

// --- J. an assets announcement re-loads the card's map pack --------------------------
// The pack effect read `map` alone, so a card opened while "Read CS2 data" was still
// running loaded whatever the pack files said AT THAT MOMENT — the pre-promote meta.json,
// or nothing at all (both sources 404 → the "map not found" note) — and kept it for the
// rest of the visit, while the active-zone labels beside it refreshed normally. The pack
// files are written by the extractor and announced through onAssetsChanged, so that is
// the event the effect must re-run on (HeatmapCard's packTick). The mechanical read is
// the meta.json round: one per announcement, none for an event that cannot write the
// pack (the no-event control).
console.log("J. an assets announcement reloads the card's pack exactly once");
{
  // The pack is cached per map (mapxform loadCachedMapPack) and earlier sections
  // mounted this same map: start from an empty cache so the mount below is a fresh read.
  const { invalidateCachedMapPacks } = await import(pathToFileURL(join(dir, 'components', 'mapxform.js')).href);
  invalidateCachedMapPacks();
  const fireAssets = () => {
    for (const cb of [...(globalThis.__assets || [])]) {
      try {
        cb();
      } catch (e) {
        errors.push(e);
      }
    }
  };
  const META = {
    radar: { width: 1024, height: 1024 },
    transform: { pos_x: -1000, pos_y: 1000, scale: 2 },
  };
  let metaReads = 0;
  const realFetch = globalThis.fetch;
  const realImage = globalThis.Image;
  // The layer decodes the radar image: no image decoder under jsdom here, so a fake resolves at once.
  globalThis.Image = class {
    set src(v) {
      this._src = v;
    }
    get src() {
      return this._src;
    }
    decode() {
      return Promise.resolve(this);
    }
  };
  globalThis.fetch = async (url) => {
    if (String(url).endsWith('/meta.json') && String(url).includes('/zonefixture/')) {
      metaReads++;
      return { ok: true, json: async () => META };
    }
    return { ok: false };
  };
  viewstate.resetViewState();
  const target = document.createElement('div');
  document.body.appendChild(target);
  const spectra = Object.freeze({
    navigate: () => {},
    track: (p) => p,
    report: (e) => errors.push(e),
    readMetricsAsReady: (names, onRead) => Promise.all(names.map((n) => onRead(n, { state: 'fresh', error: '', doc: '', value: null, rows: [] }))),
    readMetrics: async (names) => new Map(names.map((n) => [n, { state: 'fresh', error: '', doc: '', rows: [] }])),
    stateful,
  });
  const app = mount(HarnessList, {
    target,
    props: { spectra, registryKey: 'heat-assets', generate: async () => GRID, listScope: null },
  });
  const settle = async (n = 15) => {
    for (let i = 0; i < n; i++) {
      await sleep(10);
      flushSync();
    }
  };
  await settle();
  check('the card loads its pack once on mount', metaReads === 1, `reads=${metaReads}`);
  // No-event control: a zone-set change reaches this card (it re-reads the active set)
  // but cannot write the pack files, so it reloads nothing.
  for (const cb of [...(globalThis.__ev['spectra:zone-sets-changed'] || [])]) cb({});
  await settle();
  check('a zone-set change reloads no pack', metaReads === 1, `reads=${metaReads}`);
  fireAssets();
  await settle();
  check('an assets announcement reloads the pack exactly once', metaReads === 2, `reads=${metaReads}`);
  fireAssets();
  await settle();
  check('a second assets announcement reloads it again', metaReads === 3, `reads=${metaReads}`);
  // Post-unmount teardown: the pack subscription must die WITH the card —
  // a leaked onAssetsChanged listener would keep reloading a pack nobody
  // is showing (and pile up across mounts). The stub's counter and registry
  // are still installed here, so one more announcement plus the listener
  // count is the whole check.
  {
    const subs = globalThis.__assets.length;
    const after = metaReads;
    unmount(app);
    fireAssets();
    await settle();
    check(
      'after unmount an assets announcement reloads no pack',
      metaReads === after,
      `reads ${after} -> ${metaReads}`,
    );
    check(
      "after unmount the card's listener is gone from the subscription list",
      globalThis.__assets.length < subs,
      `listeners ${subs} -> ${globalThis.__assets.length}`,
    );
  }
  target.remove();
  globalThis.fetch = realFetch;
  globalThis.Image = realImage;
}

console.log('K. the Maps heatmaps surface starts with the zones toggle OFF');
{
  // The third heatmap host (builtins/map/MapHeatmaps): it mounts the same card,
  // so a fresh mount there must read the zones toggle unchecked too — with
  // section G's Match card and profile-panels' Profile card this is the
  // three-surface default pin (owner, 2026-12-12: zones off by default on all
  // three Positioning heatmaps surfaces).
  const realFetch = globalThis.fetch;
  // No pack answers: the floor/zones row is the card's own (showMap), so the
  // toggle renders without one, and the card's pack load must not hit the network.
  globalThis.fetch = async () => ({ ok: false });
  const target = document.createElement('div');
  document.body.appendChild(target);
  const spectra = Object.freeze({
    navigate: () => {},
    track: (p) => p,
    report: (e) => errors.push(e),
    readMetricsAsReady: (names, onRead) => Promise.all(names.map((n) => onRead(n, { state: 'fresh', error: '', doc: '', value: null, rows: [] }))),
    readMetrics: async (names) => new Map(names.map((n) => [n, { state: 'fresh', error: '', doc: '', rows: [] }])),
    stateful,
  });
  viewstate.resetViewState();
  const app = mount(HarnessMap, { target, props: { spectra, context: { mapName: 'zonefixture' } } });
  for (let i = 0; i < 10; i++) {
    await sleep(10);
    flushSync();
  }
  const box = target.querySelector('#heat-zones');
  check(
    'fresh mount: the Maps card reads the zones toggle OFF',
    !!box && box.checked === false,
    box ? String(box.checked) : 'missing toggle',
  );
  unmount(app);
  target.remove();
  globalThis.fetch = realFetch;
}

console.log('L. comms: listed in the kind selector, the unit names seconds of talk, and an absent or unknown voice says so in place of the map');
{
  const kind = target.querySelector('#heat-kind');
  const kinds = kind ? [...kind.options].map((o) => o.value) : [];
  check('the comms kind is offered in the match heatmap selector', kinds.includes('comms'), kinds.join(','));
  kind.value = 'comms';
  kind.dispatchEvent(new dom.window.Event('change', { bubbles: true }));
  const commsGrid = (voice) => ({ kind: 'comms', w: 4, h: 4, max: 2.5, samples: 7, pad: 450, minX: -50, maxX: 50, minY: -50, maxY: 50, cells: Array.from({ length: 16 }, (_, i) => (i === 5 ? 2.5 : 0)), ...(voice ? { voice } : {}) });
  const generateComms = async (grid) => {
    globalThis.__heat.grid = grid;
    globalThis.__calls.length = 0;
    click(target.querySelector('.heat-generate'));
    for (let i = 0; i < 10; i++) {
      await sleep(10);
      flushSync();
    }
  };
  await generateComms(commsGrid(null));
  const reads = globalThis.__calls.filter((c) => c.name === 'getHeatmap');
  check('comms reads the comms kind through the heatmap read', reads.length === 1 && reads[0].args[1] === 'comms', JSON.stringify(reads.map((c) => c.args[1])));
  check('a present comms raster shows the seconds-of-talk unit', text(target.querySelector('.heat-unit')) === 'seconds of talk · live play', text(target.querySelector('.heat-unit')));
  check('a present comms raster shows its legend', !!target.querySelector('.heat-legend'));

  await generateComms(commsGrid('absent'));
  check('an absent voice says the demo has no voice messages, in place of the legend', text(target.querySelector('.heat-stale-float')) === 'This demo has no voice messages, so nothing is plotted.', text(target.querySelector('.heat-stale-float')));
  check('an absent voice shows no legend', target.querySelector('.heat-legend') === null);

  await generateComms(commsGrid('unknown'));
  check('an unknown voice is worded as hidden voice, never as no voice', text(target.querySelector('.heat-stale-float')) === 'Voice unknown: encrypted messages, no key, so voice may be hidden.', text(target.querySelector('.heat-stale-float')));
  check('an unknown voice shows no legend', target.querySelector('.heat-legend') === null);
  globalThis.__heat.grid = GRID;
}

console.log('D. a component-supplied kind is listed under its group and generates through its definition');
{
  globalThis.__calls.length = 0;
  const extraTarget = document.createElement('div');
  document.body.appendChild(extraTarget);
  const extraApp = mount(HarnessExtra, {
    target: extraTarget,
    props: {
      spectra,
      generate: (kind, filter, def) => (def ? scripted.getUserHeatmap({ kind: 'match', matchId: 7 }, def, filter) : Promise.resolve(GRID)),
      kinds: [{ id: 'deaths', label: 'Deaths', kind: 'heatmap', sql: 'SELECT 1' }],
    },
  });
  flushSync();
  await sleep();
  const sel = extraTarget.querySelector('#heat-kind');
  const opt = sel ? [...sel.querySelectorAll('option')].find((o) => o.value === 'user:deaths') : null;
  check('a component kind is an option labelled by its label, under its group',
    !!opt && opt.textContent === 'Deaths' && opt.parentElement.label === 'Mine', opt ? opt.textContent : 'absent');
  sel.value = 'user:deaths';
  sel.dispatchEvent(new dom.window.Event('change', { bubbles: true }));
  flushSync();
  await sleep();
  click(extraTarget.querySelector('.heat-generate'));
  for (let i = 0; i < 10; i++) {
    await sleep(10);
    flushSync();
  }
  const reads = globalThis.__calls.filter((c) => c.name === 'getUserHeatmap');
  check('Generate sends the kind definition as a user heatmap read',
    reads.length === 1 && reads[0].args[1].positive === 'SELECT 1' && reads[0].args[1].polar === false,
    JSON.stringify(reads.map((c) => c.args)));
  check('the built-in heatmap read is not called for a component kind', !globalThis.__calls.some((c) => c.name === 'getHeatmap'));
  check('the component kind draws its legend', !!extraTarget.querySelector('.heat-legend'));
  unmount(extraApp);
}

console.log('E. a custom view: its own selector reaches the kind SQL as a param, and a change marks the raster stale');
{
  globalThis.__calls.length = 0;
  const customTarget = document.createElement('div');
  document.body.appendChild(customTarget);
  const customApp = mount(HarnessCustom, {
    target: customTarget,
    props: { spectra, generate: (kind, filter, def) => (def ? scripted.getUserHeatmap({ kind: 'match', matchId: 7 }, def, filter) : Promise.resolve(GRID)) },
  });
  flushSync();
  await sleep();
  const sel = customTarget.querySelector('#heat-kind');
  check('a custom view lists only its own kind', !!sel && sel.querySelectorAll('option').length === 1 && sel.value === 'user:mine',
    sel ? [...sel.querySelectorAll('option')].map((o) => o.value).join(',') : 'no #heat-kind');
  const mySel = customTarget.querySelector('#my-sel');
  check('the custom selector renders in the control group', !!mySel && mySel.value === 'kill');
  click(customTarget.querySelector('.heat-generate'));
  for (let i = 0; i < 10; i++) {
    await sleep(10);
    flushSync();
  }
  const first = globalThis.__calls.filter((c) => c.name === 'getUserHeatmap');
  check('Generate passes the selector value as a param', first.length === 1 && first[0].args[1].params.kind === 'kill',
    JSON.stringify(first.map((c) => c.args[1])));
  mySel.value = 'death';
  mySel.dispatchEvent(new dom.window.Event('change', { bubbles: true }));
  for (let i = 0; i < 6; i++) {
    await sleep(10);
    flushSync();
  }
  check('changing the selector marks the raster stale', !!customTarget.querySelector('.heat-stale'));
  click(customTarget.querySelector('.heat-generate'));
  for (let i = 0; i < 10; i++) {
    await sleep(10);
    flushSync();
  }
  const second = globalThis.__calls.filter((c) => c.name === 'getUserHeatmap');
  check('Regenerate reruns the kind with the new selector value', second.length === 2 && second[1].args[1].params.kind === 'death',
    JSON.stringify(second.map((c) => c.args[1].params)));
  unmount(customApp);
}

console.log('F2. the control group takes the sideloaded config of a zones kind as well as a heatmap kind');
{
  const ctrlTarget = document.createElement('div');
  document.body.appendChild(ctrlTarget);
  const ctrlApp = mount(HarnessControls, {
    target: ctrlTarget,
    props: { kinds: [{ id: 'zz', label: 'Zone share', kind: 'zones', sql: 'SELECT 1' }] },
  });
  flushSync();
  await sleep();
  const opt = [...ctrlTarget.querySelectorAll('#heat-kind option')].find((o) => o.value === 'user:zz');
  check('a zones config is listed under its group with its label', !!opt && opt.textContent === 'Zone share' && opt.parentElement.label === 'Mine',
    opt ? opt.textContent : 'absent');
  unmount(ctrlApp);
}

console.log('V. a custom view on the Profile and on the Map: its own kind generates through the read, and its drill names the scope');
for (const [label, listScope] of [
  ['profile', { kind: 'career', steamId: '100', window: 'all', map: 'de_test', side: 'all' }],
  ['map', { kind: 'map', map: 'de_test' }],
]) {
  const made = [];
  const viewTarget = document.createElement('div');
  document.body.appendChild(viewTarget);
  const viewApp = mount(HarnessView, {
    target: viewTarget,
    props: {
      spectra,
      map: 'zonefixture',
      listScope,
      generate: (kind, filter, def) => {
        made.push({ kind, def });
        return Promise.resolve(GRID);
      },
    },
  });
  flushSync();
  await sleep();
  const sel = viewTarget.querySelector('#heat-kind');
  check(`a custom ${label} view lists its own kind and selects it`, !!sel && sel.value === 'user:mine',
    sel ? [...sel.querySelectorAll('option')].map((o) => o.value).join(',') : 'no #heat-kind');
  click(viewTarget.querySelector('.heat-generate'));
  for (let i = 0; i < 10; i++) {
    await sleep(10);
    flushSync();
  }
  check(`a custom ${label} view generates its kind with the definition the read takes`,
    made.length === 1 && made[0].kind === 'user:mine' && made[0].def && made[0].def.positive === 'SELECT 1 AS x' && made[0].def.polar === false,
    JSON.stringify(made.map((m) => m.kind)));
  check(`a custom ${label} view draws the raster its read returned (the legend names its samples)`,
    !!viewTarget.querySelector('.heat-legend'), 'no legend after Generate');
  unmount(viewApp);
  viewTarget.remove();
}

viewstate.resetViewState();
check('no uncaught error or rejection', errors.length === 0, errors.map(String).join(' | '));
console.log(failures === 0 ? 'ALL PASS' : `${failures} FAILURE(S)`);
process.exit(failures === 0 ? 0 : 1);
