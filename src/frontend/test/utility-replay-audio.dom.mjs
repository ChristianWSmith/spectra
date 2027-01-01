// jsdom driver for the utility popup's AUDIO (UtilityThrowReplay's sound engine and the popup's own
// UtilityReplayVolume control). It pins three things at the prop and pref level:
//   1. only the utility sound rows of the pinned throw's window reach the sound engine (no gun,
//      footstep, announcer, C4 or kill row; no other player's row; no row outside the window),
//      and the engine is fed nothing but setLandmarks / setRounds / setUtilityVolume / setMuted;
//   2. the saved utility_volume and mute_utility are honoured when the popup starts (and the
//      defaults apply when they are absent);
//   3. the popup's volume slider and mute toggle change the saved pref (and the live engine
//      setting) and nothing else: no other pref is written, no engine or renderer call is made.
//
// The replay stages, the playback engine, the renderer and the sound engine are scripted stubs
// (installed as module hooks scoped to UtilityThrowReplay.svelte's own imports), so no AudioContext
// is created: the sound engine is a recording stand-in. Its pure helpers (MUTE_PREFS, prefMute,
// prefVolume) are the REAL sfx.js exports, so the defaults checked here are the shipped ones.
// The window and the world narrowing are the real utilitywindow.js functions.
//
// From frontend/ run:   node test/utility-replay-audio.dom.mjs
import { registerHooks } from 'node:module';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { pathToFileURL } from 'node:url';

const SFX_REAL = pathToFileURL(resolve('src/lib/replay/sfx.js')).href;
const data = (src) => 'data:text/javascript,' + encodeURIComponent(src);

// The stand-ins. Each import the popup pulls from the replay engine modules resolves to one of these
// (only when the importer is UtilityThrowReplay.svelte), so the rest of the app keeps the real modules.
const STUBS = {
  preload: data(`
    export function replayStages(id, opts) { globalThis.__stageCalls.push({ id, opts }); return globalThis.__stages; }
  `),
  engine: data(`
    export function createEngine(d, tr) { return globalThis.__makeRecorder('engine', { data: d, tickRate: tr }); }
  `),
  renderer: data(`
    export function createRenderer(canvas, opts) { return globalThis.__makeRecorder('renderer', { canvas, opts }); }
  `),
  world: data(`
    export function pushWorldToRenderer(renderer, world, plan) { globalThis.__pushed.push({ world, plan }); }
  `),
  icons: data(`
    export async function loadIconManifest() { return { count: 0, icons: {} }; }
    export async function preloadIcons() { return []; }
  `),
  sfx: data(`
    export { MUTE_PREFS, prefMute, prefVolume, prefSpatial, SPATIAL_PREF } from ${JSON.stringify(SFX_REAL)};
    export function createSfxEngine(opts) { return globalThis.__makeRecorder('sfx', { opts }); }
  `),
};

registerHooks({
  resolve(specifier, context, nextResolve) {
    if (specifier === 'svelte' || specifier.startsWith('svelte/')) {
      return nextResolve(specifier, { ...context, conditions: ['browser', ...(context.conditions || [])] });
    }
    if (specifier === '@wailsio/runtime') {
      return { url: pathToFileURL(resolve('test/stubs/wails-runtime.mjs')).href, shortCircuit: true };
    }
    if (specifier.includes('bindings/github.com')) {
      return { url: pathToFileURL(resolve('test/stubs/bindings.mjs')).href, shortCircuit: true };
    }
    if ((context.parentURL || '').endsWith('/components/UtilityThrowReplay.svelte')) {
      const key = {
        '../replay/preload.js': 'preload',
        '../replay/engine.js': 'engine',
        '../replay/renderer.js': 'renderer',
        '../replay/world.js': 'world',
        '../replay/icons.js': 'icons',
        '../replay/sfx.js': 'sfx',
      }[specifier];
      if (key) return { url: STUBS[key], shortCircuit: true };
    }
    return nextResolve(specifier, context);
  },
  load(url, context, nextLoad) {
    const filename = url.startsWith('file:') ? new URL(url).pathname : '';
    const inSrc = filename.startsWith(process.cwd() + '/src/');
    if (inSrc && url.endsWith('.svelte.js')) {
      const { compileModule } = globalThis.__svelteCompiler;
      return { format: 'module', source: compileModule(readFileSync(filename, 'utf8'), { filename, generate: 'client' }).js.code, shortCircuit: true };
    }
    if (inSrc && url.endsWith('.svelte')) {
      const { compile } = globalThis.__svelteCompiler;
      const source = compile(readFileSync(filename, 'utf8'), { filename, generate: 'client', css: 'injected', runes: true }).js.code;
      return { format: 'module', source, shortCircuit: true };
    }
    return nextLoad(url, context);
  },
});

const { JSDOM } = await import('jsdom');
globalThis.__svelteCompiler = await import('svelte/compiler');
const dom = new JSDOM('<!doctype html><html><body></body></html>', { pretendToBeVisual: true, url: 'http://localhost/' });
for (const k of ['window', 'document', 'navigator', 'HTMLElement', 'HTMLInputElement', 'HTMLButtonElement',
  'HTMLAnchorElement', 'SVGElement', 'Element', 'Node', 'Text', 'Comment', 'DocumentFragment', 'getComputedStyle',
  'requestAnimationFrame', 'cancelAnimationFrame', 'CustomEvent', 'Event', 'WebKitCSSMatrix', 'customElements', 'KeyboardEvent', 'MouseEvent',
  'MutationObserver']) {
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
globalThis.ResizeObserver = class {
  observe() {}
  unobserve() {}
  disconnect() {}
};
dom.window.HTMLCanvasElement.prototype.getContext = () => null;

const errors = [];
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

// Every stand-in records each method call as [name, args] on its own `calls` list, and keeps the
// instance on a per-kind list so a check can read the one the popup made.
globalThis.__stageCalls = [];
globalThis.__stages = null;
globalThis.__pushed = [];
globalThis.__made = { engine: [], renderer: [], sfx: [] };
globalThis.__makeRecorder = (kind, extra) => {
  const target = { ...extra, kind, calls: [], destroyed: false };
  const proxy = new Proxy(target, {
    get(t, p) {
      if (p in t || typeof p === 'symbol' || p === 'then') return t[p];
      return (...args) => {
        t.calls.push([p, args]);
        if (p === 'destroy') t.destroyed = true;
        return undefined;
      };
    },
  });
  globalThis.__made[kind].push(proxy);
  return proxy;
};

const { mount, unmount, flushSync } = await import('svelte');
const bindings = await import('./stubs/bindings.mjs');
const { utilityThrowWindow, isolateWorld } = await import(pathToFileURL(resolve('src/lib/replay/utilitywindow.js')).href);
const { prefVolume, prefMute, prefSpatial, MUTE_PREFS } = await import(SFX_REAL);
// The same module instance the pane imports (services.js is real here): the live-change listener is shared.
const { notifySpatialPrefChanged } = await import(pathToFileURL(resolve('src/lib/services.js')).href);
const Pane = (await import(pathToFileURL(resolve('src/lib/components/UtilityThrowReplay.svelte')).href)).default;
const VolumeControl = (await import(pathToFileURL(resolve('src/lib/components/UtilityReplayVolume.svelte')).href)).default;

// The canvas has no 2D context under jsdom; the pane never draws through it (the renderer is a stub).
const sleep = (ms = 40) => new Promise((r) => setTimeout(r, ms));
async function settle(n = 10) {
  for (let i = 0; i < n; i++) {
    await sleep(25);
    flushSync();
  }
}

let failures = 0;
function check(name, cond, detail = '') {
  if (cond) console.log(`  ok   ${name}`);
  else {
    failures++;
    console.log(`  FAIL ${name}${detail ? ': ' + detail : ''}`);
  }
}

// ---- the fixture: one pinned throw (thrower THROWER, detonation at tick 600) on a 64-tick match.
const THROWER = '76561198000000001';
const OTHER = '76561198000000002';
const THROW_TICK = 500;
const DET_TICK = 600;
const TICK_RATE = 64;
const MATCH_ID = 7;
const WINDOW = utilityThrowWindow(THROW_TICK, DET_TICK, TICK_RATE);

const utilRow = (over) => ({ steamId: THROWER, round: 3, entity: 11, ...over });
// The rows the sidecar writes name no player for a bounce or a fire cue (attacker ''), so they are
// built with steamId '' (a bounce ties to the throw by its projectile entity, 11 here).
const unattributedRow = (over) => ({ steamId: '', round: 3, entity: 11, ...over });
// The utility sound rows of the thrower's window (their kinds are UTILITY_SOUND_KINDS, any bucket).
const SOUND_ROWS = [
  utilRow({ tick: 480, kind: 'grenade_throw', bucket: 'throw' }),
  utilRow({ tick: 600, kind: 'grenade', bucket: 'detonation' }),
  unattributedRow({ tick: 550, kind: 'grenade_bounce', bucket: 'bounce' }),
  unattributedRow({ tick: 620, kind: 'extinguish', bucket: '' }),
  unattributedRow({ tick: 630, kind: 'start_failed', bucket: '' }),
  unattributedRow({ tick: 640, kind: 'fade_out', bucket: '' }),
];
const EXPECTED_KINDS = ['grenade_throw', 'grenade', 'grenade_bounce', 'extinguish', 'start_failed', 'fade_out'];
// Rows the popup must NOT feed the sound engine: the thrower's non-utility sounds in the window, a
// utility sound of another player in the window, and the thrower's utility sounds outside it.
const NON_UTILITY_ROWS = [
  utilRow({ tick: 510, kind: 'gunshot', bucket: 'shot' }),
  utilRow({ tick: 520, kind: 'footstep', bucket: 'footstep' }),
  utilRow({ tick: 530, kind: 'announcer', bucket: 'announcer' }),
  utilRow({ tick: 540, kind: 'c4_beep', bucket: 'bomb' }),
  utilRow({ tick: 560, kind: 'kill', bucket: 'kill' }),
];
const OTHER_PLAYER_ROW = { steamId: OTHER, round: 3, entity: 12, tick: 560, kind: 'grenade', bucket: 'detonation' };
// Another projectile's bounce in the window (entity 12, not this throw's): never fed.
const OTHER_BOUNCE_ROW = unattributedRow({ tick: 570, kind: 'grenade_bounce', bucket: 'bounce', entity: 12 });
const OUTSIDE_ROWS = [
  utilRow({ tick: WINDOW.from - 1, kind: 'grenade', bucket: 'detonation' }),
  unattributedRow({ tick: WINDOW.to + 1, kind: 'extinguish', bucket: '' }),
];
const WORLD_ROWS = [...SOUND_ROWS, ...NON_UTILITY_ROWS, OTHER_PLAYER_ROW, OTHER_BOUNCE_ROW, ...OUTSIDE_ROWS];

const stagesFor = () => ({
  meta: { hasSidecar: true, tickRate: TICK_RATE, players: [{ steamId: OTHER }, { steamId: THROWER }] },
  positions: { frames: [{ tick: WINDOW.from, players: [] }] },
  pack: null,
  world: { rows: WORLD_ROWS, tracks: new Map(), fires: null, smokeVoxels: null },
  state: null,
  events: null,
  elevation: null,
});

// The saved prefs the popup reads at start. `prefs` maps a key to the stored value (null = absent).
function scriptPrefs(prefs) {
  bindings.handlers.GetPref = (key) => (key in prefs ? prefs[key] : null);
}

let inst = null;
let target = null;
async function mountPane(props = {}) {
  unmountPane();
  globalThis.__made.engine.length = 0;
  globalThis.__made.renderer.length = 0;
  globalThis.__made.sfx.length = 0;
  target = document.createElement('div');
  document.body.appendChild(target);
  inst = mount(Pane, {
    target,
    props: { matchId: MATCH_ID, throwTick: THROW_TICK, detTick: DET_TICK, thrower: THROWER, ...props },
  });
  await settle(20);
}
function unmountPane() {
  if (inst) unmount(inst);
  inst = null;
  if (target) target.remove();
  target = null;
}
const sfxOf = () => globalThis.__made.sfx[0];
const engineOf = () => globalThis.__made.engine[0];
const methodsOf = (rec) => rec.calls.map(([name]) => name);
const callsOf = (rec, name) => rec.calls.filter(([n]) => n === name).map(([, args]) => args);

// Section 1: the window and the stand-ins the pane reads.
globalThis.__stages = stagesFor();
scriptPrefs({ utility_volume: 0.35, mute_utility: true });
bindings.calls.length = 0;
await mountPane();
const sfx = sfxOf();
const engine = engineOf();

check('the pane mounts a utility sound engine once for its match', globalThis.__made.sfx.length === 1 && sfx.opts.matchId === MATCH_ID,
  `${globalThis.__made.sfx.length} engines`);
check('the sound engine is driven by the pane\'s own playback engine', sfx.opts.engine === engine);
check('the pane reads its stages for the match with the forced reload', globalThis.__stageCalls.length >= 1 &&
  globalThis.__stageCalls[0].id === MATCH_ID && globalThis.__stageCalls[0].opts?.force === true,
  JSON.stringify(globalThis.__stageCalls[0]));
check('the pane sets a loop window around the throw and detonation',
  callsOf(engine, 'setLoopTicks')[0]?.[0] === WINDOW.from && callsOf(engine, 'setLoopTicks')[0]?.[1] === WINDOW.to,
  JSON.stringify(callsOf(engine, 'setLoopTicks')));

// Section 2: only the utility sound rows reach the engine.
const fed = callsOf(sfx, 'setLandmarks');
check('setLandmarks is called once at start', fed.length === 1, String(fed.length));
const fedRows = fed[0] ? fed[0][0] : [];
check('the engine is fed exactly the thrower\'s utility sound rows in the window',
  Array.isArray(fedRows) && fedRows.length === EXPECTED_KINDS.length &&
    fedRows.every((r, i) => r === SOUND_ROWS.find((s) => s.kind === EXPECTED_KINDS[i] && s.tick === r.tick)),
  JSON.stringify(fedRows && fedRows.map((r) => [r.kind, r.tick])));
check('the fed rows carry the bounce and the fire cues (sound-only kinds)',
  fedRows.some((r) => r.kind === 'grenade_bounce') && fedRows.some((r) => r.kind === 'extinguish') && fedRows.some((r) => r.kind === 'fade_out'));
const NON_UTILITY_KINDS = ['gunshot', 'footstep', 'announcer', 'c4_beep', 'kill'];
check('no gun, footstep, announcer, C4 or kill row reaches the engine',
  !fedRows.some((r) => NON_UTILITY_KINDS.includes(r.kind)));
check('no other player\'s row reaches the engine', !fedRows.some((r) => r.steamId === OTHER));
check('no other projectile\'s bounce reaches the engine', !fedRows.some((r) => r.entity === 12));
check('no row outside the loop window reaches the engine',
  !fedRows.some((r) => r.tick < WINDOW.from || r.tick > WINDOW.to));
check('the fed rows are the window\'s sound rows from isolateWorld (the same filter)',
  JSON.stringify(fedRows.map((r) => r.tick)) === JSON.stringify(isolateWorld({ rows: WORLD_ROWS, tracks: new Map(), fires: null, smokeVoxels: null },
    { from: WINDOW.from, to: WINDOW.to, thrower: THROWER }).soundRows.map((r) => r.tick)));
check('the sound engine gets no round set (the popup has no round timeline)', JSON.stringify(callsOf(sfx, 'setRounds')) === JSON.stringify([[null]]));
// The attenuation pair is the one deliberate exception to the utility-only wiring: the spatial mode and the
// spatial view (the renderer's projection) let a utility sound attenuate by its landmark position, the same
// as the regular replay. The rest of the match-wide feeds stay out. Everything else about the sound engine
// (landmarks, rounds, volume, mute) is unchanged.
const SOUND_ONLY_SETTERS = ['setSoundEvents', 'setBullets', 'setTeams', 'setDecoyPlan', 'setKitEvidence'];
check('the sound engine is never given the match-wide sound feeds (no gun, announcer, team or decoy setter)',
  !methodsOf(sfx).some((m) => SOUND_ONLY_SETTERS.includes(m)), methodsOf(sfx).join(','));
check('the sound engine receives the utility wiring plus the spatial pair (landmarks, rounds, volume, mute, view, mode)',
  JSON.stringify(methodsOf(sfx)) === JSON.stringify(['setLandmarks', 'setRounds', 'setUtilityVolume', 'setMuted', 'setSpatialView', 'setSpatialMode']),
  methodsOf(sfx).join(','));
check('the pref reads at start are the utility pair and the spatial mode only',
  JSON.stringify([...new Set(bindings.calls.filter((c) => c.method === 'GetPref').map((c) => c.args[0]))].sort()) ===
    JSON.stringify(['mute_utility', 'spatial_audio', 'utility_volume']),
  JSON.stringify(bindings.calls.filter((c) => c.method === 'GetPref').map((c) => c.args[0])));

// Section 3: the saved utility volume and mute are honoured at start.
check('the saved utility_volume (0.35) is applied at start', JSON.stringify(callsOf(sfx, 'setUtilityVolume')) === JSON.stringify([[0.35]]),
  JSON.stringify(callsOf(sfx, 'setUtilityVolume')));
check('the saved mute_utility (true) is applied to the utility bus at start',
  JSON.stringify(callsOf(sfx, 'setMuted')) === JSON.stringify([['utility', true]]), JSON.stringify(callsOf(sfx, 'setMuted')));
const pane = target.querySelector('.utility-replay');
check('the popup shows the volume control beside the play control', target.querySelector('.utility-replay-volume input[type="range"]') !== null);
check('the pane is ready (its stage shown, the loading notice gone)', pane && !pane.classList.contains('hidden'));

// Section 4: the popup's control changes the saved pref and nothing else.
unmountPane();
scriptPrefs({ utility_volume: 0.35, mute_utility: true });
bindings.calls.length = 0;
await mountPane();
const sfx2 = sfxOf();
const engine2 = engineOf();
const sfxBefore = sfx2.calls.length;
const engBefore = engine2.calls.length;
const setPrefBefore = bindings.calls.length;
const slider = target.querySelector('.utility-replay-volume input[type="range"]');
slider.value = '60';
slider.dispatchEvent(new window.Event('input', { bubbles: true }));
slider.dispatchEvent(new window.Event('change', { bubbles: true }));
await settle();
const sliderCalls = sfx2.calls.slice(sfxBefore);
check('a slider change sets the live utility level only', JSON.stringify(sliderCalls) === JSON.stringify([['setUtilityVolume', [0.6]]]),
  JSON.stringify(sliderCalls));
const sliderSets = bindings.calls.slice(setPrefBefore).filter((c) => c.method === 'SetPref');
check('a slider change persists utility_volume and no other pref',
  sliderSets.length === 1 && sliderSets[0].args[0] === 'utility_volume' && sliderSets[0].args[1] === 0.6,
  JSON.stringify(sliderSets.map((c) => c.args)));
check('a slider change makes no engine or renderer call', engine2.calls.length === engBefore);

const muteBtn = target.querySelector('.utility-replay-volume button[aria-pressed]');
const muteBefore = sfx2.calls.length;
const setPrefMuteBefore = bindings.calls.length;
muteBtn.dispatchEvent(new window.MouseEvent('click', { bubbles: true, cancelable: true }));
await settle();
const muteCalls = sfx2.calls.slice(muteBefore);
check('the mute toggle unmutes the utility bus only', JSON.stringify(muteCalls) === JSON.stringify([['setMuted', ['utility', false]]]),
  JSON.stringify(muteCalls));
const muteSets = bindings.calls.slice(setPrefMuteBefore).filter((c) => c.method === 'SetPref');
check('the mute toggle persists mute_utility and no other pref',
  muteSets.length === 1 && muteSets[0].args[0] === MUTE_PREFS.utility && muteSets[0].args[1] === false,
  JSON.stringify(muteSets.map((c) => c.args)));
check('the mute toggle makes no engine or renderer call', engine2.calls.length === engBefore);
check('the pane never writes a non-utility pref at any point', bindings.calls.every((c) =>
  c.method !== 'SetPref' || c.args[0] === 'utility_volume' || c.args[0] === 'mute_utility'),
  JSON.stringify(bindings.calls.filter((c) => c.method === 'SetPref').map((c) => c.args[0])));
unmountPane();

// Section 5: teardown destroys the sound engine it created and the playback engine it drives.
check('unmounting the popup destroys its sound engine', sfx2.destroyed === true);
check('unmounting the popup destroys its playback engine', engine2.destroyed === true);

// Section 6: with no saved prefs the popup starts at the shipped defaults.
scriptPrefs({});
bindings.calls.length = 0;
await mountPane();
const sfx3 = sfxOf();
check('absent prefs start the utility level at the shipped default', JSON.stringify(callsOf(sfx3, 'setUtilityVolume')) ===
  JSON.stringify([[prefVolume(null)]]), JSON.stringify(callsOf(sfx3, 'setUtilityVolume')));
check('absent prefs start the utility bus at its shipped mute default', JSON.stringify(callsOf(sfx3, 'setMuted')) ===
  JSON.stringify([['utility', prefMute(null, 'utility')]]), JSON.stringify(callsOf(sfx3, 'setMuted')));
// Attenuation is on by default: an unset spatial_audio key starts the utility engine attenuated.
check('an unset spatial_audio key starts the utility sound engine attenuated', JSON.stringify(callsOf(sfx3, 'setSpatialMode')) ===
  JSON.stringify([[prefSpatial(null)]]) && prefSpatial(null) === 'attenuated', JSON.stringify(callsOf(sfx3, 'setSpatialMode')));
check('the utility spatial view is wired once at start', callsOf(sfx3, 'setSpatialView').length === 1, String(callsOf(sfx3, 'setSpatialView').length));

// Section 7: a Settings change reaches the mounted popup's sound engine without a remount, and teardown
// removes the listener (a later change touches nothing).
notifySpatialPrefChanged('off');
flushSync();
check('a Settings change to off reaches the mounted utility sound engine live', JSON.stringify(callsOf(sfx3, 'setSpatialMode').at(-1)) ===
  JSON.stringify(['off']), JSON.stringify(callsOf(sfx3, 'setSpatialMode')));
notifySpatialPrefChanged('attenuated');
check('a second Settings change reaches it too', JSON.stringify(callsOf(sfx3, 'setSpatialMode').at(-1)) === JSON.stringify(['attenuated']));
const spatialCallsBefore = callsOf(sfx3, 'setSpatialMode').length;
unmountPane();
notifySpatialPrefChanged('off');
check('after teardown a Settings change makes no call on the destroyed sound engine (the listener is removed)',
  callsOf(sfx3, 'setSpatialMode').length === spatialCallsBefore && sfx3.destroyed === true);

// Section 8: a Settings change that lands while start() is still reading the saved spatial pref wins:
// the stale saved value must not overwrite it (the spatialChanged guard). The read is held open, the
// change fires, then the old saved value ('attenuated') resolves; the engine must end on the change ('off')
// and never be handed the stale value.
{
  let resolveSpatial;
  const spatialRead = new Promise((r) => {
    resolveSpatial = r;
  });
  scriptPrefs({});
  bindings.handlers.GetPref = (key) => (key === 'spatial_audio' ? spatialRead : null);
  bindings.calls.length = 0;
  const mounting = mountPane();
  for (let i = 0; i < 100 && !bindings.calls.some((c) => c.method === 'GetPref' && c.args[0] === 'spatial_audio'); i++) {
    await settle(5);
  }
  notifySpatialPrefChanged('off');
  resolveSpatial('attenuated');
  await mounting;
  await settle(40);
  const sfxRace = sfxOf();
  const modes = callsOf(sfxRace, 'setSpatialMode').map(([m]) => m);
  check('a change made during the start read reaches the engine as the last mode', modes.at(-1) === 'off', JSON.stringify(modes));
  check('the stale saved value is never handed to the engine after the change', !modes.includes('attenuated'), JSON.stringify(modes));
  unmountPane();
  bindings.handlers.GetPref = (key) => null;
}
// Section 8: the decoy. The popup's decoy icon comes from buildDecoyPlan over the window's rows (no shots: the
// popup plays the utility bus only), and the decoy's loop ends on its explosion (decoyDetTick), not its rest.
const DECOY_REST = 540;
const DECOY_DET = 900;
const DECOY_ENT = '21';
const decoyRow = (over) => ({ steamId: THROWER, round: 3, entity: 21, weapon: 'Decoy Grenade', ...over });
const DECOY_THROW = decoyRow({ tick: THROW_TICK, kind: 'grenade_throw', bucket: 'throw' });
const DECOY_LAND = decoyRow({ tick: DECOY_REST, kind: 'decoy_activated', bucket: 'land', x: 10, y: 20, z: 30 });
const DECOY_BLAST = decoyRow({ tick: DECOY_DET, kind: 'grenade', bucket: 'detonation' });
const DECOY_TRACK = new Map([[DECOY_ENT, [{ tick: THROW_TICK, x: 0, y: 0, z: 0 }, { tick: DECOY_REST, x: 10, y: 20, z: 30 }]]]);
const decoyStages = (rows) => ({ ...stagesFor(), world: { rows, tracks: DECOY_TRACK, fires: null, smokeVoxels: null } });
const lastPush = () => globalThis.__pushed[globalThis.__pushed.length - 1];

// 8a. No explosion row: no icon (the plan is empty) and the throw's trajectory and rest row still reach the renderer.
globalThis.__stages = decoyStages([DECOY_THROW, DECOY_LAND]);
globalThis.__pushed.length = 0;
await mountPane({ detTick: DECOY_REST });
const noBlast = lastPush();
check('a decoy with no explosion row draws no icon (the plan is empty)', noBlast && Array.isArray(noBlast.plan) && noBlast.plan.length === 0,
  JSON.stringify(noBlast && noBlast.plan));
check('a decoy with no explosion row still feeds its rest row to the renderer', noBlast && noBlast.world.rows.some((r) => r.kind === 'decoy_activated'),
  JSON.stringify(noBlast && noBlast.world.rows.map((r) => r.kind)));
check('a decoy with no explosion row still feeds its flight track (the trajectory)', noBlast && noBlast.world.tracks instanceof Map
  && noBlast.world.tracks.has(DECOY_ENT), JSON.stringify(noBlast && [...noBlast.world.tracks.keys()]));
unmountPane();

// 8b. With its explosion: the plan has one icon at the rest point, no shots (no state stream), and the loop ends on the blast.
globalThis.__stages = decoyStages([DECOY_THROW, DECOY_LAND, DECOY_BLAST]);
globalThis.__pushed.length = 0;
await mountPane({ detTick: DECOY_REST, decoyDetTick: DECOY_DET });
const withBlast = lastPush();
const decoyWin = utilityThrowWindow(THROW_TICK, DECOY_DET, TICK_RATE);
check('a decoy loop ends on its explosion, not its rest', callsOf(globalThis.__made.engine[0], 'setLoopTicks')[0]?.[1] === decoyWin.to,
  JSON.stringify(callsOf(globalThis.__made.engine[0], 'setLoopTicks')));
check('a decoy with its explosion gets one icon at its rest point', withBlast && withBlast.plan.length === 1
  && withBlast.plan[0].landTick === DECOY_REST && withBlast.plan[0].detTick === DECOY_DET
  && withBlast.plan[0].x === 10 && withBlast.plan[0].y === 20 && withBlast.plan[0].z === 30,
  JSON.stringify(withBlast && withBlast.plan));
check('the popup never gives the decoy a gun cadence (no state stream: no shots, no weapon)',
  withBlast && withBlast.plan.length === 1 && withBlast.plan[0].shots.length === 0 && withBlast.plan[0].weapon === null,
  JSON.stringify(withBlast && withBlast.plan));
unmountPane();

check('no runtime errors', errors.length === 0, errors.map((e) => e.message).join(' | '));
unmountPane();
console.log(failures ? `\n${failures} FAILURE(S)` : '\nALL PASS');
process.exit(failures || errors.length ? 1 : 0);
