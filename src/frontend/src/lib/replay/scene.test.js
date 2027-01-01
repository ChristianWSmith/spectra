import { test } from 'node:test';
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { installEsmDirHook } from '../../../test/esm-dir-hook.mjs';

// scene.js → world.js → services.js → the generated bindings: redirect them to
// the test stubs before the module graph loads (same wiring as world-hydration.test.js).
installEsmDirHook();
const stub = (name) => new URL(`../../../test/stubs/${name}`, import.meta.url).href;
registerHooks({
  resolve(specifier, context, nextResolve) {
    if (specifier === '@wailsio/runtime') return { url: stub('wails-runtime.mjs'), shortCircuit: true };
    if (specifier.includes('bindings/github.com')) return { url: stub('bindings.mjs'), shortCircuit: true };
    return nextResolve(specifier, context);
  },
});

const { createReplayScene } = await import('./scene.js');

const WORLD_SETTERS = [
  'setAliveCounts', 'setBombActions', 'setDecoyPlan', 'setDoorRuns',
  'setFireCells', 'setGrenadeTracks', 'setKitEvidence', 'setLandmarks', 'setSmokeVoxels',
];

// A recording renderer: every setter call is logged in order, so the test
// pins the push sequence and the values each setter received.
function fakeRendererFactory(log) {
  return (canvas, opts) => {
    log.push(['createRenderer', canvas, opts]);
    const r = { destroyed: false };
    // world-push setters (pushWorldToRenderer) are logged too; the assertions filter them
    for (const name of WORLD_SETTERS) r[name] = (...args) => log.push([name, ...args]);
    const setters = [
      'setRounds', 'setPack', 'setDoorGeom', 'setElevation', 'setBlinds', 'setChat', 'setIcons',
      'setVoices', 'setSlotPresence', 'setTeamTint', 'setSoundPulseGate', 'setPlayerSoundCues', 'setEnemyRanges', 'setOpponentDead', 'setCameraPresence', 'setSideInsets',
      'setStateIndex', 'setSideIndex', 'setBullets', 'resize', 'setCameraMode',
      'setDropLayers', 'setOverlayLayers', 'setTrails', 'setOverlaysVisible',
    ];
    for (const name of setters) {
      r[name] = (...args) => log.push([name, ...args]);
    }
    r.destroy = () => {
      r.destroyed = true;
      log.push(['renderer.destroy']);
    };
    return r;
  };
}

function fakeEngineFactory(log) {
  return (data, tickRate) => {
    log.push(['createEngine', data, tickRate]);
    return {
      setRounds: (r) => log.push(['setRounds', r]),
      setSkipFreeze: (v) => log.push(['setSkipFreeze', v]),
      destroy: () => log.push(['engine.destroy']),
    };
  };
}

function inputs(overrides = {}) {
  let thunkCalls = 0;
  return {
    base: {
      rounds: ['r1'],
      skipFreeze: true,
      pack: 'pack',
      radarImg: 'radar',
      packTf: 'tf',
      layerImgs: 'layers',
      doorGeom: 'doors',
      elevation: 'elev',
      world: {}, // an empty world: pushWorldToRenderer runs and makes its setter calls
      decoyPlan: () => ({ decoy: true }),
      blindRows: [],
      chatLines: [],
      iconObj: {},
      playerColors: ['c'],
      speaking: null,
      radarPresence: () => true,
      opponentDeadOf: () => false,
      playerConnected: () => true,
      sideInsets: () => [3, 4],
      stateIndex: 'si',
      sideIndex: 'sx',
      bullets: () => ['b'],
      cameraMode: 'smart',
      dropLayers: { guns: false, util: false, kits: false },
      overlayLayers: { hud: true, feed: true, chat: false },
      trails: false,
      overlaysVisible: true,
      ...overrides,
    },
    thunkCalls: () => thunkCalls,
  };
}

test('createReplayScene builds the engine eagerly and the renderer only on start', () => {
  const log = [];
  const scene = createReplayScene({
    canvas: 'canvas',
    data: 'data',
    tickRate: 64,
    players: ['p'],
    engineFactory: fakeEngineFactory(log),
    rendererFactory: fakeRendererFactory(log),
  });
  assert.deepEqual(log, [['createEngine', 'data', 64]]);
  assert.equal(scene.renderer, null);
});

test('start pushes rounds and skip-freeze first, then the renderer inputs in order', () => {
  const log = [];
  const onUserCamera = () => {};
  const scene = createReplayScene({
    canvas: 'canvas',
    data: 'data',
    tickRate: 64,
    players: ['p'],
    onUserCamera,
    engineFactory: fakeEngineFactory(log),
    rendererFactory: fakeRendererFactory(log),
  });
  const { base } = inputs();
  const started = scene.start(base);
  const names = log.map((e) => e[0]).filter((n) => !WORLD_SETTERS.includes(n));
  assert.deepEqual(names.slice(0, 4), ['createEngine', 'setRounds', 'setSkipFreeze', 'createRenderer']);
  assert.deepEqual(names.slice(4), [
    'setPack', 'setDoorGeom', 'setElevation', 'setRounds', 'setBlinds', 'setChat', 'setIcons',
    'setVoices', 'setSlotPresence', 'setTeamTint', 'setSoundPulseGate', 'setPlayerSoundCues', 'setEnemyRanges', 'setOpponentDead', 'setCameraPresence', 'setSideInsets',
    'setStateIndex', 'setSideIndex', 'setBullets', 'resize', 'setCameraMode',
    'setDropLayers', 'setOverlayLayers', 'setTrails', 'setOverlaysVisible',
  ]);
  const create = log.find((e) => e[0] === 'createRenderer');
  assert.equal(create[1], 'canvas');
  assert.equal(create[2].engine, scene.engine);
  assert.equal(create[2].data, 'data');
  assert.deepEqual(create[2].players, ['p']);
  assert.equal(create[2].onUserCamera, onUserCamera);
  assert.deepEqual(log.find((e) => e[0] === 'setSideInsets').slice(1), [3, 4]);
  assert.deepEqual(log.find((e) => e[0] === 'setBullets').slice(1), [['b']]);
  // the HUD layer flag (the score/timer margin's input) reaches the renderer unchanged
  assert.deepEqual(log.find((e) => e[0] === 'setOverlayLayers').slice(1), [{ hud: true, feed: true, chat: false }]);
  assert.equal(started.renderer, scene.renderer);
  assert.deepEqual(started.bullets, ['b']);
});

test('rendererOptions are passed through to the renderer factory', () => {
  const log = [];
  const viewport = () => ({ cssW: 10, cssH: 10, dpr: 1 });
  const scene = createReplayScene({
    canvas: 'canvas',
    data: 'data',
    tickRate: 64,
    players: [],
    rendererOptions: { viewport },
    engineFactory: fakeEngineFactory(log),
    rendererFactory: fakeRendererFactory(log),
  });
  scene.start(inputs().base);
  const create = log.find((e) => e[0] === 'createRenderer');
  assert.equal(create[2].viewport, viewport);
});

test('thunks are evaluated at their point in the sequence, once each', () => {
  const log = [];
  let decoy = 0;
  let insets = 0;
  let bullets = 0;
  const scene = createReplayScene({
    canvas: 'canvas',
    data: 'data',
    tickRate: 64,
    players: [],
    engineFactory: fakeEngineFactory(log),
    rendererFactory: fakeRendererFactory(log),
  });
  scene.start({
    ...inputs().base,
    decoyPlan: () => (decoy++, 'plan'),
    sideInsets: () => (insets++, [0, 0]),
    bullets: () => (bullets++, []),
  });
  assert.equal(decoy, 1);
  assert.equal(insets, 1);
  assert.equal(bullets, 1);
});

test('destroy tears down the engine, then the renderer', () => {
  const log = [];
  const scene = createReplayScene({
    canvas: 'canvas',
    data: 'data',
    tickRate: 64,
    players: [],
    engineFactory: fakeEngineFactory(log),
    rendererFactory: fakeRendererFactory(log),
  });
  scene.start(inputs().base);
  log.length = 0;
  scene.destroy();
  assert.deepEqual(log.map((e) => e[0]), ['engine.destroy', 'renderer.destroy']);
  assert.equal(scene.renderer, null);
});
