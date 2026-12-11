import './compile-worker-node.mjs';
import { copyClosure, fillServiceStub } from './copy-closure.mjs';
// jsdom driver for the three Zones panels (match-zones, profile-zones, map-zones), mounted
// side by side with scripted services (no Wails backend). It pins the panels' coherence rule:
// a row's key is its POSITION in the map's ACTIVE zone set, so labels and values must move
// together — when a zone-set write lands while a panel is mounted (Go announces it as
// spectra:zone-sets-changed) the panel re-reads BOTH the set (its labels) and the stored
// values (the cells keyed by the new set's zone_key positions), INCLUDING a write that lands
// while no subscription is held (a panel at its 'all' pick, a failed meta read) — the epoch,
// not the subscription's delivery, is what re-runs the values read. It also pins the loop
// guards: the subscription's first delivery and a re-subscription after a map change must not
// trigger a spurious values re-read, and a panel with no map picked subscribes to nothing.
// Section G pins the ORDERING the epoch alone cannot give: a values read that settles before
// the labels land must not draw a fresh value in a row still labelled with the old set.
// G2 runs that rule over all three panels, and G3 delivers a values read INSIDE the gated
// window — the case only the apply-time half of the gate catches.
//
// The panels DRAW their zones (components/ZonesRadar.svelte), so the labels a table used to
// hold are now two things: the canvas's fillText (recorded below — a jsdom canvas paints no
// pixels, but it does report its draw calls) and the radar's text list (.zr-list, the canvas's
// text alternative). Section H pins the drawing itself: the floor control, each zone's name
// and figure on the radar, and the metric each surface reads (the all-players AGGREGATE for
// "All players" and for Maps — never a sum the view could have done itself).
//
// Run: node test/zones-panels.dom.mjs   (from frontend/)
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
  'CustomEvent', 'Event', 'KeyboardEvent', 'MouseEvent', 'MutationObserver', 'localStorage',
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
if (!globalThis.ResizeObserver) globalThis.ResizeObserver = class { observe() {} unobserve() {} disconnect() {} };

const errors = [];
process.on('uncaughtException', (e) => {
  errors.push(e);
  console.error('UNCAUGHT: ' + (e && e.stack ? e.stack : e));
});
process.on('unhandledRejection', (e) => {
  errors.push(e);
  console.error('REJECTION: ' + (e && e.stack ? e.stack : e));
});

const dir = join('.dom-cache', 'zones-panels');
// The three panels and everything they reach are copied by closure (test/copy-closure.mjs);
// services.js is scripted below and never walked.
copyClosure({
  dir,
  entries: [
    'builtins/match/MatchZones.svelte',
    'builtins/profile/ProfileZones.svelte',
    'builtins/map/MapZones.svelte',
  ],
  skip: new Map([['services.js', '']]),
});
mkdirSync(dir, { recursive: true });

// The services the closure reads: scripted by the driver. globalThis.__zones holds the
// active set per map; every getActiveZoneSet read is recorded in globalThis.__zoneReads,
// and every event the driver fires lands in the onEvent registry below (activezones.svelte.js
// subscribes to spectra:zone-sets-changed at module load).
const SCRIPTED = `
export const getActiveZoneSet = (map) => {
  globalThis.__zoneReads.push(map);
  const f = globalThis.__zones;
  const set = (f && f.sets && f.sets[map]) || null;
  // The driver's gate (set only by the section that needs it): the read is issued now, at the
  // write's epoch, but resolves when the driver releases it — the labels land after the values.
  const gate = globalThis.__zoneGate;
  return gate ? gate.then(() => set) : Promise.resolve(set);
};
export const invalidate = () => {};
const listeners = (globalThis.__zoneEvents = globalThis.__zoneEvents || {});
export const onEvent = (name, cb) => {
  (listeners[name] = listeners[name] || []).push(cb);
  return () => {
    const l = listeners[name] || [];
    const i = l.indexOf(cb);
    if (i >= 0) l.splice(i, 1);
  };
};
export const errText = (e) => (e == null ? 'unknown error' : String((e && e.message) || e));
// onAssetsChanged is a real registry (the same shape services.js keeps): ZonesRadar
// re-loads its map pack on the extraction announcement, and the driver fires the
// announcement through globalThis.__assetsListeners.
export const onAssetsChanged = (cb) => {
  const l = (globalThis.__assetsListeners = globalThis.__assetsListeners || []);
  l.push(cb);
  return () => {
    const i = l.indexOf(cb);
    if (i >= 0) l.splice(i, 1);
  };
};
`;
writeFileSync(
  join(dir, 'services.js'),
  fillServiceStub(SCRIPTED, readFileSync('src/lib/services.js', 'utf8')),
);

const compileTo = (src, filename, out) => writeFileSync(out, compile(src, { filename, generate: 'client' }).js.code);
const strip = (src) => src.replace(/from '(?:\.\.\/)+strings\/index\.js'/g, `from '${STRINGS}'`);

// The harness mounts the three panels with one context, the way each surface's builtin does.
const harnessSrc = `<script>
  import MatchZones from './builtins/match/MatchZones.js';
  import ProfileZones from './builtins/profile/ProfileZones.js';
  import MapZones from './builtins/map/MapZones.js';
  let { spectra, context } = $props();
</script>
<div class="hz"><MatchZones {spectra} {context} /></div>
<div class="pz"><ProfileZones {spectra} {context} /></div>
<div class="mz"><MapZones {spectra} {context} /></div>`;
compileTo(strip(harnessSrc), 'harness.svelte', join(dir, 'harness.js'));

const { mount, unmount, flushSync } = await import('svelte');
const viewstate = await import(pathToFileURL(join(dir, 'viewstate.svelte.js')).href);
const { default: Harness } = await import(pathToFileURL(join(dir, 'harness.js')).href);

const sleep = (ms = 40) => new Promise((r) => setTimeout(r, ms));
let failures = 0;
function check(name, cond, detail = '') {
  if (cond) console.log('  ok   ' + name);
  else {
    failures++;
    console.log('  FAIL ' + name + (detail ? ' — ' + detail : ''));
  }
}
const text = (el) => (el ? el.textContent.replace(/\s+/g, ' ').trim() : '');
const settle = async (n = 15) => {
  for (let i = 0; i < n; i++) {
    await sleep(10);
    flushSync();
  }
};

// --- the fixture -------------------------------------------------------------------
// The map's active zone set: two sets, the second with a different SHAPE (three zones), so a
// label set that failed to refresh cannot pass by coincidence.
const SET_A = { id: 1, name: 'set-a', map: 'de_mirage', origin: 'user', zones: [
  { name: 'a', label: 'Alpha Zone', polygon: [[0, 0], [10, 0], [10, 10], [0, 10]] },
  { name: 'b', label: 'Bravo Zone', polygon: [[20, 0], [30, 0], [30, 10], [20, 10]] },
] };
// Height bounds so the pack stub's floor bands can PLACE a zone (zonefootprint.js
// zonesInBand): Xray and Yankee carry the Lower floor's band, so they draw on the
// default floor only; Zulu carries no Z at all, so the band cannot place it and it
// draws on every floor. Measured 2026-12-11 against the two-floor pack stub below
// (Lower z -1000..-500, Upper z 300..500): the default floor lists all three, the
// Upper floor lists Zulu alone — the radar and its text list move together.
const SET_B = { id: 2, name: 'set-b', map: 'de_mirage', origin: 'user', zones: [
  { name: 'x', label: 'Xray Zone', polygon: [[0, 0], [10, 0], [10, 10], [0, 10]], zMin: -1000, zMax: -500 },
  { name: 'y', label: 'Yankee Zone', polygon: [[20, 0], [30, 0], [30, 10], [20, 10]], zMin: -1000, zMax: -500 },
  { name: 'z', label: 'Zulu Zone', polygon: [[40, 0], [50, 0], [50, 10], [40, 10]] },
] };
// The set written while NOTHING holds a subscription (the profile panel at its 'all' pick):
// two zones again, with labels no earlier set uses, so a stale label set cannot pass.
const SET_C = { id: 3, name: 'set-c', map: 'de_mirage', origin: 'user', zones: [
  { name: 'k', label: 'Kilo Zone', polygon: [[0, 0], [10, 0], [10, 10], [0, 10]] },
  { name: 'l', label: 'Lima Zone', polygon: [[20, 0], [30, 0], [30, 10], [20, 10]] },
] };
const MAP = 'de_mirage';
const ALPHA = '76561198000000001';
const ROWS = [[ALPHA, 'Alpha', 'ct'], ['76561198000000002', 'Bravo', 't']];
// One stored value per (subject, dim) the panels look up: dim is "<map>|<zone key>", and the
// SUBJECT is the row's own — '' for an all-players aggregate row, the player for a per-player
// one (the driver models both shapes so a panel that read the wrong metric looks wrong: the
// aggregate row is READ, never summed from the per-player ones). The per-player match rows
// carry a +50 offset so a player pick is visible in the DOM apart from the aggregate figures.
// __valueGen (the driver bumps it with a write) moves every value by 100, so a FRESH value is
// distinguishable in the DOM from the one the previous set's frame showed — section G reads
// that difference to see which set's numbers a row is drawing.
const valuesFor = (name) => {
  const gen = globalThis.__valueGen || 0;
  const off = name.startsWith('match_zone_') && !name.includes('_all_') ? 50 : 0;
  const subject = name.includes('_all_') ? '' : ALPHA;
  return [0, 1, 2].map((i) => ({ subject, dim: `${MAP}|${i}`, value: i + 1 + off + 100 * gen }));
};
globalThis.__zones = { sets: { [MAP]: SET_A } };
globalThis.__zoneReads = [];
globalThis.__valueReads = []; // { names } per readMetricsAsReady call

// The read API the panels consume: roster SQL, the stateful whole-record reads and the
// stored-metric reads. Every metric read is recorded so the driver can count re-reads.
// The metric names the panels read: the all-players AGGREGATE for the match panel's "All
// players" pick and for the whole Maps surface (which has no player selector), the
// per-player match metric for a picked player, and the single-subject career metric for the
// profile (already per-player, so it needs no aggregate).
const METRICS = [
  'match_zone_all_presence', 'match_zone_all_kills', 'match_zone_presence', 'match_zone_kills',
  'career_zone_presence', 'career_zone_kills', 'map_zone_all_presence', 'map_zone_all_kills',
];
const slot = (value) => ({ done: Promise.resolve({ state: 'ok', value }) });
const spectra = Object.freeze({
  report: (e) => errors.push(e),
  navigate: () => {},
  track: (p) => p,
  queryAsReady: async (sql) => ({ columns: [], rows: ROWS.map((r) => [...r]) }),
  readMetricsAsReady: (names, onRead) => {
    globalThis.__valueReads.push([...names]);
    const deliver = () => {
      for (const n of names) onRead(n, { state: 'fresh', error: '', doc: '', value: null, rows: valuesFor(n) });
    };
    // The driver's values gate (set only by the section that needs it): the read is ISSUED
    // now, while the labels are still current, and DELIVERED when the driver says — so a read
    // can settle inside a gated window with the write already landed. valuesFor runs at
    // DELIVERY, so the generation the driver bumps while the read is held is what it carries.
    const gate = globalThis.__valueGate;
    if (gate) gate.held.push(deliver);
    else deliver();
    return Promise.resolve();
  },
  stateful: Object.freeze({
    getMatch: () => slot({ id: 7, map: MAP, sideSwitches: 0, tickRate: 64 }),
    listMetrics: () => slot(METRICS.map((n) => ({ name: n, format: 'int' }))),
    listMapNames: () => slot([MAP, 'de_dust2']),
    listPlayers: () => slot(ROWS.map(([steamId, name]) => ({ steamId, name }))),
  }),
});

// --- the radar's two inputs -------------------------------------------------------
// The pack fetch (mapxform.loadMapPack) is stubbed: a two-floor pack with a transform and
// no radar art, so the radar mounts with a place to put the zones (the stage colour, no
// image jsdom could not decode anyway) and the FLOOR selector shows — geometry the draw
// below can be asserted against, with no network. Every meta.json read is counted: the
// pack is the one thing an extraction announcement must re-load (section I).
globalThis.__metaReads = 0;
globalThis.fetch = async (url) => {
  if (String(url).includes('meta.json')) globalThis.__metaReads++;
  return String(url).includes('de_mirage/meta.json')
    ? {
        ok: true,
        json: async () => ({
          transform: { pos_x: -2048, pos_y: 2048, scale: 4 },
          layers: [
            { id: 'low', name: 'Lower', z_min: -1000, z_max: -500 },
            { id: 'high', name: 'Upper', z_min: 300, z_max: 500 },
          ],
        }),
      }
    : { ok: false, json: async () => null };
};

// The radar draws through this recording context: each clearRect starts a frame and every
// fillText in it is a drawn label — the zone's name, then its "<kind>: <figure>" line. A
// jsdom canvas paints no pixels, so the DRAW is asserted through its calls; the colour and
// geometry maths are unit tested (src/lib/components/zoneramp.test.js) instead.
const frames = [];
const frame = () => frames[frames.length - 1] || [];
const lastDrawn = () => [...frames].reverse().find((f) => f.length) || [];
dom.window.HTMLCanvasElement.prototype.getContext = () =>
  new Proxy(
    {},
    {
      get: (t, k) =>
        k in t
          ? t[k]
          : k === 'measureText'
            ? () => ({ width: 0 })
            : (...a) => {
                if (k === 'clearRect') frames.push([]);
                else if (k === 'fillText') frame().push(a[0]);
              },
      set: (t, k, v) => ((t[k] = v), true),
    },
  );

const target = document.createElement('div');
document.body.appendChild(target);
viewstate.resetViewState();
const app = mount(Harness, { target, props: { spectra, context: { matchId: 7, steamId: ALPHA, round: null, mapName: MAP } } });
await settle();

const rootOf = (cls) => target.querySelector(cls);
// The panels DRAW their zones, so the labels a table's first column used to hold are the
// radar's TEXT LIST: one <li> per zone of the active set, carrying the zone's name and its
// figure as two spans — the two fields the table's row carried.
const zoneItems = (cls) => [...(rootOf(cls)?.querySelectorAll('.zr-list li') || [])];
const labelsIn = (cls) => zoneItems(cls).map((li) => text(li.children[0]));
const rowsIn = (cls) => zoneItems(cls).map((li) => [...li.children].map(text));
const setKind = (cls, kind) => {
  const sel = rootOf(cls)?.querySelector('#zone-kind');
  sel.value = kind;
  sel.dispatchEvent(new dom.window.Event('change', { bubbles: true }));
};
const valueReadsFor = (metric) => globalThis.__valueReads.filter((r) => r.includes(metric)).length;
const careerReads = () => globalThis.__valueReads.filter((r) => r.some((n) => n.startsWith('career_'))).length;
const fireZoneSetsChanged = () => {
  for (const cb of [...(globalThis.__zoneEvents['spectra:zone-sets-changed'] || [])]) cb({});
};

console.log('A. the panels mount with the active set\'s labels, one values read each');
{
  check('match-zones lists set A\'s zone labels in the set\'s order',
    JSON.stringify(labelsIn('.match-zones')) === JSON.stringify(['Alpha Zone', 'Bravo Zone']),
    JSON.stringify(labelsIn('.match-zones')));
  check('map-zones lists set A\'s zone labels',
    JSON.stringify(labelsIn('.map-zones')) === JSON.stringify(['Alpha Zone', 'Bravo Zone']),
    JSON.stringify(labelsIn('.map-zones')));
  check('profile-zones waits at its map pick (no list, no radar)',
    !rootOf('.prof-zones')?.querySelector('.zr-list') && text(rootOf('.prof-zones')).length > 0,
    text(rootOf('.prof-zones')).slice(0, 120));
  // Loop guard: the subscription's FIRST delivery must not re-run the values read.
  check('each panel read its values exactly once on mount (no spurious re-read)',
    valueReadsFor('match_zone_all_presence') === 1 && valueReadsFor('map_zone_all_presence') === 1 && valueReadsFor('career_zone_presence') === 1,
    JSON.stringify(globalThis.__valueReads));
  check('the set is read once for the map, and never for the unpicked profile map',
    globalThis.__zoneReads.filter((m) => m === MAP).length === 1 && !globalThis.__zoneReads.includes(''),
    JSON.stringify(globalThis.__zoneReads));
}

console.log('B. profile-zones picks its map and shows the same set, without a values re-read');
{
  const sel = rootOf('.prof-zones').querySelector('#zone-map');
  sel.value = MAP;
  sel.dispatchEvent(new dom.window.Event('change', { bubbles: true }));
  await settle();
  check('profile-zones lists set A\'s zone labels once the map is picked',
    JSON.stringify(labelsIn('.prof-zones')) === JSON.stringify(['Alpha Zone', 'Bravo Zone']),
    JSON.stringify(labelsIn('.prof-zones')));
  check('the map pick does not re-run the values read (the unit already holds every map\'s dims)',
    valueReadsFor('career_zone_presence') === 1, JSON.stringify(globalThis.__valueReads));
}

console.log('C. a zone-set write lands while the panels are mounted: labels AND values move together');
{
  globalThis.__zones.sets[MAP] = SET_B;
  fireZoneSetsChanged();
  await settle();
  // THE U-A pin: rows are position-keyed into the active set, so a refresh of one half
  // without the other shows one set's names over another set's numbers.
  check('match-zones relabels to the new set (three zones now)',
    JSON.stringify(labelsIn('.match-zones')) === JSON.stringify(['Xray Zone', 'Yankee Zone', 'Zulu Zone']),
    JSON.stringify(labelsIn('.match-zones')));
  check('map-zones relabels to the new set',
    JSON.stringify(labelsIn('.map-zones')) === JSON.stringify(['Xray Zone', 'Yankee Zone', 'Zulu Zone']),
    JSON.stringify(labelsIn('.map-zones')));
  check('profile-zones relabels to the new set',
    JSON.stringify(labelsIn('.prof-zones')) === JSON.stringify(['Xray Zone', 'Yankee Zone', 'Zulu Zone']),
    JSON.stringify(labelsIn('.prof-zones')));
  check('each panel re-read its values once under the new set\'s keys',
    valueReadsFor('match_zone_all_presence') === 2 && valueReadsFor('map_zone_all_presence') === 2 && valueReadsFor('career_zone_presence') === 2,
    JSON.stringify(globalThis.__valueReads));
  const cells = rowsIn('.match-zones');
  check('three rows, and the first zone\'s stored value under the new set\'s key',
    cells.length === 3 && cells[0][1] === '1',
    JSON.stringify(cells));
}

console.log('D. a kind change after the write reads the new metric over the new set\'s labels');
{
  setKind('.match-zones', 'kills');
  setKind('.map-zones', 'kills');
  setKind('.prof-zones', 'kills');
  await settle();
  check('match-zones keeps the new set\'s labels after the kind change',
    JSON.stringify(labelsIn('.match-zones')) === JSON.stringify(['Xray Zone', 'Yankee Zone', 'Zulu Zone']),
    JSON.stringify(labelsIn('.match-zones')));
  check('map-zones keeps the new set\'s labels after the kind change',
    JSON.stringify(labelsIn('.map-zones')) === JSON.stringify(['Xray Zone', 'Yankee Zone', 'Zulu Zone']),
    JSON.stringify(labelsIn('.map-zones')));
  check('profile-zones keeps the new set\'s labels after the kind change',
    JSON.stringify(labelsIn('.prof-zones')) === JSON.stringify(['Xray Zone', 'Yankee Zone', 'Zulu Zone']),
    JSON.stringify(labelsIn('.prof-zones')));
  check('the kind change re-read the chosen metric exactly once per panel',
    valueReadsFor('match_zone_all_kills') === 1 && valueReadsFor('map_zone_all_kills') === 1 && valueReadsFor('career_zone_kills') === 1,
    JSON.stringify(globalThis.__valueReads));
}

console.log('E. a panel with no map picked subscribes to nothing, and a write still reaches its values read');
{
  const before = careerReads();
  const readsBefore = globalThis.__zoneReads.length;
  const sel = rootOf('.prof-zones').querySelector('#zone-map');
  sel.value = 'all';
  sel.dispatchEvent(new dom.window.Event('change', { bubbles: true }));
  await settle();
  fireZoneSetsChanged();
  await settle();
  // THE U-P3-1 first half: the write lands with NO subscription held, so the delivery guard
  // never runs — only the epoch can move this panel's read.
  check('the unpicked profile panel re-reads its values on the write (no subscription holds it)',
    careerReads() === before + 1, JSON.stringify(globalThis.__valueReads));
  check('the unpicked profile panel holds no rows after the change (it still fetches no set)',
    labelsIn('.prof-zones').length === 0 && !globalThis.__zoneReads.includes(''),
    JSON.stringify(labelsIn('.prof-zones')));
  check('the subscribed panels still re-read the set after the change (the cache was dropped)',
    globalThis.__zoneReads.length > readsBefore, `${readsBefore} -> ${globalThis.__zoneReads.length}`);
}

console.log('F. a write landing while the profile panel holds no subscription is picked up by the pick after it');
{
  const before = careerReads();
  globalThis.__zones.sets[MAP] = SET_C;
  fireZoneSetsChanged();
  await settle();
  const sel = rootOf('.prof-zones').querySelector('#zone-map');
  sel.value = MAP;
  sel.dispatchEvent(new dom.window.Event('change', { bubbles: true }));
  await settle();
  // THE U-P3-1 pin: the values read ran once for the write (while nothing was subscribed),
  // and the pick after it adds none — without the epoch the count never moves, and the cells
  // would show the pre-write rows keyed by the OLD set's positions under the new set's labels.
  check('the write re-read the career values while no subscription was held',
    careerReads() === before + 1,
    `before ${before}: ${JSON.stringify(globalThis.__valueReads)}`);
  check('picking the map after the write shows the new set\'s labels',
    JSON.stringify(labelsIn('.prof-zones')) === JSON.stringify(['Kilo Zone', 'Lima Zone']),
    JSON.stringify(labelsIn('.prof-zones')));
  check('the pick itself adds no values read (the first-delivery guard still holds)',
    careerReads() === before + 1,
    JSON.stringify(globalThis.__valueReads));
}

console.log('G. a values read settling before the labels never draws a fresh value under the old set\'s names');
{
  // The write moves the epoch at once, but the meta read (the labels) is gated here, so the
  // values read issued in the same flush settles FIRST — the window in which a fresh number
  // could be drawn in a row still labelled with the previous set's zone names. __valueGen
  // moves every stored value by 100, so "fresh" is visible in the DOM.
  const oldLabels = labelsIn('.match-zones');
  globalThis.__valueGen = 1;
  let releaseMeta;
  globalThis.__zoneGate = new Promise((r) => (releaseMeta = r));
  globalThis.__zones.sets[MAP] = SET_B;
  const readsBefore = globalThis.__valueReads.length;
  fireZoneSetsChanged();
  flushSync(); // the epoch moved: the values effect re-runs; the labels are still set C's
  await sleep(10); // the values read settles while zoneMeta still holds the old set
  flushSync();
  const held = rowsIn('.match-zones');
  check(
    'no fresh value is drawn in a row whose label is still the old set\'s',
    !held.some((row) => oldLabels.includes(row[0]) && row.slice(1).some((v) => Number(v) >= 100)),
    JSON.stringify(held),
  );
  releaseMeta();
  globalThis.__zoneGate = null;
  await settle();
  const after = rowsIn('.match-zones');
  check(
    'once the labels land the fresh values show under the new set\'s labels',
    JSON.stringify(labelsIn('.match-zones')) === JSON.stringify(['Xray Zone', 'Yankee Zone', 'Zulu Zone']) &&
      after[0][1] === '101',
    `${JSON.stringify(after)} labels=${JSON.stringify(labelsIn('.match-zones'))}`,
  );
  check(
    'the write cost one values read per panel (the gate never doubles it)',
    globalThis.__valueReads.length === readsBefore + 3,
    `reads ${readsBefore} -> ${globalThis.__valueReads.length}`,
  );
}

// --- G2. the label gate holds in ALL THREE panels ----------------------------------------
// Section G above observes only the match panel, so dropping `if (!labelsStale)` from the
// map or the profile panel passed: their gated window is never sampled, and the effect's
// re-issue after the labels land keeps the final DOM and the read counts correct.
// What each panel's two checks actually pin:
//   * the ISSUE half — without `if (!labelsStale)` at issue the panel issues while stale,
//     its apply holds the unit, and nothing re-runs the effect when the labels arrive, so
//     the panel would sit at its pending state forever (the "once the labels land" check
//     fails on its own);
//   * the gated-window check is only a JOINT pin of both halves. In this flow no values
//     read is in flight across the write — the issue hold blocks every post-write issue,
//     and section G's reads settled during its `await settle()` — so with the APPLY-time
//     hold alone deleted the window holds no fresh value to draw and the check still
//     passes. Only removing both halves trips it.
// G3 below closes that gap: it delivers a values read INSIDE the window, which is what the
// apply-time hold alone is pinned by.
console.log('G2. the labels-gated window and the landing are pinned on every panel');
{
  const rowsOf = rowsIn;
  const oldLabels = labelsIn('.match-zones'); // all three panels still draw section G's set (three zones)
  globalThis.__valueGen = 2;
  let releaseMeta;
  globalThis.__zoneGate = new Promise((r) => (releaseMeta = r));
  globalThis.__zones.sets[MAP] = SET_C; // a different SHAPE (two zones) again, so a stale label set cannot pass
  const readsBefore = globalThis.__valueReads.length;
  fireZoneSetsChanged();
  flushSync(); // the epoch moved: the values effects re-run; the labels are still the previous set's
  await sleep(10); // the values reads settle while zoneMeta still holds the old set
  flushSync();
  for (const [cls, name] of [['.map-zones', 'map-zones'], ['.prof-zones', 'profile-zones']]) {
    const held = rowsOf(cls);
    check(
      `${name} draws no fresh value in a row labelled with the old set's zone (gated window)`,
      held.length > 0 && !held.some((row) => oldLabels.includes(row[0]) && row.slice(1).some((v) => Number(v) >= 200)),
      JSON.stringify(held),
    );
  }
  releaseMeta();
  globalThis.__zoneGate = null;
  await settle();
  for (const [cls, name] of [['.map-zones', 'map-zones'], ['.prof-zones', 'profile-zones']]) {
    const after = rowsOf(cls);
    check(
      `${name} draws the fresh values once the labels land`,
      JSON.stringify(labelsIn(cls)) === JSON.stringify(['Kilo Zone', 'Lima Zone']) && after[0][1] === '201',
      `${JSON.stringify(after)} labels=${JSON.stringify(labelsIn(cls))}`,
    );
  }
  check(
    'the second write also cost one values read per panel',
    globalThis.__valueReads.length === readsBefore + 3,
    `reads ${readsBefore} -> ${globalThis.__valueReads.length}`,
  );
}

// --- G3. the apply-time hold with a values read in flight across the write --------------
// G2's window holds no in-flight values read, so its gated-window check pins the
// apply-time half only jointly with the issue half. This section closes that: each panel's
// values read is ISSUED while the labels are still current (a kind change) and held, a
// write lands, and the held read is DELIVERED inside the gated window — after the epoch has
// moved, before the effect's re-run flushes. The apply-time hold must drop it there;
// without it the new generation's numbers are drawn in rows still labelled with the
// previous set's zones.
console.log('G3. a values read delivered inside the window never lands under the old labels');
{
  const rowsOf = rowsIn;
  const PANELS = [['.match-zones', 'match-zones'], ['.map-zones', 'map-zones'], ['.prof-zones', 'profile-zones']];
  const oldLabels = labelsIn('.match-zones'); // all three panels still draw section G2's set
  const readsBefore = globalThis.__valueReads.length;
  globalThis.__valueGate = { held: [] };
  for (const [cls] of PANELS) setKind(cls, 'presence'); // a kind change issues a read per panel
  flushSync();
  check('the kind change issued one values read per panel, held by the driver',
    globalThis.__valueReads.length === readsBefore + 3 && globalThis.__valueGate.held.length === 3,
    `reads ${readsBefore} -> ${globalThis.__valueReads.length}, held=${globalThis.__valueGate.held.length}`);
  globalThis.__valueGen = 3; // the held reads carry the NEW generation when they are delivered
  let releaseMeta;
  globalThis.__zoneGate = new Promise((r) => (releaseMeta = r));
  globalThis.__zones.sets[MAP] = SET_B; // a different SHAPE again (three zones)
  const held = globalThis.__valueGate.held;
  // One synchronous block: the deliveries queue their settles, the write then moves the
  // epoch, and the effect's re-run follows — so the settles run with the epoch already
  // moved and the labels still the previous set's. Nothing may flush before them.
  for (const deliver of held) deliver();
  fireZoneSetsChanged();
  globalThis.__valueGate = null;
  await sleep(10); // the delivered reads settle, then the effect re-runs and issues nothing
  flushSync();
  for (const [cls, name] of PANELS) {
    const heldRows = rowsOf(cls);
    check(
      `${name} drops the read delivered inside the window (the apply-time hold)`,
      heldRows.length > 0 && !heldRows.some((row) => oldLabels.includes(row[0]) && row.slice(1).some((v) => Number(v) >= 300)),
      JSON.stringify(heldRows),
    );
  }
  releaseMeta();
  globalThis.__zoneGate = null;
  await settle();
  for (const [cls, name] of PANELS) {
    const after = rowsOf(cls);
    check(
      `${name} shows the fresh values once the labels land`,
      JSON.stringify(labelsIn(cls)) === JSON.stringify(['Xray Zone', 'Yankee Zone', 'Zulu Zone']) && after[0][1] === '301',
      `${JSON.stringify(after)} labels=${JSON.stringify(labelsIn(cls))}`,
    );
  }
  check(
    'the held reads plus the landing cost one values read per panel',
    globalThis.__valueReads.length === readsBefore + 6,
    `reads ${readsBefore} -> ${globalThis.__valueReads.length}`,
  );
}

// --- H. the radar draws the set, and each surface reads the right metric ------------
// The panels no longer render a table: ZonesRadar draws the zones on the radar (each zone
// filled at its figure and labelled with its name and "<kind>: <figure>") and carries the
// text list a screen reader gets. What the earlier sections pinned about the DATA is
// re-pointed at that list; what a table could never show — the drawing itself, the floor
// control, and WHICH metric each surface reads — is pinned here. A jsdom canvas paints no
// pixels, so the draw is asserted through its fillText calls (the recording above).
console.log('H. the radar draws each zone with its figure, and each surface reads its own metric');
{
  const drawn = () => lastDrawn();
  // A fresh recording over the pack stub's two floors: the selector is there
  // because the pack is multi-floor, and the zones' height bounds (fixture
  // note) place them — Xray and Yankee sit on the LOWER floor, Zulu carries
  // no Z so the band cannot place it and it draws on both.
  frames.length = 0;
  const floor = rootOf('.match-zones').querySelector('#zr-floor');
  check('the multi-floor pack offers a floor selector on the radar',
    !!floor && floor.options.length === 2,
    floor ? `options=${floor.options.length}` : 'no #zr-floor');
  check('every panel with a map mounts a radar canvas with its text list',
    !!rootOf('.match-zones').querySelector('.heat-canvas-wrap canvas') &&
      !!rootOf('.prof-zones').querySelector('.heat-canvas-wrap canvas') &&
      !!rootOf('.map-zones').querySelector('.heat-canvas-wrap canvas'),
    JSON.stringify(['.match-zones', '.prof-zones', '.map-zones'].map((c) => !!rootOf(c)?.querySelector('canvas'))));

  // THE OWNER RULING (the list mirrors the drawing): flipping the floor moves
  // the draw set to the band's zones, and the text list follows it exactly —
  // Xray and Yankee are on the Lower floor, so they leave both the radar and
  // the list; Zulu (unplaceable, drawn on every floor) stays with its figure.
  // The figures are whole-set, so the flip costs no read and moves no number,
  // and the OTHER panels keep their own floor's list.
  const readsBeforeFlip = globalThis.__valueReads.length;
  const otherPanelsBefore = [labelsIn('.map-zones'), labelsIn('.prof-zones')];
  floor.value = '1';
  floor.dispatchEvent(new dom.window.Event('change', { bubbles: true }));
  await settle();
  check('switching floors narrows the radar to that floor\'s zones',
    drawn().includes('Zulu Zone') && !drawn().includes('Xray Zone') && !drawn().includes('Yankee Zone'),
    JSON.stringify(drawn()));
  check('the text list mirrors the drawing: only the live floor\'s zones are listed, with their figures',
    JSON.stringify(rowsIn('.match-zones')) === JSON.stringify([['Zulu Zone', '303']]),
    JSON.stringify(rowsIn('.match-zones')));
  check('the other panels keep their own floor\'s list (a floor is per radar)',
    JSON.stringify([labelsIn('.map-zones'), labelsIn('.prof-zones')]) === JSON.stringify(otherPanelsBefore) &&
      JSON.stringify(otherPanelsBefore[0]) === JSON.stringify(['Xray Zone', 'Yankee Zone', 'Zulu Zone']),
    JSON.stringify([labelsIn('.map-zones'), labelsIn('.prof-zones')]));
  check('the flip reads nothing (the figures are whole-set)',
    globalThis.__valueReads.length === readsBeforeFlip,
    `reads ${readsBeforeFlip} -> ${globalThis.__valueReads.length}`);

  // Back to the default floor: the whole set draws again, each zone with its
  // figure, and the list round-trips with it.
  floor.value = '0';
  floor.dispatchEvent(new dom.window.Event('change', { bubbles: true }));
  await settle();
  check('the radar draws every zone of the active set by name',
    ['Xray Zone', 'Yankee Zone', 'Zulu Zone'].every((n) => drawn().includes(n)),
    JSON.stringify(drawn()));
  check('each drawn zone carries its figure on a second line beside its name',
    drawn().includes('Presence: 301') && drawn().includes('Presence: 302') && drawn().includes('Presence: 303'),
    JSON.stringify(drawn()));
  check('the text list round-trips back to the whole set with the same figures',
    JSON.stringify(rowsIn('.match-zones')) === JSON.stringify([
      ['Xray Zone', '301'], ['Yankee Zone', '302'], ['Zulu Zone', '303'],
    ]),
    JSON.stringify(rowsIn('.match-zones')));
  // The metric each surface reads. "All players" and the whole Maps surface take the
  // AGGREGATE metric; a view never sums the per-player rows itself (View computation).
  check('all players reads the all-players aggregate metric, never the per-player one',
    valueReadsFor('match_zone_all_presence') === 4 && valueReadsFor('match_zone_presence') === 0,
    JSON.stringify(globalThis.__valueReads));
  check('the map surface reads the all-players aggregate (it has no player selector)',
    valueReadsFor('map_zone_all_presence') === 4 && valueReadsFor('map_zone_presence') === 0,
    JSON.stringify(globalThis.__valueReads));
  // A picked player: the match panel switches to that player's own metric, and the figure
  // on the radar moves with it (the driver's per-player rows carry a +50 offset).
  frames.length = 0;
  const pSel = rootOf('.match-zones').querySelector('#zone-player');
  pSel.value = ALPHA;
  pSel.dispatchEvent(new dom.window.Event('change', { bubbles: true }));
  await settle();
  check('picking a player switches the match panel to that player\'s own metric',
    valueReadsFor('match_zone_presence') === 1,
    JSON.stringify(globalThis.__valueReads));
  check('the picked player\'s figure replaces the aggregate figure, in the list and on the radar',
    rowsIn('.match-zones')[0][1] === '351' && drawn().includes('Presence: 351'),
    `${JSON.stringify(rowsIn('.match-zones'))} drawn=${JSON.stringify(drawn())}`);
}

// --- I. an extraction announcement re-loads each mounted radar's pack -----------------
// The pack effect read `map` alone, so a radar opened while "Read CS2 data" was still
// running loaded whatever the pack files said AT THAT MOMENT — the pre-promote meta.json,
// or nothing at all (both sources 404 → the "map not found" note) — and kept it for the
// rest of the visit, while the active-zone labels beside it refreshed normally. The pack
// files are written by the extractor and announced through onAssetsChanged, so that is
// the event the effect must re-run on (ZonesRadar's packTick). The mechanical read is the
// meta.json round: one per mounted radar per announcement, and NONE for an event that
// cannot write the pack (the no-event control).
console.log('I. an assets announcement reloads every mounted radar pack exactly once');
{
  const fireAssets = () => {
    for (const cb of [...(globalThis.__assetsListeners || [])]) {
      try {
        cb();
      } catch (e) {
        errors.push(e);
      }
    }
  };
  const metaReads = () => globalThis.__metaReads;
  const radars = target.querySelectorAll('.zr').length;
  const before = metaReads();
  check(
    'three radars are mounted with a pack loaded (the control population)',
    radars === 3 && before >= radars,
    `radars=${radars} reads=${before}`,
  );
  // No-event control: a zone-set change reaches these panels (they re-read their set and
  // values) but cannot write the pack files, so it reloads nothing.
  fireZoneSetsChanged();
  await settle();
  check('a zone-set change reloads no pack', metaReads() === before, `reads ${before} -> ${metaReads()}`);
  fireAssets();
  await settle();
  check(
    'an assets announcement reloads each mounted pack exactly once',
    metaReads() === before + radars,
    `reads ${before} -> ${metaReads()} for ${radars} radars`,
  );
  const after = metaReads();
  fireAssets();
  await settle();
  check(
    'a second announcement reloads them again (nothing is remembered across events)',
    metaReads() === after + radars,
    `reads ${after} -> ${metaReads()}`,
  );
}

// Post-unmount teardown: the pack subscription must die WITH the radar —
// a leaked onAssetsChanged listener would keep reloading packs nobody is
// showing (and pile up across mounts). Section I's counter still reads
// through the same globals, so one more announcement plus the listener
// count is the whole check.
{
  const subs = (globalThis.__assetsListeners || []).length;
  const after = globalThis.__metaReads;
  unmount(app);
  for (const cb of [...(globalThis.__assetsListeners || [])]) {
    try {
      cb();
    } catch (e) {
      errors.push(e);
    }
  }
  await settle();
  check(
    'after unmount an assets announcement reloads no pack',
    globalThis.__metaReads === after,
    `reads ${after} -> ${globalThis.__metaReads}`,
  );
  check(
    'after unmount the radars\' listeners are gone from the subscription list',
    (globalThis.__assetsListeners || []).length < subs,
    `listeners ${subs} -> ${(globalThis.__assetsListeners || []).length}`,
  );
}
check('no uncaught error or rejection', errors.length === 0, errors.map(String).join(' | '));
console.log(failures === 0 ? 'ALL PASS' : `${failures} FAILURE(S)`);
process.exit(failures === 0 ? 0 : 1);
