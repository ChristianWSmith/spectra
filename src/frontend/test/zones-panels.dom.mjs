import './compile-worker-node.mjs';
import { copyClosure, fillServiceStub, freshCache } from './copy-closure.mjs';
// jsdom driver for the three Zones panels (match-zones, profile-zones, map-zones), mounted
// side by side with scripted services (no Wails backend). It pins the panels' coherence rule:
// a row's key is its POSITION in the map's ACTIVE zone set, so labels and figures must move
// together — when a zone-set write lands while a panel is mounted (Go announces it as
// spectra:zone-sets-changed) the panel re-reads BOTH the set (its labels) and the figures
// keyed by the new set's zone_key positions, INCLUDING a write that lands while no
// subscription is held (a panel at its 'all' pick, a failed meta read) — the epoch, not the
// subscription's delivery, is what makes the panel out of date.
//
// The panels read on GENERATE only (HM-ZONES item 6, mirroring HeatmapCard's machine): a
// control change, a zone-set write and a floor flip raise the stale line and read NOTHING;
// Generate / Regenerate fires exactly one server-side admitted read (GetZoneValues and its
// career/map twins) with the HeatmapFilter the heatmap sends (round range, player, side at
// round, team list, the floor's z band); Clear drops the figures back to the pre-generate
// state; Save image hands the radar's own canvas to spectra.saveCanvasPNG. The read's
// labels gate survives as an APPLY gate: a read issued before a write never lands its
// figures under the new set's names (sections G, G2, G3), so one coherent old-labels/
// old-figures frame stands until Regenerate.
//
// The panels DRAW their zones (components/ZonesRadar.svelte), so the labels a table used to
// hold are now two things: the canvas's fillText (recorded below — a jsdom canvas paints no
// pixels, but it does report its draw calls) and the radar's text list (.zr-list, the
// canvas's text alternative). Section H pins the drawing itself: the floor control, each
// zone's name and figure on the radar, and the GRAIN each surface shows (the all-players
// fold for "All players" and for Maps, never a sum the view could have done itself).
// Section J pins the radar's pan/zoom (lib/radarview.js): the wheel zooms-to-cursor and is
// preventDefault-ed, the middle-button drag translates the stage's draw (and claims
// nothing else — the floor select is untouched), the draw never becomes a context
// transform, the label fonts keep their screen size under zoom, a label's anchor moves
// with the view, and neither gesture reads a figure or raises the stale line.
// Section K pins where the floating control cluster renders: at the PANEL's root, outside
// the radar's wrap (the wrap is capped by --radar-h × aspect, so its corner is not the
// panel's), the way HeatmapCard renders its own .heat-foot in the card's section.
// Section A0 pins the loading-line freeze on the FIRST load (pack reads held in the
// driver: no "loading map pack…" line, no ctx touch, exactly one paint per radar after
// the release), section A/B the reserve's fill-model parity (the pre-map blank box and
// the loaded radar box read through one computed-style function must be identical), and
// section L the same freeze over a held pack reload (the pack flow a map/set switch
// takes): no line, no redraw in flight, exactly one repaint each after the release.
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

const dir = freshCache('zones-panels');
const S = await import(STRINGS);
// The three panels and everything they reach are copied by closure (test/copy-closure.mjs);
// services.js is scripted below and never walked.
copyClosure({
  dir,
  entries: [
    'builtins/match/MatchZones.svelte',
    'builtins/profile/ProfileZones.svelte',
    'builtins/map/MapZones.svelte',
    'components/HeatmapCard.svelte',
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
  // write's epoch, but resolves when the driver releases it — the labels land after the figures.
  const gate = globalThis.__zoneGate;
  return gate ? gate.then(() => set) : Promise.resolve(set);
};
export const invalidate = () => {};
// A component's own zones kind (services.js): the rows the driver scripts, the binds the statement
// reads, and the list reads, recorded.
export const getUserZoneValues = (scope, def, filter) => {
  (globalThis.__userZoneReads = globalThis.__userZoneReads || []).push({ scope, def, filter });
  return Promise.resolve(globalThis.__userZoneRows || []);
};
export const getUserZoneFilters = (def) => {
  (globalThis.__userZoneFilterReads = globalThis.__userZoneFilterReads || []).push(def);
  return Promise.resolve(globalThis.__userZoneBinds || []);
};
export const getUserZoneEvents = (scope, def, zone, filter, limit, offset) => {
  (globalThis.__userZoneEventReads = globalThis.__userZoneEventReads || []).push({ scope, def, zone, filter, limit, offset });
  return Promise.resolve({ rows: [], total: 0, truncated: false, limit: 50, offset: 0 });
};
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
// The Match zone click's results read (ZoneEvents, scope kind match): recorded, and answered with no rows.
export const getMatchHeatmapEvents = (...args) => {
  (globalThis.__matchEventReads = globalThis.__matchEventReads || []).push({ args });
  return Promise.resolve({ rows: [], rosters: {}, total: 0, truncated: false, limit: 50, offset: 0 });
};
// The Map and Profile zone clicks' results reads (ZoneEvents, scopes map and career): recorded the same way.
export const getMapHeatmapEvents = (...args) => {
  (globalThis.__mapEventReads = globalThis.__mapEventReads || []).push({ args });
  return Promise.resolve({ rows: [], rosters: {}, total: 0, truncated: false, limit: 50, offset: 0 });
};
export const getCareerHeatmapEvents = (...args) => {
  (globalThis.__careerEventReads = globalThis.__careerEventReads || []).push({ args });
  return Promise.resolve({ rows: [], rosters: {}, total: 0, truncated: false, limit: 50, offset: 0 });
};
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
const keyHarnessSrc = `<script>
  import MatchZones from './builtins/match/MatchZones.js';
  import ProfileZones from './builtins/profile/ProfileZones.js';
  let { spectra } = $props();
  let ctx = $state(globalThis.__initCtx);
  globalThis.__setCtx = (c) => {
    ctx = c;
  };
</script>
<div class="hz"><MatchZones {spectra} context={ctx} /></div>
<div class="pz"><ProfileZones {spectra} context={ctx} /></div>`;
compileTo(strip(keyHarnessSrc), 'keyharness.svelte', join(dir, 'keyharness.js'));
const keyHeatSrc = `<script>
  import HeatmapCard from './components/HeatmapCard.js';
  import { KIND_GROUPS } from './heatmapshared.js';
  let { spectra } = $props();
  let key = $state(globalThis.__heatInitKey);
  globalThis.__setHeatKey = (k) => {
    key = k;
  };
</script>
<div class="hc"><HeatmapCard {spectra} map="de_mirage" registryKey={key} generate={globalThis.__heatGenerate} showMap={false} showTeam={false} showPlayer={false} kindGroups={KIND_GROUPS} defaultKind="kd" showRoundRange={false} /></div>`;
compileTo(strip(keyHeatSrc), 'keyheat.svelte', join(dir, 'keyheat.js'));
// A component's zones view (the custom-view composition): the card's controls, the radar, and the
// rows the view reads through getUserZoneValues as the radar's unit.
const userZonesSrc = `<script>
  import ZonesRadar from './components/ZonesRadar.js';
  import HeatControls from './components/HeatControls.js';
  import { subscribeActiveZones } from './activezones.svelte.js';
  import { getUserZoneValues } from './services.js';
  import { zoneUnit } from './builtins/match/panelhelpers.js';
  let { map, scope, def, kinds } = $props();
  let zoneMeta = $state(null);
  let unit = $state([]);
  let kind = $state('user:zz');
  $effect(() => subscribeActiveZones(map, (m) => { zoneMeta = m; }));
  $effect(() => {
    getUserZoneValues(scope, def, { roundFrom: -1, roundTo: -1 }).then((rows) => { unit = zoneUnit(rows); });
  });
</script>
<div class="uz">
  <HeatControls bind:kind {kinds} kindsLabel="Mine" showMap={true} showTeam={true} showPlayer={true} showRoundRange={true} />
  <ZonesRadar {map} {zoneMeta} {unit} subject="" kind={kind} format="count" />
</div>`;
compileTo(strip(userZonesSrc), 'userzones.svelte', join(dir, 'userzones.js'));

const { mount, unmount, flushSync } = await import('svelte');
const viewstate = await import(pathToFileURL(join(dir, 'viewstate.svelte.js')).href);
const { default: Harness } = await import(pathToFileURL(join(dir, 'harness.js')).href);
const { default: KeyHarness } = await import(pathToFileURL(join(dir, 'keyharness.js')).href);
const { default: KeyHeat } = await import(pathToFileURL(join(dir, 'keyheat.js')).href);
const { default: UserZones } = await import(pathToFileURL(join(dir, 'userzones.js')).href);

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
const click = (el) => el && el.dispatchEvent(new dom.window.MouseEvent('click', { bubbles: true }));
const setSel = (el, v) => {
  el.value = v;
  el.dispatchEvent(new dom.window.Event('change', { bubbles: true }));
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
const BRAVO = '76561198000000002';
// The scoreboard: two humans and one bot. The WHOLE scoreboard is the roster the team
// filter's membership is built from (HeatmapsPanel's own read — bots included), while the
// player picker takes the humans only (listedPlayers).
const SCOREBOARD = [
  { steamId: ALPHA, name: 'Alpha', side: 'ct', isBot: false },
  { steamId: BRAVO, name: 'Bravo', side: 't', isBot: false },
  { steamId: 'BOT-1', name: 'Bot', side: 't', isBot: true },
];
const ROWS = SCOREBOARD.filter((p) => !p.isBot).map((p) => [p.steamId, p.name, p.side]);

// The zone-value response: BOTH grains ride every read (zonevalues.go) — the subject ""
// all-players fold and the per-subject rows — so a panel that summed rows instead of
// reading its grain would show a different number. The per-subject match rows carry a +50
// offset so a player pick is visible in the DOM apart from the fold figures. __valueGen
// (the driver bumps it with a write) moves every figure by 100, so a FRESH figure is
// distinguishable in the DOM from the one the previous set's frame showed.
const rowsFor = (surface) => {
  const gen = globalThis.__valueGen || 0;
  const perSubject = surface === 'match' ? 50 : 0;
  return [0, 1, 2].flatMap((i) => [
    { subject: '', dim: `${MAP}|${i}`, value: i + 1 + 100 * gen },
    { subject: ALPHA, dim: `${MAP}|${i}`, value: i + 1 + perSubject + 100 * gen },
  ]);
};
globalThis.__zones = { sets: { [MAP]: SET_A } };
globalThis.__zoneReads = []; // getActiveZoneSet reads (the labels)
globalThis.__valueReads = []; // { surface, kind, filter } per zone-value read
globalThis.__metricReads = []; // stored-metric reads — the panels must issue NONE

// The read API the panels consume: the whole-record reads as state slots, the metric
// catalogue (the figure's format) and the three zone-value reads. Every zone read is
// recorded so the driver can count them; __valueGate holds a read's DELIVERY so a read can
// settle inside a gated window with the write already landed (rowsFor runs at delivery, so
// the generation the driver bumps while the read is held is what it carries).
const zoneValueRead = (surface, kindOf, filterOf) => (...args) => {
  globalThis.__valueReads.push({ surface, kind: kindOf(args), filter: filterOf(args) });
  const gate = globalThis.__valueGate;
  if (gate) return new Promise((resolve) => gate.held.push(() => resolve(rowsFor(surface))));
  if (globalThis.__zoneValueFails > 0) {
    globalThis.__zoneValueFails--;
    return Promise.reject(new Error('scripted zone read failure'));
  }
  return Promise.resolve(rowsFor(surface));
};
const slot = (value) => ({ done: Promise.resolve({ state: 'ok', value }) });
const slotOf = (fn) => (...args) => ({ done: fn(...args).then((v) => ({ state: 'ok', value: v })) });
// The metric catalogue the panels read their figure FORMAT from. Every name is
// mapped to 'int' by the listMetrics stub below — including the K/D folds, whose
// real catalogue tag is float2 — so a figure renders as the integer the fixture
// stores whatever kind is chosen.
const METRICS = [
  'match_zone_all_presence', 'match_zone_all_kills', 'match_zone_kd', 'match_zone_all_kd',
  'match_zone_presence', 'match_zone_kills',
  'career_zone_presence', 'career_zone_kills', 'career_zone_kd',
  'map_zone_all_presence', 'map_zone_all_kills', 'map_zone_all_kd',
];
const spectra = Object.freeze({
  report: (e) => errors.push(e),
  // Recorded, not dropped: a zone click must open the results popup and never navigate.
  navigate: (...a) => {
    (globalThis.__navs = globalThis.__navs || []).push(a);
  },
  track: (p) => p,
  queryAsReady: async (sql) => ({ columns: [], rows: ROWS.map((r) => [...r]) }),
  readMetricsAsReady: (names, onRead) => {
    globalThis.__metricReads.push([...names]);
    for (const n of names) onRead(n, { state: 'fresh', error: '', doc: '', value: null, rows: [] });
    return Promise.resolve();
  },
  saveCanvasPNG: async (canvas, filename) => {
    globalThis.__saves.push({ canvas, filename });
  },
  stateful: Object.freeze({
    getMatch: () => slot({ id: 7, map: MAP, sideSwitches: 0, tickRate: 64 }),
    getScoreboard: () => slot(SCOREBOARD.map((p) => ({ ...p }))),
    getRounds: () => slot([]),
    listMetrics: () => slot(METRICS.map((n) => ({ name: n, format: 'int' }))),
    listMapNames: () => slot([MAP, 'de_dust2']),
    listPlayers: () => slot(ROWS.map(([steamId, name]) => ({ steamId, name }))),
    getZoneValues: slotOf(zoneValueRead('match', (a) => a[1], (a) => a[2])),
    getCareerZoneValues: slotOf(zoneValueRead('career', (a) => a[2], (a) => a[3])),
    getMapZoneValues: slotOf(zoneValueRead('map', (a) => a[1], (a) => a[2])),
  }),
});
globalThis.__saves = [];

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

// The pack-read gate (sections A0 and L): while it is armed every meta.json
// call PARKS instead of answering, so a pack read can be held open across a
// set of assertions — the flight window the freeze pins measure. Releasing
// drains the parked calls into the stub above (which still counts every
// read), so a release costs the reads nothing.
const heldPackReads = [];
let packReadsHeld = false;
const realFetch = globalThis.fetch;
globalThis.fetch = (url, ...rest) => {
  const run = () => realFetch(url, ...rest);
  if (packReadsHeld && String(url).includes('meta.json')) {
    return new Promise((resolve) => heldPackReads.push(() => resolve(run())));
  }
  return run();
};
const holdPackReads = () => {
  packReadsHeld = true;
};
const releasePackReads = () => {
  packReadsHeld = false;
  for (const release of heldPackReads.splice(0)) release();
};

// The radar draws through this recording context: each clearRect starts a frame and every
// fillText in it is a drawn label — the zone's name, then its "<kind>: <figure>" line. A
// jsdom canvas paints no pixels, so the DRAW is asserted through its calls; the colour and
// geometry maths are unit tested (src/lib/components/zoneramp.test.js) instead.
const frames = [];
const frame = () => frames[frames.length - 1] || [];
const lastDrawn = () => [...frames].reverse().find((f) => f.length) || [];
const drawn = () => lastDrawn();
// The pan/zoom section also reads the stage's fillRect destination (the
// view rect), every font the draw sets (the chrome that must keep its
// screen size under zoom), the fillText positions (labels follow the
// view) and any setTransform (the view must never become a context
// transform — a CSS/context transform would break the client → px reads).
const stageRects = []; // fillRect args — the stage's view rect
const fontSets = []; // ctx.font = … (label fonts and the placer's measure)
const textPos = []; // { text, x, y } per fillText
const measureCalls = []; // measureText texts — the label placer's search (one per font step)
const xforms = []; // setTransform args
// Per-canvas clearRect counts (sections A0 and L): a paint always clears the
// backing store first, so a count per canvas element is "how many frames has
// THIS radar painted" — the freeze pins read it to prove that a held pack
// read paints nothing and that releasing it paints exactly once per radar.
const clearsByCanvas = new Map();
const clearsOfCanvas = (el) => (el ? clearsByCanvas.get(el) || 0 : -1);
dom.window.HTMLCanvasElement.prototype.getContext = function () {
  const el = this;
  return new Proxy(
    {},
    {
      get: (t, k) =>
        k in t
          ? t[k]
          : k === 'measureText'
            ? (...a) => {
                measureCalls.push(a[0]);
                return { width: 0 };
              }
            : (...a) => {
                if (k === 'clearRect') {
                  frames.push([]);
                  clearsByCanvas.set(el, (clearsByCanvas.get(el) || 0) + 1);
                } else if (k === 'fillText') {
                  frame().push(a[0]);
                  textPos.push({ text: a[0], x: a[1], y: a[2] });
                } else if (k === 'fillRect') stageRects.push(a);
                else if (k === 'setTransform') xforms.push(a);
              },
      set: (t, k, v) => {
        if (k === 'font') fontSets.push(v);
        t[k] = v;
        return true;
      },
    },
  );
};

const target = document.createElement('div');
document.body.appendChild(target);
viewstate.resetViewState();
// First load under a held pack read (section A0): every radar mounts with its
// meta.json read parked, so the flight window starts at mount.
holdPackReads();
const app = mount(Harness, { target, props: { spectra, context: { matchId: 7, steamId: ALPHA, round: null, mapName: MAP } } });
await settle();

const rootOf = (cls) => target.querySelector(cls);
// The panels DRAW their zones, so the labels a table's first column used to hold are the
// radar's TEXT LIST: one <li> per zone of the active set, carrying the zone's name and its
// figure as two spans — the two fields the table's row carried.
const zoneItems = (cls) => [...(rootOf(cls)?.querySelectorAll('.zr-list li') || [])];
const labelsIn = (cls) => zoneItems(cls).map((li) => text(li.children[0]));
const rowsIn = (cls) => zoneItems(cls).map((li) => [...li.children].map(text));
// The shared control group's ids (components/HeatControls.svelte — the same ids the
// heatmap card renders, HM-ZONES item 5).
const setKind = (cls, kind) => setSel(rootOf(cls)?.querySelector('#heat-kind'), kind);
const setSide = (cls, side) => setSel(rootOf(cls)?.querySelector('#heat-side'), side);
const generateBtn = (cls) => rootOf(cls)?.querySelector('.heat-generate');
const staleIn = (cls) => !!rootOf(cls)?.querySelector('.heat-stale');
const generateOn = async (cls) => {
  click(generateBtn(cls));
  await settle();
};
const readsFor = (surface, kind) =>
  globalThis.__valueReads.filter((r) => r.surface === surface && (kind == null || r.kind === kind)).length;
const careerReads = () => readsFor('career');
const clickAlphaOn = async (cls) => {
  const cv = rootOf(cls).querySelector('canvas.heat-canvas');
  cv.getBoundingClientRect = () => ({
    left: 0, top: 0, right: cv.width, bottom: cv.height, width: cv.width, height: cv.height, x: 0, y: 0,
  });
  const idx = textPos.map((t) => t.text).lastIndexOf('Alpha Zone');
  const name = textPos[idx];
  const fig = textPos[idx + 1];
  const hit = { x: name.x, y: (name.y + fig.y) / 2 };
  const at = (type) =>
    new dom.window.PointerEvent(type, { clientX: hit.x, clientY: hit.y, bubbles: true, button: 0, pointerId: 9 });
  cv.dispatchEvent(at('pointerdown'));
  cv.dispatchEvent(at('pointerup'));
  await settle();
  dom.window.document.querySelector('.preview-close')?.dispatchEvent(new dom.window.MouseEvent('click', { bubbles: true }));
  await settle();
};
const lastRead = (surface) => [...globalThis.__valueReads].reverse().find((r) => r.surface === surface);
const fireZoneSetsChanged = () => {
  for (const cb of [...(globalThis.__zoneEvents['spectra:zone-sets-changed'] || [])]) cb({});
};

// --- A0. the first load holds the empty box while its pack reads are in flight ---
// The owner's flash: zones flashed "loading map pack…" before the radar
// appeared. The first load under a HELD pack read is the flight window: no
// line may render (a fast flight must never paint it), and no radar may touch
// its ctx at all — the reserved empty box stands. Releasing the reads is the
// settle: each mounted radar then paints EXACTLY once (the match and map
// radars; the profile is still pre-map and its reserve never paints).
console.log('A0. the first load holds the empty box while its pack reads are in flight');
{
  const panelRadar = (cls) => rootOf(cls)?.querySelector('canvas.heat-canvas');
  const loadingLine = () => text(target).includes(S.heatmaps.loadingMapPack);
  check(
    'no "loading map pack…" line while the pack reads are in flight (a fast flight never paints it)',
    !loadingLine(),
    text(target).slice(0, 160),
  );
  check(
    'no radar touches its ctx while the pack reads are in flight (the reserved empty box stands)',
    ['.match-zones', '.map-zones', '.prof-zones'].every((cls) => clearsOfCanvas(panelRadar(cls)) === 0),
    JSON.stringify(
      Object.fromEntries(['.match-zones', '.map-zones', '.prof-zones'].map((c) => [c, clearsOfCanvas(panelRadar(c))])),
    ),
  );
  releasePackReads();
  await settle();
  const painted = Object.fromEntries(['.match-zones', '.map-zones', '.prof-zones'].map((c) => [c, clearsOfCanvas(panelRadar(c))]));
  check(
    'exactly one paint per radar after the reads settle (the match and the map radars; the profile reserve paints never)',
    painted['.match-zones'] === 1 && painted['.map-zones'] === 1 && painted['.prof-zones'] === 0,
    JSON.stringify(painted),
  );
}

// The box's sizing INPUTS, read as computed styles: jsdom lays nothing out
// AND loads no stylesheet, so what a box's size is MADE of here is the fitRadar
// cap and aspect on the .zr root plus the canvas attributes that give the wrap
// its height — the stylesheet's width cap itself is pinned by rule read (see
// section A). Sections A and B feed the SAME function the reserved blank and
// the loaded radar, so their records are directly comparable (the fill-model
// parity pin).
const boxInputs = (wrap) => {
  const zr = wrap && wrap.closest('.zr');
  const zrCs = zr ? getComputedStyle(zr) : null;
  const cv = wrap && wrap.querySelector('canvas');
  return {
    zr: !!zr,
    radarH: zrCs ? zrCs.getPropertyValue('--radar-h').trim() : '',
    aspect: zrCs ? zrCs.getPropertyValue('--heat-aspect').trim() : '',
    canvas: cv ? `${cv.getAttribute('width')}x${cv.getAttribute('height')}` : '',
  };
};

console.log("A. the panels mount with the active set's labels and read nothing until Generate");
{
  check("match-zones lists set A's zone labels in the set's order",
    JSON.stringify(labelsIn('.match-zones')) === JSON.stringify(['Alpha Zone', 'Bravo Zone']),
    JSON.stringify(labelsIn('.match-zones')));
  check("map-zones lists set A's zone labels",
    JSON.stringify(labelsIn('.map-zones')) === JSON.stringify(['Alpha Zone', 'Bravo Zone']),
    JSON.stringify(labelsIn('.map-zones')));
  check('profile-zones waits at its map pick (no list — the reserved frame draws no radar)',
    !rootOf('.prof-zones')?.querySelector('.zr-list') && text(rootOf('.prof-zones')).length > 0,
    text(rootOf('.prof-zones')).slice(0, 120));
  // The pre-map note is gone from the PROFILE arm only (owner, 2026-12-12): the
  // reserved radar frame is the affordance while it waits. The string was this
  // panel's own — neither MapZones ("No map is selected.") nor MatchZones
  // ("map name unknown — zones unavailable") ever rendered it.
  check('profile-zones draws no pre-map note while it waits',
    !/Choose a map to see its zones/.test(text(rootOf('.prof-zones'))),
    text(rootOf('.prof-zones')).slice(0, 120));
  // A zone click is inert while no map is picked: the reserved radar has no zone to hit,
  // so a bare left click opens no events popup (ZoneEvents renders only on a request).
  {
    const pcv = rootOf('.prof-zones').querySelector('canvas.heat-canvas');
    const at = (type) => new dom.window.PointerEvent(type, { clientX: 5, clientY: 5, bubbles: true, button: 0, pointerId: 7 });
    pcv.dispatchEvent(at('pointerdown'));
    pcv.dispatchEvent(at('pointerup'));
    await settle();
    check('a bare left click on the no-map zone radar opens no events popup',
      !dom.window.document.querySelector('.preview-overlay'),
      'a .preview-overlay opened on a no-map zone click');
  }
  // …and it RESERVES the radar's frame while it waits (the heatmaps' rule,
  // item: the layout must not jump when the map is picked): the reserve is
  // ZonesRadar's OWN frame in its no-map state — .zr with fitRadar's
  // --radar-h cap, the pre-pack --heat-aspect and the .heat-canvas-wrap
  // width cap — never a hand-written box. Every input that sizes the blank
  // is captured here as a computed-style record and compared with the
  // loaded radar's in section B (the fill-model parity ruling: the blank
  // box must BE the loaded box).
  const profReserve = rootOf('.prof-zones')?.querySelector('.heat-radar-reserve');
  const reserveBox = boxInputs(profReserve);
  check(
    'profile-zones reserves its radar frame pre-map (ZonesRadar\'s own chain: fitRadar cap, pre-pack aspect, canvas height)',
    reserveBox.zr && reserveBox.radarH !== '' && reserveBox.aspect !== '' && reserveBox.canvas !== '',
    JSON.stringify(reserveBox),
  );
  globalThis.__reserveBox = reserveBox;
  // The WIDTH half of the model is the stylesheet's (jsdom loads no
  // stylesheet, so it is pinned by rule read the way heatmap-layer reads
  // it): one .heat-canvas-wrap rule caps both the blank wrap and the loaded
  // radar's wrap — width 100% bounded by --radar-h × --heat-aspect — so the
  // two caps resolve identically once the vars above match.
  const m3a = readFileSync(new URL('../public/style-m3a.css', import.meta.url), 'utf8');
  const wrapRule = /^\s*\.heat-canvas-wrap\s*\{([^}]*)\}/m.exec(m3a);
  check(
    'the blank wrap and the loaded wrap share the ONE width model (the .heat-canvas-wrap cap rule)',
    !!wrapRule &&
      /max-width:\s*calc\(var\(--radar-h, 60vh\) \* var\(--heat-aspect, 1\)\)/.test(wrapRule[1]) &&
      /width:\s*100%/.test(wrapRule[1]),
    wrapRule ? wrapRule[1].replace(/\s+/g, ' ').trim() : 'no .heat-canvas-wrap rule',
  );
  // Before Generate there is no read to drill, so the zones canvas keeps the
  // default cursor (no crosshair promising a click that yields a result). The
  // crosshair arrives with a generated read (section B2).
  const zrCanvas = rootOf('.match-zones')?.querySelector('canvas.heat-canvas');
  check('the zones radar canvas keeps the default cursor before Generate (nothing to drill yet)',
    !!zrCanvas && zrCanvas.style.cursor === 'default',
    zrCanvas ? zrCanvas.style.cursor : 'no canvas');
  // The unpicked panel still offers Generate (as Profile → Heatmaps does), disabled
  // until a map is picked; Clear and Save stay gated on a generated read, so they
  // are not rendered here.
  check('the unpicked panel offers Generate, disabled until a map is picked',
    !!rootOf('.prof-zones')?.querySelector('.heat-foot') &&
      !!generateBtn('.prof-zones') &&
      generateBtn('.prof-zones').disabled === true,
    text(rootOf('.prof-zones')).slice(0, 120));
  // THE NO-AUTO-READ property (item 6): mounting is a labels read only — the figures
  // come from the user's Generate, never from a mount effect.
  check('no zone-value read fires on mount (the figures wait for Generate)',
    globalThis.__valueReads.length === 0, JSON.stringify(globalThis.__valueReads));
  // MatchZones reads the stored match_round_score once on mount: the round pickers' scorelines
  // are a stored metric by design (the running score per round, not a zone figure). That is the
  // ONLY stored-metric read allowed; every other metric read (and any zone figure) still fails here.
  check('no stored-metric read fires except the match_round_score scorelines (the data layer is the zone read)',
    globalThis.__metricReads.every((names) => names.length === 1 && names[0] === 'match_round_score') &&
      globalThis.__metricReads.length <= 1,
    JSON.stringify(globalThis.__metricReads));
  check('Generate is offered before any figures on the two mapped panels',
    text(generateBtn('.match-zones')) === 'Generate' && text(generateBtn('.map-zones')) === 'Generate',
    `${text(generateBtn('.match-zones'))} / ${text(generateBtn('.map-zones'))}`);
  check('the panels carry the shared control group (kind and Side at round, the heatmap ids)',
    !!rootOf('.match-zones').querySelector('#heat-kind') &&
      !!rootOf('.match-zones').querySelector('#heat-side') &&
      !!rootOf('.prof-zones').querySelector('#heat-side') &&
      !!rootOf('.map-zones').querySelector('#heat-side'),
    'missing #heat-kind/#heat-side');
  // The team filter's roster is the WHOLE scoreboard (bots included — HeatmapsPanel's
  // getScoreboard read), while the player picker takes the humans only.
  const pSel = rootOf('.match-zones').querySelector('#heat-player');
  const names = pSel ? [...pSel.options].map((o) => o.textContent.trim()) : [];
  check('the player picker lists the humans only (the bot is filtered)',
    names.includes('Alpha') && names.includes('Bravo') && !names.includes('Bot'), names.join('|'));
  check('the set is read once for the map, and never for the unpicked profile map',
    globalThis.__zoneReads.filter((m) => m === MAP).length === 1 && !globalThis.__zoneReads.includes(''),
    JSON.stringify(globalThis.__zoneReads));
}

console.log('B. profile-zones picks its map and shows the same set, without a read');
{
  setSel(rootOf('.prof-zones').querySelector('#zone-map'), MAP);
  await settle();
  check("profile-zones lists set A's zone labels once the map is picked",
    JSON.stringify(labelsIn('.prof-zones')) === JSON.stringify(['Alpha Zone', 'Bravo Zone']),
    JSON.stringify(labelsIn('.prof-zones')));
  check('the map pick reads nothing (the figures wait for Generate)',
    globalThis.__valueReads.length === 0, JSON.stringify(globalThis.__valueReads));
  // THE FILL-MODEL PARITY (the owner's ruling): the blank box the panel
  // reserved before the pick and the box the loaded radar occupies now are
  // the SAME box under the same inputs — the same fitRadar cap, the same
  // --heat-aspect, the same stylesheet width cap, the same canvas-driven
  // height. Both records come from boxInputs (above), taken in one window
  // of the same mount, so a hand-written reserve or a divergent aspect
  // fallback fails here with both records in the message.
  const loadedBox = boxInputs(rootOf('.prof-zones')?.querySelector('.zr-wrap'));
  check(
    'the reserved blank box and the loaded radar box are identical (fill-model parity: same cap, aspect, width, height)',
    !!globalThis.__reserveBox && JSON.stringify(loadedBox) === JSON.stringify(globalThis.__reserveBox),
    `reserve=${JSON.stringify(globalThis.__reserveBox)} loaded=${JSON.stringify(loadedBox)}`,
  );
}

console.log('B2. Generate fires exactly one zone read per panel, with the floor z band on the wire');
{
  globalThis.__valueReads.length = 0;
  await generateOn('.match-zones');
  const [matchRead] = globalThis.__valueReads;
  check('exactly one read, for match 7 and the K/D kind (the default)',
    globalThis.__valueReads.length === 1 && matchRead.surface === 'match' && matchRead.kind === 'kd',
    JSON.stringify(globalThis.__valueReads.map((r) => [r.surface, r.kind])));
  check("the read carries the selected floor's z band and its unknown-Z flag (the heatmap's wire)",
    !!matchRead.filter && matchRead.filter.zMin === -1000 && matchRead.filter.zMax === -500 &&
      matchRead.filter.includeUnknownZ === true && matchRead.filter.roundFrom === -1 &&
      matchRead.filter.roundTo === -1 && matchRead.filter.steamId === '',
    JSON.stringify(matchRead.filter));
  await generateOn('.map-zones');
  check('the map panel reads its own grain (GetMapZoneValues, the map and the kind)',
    readsFor('map', 'kd') === 1 && globalThis.__valueReads.length === 2,
    JSON.stringify(globalThis.__valueReads.map((r) => [r.surface, r.kind])));
  await generateOn('.prof-zones');
  check('the profile panel reads its own grain (GetCareerZoneValues, this player and the picked map)',
    readsFor('career', 'kd') === 1 &&
      globalThis.__valueReads.length === 3,
    JSON.stringify(globalThis.__valueReads.map((r) => [r.surface, r.kind])));
  check('Generate becomes Regenerate once figures exist',
    text(generateBtn('.match-zones')) === 'Regenerate' && text(generateBtn('.prof-zones')) === 'Regenerate',
    `${text(generateBtn('.match-zones'))} / ${text(generateBtn('.prof-zones'))}`);
  check('the figures are current: no stale line yet', !staleIn('.match-zones') && !staleIn('.map-zones'),
    `${staleIn('.match-zones')} / ${staleIn('.map-zones')}`);
  const cells = rowsIn('.match-zones');
  check("the all-players fold is READ, never summed: the first zone's figure under the new key",
    cells.length === 2 && cells[0][1] === '1',
    JSON.stringify(cells));
  // After Generate with a bbox kind (kd) the radar shows the crosshair: no inline
  // override, so the stylesheet's canvas.heat-canvas crosshair stands (the heatmap's rule).
  const matchCanvasB2 = rootOf('.match-zones')?.querySelector('canvas.heat-canvas');
  const mapCanvasB2 = rootOf('.map-zones')?.querySelector('canvas.heat-canvas');
  check('after Generate with a bbox kind, the match zones canvas shows the crosshair (no inline cursor)',
    !!matchCanvasB2 && matchCanvasB2.style.cursor === '',
    matchCanvasB2 ? matchCanvasB2.style.cursor : 'no canvas');
  check('after Generate with a bbox kind, the map zones canvas shows the crosshair (no inline cursor)',
    !!mapCanvasB2 && mapCanvasB2.style.cursor === '',
    mapCanvasB2 ? mapCanvasB2.style.cursor : 'no canvas');
}

console.log('B3. a bare click on a match zone opens its results popup, keyed by the zone, and never navigates');
{
  const cv = rootOf('.match-zones').querySelector('canvas.heat-canvas');
  // jsdom has no layout: the canvas stands at its own backing size, so client px are backing px.
  cv.getBoundingClientRect = () => ({
    left: 0, top: 0, right: cv.width, bottom: cv.height, width: cv.width, height: cv.height, x: 0, y: 0,
  });
  // Alpha Zone's label is drawn inside its outline: its last fillText is a point in the zone.
  // The label block (name, then the figure line) sits on the zone's centroid: its midpoint is the hit.
  const alphaIdx = textPos.map((t) => t.text).lastIndexOf('Alpha Zone');
  const alphaName = textPos[alphaIdx];
  const alphaFig = textPos[alphaIdx + 1];
  const hit = { x: alphaName.x, y: (alphaName.y + alphaFig.y) / 2 };
  const at = (type) =>
    new dom.window.PointerEvent(type, { clientX: hit.x, clientY: hit.y, bubbles: true, button: 0, pointerId: 9 });
  const navsBefore = (globalThis.__navs || []).length;
  globalThis.__matchEventReads = [];
  cv.dispatchEvent(at('pointerdown'));
  cv.dispatchEvent(at('pointerup'));
  await settle();
  const reads = globalThis.__matchEventReads;
  check('the zone click reads the match results once, for match 7 and the generated kind',
    reads.length === 1 && reads[0].args[0] === 7 && reads[0].args[1] === 'kd',
    JSON.stringify(reads.map((r) => r.args.slice(0, 2))));
  check('the click box carries the zone key (Alpha is the first zone of the set)',
    reads.length === 1 && reads[0].args[3] && reads[0].args[3].zone === 0 &&
      reads[0].args[3].minX === 0 && reads[0].args[3].maxX === 10,
    reads.length === 1 ? JSON.stringify(reads[0].args[3]) : 'no read');
  check('the click filter is the generated figure\'s filter (the population the figure counts)',
    reads.length === 1 && JSON.stringify(reads[0].args[2]) === JSON.stringify(lastRead('match').filter),
    reads.length === 1 ? JSON.stringify(reads[0].args[2]) : 'no read');
  check('the results popup opens over the radar', !!dom.window.document.querySelector('.preview-overlay'));
  check('the zone click does not navigate (the replay is not opened)',
    (globalThis.__navs || []).length === navsBefore, JSON.stringify((globalThis.__navs || []).slice(navsBefore)));
  dom.window.document.querySelector('.preview-close')?.dispatchEvent(new dom.window.MouseEvent('click', { bubbles: true }));
  await settle();
  check('closing the popup leaves no overlay open', !dom.window.document.querySelector('.preview-overlay'));
}

// B4 — the zone popup lists the population the clicked figure counts, on every zones surface:
// the controls the figures were GENERATED under (side at round, roster, round range, floor band)
// are the popup's filter, whatever the controls say after Generate.
console.log('B4. the zone popup follows the generated settings on every surface (side, floor, team, then a control change)');
{
  // Match: side at round ct, the team roster (finalTeam) t, the floor band; then a side change.
  globalThis.__valueReads.length = 0;
  globalThis.__matchEventReads = [];
  const matchPanel = rootOf('.match-zones');
  const floorOpts = matchPanel.querySelector('#heat-floor')?.options.length || 0;
  if (floorOpts > 1) setSel(matchPanel.querySelector('#heat-floor'), '1');
  setSide('.match-zones', 'ct');
  setSel(matchPanel.querySelector('#heat-team'), 't');
  await generateOn('.match-zones');
  const genM = lastRead('match');
  setSide('.match-zones', 't');
  setSel(matchPanel.querySelector('#heat-team'), 'ct');
  await clickAlphaOn('.match-zones');
  const popM = globalThis.__matchEventReads[0];
  check('match: the popup is read for the match and the figure\'s kind',
    !!popM && popM.args[0] === 7 && popM.args[1] === genM.kind,
    JSON.stringify(popM && popM.args.slice(0, 2)));
  check('match: the popup filter equals the generated figure filter (side, roster, floor band, unknown Z)',
    !!popM && JSON.stringify(popM.args[2]) === JSON.stringify(genM.filter),
    `popup=${JSON.stringify(popM && popM.args[2])} figure=${JSON.stringify(genM.filter)}`);
  check('match: the generated side at round rides as the team key, the roster as steamIds',
    !!genM.filter && genM.filter.team === 'ct' && Array.isArray(genM.filter.steamIds),
    JSON.stringify(genM.filter));
  check('match: the control changed after Generate does not reach the popup',
    !!popM && popM.args[2].team === 'ct',
    JSON.stringify(popM && popM.args[2]));
  // Back to the defaults the later sections start from.
  setSide('.match-zones', '');
  setSel(matchPanel.querySelector('#heat-team'), '');
  if (floorOpts > 1) setSel(matchPanel.querySelector('#heat-floor'), '0');

  // Map: no side or team control; the floor band is picked, and the kind changes after Generate.
  globalThis.__valueReads.length = 0;
  globalThis.__mapEventReads = [];
  const mapFloor = rootOf('.map-zones').querySelector('#heat-floor');
  if (mapFloor && mapFloor.options.length > 1) setSel(mapFloor, '1');
  await generateOn('.map-zones');
  const genMap = lastRead('map');
  setKind('.map-zones', 'kills');
  await clickAlphaOn('.map-zones');
  const popMap = globalThis.__mapEventReads[0];
  check('map: the popup filter equals the generated figure filter (floor band; the kind changed after Generate does not move it)',
    !!popMap && !!genMap && JSON.stringify(popMap.args[3]) === JSON.stringify(genMap.filter),
    `popup=${JSON.stringify(popMap && popMap.args[3])} figure=${JSON.stringify(genMap && genMap.filter)}`);

  // Profile: the floor band is picked, and the kind changes after Generate.
  globalThis.__valueReads.length = 0;
  globalThis.__careerEventReads = [];
  const profFloor = rootOf('.prof-zones').querySelector('#heat-floor');
  if (profFloor && profFloor.options.length > 1) setSel(profFloor, '1');
  await generateOn('.prof-zones');
  const genProf = lastRead('career');
  setKind('.prof-zones', 'kills');
  await clickAlphaOn('.prof-zones');
  const popProf = globalThis.__careerEventReads[0];
  setKind('.map-zones', 'kd');
  setKind('.prof-zones', 'kd');
  if (mapFloor && mapFloor.options.length > 1) setSel(mapFloor, '0');
  if (profFloor && profFloor.options.length > 1) setSel(profFloor, '0');
  check('profile: the popup filter equals the generated figure filter (floor band; the kind changed after Generate does not move it)',
    !!popProf && !!genProf && JSON.stringify(popProf.args[5]) === JSON.stringify(genProf.filter),
    `popup=${JSON.stringify(popProf && popProf.args[5])} figure=${JSON.stringify(genProf && genProf.filter)}`);
  check("profile: the popup scope is the panel's picked map and the all-window, all-side career scope",
    !!popProf && popProf.args[2] === 'de_mirage' && popProf.args[1] === 'all' && popProf.args[3] === 'all',
    JSON.stringify(popProf && popProf.args.slice(0, 4)));
}

console.log('C. a control change marks the figures out of date; no read fires until Regenerate');
{
  globalThis.__valueReads.length = 0;
  setKind('.match-zones', 'kills');
  await settle();
  check('the stale line shows after a control change', staleIn('.match-zones'));
  check('a control change alone reads nothing', globalThis.__valueReads.length === 0,
    JSON.stringify(globalThis.__valueReads));
  setKind('.match-zones', 'kd'); // back to the generated kind, so section D starts from a matching control
  await settle();
}

console.log("D. a zone-set write moves the labels, holds the figures and reads nothing");
{
  globalThis.__zones.sets[MAP] = SET_B;
  globalThis.__valueReads.length = 0;
  fireZoneSetsChanged();
  await settle();
  // THE U-A pin: rows are position-keyed into the active set, so a refresh of one half
  // without the other shows one set's names over another set's numbers. In the generate
  // world the FIGURES hold (no auto-read) and the stale line says so.
  check('match-zones relabels to the new set (three zones now)',
    JSON.stringify(labelsIn('.match-zones')) === JSON.stringify(['Xray Zone', 'Yankee Zone', 'Zulu Zone']),
    JSON.stringify(labelsIn('.match-zones')));
  check('map-zones relabels to the new set',
    JSON.stringify(labelsIn('.map-zones')) === JSON.stringify(['Xray Zone', 'Yankee Zone', 'Zulu Zone']),
    JSON.stringify(labelsIn('.map-zones')));
  check('profile-zones relabels to the new set',
    JSON.stringify(labelsIn('.prof-zones')) === JSON.stringify(['Xray Zone', 'Yankee Zone', 'Zulu Zone']),
    JSON.stringify(labelsIn('.prof-zones')));
  check('the write reads nothing — the epoch raises the stale line instead',
    globalThis.__valueReads.length === 0 && staleIn('.match-zones') && staleIn('.map-zones') && staleIn('.prof-zones'),
    JSON.stringify(globalThis.__valueReads));
  const cells = rowsIn('.match-zones');
  check("the old set's figures stand under the new labels until Regenerate (one coherent frame)",
    cells.length === 3 && cells[0][1] === '1', JSON.stringify(cells));
}

console.log('D2. a kind change after the write still reads nothing, and keeps the labels');
{
  globalThis.__valueReads.length = 0;
  setKind('.match-zones', 'kills');
  setKind('.map-zones', 'kills');
  setKind('.prof-zones', 'kills');
  await settle();
  check("match-zones keeps the new set's labels after the kind change",
    JSON.stringify(labelsIn('.match-zones')) === JSON.stringify(['Xray Zone', 'Yankee Zone', 'Zulu Zone']),
    JSON.stringify(labelsIn('.match-zones')));
  check("map-zones keeps the new set's labels after the kind change",
    JSON.stringify(labelsIn('.map-zones')) === JSON.stringify(['Xray Zone', 'Yankee Zone', 'Zulu Zone']),
    JSON.stringify(labelsIn('.map-zones')));
  check("profile-zones keeps the new set's labels after the kind change",
    JSON.stringify(labelsIn('.prof-zones')) === JSON.stringify(['Xray Zone', 'Yankee Zone', 'Zulu Zone']),
    JSON.stringify(labelsIn('.prof-zones')));
  check('the kind change reads nothing per panel', globalThis.__valueReads.length === 0,
    JSON.stringify(globalThis.__valueReads));
  // The labels are the GENERATED kind's: the second line keeps the kd word (K/D) that
  // the last Generate drew, and no "Kills:" line appears until Regenerate. The live
  // select moved to Kills, but the drawn zones (and their colours) did not.
  check("the second line keeps the generated kind word after a kind change (K/D, not the live Kills)",
    drawn().some((t) => String(t).startsWith('K/D: ')) && !drawn().some((t) => String(t).startsWith('Kills: ')),
    JSON.stringify(drawn()));
  check('the stale line still shows after the kind change (the dirty gate reads the live kind)',
    staleIn('.match-zones') && staleIn('.map-zones') && staleIn('.prof-zones'),
    `${staleIn('.match-zones')} / ${staleIn('.map-zones')} / ${staleIn('.prof-zones')}`);
}

console.log('D3. Regenerate after the write reads once per panel and lands the fresh figures');
{
  globalThis.__valueReads.length = 0;
  globalThis.__valueGen = 1;
  await generateOn('.match-zones');
  await generateOn('.map-zones');
  await generateOn('.prof-zones');
  check('one read per panel, each under the chosen kind',
    readsFor('match', 'kills') === 1 && readsFor('map', 'kills') === 1 && readsFor('career', 'kills') === 1 &&
      globalThis.__valueReads.length === 3,
    JSON.stringify(globalThis.__valueReads.map((r) => [r.surface, r.kind])));
  const cells = rowsIn('.match-zones');
  check("the fresh figures land under the new set's labels (generation 1)",
    JSON.stringify(labelsIn('.match-zones')) === JSON.stringify(['Xray Zone', 'Yankee Zone', 'Zulu Zone']) &&
      cells[0][1] === '101',
    `${JSON.stringify(cells)} labels=${JSON.stringify(labelsIn('.match-zones'))}`);
  check('the stale line clears once the figures match the controls and the set',
    !staleIn('.match-zones') && !staleIn('.map-zones') && !staleIn('.prof-zones'),
    `${staleIn('.match-zones')} / ${staleIn('.map-zones')} / ${staleIn('.prof-zones')}`);
  // Regenerate is the moment the labels move to the new kind (the Kills word, not K/D).
  check('after Regenerate the second line shows the new kind (Kills), and no K/D line remains',
    drawn().some((t) => String(t).startsWith('Kills: ')) && !drawn().some((t) => String(t).startsWith('K/D: ')),
    JSON.stringify(drawn()));
}

console.log('E. a panel with no map picked subscribes to nothing, and a write still reads nothing');
{
  const before = careerReads();
  const readsBefore = globalThis.__zoneReads.length;
  setSel(rootOf('.prof-zones').querySelector('#zone-map'), 'all');
  await settle();
  fireZoneSetsChanged();
  await settle();
  // THE U-P3-1 first half: the write lands with NO subscription held, so the delivery
  // guard never runs — only the epoch can make a panel out of date, and in the generate
  // world that raises dirty, never a read.
  check('the unpicked profile panel reads nothing on the write (no subscription holds it)',
    careerReads() === before, JSON.stringify(globalThis.__valueReads));
  check('the unpicked profile panel holds no rows after the change (it still fetches no set)',
    labelsIn('.prof-zones').length === 0 && !globalThis.__zoneReads.includes(''),
    JSON.stringify(labelsIn('.prof-zones')));
  check('the subscribed panels still re-read the set after the change (the cache was dropped)',
    globalThis.__zoneReads.length > readsBefore, `${readsBefore} -> ${globalThis.__zoneReads.length}`);
}

console.log("F. a write landing while the profile panel holds no subscription is picked up by the pick after it");
{
  const before = careerReads();
  globalThis.__zones.sets[MAP] = SET_C;
  fireZoneSetsChanged();
  await settle();
  setSel(rootOf('.prof-zones').querySelector('#zone-map'), MAP);
  await settle();
  // THE U-P3-1 pin: the epoch, not the delivery, is what moves this panel — and in the
  // generate world it moves the STALE LINE, never a read: the pick after the write adds
  // none, and the figures wait for Regenerate.
  check('the write read nothing while no subscription was held',
    careerReads() === before, `before ${before}: ${JSON.stringify(globalThis.__valueReads)}`);
  check("picking the map after the write shows the new set's labels",
    JSON.stringify(labelsIn('.prof-zones')) === JSON.stringify(['Kilo Zone', 'Lima Zone']),
    JSON.stringify(labelsIn('.prof-zones')));
  check('the pick itself adds no read (the no-auto-read property still holds)',
    careerReads() === before, JSON.stringify(globalThis.__valueReads));
  check('the picked panel is out of date until Regenerate', staleIn('.prof-zones'),
    'no stale line');
  globalThis.__valueGen = 2;
  await generateOn('.prof-zones');
  check('Regenerate reads once and lands the fresh figures',
    careerReads() === before + 1 && rowsIn('.prof-zones')[0][1] === '201',
    `${JSON.stringify(rowsIn('.prof-zones'))} reads=${careerReads()}`);
  check('and the stale line clears', !staleIn('.prof-zones'), 'stale line still up');
}

// --- G. a read issued before a write never lands under the new labels ------------------
// The apply-time hold survived the generate machine (the issue half died with the auto-
// read effect: a control change issues nothing now). What is pinned here: a read the user
// started BEFORE a zone-set write settles after it, and must NOT land — its figures were
// admitted under the old set's keys, so applying them under the new set's names (or, worse,
// stamping the read epoch current and clearing the stale line) would silently pair one
// set's numbers with another set's labels. __valueGen moves every figure by 100, so
// "fresh" is visible in the DOM.
console.log('G. a read delivered after a write never lands under the new labels');
{
  const oldLabels = labelsIn('.match-zones');
  globalThis.__valueGen = 3;
  globalThis.__valueGate = { held: [] };
  const readsBefore = globalThis.__valueReads.length;
  await generateOn('.match-zones'); // the read is issued now, held by the driver
  check('the Generate read is issued and held by the driver',
    globalThis.__valueReads.length === readsBefore + 1 && globalThis.__valueGate.held.length === 1,
    `reads ${readsBefore} -> ${globalThis.__valueReads.length}, held=${globalThis.__valueGate.held.length}`);
  let releaseMeta;
  globalThis.__zoneGate = new Promise((r) => (releaseMeta = r));
  globalThis.__zones.sets[MAP] = SET_B;
  fireZoneSetsChanged(); // the epoch moves while the read is in flight; the labels are gated
  await sleep(10);
  const held = globalThis.__valueGate.held;
  for (const deliver of held) deliver(); // the read settles inside the gated window
  globalThis.__valueGate = null;
  await sleep(10);
  flushSync();
  const heldRows = rowsIn('.match-zones');
  check(
    'no fresh figure is drawn in a row whose label is still the old set\'s',
    !heldRows.some((row) => oldLabels.includes(row[0]) && row.slice(1).some((v) => Number(v) >= 300)),
    JSON.stringify(heldRows),
  );
  releaseMeta();
  globalThis.__zoneGate = null;
  await settle();
  const after = rowsIn('.match-zones');
  check(
    'once the labels land the figures are the PREVIOUS read\'s under the new labels, and the panel is out of date',
    JSON.stringify(labelsIn('.match-zones')) === JSON.stringify(['Xray Zone', 'Yankee Zone', 'Zulu Zone']) &&
      after[0][1] === '101' && staleIn('.match-zones'),
    `${JSON.stringify(after)} labels=${JSON.stringify(labelsIn('.match-zones'))} stale=${staleIn('.match-zones')}`,
  );
  check(
    'the held read cost one read and landed nothing (the apply-time hold, no double read)',
    globalThis.__valueReads.length === readsBefore + 1,
    `reads ${readsBefore} -> ${globalThis.__valueReads.length}`,
  );
}

// --- G2. the hold is pinned on ALL THREE panels ---------------------------------------
// Section G observes only the match panel, so dropping the apply gate from the map or the
// profile panel passed: their gated window is never sampled. Each panel's two checks below
// pin the same rule on its own read (its own binding, its own grain).
console.log('G2. the apply hold is pinned on every panel');
{
  globalThis.__valueGen = 4;
  globalThis.__valueGate = { held: [] };
  const readsBefore = globalThis.__valueReads.length;
  await generateOn('.map-zones');
  await generateOn('.prof-zones');
  check('each panel issued one read, held by the driver',
    globalThis.__valueReads.length === readsBefore + 2 && globalThis.__valueGate.held.length === 2,
    `reads ${readsBefore} -> ${globalThis.__valueReads.length}, held=${globalThis.__valueGate.held.length}`);
  let releaseMeta;
  globalThis.__zoneGate = new Promise((r) => (releaseMeta = r));
  globalThis.__zones.sets[MAP] = SET_C; // a different SHAPE (two zones) again
  fireZoneSetsChanged();
  await sleep(10);
  for (const deliver of [...globalThis.__valueGate.held]) deliver();
  globalThis.__valueGate = null;
  await sleep(10);
  flushSync();
  for (const [cls, name] of [['.map-zones', 'map-zones'], ['.prof-zones', 'profile-zones']]) {
    const held = rowsIn(cls);
    check(
      `${name} draws no fresh figure in a row labelled with the old set's zone (the apply hold)`,
      held.length > 0 && !held.some((row) => row.slice(1).some((v) => Number(v) >= 400)),
      JSON.stringify(held),
    );
  }
  releaseMeta();
  globalThis.__zoneGate = null;
  await settle();
  for (const [cls, name] of [['.map-zones', 'map-zones'], ['.prof-zones', 'profile-zones']]) {
    check(
      `${name} keeps its previous figures under the new labels and stays out of date`,
      JSON.stringify(labelsIn(cls)) === JSON.stringify(['Kilo Zone', 'Lima Zone']) && staleIn(cls),
      `${JSON.stringify(rowsIn(cls))} labels=${JSON.stringify(labelsIn(cls))} stale=${staleIn(cls)}`,
    );
  }
  check(
    'the two held reads cost two reads and landed nothing',
    globalThis.__valueReads.length === readsBefore + 2,
    `reads ${readsBefore} -> ${globalThis.__valueReads.length}`,
  );
  // Recover: Regenerate lands the held generation under the settled labels.
  await generateOn('.map-zones');
  await generateOn('.prof-zones');
  check('Regenerate after the hold lands the fresh figures and clears the stale line',
    rowsIn('.map-zones')[0][1] === '401' && rowsIn('.prof-zones')[0][1] === '401' &&
      !staleIn('.map-zones') && !staleIn('.prof-zones'),
    `${JSON.stringify(rowsIn('.map-zones'))} / ${JSON.stringify(rowsIn('.prof-zones'))}`);
}

// --- G3. a read whose labels settled first still never lands ----------------------------
// G and G2 deliver their held read while the labels are still gated, so the labels gate
// alone catches them. This section closes the other half of the window: the labels LAND
// first (labelsStale is false again by the time the read settles), so only the epoch the
// read was ISSUED at can drop it — its rows were admitted under the old set's keys, and
// landing them would also stamp the read current and clear the stale line (a silent
// one-set's-numbers-under-another-set's-labels frame).
console.log('G3. a read issued before a write never lands, even after the labels have settled');
{
  const readsBefore = globalThis.__valueReads.length;
  const beforeRows = rowsIn('.match-zones');
  globalThis.__valueGen = 6;
  globalThis.__valueGate = { held: [] };
  await generateOn('.match-zones'); // issued at the current epoch, held by the driver
  check('the Generate read is issued and held', globalThis.__valueReads.length === readsBefore + 1,
    `reads ${readsBefore} -> ${globalThis.__valueReads.length}`);
  globalThis.__zones.sets[MAP] = SET_B;
  fireZoneSetsChanged();
  await settle(); // the labels re-read and land (no gate): labelsStale is false again
  check("the labels have settled on the new set while the read is still in flight",
    JSON.stringify(labelsIn('.match-zones')) === JSON.stringify(['Xray Zone', 'Yankee Zone', 'Zulu Zone']) &&
      rowsIn('.match-zones')[0][1] === beforeRows[0][1],
    `${JSON.stringify(labelsIn('.match-zones'))} / ${JSON.stringify(rowsIn('.match-zones'))}`);
  for (const deliver of [...globalThis.__valueGate.held]) deliver();
  globalThis.__valueGate = null;
  await sleep(10);
  flushSync();
  check(
    "the read delivered after the labels settled is dropped: the old figures stand and the panel stays out of date",
    rowsIn('.match-zones')[0][1] === beforeRows[0][1] && staleIn('.match-zones'),
    `${JSON.stringify(rowsIn('.match-zones'))} stale=${staleIn('.match-zones')}`,
  );
  check('the dropped read cost exactly one read (nothing re-issued it)',
    globalThis.__valueReads.length === readsBefore + 1,
    `reads ${readsBefore} -> ${globalThis.__valueReads.length}`,
  );
  await generateOn('.match-zones');
  check('Regenerate lands the fresh figures and clears the stale line',
    rowsIn('.match-zones')[0][1] === '601' && !staleIn('.match-zones'),
    `${JSON.stringify(rowsIn('.match-zones'))} stale=${staleIn('.match-zones')}`,
  );
}

// --- H. the radar draws the set, the floor flip reads nothing, each surface shows its own grain ---
// The panels no longer render a table: ZonesRadar draws the zones on the radar (each zone
// filled at its figure and labelled with its name and "<kind>: <figure>") and carries the
// text list a screen reader gets. What the earlier sections pinned about the DATA is
// re-pointed at that list; what a table could never show — the drawing itself, the floor
// control (now the shared group's), and WHICH GRAIN each surface shows — is pinned here.
// A jsdom canvas paints no pixels, so the draw is asserted through its fillText calls
// (the recording above).
console.log('H. the radar draws each zone with its figure, the floor flip reads nothing, each surface shows its own grain');
{
  // Land on SET_B (three zones, two of them floor-bound) with fresh figures, the way a
  // user gets there: a write, then one Regenerate per panel.
  globalThis.__zones.sets[MAP] = SET_B;
  fireZoneSetsChanged();
  await settle();
  globalThis.__valueGen = 5;
  globalThis.__valueReads.length = 0;
  await generateOn('.match-zones');
  await generateOn('.map-zones');
  await generateOn('.prof-zones');
  check('the recovery read costs one read per panel and clears every stale line',
    globalThis.__valueReads.length === 3 && !staleIn('.match-zones') && !staleIn('.map-zones') && !staleIn('.prof-zones'),
    `${globalThis.__valueReads.length} reads`);

  frames.length = 0;
  const floor = rootOf('.match-zones').querySelector('#heat-floor');
  check("the multi-floor pack offers a floor selector on the radar (the shared group's)",
    !!floor && floor.options.length === 2,
    floor ? `options=${floor.options.length}` : 'no #heat-floor');
  check('every panel with a map mounts a radar canvas with its text list',
    !!rootOf('.match-zones').querySelector('.heat-canvas-wrap canvas') &&
      !!rootOf('.prof-zones').querySelector('.heat-canvas-wrap canvas') &&
      !!rootOf('.map-zones').querySelector('.heat-canvas-wrap canvas'),
    JSON.stringify(['.match-zones', '.prof-zones', '.map-zones'].map((c) => !!rootOf(c)?.querySelector('canvas'))));

  // THE OWNER RULING (the list mirrors the drawing): flipping the floor moves
  // the draw set to the band's zones, and the text list follows it exactly —
  // Xray and Yankee are on the Lower floor, so they leave both the radar and
  // the list; Zulu (unplaceable, drawn on every floor) stays with its figure.
  // The figures were generated for the whole set, so the flip costs no read and
  // moves no number — it only marks them out of date (the stale line).
  const readsBeforeFlip = globalThis.__valueReads.length;
  const otherPanelsBefore = [labelsIn('.map-zones'), labelsIn('.prof-zones')];
  setSel(floor, '1');
  await settle();
  check("switching floors narrows the radar to that floor's zones",
    drawn().includes('Zulu Zone') && !drawn().includes('Xray Zone') && !drawn().includes('Yankee Zone'),
    JSON.stringify(drawn()));
  check("the text list mirrors the drawing: only the live floor's zones are listed, with their figures",
    JSON.stringify(rowsIn('.match-zones')) === JSON.stringify([['Zulu Zone', '503']]),
    JSON.stringify(rowsIn('.match-zones')));
  check('the other panels keep their own floor\'s list (a floor is per radar)',
    JSON.stringify([labelsIn('.map-zones'), labelsIn('.prof-zones')]) === JSON.stringify(otherPanelsBefore) &&
      JSON.stringify(otherPanelsBefore[0]) === JSON.stringify(['Xray Zone', 'Yankee Zone', 'Zulu Zone']),
    JSON.stringify([labelsIn('.map-zones'), labelsIn('.prof-zones')]));
  check('the flip reads nothing (the figures are whole-set)',
    globalThis.__valueReads.length === readsBeforeFlip,
    `reads ${readsBeforeFlip} -> ${globalThis.__valueReads.length}`);
  check('the flip marks the figures out of date (the floor is part of the filter)',
    staleIn('.match-zones'), 'no stale line after a floor flip');

  // Back to the default floor: the whole set draws again, each zone with its
  // figure, and the list round-trips with it.
  setSel(floor, '0');
  await settle();
  check('the radar draws every zone of the active set by name',
    ['Xray Zone', 'Yankee Zone', 'Zulu Zone'].every((n) => drawn().includes(n)),
    JSON.stringify(drawn()));
  check('each drawn zone carries its figure on a second line beside its name',
    drawn().includes('Kills: 501') && drawn().includes('Kills: 502') && drawn().includes('Kills: 503'),
    JSON.stringify(drawn()));
  check('the text list round-trips back to the whole set with the same figures',
    JSON.stringify(rowsIn('.match-zones')) === JSON.stringify([
      ['Xray Zone', '501'], ['Yankee Zone', '502'], ['Zulu Zone', '503'],
    ]),
    JSON.stringify(rowsIn('.match-zones')));
  // The GRAIN each surface shows. "All players" and the whole Maps surface take the
  // response's subject "" fold; a view never sums the per-subject rows itself (View
  // computation) — the per-subject row carries +50, so a summed implementation would
  // show a different number than the fold the read serves.
  check('all players shows the all-players fold, never the sum of the per-subject rows',
    JSON.stringify(rowsIn('.match-zones').map((r) => r[1])) === JSON.stringify(['501', '502', '503']),
    JSON.stringify(rowsIn('.match-zones')));
  check('the map surface shows the all-players fold (it has no player selector)',
    JSON.stringify(rowsIn('.map-zones').map((r) => r[1])) === JSON.stringify(['501', '502', '503']),
    JSON.stringify(rowsIn('.map-zones')));
  check('the profile surface shows this player\'s own rows',
    JSON.stringify(rowsIn('.prof-zones').map((r) => r[1])) === JSON.stringify(['501', '502', '503']),
    JSON.stringify(rowsIn('.prof-zones')));
}

console.log('H2. picking a player marks the figures out of date and reads nothing; Regenerate switches grain');
{
  frames.length = 0;
  const readsBefore = globalThis.__valueReads.length;
  setSel(rootOf('.match-zones').querySelector('#heat-player'), ALPHA);
  await settle();
  check('picking a player reads nothing', globalThis.__valueReads.length === readsBefore,
    `reads ${readsBefore} -> ${globalThis.__valueReads.length}`);
  check('picking a player marks the figures out of date', staleIn('.match-zones'), 'no stale line');
  await generateOn('.match-zones');
  check('Regenerate reads once with the player on the wire',
    globalThis.__valueReads.length === readsBefore + 1 &&
      globalThis.__valueReads[readsBefore].filter.steamId === ALPHA,
    JSON.stringify(globalThis.__valueReads[readsBefore] && globalThis.__valueReads[readsBefore].filter));
  const cells = rowsIn('.match-zones');
  check("the picked player's figure replaces the fold figure, in the list and on the radar",
    cells[0][1] === '551' && drawn().includes('Kills: 551'),
    `${JSON.stringify(cells)} drawn=${JSON.stringify(drawn())}`);
  check('the stale line clears once the figures match the controls', !staleIn('.match-zones'), 'stale line still up');
}

console.log("H2b. the team filter's roster is the whole scoreboard, bot included (the heatmap's parity)");
{
  // The roster ruling (HM-ZONES item 5): MatchZones reads the WHOLE scoreboard through
  // getScoreboard — the same read HeatmapsPanel makes — so the team filter's steamIds
  // carry the bots a humans-only roster would drop, while the Player picker stays humans
  // only (pinned in A). Side at round stays on its own wire key beside it.
  setSel(rootOf('.match-zones').querySelector('#heat-player'), '');
  setSel(rootOf('.match-zones').querySelector('#heat-team'), 't');
  await settle();
  const readsBefore = globalThis.__valueReads.length;
  await generateOn('.match-zones');
  const read = globalThis.__valueReads[readsBefore];
  check("team T sends the steamIds of its final-side roster, the bot included",
    !!read && JSON.stringify(read.filter.steamIds) === JSON.stringify([BRAVO, 'BOT-1']),
    JSON.stringify(read && read.filter));
  check('the team filter keeps the side-at-round key of its own control (they compose)',
    !!read && read.filter.team === '' && read.filter.steamId === '',
    JSON.stringify(read && read.filter));
  setSel(rootOf('.match-zones').querySelector('#heat-team'), '');
  await settle();
}

console.log('H3. Clear drops the figures back to the pre-generate state; Save image hands the radar canvas over');
{
  const clr = rootOf('.match-zones').querySelector('.heat-clear');
  const sav = rootOf('.match-zones').querySelector('.heat-save');
  check('Clear and Save image are offered once figures exist',
    !!clr && text(clr) === 'Clear' && !!sav && text(sav).includes('Save image'),
    `${clr ? text(clr) : 'no Clear'} / ${sav ? text(sav) : 'no Save'}`);
  check('Save image sits to the left of Generate', !!clr && !!sav &&
    (sav.compareDocumentPosition(generateBtn('.match-zones')) & dom.window.Node.DOCUMENT_POSITION_FOLLOWING) !== 0,
    'wrong order');
  globalThis.__saves.length = 0;
  click(sav);
  await settle(4);
  check('Save image hands the radar canvas to spectra.saveCanvasPNG under a zones-<map>-<date> name',
    globalThis.__saves.length === 1 && !!globalThis.__saves[0].canvas &&
      /^zones-de_mirage-\d{4}-\d{2}-\d{2}\.png$/.test(globalThis.__saves[0].filename),
    JSON.stringify(globalThis.__saves.map((s) => s.filename)));
  const readsBefore = globalThis.__valueReads.length;
  click(clr);
  await settle(4);
  check('clicking Clear removes the figures: no Clear and no Save',
    !rootOf('.match-zones').querySelector('.heat-clear') && !rootOf('.match-zones').querySelector('.heat-save'),
    'buttons still there');
  check('back to the pre-generate state: Generate is offered again, and Clear read nothing',
    text(generateBtn('.match-zones')) === 'Generate' && globalThis.__valueReads.length === readsBefore,
    `${text(generateBtn('.match-zones'))} reads=${globalThis.__valueReads.length - readsBefore}`);
  check('the figure lines are gone with the figures (the zones draw outline-only again)',
    !drawn().some((t) => String(t).startsWith('Kills:')), JSON.stringify(drawn()));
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
  // The three radars draw ONE map, and the pack is cached per map (mapxform
  // loadCachedMapPack): the mounts share one read, so the reload below is one read.
  check(
    'three radars are mounted with a pack loaded (the control population; one map, one cached pack)',
    radars === 3 && before >= 1,
    `radars=${radars} reads=${before}`,
  );
  // No-event control: a zone-set change reaches these panels (they re-read their set)
  // but cannot write the pack files, so it reloads nothing.
  fireZoneSetsChanged();
  await settle();
  check('a zone-set change reloads no pack', metaReads() === before, `reads ${before} -> ${metaReads()}`);
  fireAssets();
  await settle();
  check(
    'an assets announcement reloads the shared map pack exactly once (three radars, one map)',
    metaReads() === before + 1,
    `reads ${before} -> ${metaReads()} for ${radars} radars`,
  );
  const after = metaReads();
  fireAssets();
  await settle();
  check(
    'a second announcement reloads it again (nothing is remembered across events)',
    metaReads() === after + 1,
    `reads ${after} -> ${metaReads()}`,
  );
}

console.log('J. pan and zoom on the zones radar: wheel zoom-to-cursor, middle-drag pan, screen-size labels');
{
  // The match panel's radar canvas. jsdom has no layout: the default
  // getBoundingClientRect is all zeros, which the wheel and pan client →
  // backing mapping would divide by — stub the canvas at its OWN backing
  // size, so client px and backing px are 1:1 and the view's arithmetic
  // is what the pins read.
  const cv = rootOf('.match-zones').querySelector('canvas.heat-canvas');
  check('the match radar mounts its canvas', !!cv, cv ? 'found' : 'missing');
  cv.getBoundingClientRect = () => ({
    left: 0,
    top: 0,
    right: cv.width,
    bottom: cv.height,
    width: cv.width,
    height: cv.height,
    x: 0,
    y: 0,
  });
  // The FIT baseline, recorded from the draws before this section (every
  // one of them ran at z 1): the stage rect, the label fonts and each
  // label's position.
  const fitRect = stageRects[stageRects.length - 1];
  const fitFonts = [...fontSets];
  const fitZulu = [...textPos].reverse().find((t) => t.text === 'Zulu Zone');
  const readsBefore = globalThis.__valueReads.length;
  const floorSel = rootOf('.match-zones').querySelector('#heat-floor');

  const wheelOn = (x, y, deltaY) => {
    const ev = new dom.window.WheelEvent('wheel', { clientX: x, clientY: y, deltaY, bubbles: true, cancelable: true });
    cv.dispatchEvent(ev);
    return ev;
  };
  const pointerOn = (type, x, y, opts = {}) => {
    const ev = new dom.window.PointerEvent(type, { clientX: x, clientY: y, bubbles: true, button: 0, pointerId: 1, ...opts });
    cv.dispatchEvent(ev);
    return ev;
  };

  // --- wheel: zoom-to-cursor, applied to the stage's draw ----------------
  const rectsBefore = stageRects.length;
  const measuresBeforeZoom = measureCalls.length;
  const ev1 = wheelOn(0.5, 0.5, -100);
  await settle();
  check('wheel: the zoom is preventDefault-ed (the page never scrolls while zooming)', ev1.defaultPrevented);
  // A zoom step moves the placed labels; it never re-places them (the placer's
  // grid search + measureText ladder ran once at fit, and runs again only when
  // the zone set, the transform or the canvas size changes).
  check(
    'a zoom step re-places no label (no measureText: the placement is reused and scaled)',
    measureCalls.length === measuresBeforeZoom,
    `measureText calls ${measuresBeforeZoom} -> ${measureCalls.length}`,
  );
  const wantTx = 0.5 - 0.5 * 1.15; // zoomAt about the cursor: ix = 0.5, z 1 → 1.15
  const stage = stageRects[stageRects.length - 1];
  check(
    'wheel: the stage draw scales by 1.15 and translates about the cursor',
    stageRects.length > rectsBefore &&
      Math.abs(stage[0] - wantTx) < 1e-12 &&
      Math.abs(stage[1] - wantTx) < 1e-12 &&
      Math.abs(stage[2] - 1.15) < 1e-12 &&
      Math.abs(stage[3] - 1.15) < 1e-12,
    `fit=${JSON.stringify(fitRect)} zoomed=${JSON.stringify(stage)} want tx=${wantTx}`,
  );

  // --- middle-drag pan translates the stage (and claims nothing else) ----
  const stageBefore = [...stage];
  pointerOn('pointerdown', 0, 0, { button: 1, cancelable: true });
  pointerOn('pointermove', 0.3, 0.2);
  pointerOn('pointerup', 0.3, 0.2);
  await settle();
  {
    const panned = stageRects[stageRects.length - 1];
    check(
      'middle-drag translates the stage draw by the delta (backing px)',
      panned[0] === stageBefore[0] + 0.3 &&
        panned[1] === stageBefore[1] + 0.2 &&
        panned[2] === stageBefore[2] &&
        panned[3] === stageBefore[3],
      `tx ${stageBefore[0]} -> ${panned[0]} (want +0.3), ty ${stageBefore[1]} -> ${panned[1]} (want +0.2)`,
    );
    check(
      'the middle-drag claims nothing else (the floor select is untouched)',
      !!floorSel && floorSel.value === '0',
      floorSel ? `value=${floorSel.value}` : 'no #heat-floor',
    );
  }

  // --- labels: screen-size fonts, anchors following the view -------------
  check(
    'the view is never a context transform (the draw stays identity — screen-size fonts depend on it)',
    xforms.length === 0,
    JSON.stringify(xforms.slice(-3)),
  );
  const zoomFonts = fontSets.slice(fitFonts.length);
  const pxOf = (f) => Number.parseFloat(/(\d+(?:\.\d+)?)px/.exec(f)?.[1]);
  check(
    'label fonts stay on the screen-size ladder under zoom (never scaled by z)',
    zoomFonts.length > 0 &&
      zoomFonts.every((f) => Number.isInteger(pxOf(f)) && pxOf(f) >= 8 && pxOf(f) <= 11),
    JSON.stringify(zoomFonts),
  );
  {
    const zoomZulu = [...textPos].reverse().find((t) => t.text === 'Zulu Zone');
    check(
      'labels follow the view (their anchors move with the zoom and pan)',
      !!fitZulu && !!zoomZulu && (fitZulu.x !== zoomZulu.x || fitZulu.y !== zoomZulu.y),
      `fit=${JSON.stringify(fitZulu)} zoomed=${JSON.stringify(zoomZulu)}`,
    );
    // The exact mapping: a label's box centre is its unzoomed placement scaled
    // by the zoom and translated by the stage's translation (the zone draw's
    // own at() formula), so the label moves WITH the zones. The name is drawn
    // a fixed screen offset above the centre (gap = 0.6 × its font, never
    // scaled), so the y check solves for that offset and requires it to be a
    // real font gap (8–11 px font).
    const cur = stageRects[stageRects.length - 1];
    const gapImplied = (zoomZulu.y - (fitZulu.y * cur[3] + cur[1])) / (cur[3] - 1);
    const fontPx = Math.round(gapImplied / 0.6);
    check(
      'labels move with the view: x is the fit x × zoom + translation; y the same up to a screen-px gap',
      !!fitZulu &&
        !!zoomZulu &&
        Math.abs(zoomZulu.x - (fitZulu.x * cur[2] + cur[0])) < 1e-6 &&
        Math.abs(gapImplied - 0.6 * fontPx) < 1e-6 &&
        fontPx >= 8 &&
        fontPx <= 11,
      `fit=${JSON.stringify(fitZulu)} view=${JSON.stringify(cur)} zoomed=${JSON.stringify(zoomZulu)} gap=${gapImplied}`,
    );
  }

  // --- pan and zoom touch nothing but the draw ---------------------------
  check(
    'pan and zoom read nothing and raise no stale line (the panels read on Generate only)',
    globalThis.__valueReads.length === readsBefore && !staleIn('.match-zones'),
    `reads ${readsBefore} -> ${globalThis.__valueReads.length}, stale=${staleIn('.match-zones')}`,
  );

  // --- the pan bound (radarview clampPan) --------------------------------
  // A large middle-drag stops at the bound instead of carrying the stage
  // off the backing store: the drawn rect keeps overlapping it by at least
  // slack = bw/2 per axis (a radar panned fully off-canvas
  // had no recovery gesture — 2026-12-11). bw/bh come off the FIT stage
  // rect recorded before this section (z 1 → the rect IS the backing
  // store); the harness's stage fillRect carries it either way.
  {
    const bwFit = fitRect[2];
    const bhFit = fitRect[3];
    const stage0 = stageRects[stageRects.length - 1];
    const z = stage0[2] / bwFit;
    const slackX = bwFit / 2;
    const slackY = bhFit / 2;
    pointerOn('pointerdown', 0, 0, { button: 1, cancelable: true });
    pointerOn('pointermove', 10, 10);
    pointerOn('pointerup', 10, 10);
    await settle();
    const after = stageRects[stageRects.length - 1];
    check(
      'a large middle-drag stops at the pan bound (the stage can never leave the backing store)',
      after[0] === bwFit - slackX && after[1] === bhFit - slackY,
      `tx ${after[0]}, ty ${after[1]}, want ${bwFit - slackX}/${bhFit - slackY} (z=${z})`,
    );
    check(
      'at the bound the stage still overlaps the backing store',
      Math.min(after[0] + after[2], bwFit) - Math.max(after[0], 0) >= slackX - 1e-9 &&
        Math.min(after[1] + after[3], bhFit) - Math.max(after[1], 0) >= slackY - 1e-9,
      JSON.stringify(after),
    );
  }
}

// --- K. the floating control cluster anchors to the PANEL, not to the radar ----
// The cluster (Generate / Regenerate / Save image / Clear, with the stale line
// over it) used to travel into ZonesRadar as a snippet and render INSIDE
// .heat-canvas-wrap — the aspect-capped radar wrap, whose bottom-right corner
// is not the panel's (the wrap is capped by --radar-h × aspect and can end up
// narrower than the panel). It now renders at the PANEL's root, where
// HeatmapCard renders its own .heat-foot (in the card's section), so its
// containing block is the panel's content box. The mechanical read: a direct
// child of the panel root with no .heat-canvas-wrap — and no .zr at all —
// among its ancestors, plus the positioning context that makes the corner the
// panel's (jsdom lays nothing out, so the declaring rule is what is read).
console.log('K. the float cluster sits at the panel root, outside the radar wrap');
{
  for (const cls of ['.match-zones', '.prof-zones', '.map-zones']) {
    const root = rootOf(cls);
    const foot = root && root.querySelector('.heat-foot');
    check(
      `${cls}: the cluster is rendered at the panel root, outside the radar`,
      !!foot &&
        foot.parentElement === root &&
        !foot.closest('.heat-canvas-wrap') &&
        !foot.closest('.zr'),
      foot
        ? `parent=${foot.parentElement ? foot.parentElement.className : 'none'} wrap=${!!foot.closest('.heat-canvas-wrap')} zr=${!!foot.closest('.zr')}`
        : 'no .heat-foot',
    );
  }
  const m3a = readFileSync(new URL('../public/style-m3a.css', import.meta.url), 'utf8');
  const rule = /([^{}]*\.map-zones[^{}]*)\{([^{}]*)\}/.exec(m3a);
  check(
    "the three panel roots are the cluster's declared positioning context",
    !!rule &&
      ['.match-zones', '.prof-zones', '.map-zones'].every((s) => rule[1].includes(s)) &&
      /position:\s*relative/.test(rule[2]),
    rule
      ? `${rule[1].trim().replace(/\s+/g, ' ')} { ${rule[2].trim().replace(/\s+/g, ' ')} }`
      : 'no .map-zones rule',
  );
}

// --- L. a pack reload in flight freezes every radar (the switch's rule) --------
// The assets announcement drives the SAME pack flow a map/set switch takes
// (ZonesRadar's effect lands `pack = null` synchronously and starts a fresh
// meta.json read per radar). Held open by the gate, every frozen frame must
// stay: no loading line (the frame is not empty — it holds the last coherent
// picture, so the line has nothing to explain) and not one ctx touch on any
// radar. Releasing the reads repaints each radar EXACTLY once.
console.log('L. a pack reload in flight freezes every radar (no line, no redraw)');
{
  await settle(); // drain anything the previous section queued before the baseline
  const panelRadar = (cls) => rootOf(cls)?.querySelector('canvas.heat-canvas');
  const panels = ['.match-zones', '.prof-zones', '.map-zones'];
  const loadingLine = () => text(target).includes(S.heatmaps.loadingMapPack);
  const clearsNow = () => Object.fromEntries(panels.map((c) => [c, clearsOfCanvas(panelRadar(c))]));
  const before = clearsNow();
  holdPackReads();
  for (const cb of [...(globalThis.__assetsListeners || [])]) {
    try {
      cb();
    } catch (e) {
      errors.push(e);
    }
  }
  await settle();
  check(
    'no "loading map pack…" line while the reloads are in flight (the frozen frame says enough)',
    !loadingLine(),
    text(target).slice(0, 160),
  );
  const during = clearsNow();
  check(
    'no radar redraws while the reloads are in flight (every last coherent frame stays)',
    panels.every((c) => during[c] === before[c]),
    `before=${JSON.stringify(before)} during=${JSON.stringify(during)}`,
  );
  releasePackReads();
  await settle();
  const after = clearsNow();
  check(
    'exactly one repaint per radar after the reads settle (the frozen frame is replaced once each)',
    panels.every((c) => after[c] === before[c] + 1),
    `before=${JSON.stringify(before)} after=${JSON.stringify(after)}`,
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
    "after unmount the radars' listeners are gone from the subscription list",
    (globalThis.__assetsListeners || []).length < subs,
    `listeners ${subs} -> ${(globalThis.__assetsListeners || []).length}`,
  );
}
// --- N. the zones panels remember their state (the HeatmapCard write-through) ---------
console.log('N. the zones panels remember their state: leave and return, a key change without a remount, the Profile map');
{
  const ctlVal = (cls, id) => rootOf(cls)?.querySelector(id)?.value;
  const snapOf = () => ({
    match: { rows: rowsIn('.match-zones'), kind: ctlVal('.match-zones', '#heat-kind'), side: ctlVal('.match-zones', '#heat-side'), stale: staleIn('.match-zones') },
    prof: { rows: rowsIn('.prof-zones'), kind: ctlVal('.prof-zones', '#heat-kind'), map: ctlVal('.prof-zones', '#zone-map'), stale: staleIn('.prof-zones') },
    map: { rows: rowsIn('.map-zones'), kind: ctlVal('.map-zones', '#heat-kind'), stale: staleIn('.map-zones') },
  });
  const mainCtx = { matchId: 7, steamId: ALPHA, round: null, mapName: MAP };
  viewstate.resetViewState();
  let app2 = mount(Harness, { target, props: { spectra, context: mainCtx } });
  await settle();
  setSide('.match-zones', 'ct');
  setKind('.match-zones', 'kills');
  setSel(rootOf('.prof-zones').querySelector('#zone-map'), MAP);
  await settle();
  setKind('.prof-zones', 'kills');
  setKind('.map-zones', 'kills');
  await generateOn('.match-zones');
  await generateOn('.map-zones');
  await generateOn('.prof-zones');
  const generated = snapOf();
  const figuresOn = generated.match.rows.length > 0 && generated.prof.rows.length > 0 && generated.map.rows.length > 0;
  check('generate: every panel draws its figures under the chosen controls', figuresOn && generated.prof.map === MAP,
    JSON.stringify(generated));

  // Leave and return: the same controls, the same figures, no new read.
  const readsBeforeLeave = globalThis.__valueReads.length;
  unmount(app2);
  app2 = mount(Harness, { target, props: { spectra, context: mainCtx } });
  await settle();
  const returned = snapOf();
  check('leave and return: the same controls and the same figures on every panel',
    JSON.stringify(returned) === JSON.stringify(generated), `${JSON.stringify(generated)} -> ${JSON.stringify(returned)}`);
  check('leave and return: no read is issued (the figures come back from the record)',
    globalThis.__valueReads.length === readsBeforeLeave, JSON.stringify(globalThis.__valueReads.slice(readsBeforeLeave)));
  await clickAlphaOn('.prof-zones');
  const popP = globalThis.__careerEventReads.at(-1);
  check('leave and return: the zone click opens the list of the restored figure (the map and the kind)',
    !!popP && popP.args[2] === MAP && popP.args[4] === 'kills', JSON.stringify(popP && popP.args.slice(0, 5)));
  await clickAlphaOn('.match-zones');
  const popM = globalThis.__matchEventReads.at(-1);
  check('leave and return: the match click opens the restored kind with the restored side at round',
    !!popM && popM.args[1] === 'kills' && popM.args[2].team === 'ct', JSON.stringify(popM && popM.args.slice(0, 3)));

  // The Profile map changes after Generate: the old figures never pair with the new map's zones.
  globalThis.__zones.sets.de_dust2 = { ...SET_A, id: 9, map: 'de_dust2', zones: [
    { name: 'd', label: 'Delta Zone', polygon: [[0, 0], [10, 0], [10, 10], [0, 10]] },
  ] };
  setSel(rootOf('.prof-zones').querySelector('#zone-map'), 'de_dust2');
  await settle();
  check('profile map change after Generate: the new map\'s zones show with no old figures',
    JSON.stringify(rowsIn('.prof-zones')) === JSON.stringify([['Delta Zone', '']]) && !rootOf('.prof-zones').querySelector('.heat-clear'),
    JSON.stringify(rowsIn('.prof-zones')));
  setSel(rootOf('.prof-zones').querySelector('#zone-map'), MAP);
  await settle();
  check('profile map change back: the picked map\'s own figures return from its record',
    JSON.stringify(rowsIn('.prof-zones')) === JSON.stringify(generated.prof.rows), JSON.stringify(rowsIn('.prof-zones')));
  unmount(app2);

  // A key change without a remount: the new key's record applies, and the old one is never written under it.
  globalThis.__initCtx = mainCtx;
  const keyApp = mount(KeyHarness, { target, props: { spectra } });
  await settle();
  const other = { matchId: 8, steamId: BRAVO, round: null, mapName: MAP };
  globalThis.__setCtx(mainCtx);
  await settle();
  setSel(rootOf('.prof-zones').querySelector('#zone-map'), MAP);
  setKind('.prof-zones', 'kills');
  await generateOn('.prof-zones');
  const aProf = rowsIn('.prof-zones');
  setSide('.match-zones', 'ct');
  setKind('.match-zones', 'kills');
  await generateOn('.match-zones');
  const aMatch = rowsIn('.match-zones');
  check('key change setup: the first player and match have figures', aProf.length > 0 && aMatch.length > 0);
  globalThis.__setCtx(other);
  await settle();
  check('key change to another player and match: the new key shows no old figures and no old controls',
    rowsIn('.prof-zones').length === 0 && rowsIn('.match-zones').every((r) => r[1] === '') &&
      !rootOf('.prof-zones').querySelector('.heat-clear') && !rootOf('.match-zones').querySelector('.heat-clear') &&
      ctlVal('.prof-zones', '#heat-kind') === 'kd',
    `prof=${JSON.stringify(rowsIn('.prof-zones'))} match=${JSON.stringify(rowsIn('.match-zones'))} kind=${ctlVal('.prof-zones', '#heat-kind')}`);
  setKind('.prof-zones', 'deaths');
  await settle();
  globalThis.__setCtx(mainCtx);
  await settle();
  check('key change back without a remount: the first record returns intact (its kind is not overwritten)',
    ctlVal('.prof-zones', '#heat-kind') === 'kills' && JSON.stringify(rowsIn('.prof-zones')) === JSON.stringify(aProf) &&
      ctlVal('.match-zones', '#heat-side') === 'ct' && JSON.stringify(rowsIn('.match-zones')) === JSON.stringify(aMatch),
    `kind=${ctlVal('.prof-zones', '#heat-kind')} side=${ctlVal('.match-zones', '#heat-side')}`);
  globalThis.__setCtx(other);
  await settle();
  check("the other player's record keeps what was set on it (deaths), so the write went to its own key",
    ctlVal('.prof-zones', '#heat-kind') === 'deaths', ctlVal('.prof-zones', '#heat-kind'));
  unmount(keyApp);
}

// --- O. a key change or a control change while a read is out ------------------------
console.log('O. a read held across a key change or a control change: dropped, or marked out of date; a key change keeps later changes');
{
  const mainCtx = { matchId: 7, steamId: ALPHA, round: null, mapName: MAP };
  const other = { matchId: 8, steamId: BRAVO, round: null, mapName: MAP };
  const ctlVal = (cls, id) => rootOf(cls)?.querySelector(id)?.value;
  const figuresIn = (cls) => rowsIn(cls).filter((r) => r[1] !== '\u2014' && r[1] !== '');
  const release = async () => {
    const f = globalThis.__valueGate.held.shift();
    if (f) f();
    await settle();
  };
  viewstate.resetViewState();
  globalThis.__initCtx = mainCtx;
  let keyApp = mount(KeyHarness, { target, props: { spectra } });
  await settle();

  // O1: a control changed after a key change (no remount) is the one that is remembered.
  globalThis.__setCtx(other);
  await settle();
  setKind('.prof-zones', 'deaths');
  setSide('.match-zones', 'ct');
  await settle();
  unmount(keyApp);
  globalThis.__initCtx = other;
  keyApp = mount(KeyHarness, { target, props: { spectra } });
  await settle();
  check('a key change without a remount: the controls changed after it are remembered (kind, side at round)',
    ctlVal('.prof-zones', '#heat-kind') === 'deaths' && ctlVal('.match-zones', '#heat-side') === 'ct',
    `kind=${ctlVal('.prof-zones', '#heat-kind')} side=${ctlVal('.match-zones', '#heat-side')}`);

  // O2: a read held while the Profile key changes: its result is dropped, the new Generate
  // works and is not cleared by the old read ending.
  globalThis.__setCtx(mainCtx);
  await settle();
  globalThis.__valueGate = { held: [] };
  setSel(rootOf('.prof-zones').querySelector('#zone-map'), MAP);
  await settle();
  setKind('.prof-zones', 'kills');
  await settle();
  await generateOn('.prof-zones');
  check('held read: the first Generate is out (one held read)', globalThis.__valueGate.held.length === 1,
    String(globalThis.__valueGate.held.length));
  globalThis.__setCtx(other);
  await settle();
  setSel(rootOf('.prof-zones').querySelector('#zone-map'), MAP);
  await settle();
  setKind('.prof-zones', 'kills');
  await settle();
  await generateOn('.prof-zones');
  check('held read: the new key Generate is out too (two held reads)', globalThis.__valueGate.held.length === 2,
    String(globalThis.__valueGate.held.length));
  await release();
  check('held read: the old read ending does not put its figures under the new key',
    figuresIn('.prof-zones').length === 0 && !rootOf('.prof-zones').querySelector('.heat-clear'),
    JSON.stringify(rowsIn('.prof-zones')));
  check('held read: the old read ending does not clear the new Generate (it is still loading)',
    !!generateBtn('.prof-zones') && generateBtn('.prof-zones').disabled === true,
    String(generateBtn('.prof-zones') && generateBtn('.prof-zones').disabled));
  await release();
  check('held read: the new key\'s own read lands (its figures are drawn, Clear is offered, Generate is free)',
    !!rootOf('.prof-zones').querySelector('.heat-clear') && generateBtn('.prof-zones').disabled === false,
    JSON.stringify(rowsIn('.prof-zones')));

  // O3: a control changed while the read is out: the figures that land are out of date.
  globalThis.__setCtx(mainCtx);
  await settle();
  globalThis.__valueGate = { held: [] };
  setKind('.prof-zones', 'kills');
  await settle();
  await generateOn('.prof-zones');
  setKind('.prof-zones', 'deaths');
  await settle();
  await release();
  check('a control changed during a held read: the landed figures are marked out of date',
    staleIn('.prof-zones') && figuresIn('.prof-zones').length > 0,
    `stale=${staleIn('.prof-zones')} figures=${figuresIn('.prof-zones').length}`);
  globalThis.__valueGate = null;
  unmount(keyApp);
}

// --- P. the heatmap card: a key change without a remount, and a read held across one ----
console.log('P. the heatmap card: a control changed after a key change is remembered; a read held across a key change is dropped');
{
  const GRID = { w: 1, h: 1, minX: 0, maxX: 1, minY: 0, maxY: 1, cells: [] };
  globalThis.__heatGate = null;
  globalThis.__heatGenerate = () => {
    if (globalThis.__heatGate) return new Promise((resolve) => globalThis.__heatGate.held.push(() => resolve(GRID)));
    return Promise.resolve(GRID);
  };
  const heatKindOf = () => rootOf('.hc')?.querySelector('#heat-kind')?.value;
  const genBtn = () => rootOf('.hc')?.querySelector('.heat-generate');
  const releaseHeat = async () => {
    const f = globalThis.__heatGate.held.shift();
    if (f) f();
    await settle();
  };
  viewstate.resetViewState();
  globalThis.__heatInitKey = 'heat-main';
  let heatApp = mount(KeyHeat, { target, props: { spectra } });
  await settle();
  globalThis.__setHeatKey('heat-other');
  await settle();
  setKind('.hc', 'deaths');
  await settle();
  unmount(heatApp);
  globalThis.__heatInitKey = 'heat-other';
  heatApp = mount(KeyHeat, { target, props: { spectra } });
  await settle();
  check('heatmap: a key change without a remount, then a control change, is remembered after leave and return',
    heatKindOf() === 'deaths', String(heatKindOf()));
  unmount(heatApp);

  // A read held across a key change: the old read ends with nothing applied and no Generate freed.
  globalThis.__heatInitKey = 'heat-main';
  heatApp = mount(KeyHeat, { target, props: { spectra } });
  await settle();
  globalThis.__heatGate = { held: [] };
  setKind('.hc', 'kills');
  await settle();
  await generateOn('.hc');
  globalThis.__setHeatKey('heat-other');
  await settle();
  await generateOn('.hc');
  check('heatmap held read: two reads are out (the old key and the new one)', globalThis.__heatGate.held.length === 2,
    String(globalThis.__heatGate.held.length));
  await releaseHeat();
  check('heatmap held read: the old read ending does not free the new Generate (still loading)',
    !!genBtn() && genBtn().disabled === true, String(genBtn() && genBtn().disabled));
  await releaseHeat();
  check('heatmap held read: the new read lands and Generate is free again', !!genBtn() && genBtn().disabled === false,
    String(genBtn() && genBtn().disabled));
  globalThis.__heatGate = null;
  unmount(heatApp);
}

console.log('U. a sideloaded zones value reaches ZonesRadar, and the view shows only the filters its statement reads');
{
  const target = document.createElement('div');
  document.body.appendChild(target);
  const zzKinds = [{ id: 'zz', label: 'Zone share', kind: 'zones', sql: 'SELECT 1' }];
  const def = { kind: 'zones', polar: false, positive: 'SELECT 1', negative: '', positiveLabel: '', negativeLabel: '', events: '', params: {} };
  globalThis.__userZoneRows = [{ subject: '', dim: `${MAP}|0`, value: 7 }];
  globalThis.__userZoneBinds = [':round_from', ':z_min'];
  globalThis.__userZoneReads = [];
  const app = mount(UserZones, { target, props: { map: MAP, scope: { kind: 'map', map: MAP }, def, kinds: zzKinds } });
  await settle(40);
  const items = [...target.querySelectorAll('.zr-list li')].map((li) => text(li));
  check('the sideloaded zones rows reach the radar: the zone list shows its figure',
    items.filter((t) => /7$/.test(t)).length === 1 && items.filter((t) => /—$/.test(t)).length === 2, items.join(' | '));
  check('the read was the zones read of the kind, with the view filter', globalThis.__userZoneReads.length >= 1 &&
    globalThis.__userZoneReads[0].def.positive === 'SELECT 1' && globalThis.__userZoneReads[0].filter.roundFrom === -1,
    JSON.stringify(globalThis.__userZoneReads[0] && globalThis.__userZoneReads[0].filter));
  check('the controls show the round range and the floor only (the binds the statement reads)',
    !!target.querySelector('#heat-from') && !target.querySelector('#heat-side') && !target.querySelector('#heat-player') && !target.querySelector('#heat-team'),
    ['heat-from', 'heat-side', 'heat-player', 'heat-team'].map((id) => id + '=' + !!target.querySelector('#' + id)).join(' '));
  unmount(app);
  target.remove();
}
globalThis.__userZoneRows = null;
globalThis.__userZoneBinds = null;

check('no uncaught error or rejection', errors.length === 0, errors.map(String).join(' | '));
console.log(failures === 0 ? 'ALL PASS' : `${failures} FAILURE(S)`);
process.exit(failures === 0 ? 0 : 1);
