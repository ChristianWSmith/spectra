// exportHost — the export job's wiring, with fakes for the save dialog, the
// session transport, the replay scene and the MP4 sink. The real driver
// (runExport), the real offline audio (createExportAudio) and the real plan run.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';

// The host reaches sfx.js and services.js (the Wails runtime and bindings),
// so the module-hook stubs exportAudio.test.js uses are installed first.
const stub = (name) => new URL(`../../../test/stubs/${name}`, import.meta.url).href;
registerHooks({
  resolve(specifier, context, nextResolve) {
    if (specifier === '@wailsio/runtime') return { url: stub('wails-runtime.mjs'), shortCircuit: true };
    if (specifier.includes('bindings/github.com')) return { url: stub('bindings.mjs'), shortCircuit: true };
    return nextResolve(specifier, context);
  },
});

const {
  runVideoExport,
  exportSceneInputs,
  exportAudioSettings,
  bankFromManifest,
  projectionFor,
  exportRendererOptions,
  exportRadarOptions,
  exportLayout,
  EXPORT_BACKDROP_COLOR,
} = await import('./exportHost.js');
const { startVideoExportJob, exportJob, cancelVideoExport } = await import('./exportjob.js');
const { defaultExportSettings, EXPORT_RESOLUTIONS } = await import('./exportSettings.js');
const { smartCamTarget, smartZoomCap } = await import('./renderer.js');
const { rhoFor } = await import('./spatialgain.js');

// The four export sizes at or above the 1080-px layout height (1080p, 1440p, 4K, 8K).
const DENSE_SIZES = ['fhd', 'qhd', 'uhd4k', 'uhd8k'].map((k) => EXPORT_RESOLUTIONS[k]);
const { EXPORT_CARD_COLUMN_INSET } = await import('./exportCards.js');

const { exportDropLayers, EXPORT_RADAR_EDGE_INSET } = await import('./exportHost.js');
const { drawRadarImage } = await import('./renderer.js');

const TICK_RATE = 64;

// Two rounds: round 1 is ticks 0..127 (round 2 starts at 128), so the default
// interval of round 1 alone is 2 s of game time at 1x: 128 ticks, 30 fps, 60 frames.
const FIXTURE_ROUNDS = [
  { number: 1, startTick: 0, freezeEndTick: 0, endTick: 100 },
  { number: 2, startTick: 128, freezeEndTick: 0, endTick: 200 },
];
const FIXTURE_TICKS = [0, 64, 128, 192, 256];

function settings(over = {}) {
  const s = defaultExportSettings({ rounds: FIXTURE_ROUNDS });
  return { ...s, interval: { startRound: 1, endRound: 1 }, skipFreeze: false, ...over };
}

function fakeTransport(log, { failFinish = false } = {}) {
  let n = 0;
  return {
    start: async () => {
      log.push('start');
      n += 1;
      return `sess-${n}`;
    },
    chunk: async (id, index) => {
      log.push(`chunk:${index}`);
    },
    finish: async (id, dest) => {
      log.push('finish');
      if (failFinish) throw new Error('finish refused');
      return { path: dest, bytes: 3 };
    },
    cancel: async (id) => {
      log.push(`cancel:${id}`);
    },
  };
}

// A scene fake: the renderer records frames and can throw on one frame.
function fakeScene(log, { throwAtFrame = -1, followCalls = [] } = {}) {
  let frame = 0;
  let destroyed = false;
  const renderer = {
    prepareFrame() {
      return { tilesReady: Promise.resolve() };
    },
    renderFrame(tick) {
      log.push(`frame:${tick}`);
      if (frame === throwAtFrame) throw new Error('render exploded');
      frame += 1;
    },
    worldToScreen: (x, y) => ({ x, y }),
    playerPosAt: () => null,
    // The export's card hook (exportCards.js): recorded, and never called by the fake.
    postPaint: null,
    setPostPaint(fn) {
      renderer.postPaint = fn;
    },
    setFeedFloor() {},
    setChatFloor() {},
  };
  const scene = {
    engine: { setFollow: (slot) => followCalls.push(slot) },
    startInputs: null,
    start(inputs) {
      scene.startInputs = inputs;
      log.push('scene.start');
      return { renderer, bullets: [] };
    },
    destroy() {
      destroyed = true;
      log.push('scene.destroy');
    },
    get destroyed() {
      return destroyed;
    },
  };
  return { scene, makeScene: () => scene };
}

// A sink fake: every video frame yields 3 bytes, so the driver streams chunks.
function fakeSinkFactory() {
  return async ({ onData }) => ({
    submitVideo: async (canvas, tsUs, key, signal) => {
      if (signal && signal.aborted) throw Object.assign(new Error('aborted'), { name: 'AbortError' });
      onData(new Uint8Array([1, 2, 3]));
    },
    submitAudio: async () => {},
    flush: async () => {},
    close: () => {},
  });
}

function replayFixture(extra = {}) {
  return {
    matchId: 'm1',
    tickRate: TICK_RATE,
    data: { ticks: FIXTURE_TICKS },
    players: [],
    rounds: FIXTURE_ROUNDS,
    viewInputs: { rounds: [], world: null, pack: null },
    cueInputs: {},
    getBuffer: () => undefined,
    prepareAudio: async () => ({ sounds: {} }),
    fetchVoicePCM: null,
    theme: null,
    ...extra,
  };
}

function hostArgs(log, opts = {}) {
  const sc = fakeScene(log, opts.scene || {});
  return {
    settings: opts.settings || settings(),
    replay: replayFixture(opts.replay || {}),
    chooseDest: opts.chooseDest || (async () => '/tmp/out.mp4'),
    transport: opts.transport || fakeTransport(log, opts.transportOpts || {}),
    makeScene: sc.makeScene,
    createCanvas: () => ({ width: 0, height: 0 }),
    sinkFactory: fakeSinkFactory(),
    ...opts.extra,
    _scene: sc.scene,
  };
}

function strip(args) {
  const { _scene, ...rest } = args;
  return rest;
}

test('StartExport runs before the first frame is rendered', async () => {
  const log = [];
  const out = await runVideoExport(strip(hostArgs(log)));
  assert.equal(out.state, 'done');
  const startAt = log.indexOf('start');
  const firstFrame = log.findIndex((e) => e.startsWith('frame:'));
  assert.ok(startAt >= 0 && firstFrame > startAt, `start at ${startAt}, first frame at ${firstFrame}`);
  assert.equal(log.filter((e) => e === 'finish').length, 1);
});

test('the outcome says when map tiles failed for good (the finished export shows a note for it)', async () => {
  assert.equal((await runVideoExport(strip(hostArgs([])))).degraded, false);
  const args = hostArgs([]);
  const start = args._scene.start;
  args._scene.start = (inputs) => {
    const started = start(inputs);
    started.renderer.prepareFrame = () => ({ tilesReady: Promise.resolve({ failed: 1 }) });
    return started;
  };
  assert.equal((await runVideoExport(strip(args))).degraded, true);
});

test('the round interval is converted to ticks: the name names the rounds, the dialog runs before the session', async () => {
  const log = [];
  const args = strip(
    hostArgs(log, {
      settings: { ...settings(), interval: { startRound: 1, endRound: 2 } },
      chooseDest: async (name) => {
        log.push(`dialog:${name}`);
        return '/x.mp4';
      },
    }),
  );
  await runVideoExport(args);
  assert.equal(log[0], 'dialog:spectra-m1-round1-2.mp4');
});

test('the default name ends in .mp4 (the only container)', async () => {
  const log = [];
  const args = strip(
    hostArgs(log, {
      settings: { ...settings(), interval: { startRound: 1, endRound: 2 } },
      chooseDest: async (name) => {
        log.push(`dialog:${name}`);
        return '/x.mp4';
      },
    }),
  );
  await runVideoExport(args);
  assert.equal(log[0], 'dialog:spectra-m1-round1-2.mp4');
});

test('a destination that is not .mp4 is refused up front: no scene, no frame, no session', async () => {
  for (const dest of ['/x.webm', '/x', '/x.mp4.webm']) {
    const log = [];
    let built = 0;
    const args = strip(hostArgs(log, { chooseDest: async () => dest }));
    args.makeScene = () => {
      built += 1;
      throw new Error('must not build');
    };
    await assert.rejects(runVideoExport(args), /must end in \.mp4/, dest);
    assert.equal(built, 0, `${dest}: no scene is built`);
    assert.equal(log.indexOf('start'), -1, `${dest}: no session starts`);
    assert.equal(log.filter((e) => e.startsWith('frame:')).length, 0, `${dest}: no frame renders`);
  }
});

test('an interval that names no round of the match is refused before the dialog opens', async () => {
  const log = [];
  await assert.rejects(
    runVideoExport(strip(hostArgs(log, { settings: { ...settings(), interval: { startRound: 1, endRound: 7 } } }))),
    RangeError,
  );
  assert.deepEqual(log, []);
});

test('a refused save dialog starts nothing and builds nothing', async () => {
  const log = [];
  let built = 0;
  const args = strip(hostArgs(log, { chooseDest: async () => '' }));
  args.makeScene = () => {
    built += 1;
    throw new Error('must not build');
  };
  const out = await runVideoExport(args);
  assert.equal(out.state, 'refused');
  assert.equal(built, 0);
  assert.deepEqual(log, []);
});

test('the save dialog is asked for the path before the session opens', async () => {
  const log = [];
  const args = strip(hostArgs(log, { chooseDest: async (name) => { log.push(`dialog:${name}`); return '/x.mp4'; } }));
  await runVideoExport(args);
  assert.ok(log[0].startsWith('dialog:spectra-m1-'), log[0]);
  assert.ok(log.indexOf('start') > 0, 'the session opens after the dialog');
});

test('a render error cancels the session and rejects', async () => {
  const log = [];
  const args = strip(hostArgs(log, { scene: { throwAtFrame: 3 } }));
  await assert.rejects(runVideoExport(args), /render exploded/);
  assert.ok(log.includes('cancel:sess-1'), log.join(' '));
  assert.ok(!log.includes('finish'));
});

test('a finish error cancels the session and rejects', async () => {
  const log = [];
  await assert.rejects(runVideoExport(strip(hostArgs(log, { transportOpts: { failFinish: true } }))), /finish refused/);
  assert.ok(log.includes('cancel:sess-1'));
});

test('cancel mid-run resolves cancelled and cancels the session', async () => {
  const log = [];
  const controller = new AbortController();
  const out = await runVideoExport(
    strip(
      hostArgs(log, {
        extra: {
          signal: controller.signal,
          onProgress: ({ frame }) => {
            if (frame === 5) controller.abort();
          },
        },
      }),
    ),
  );
  assert.equal(out.state, 'cancelled');
  assert.ok(log.includes('cancel:sess-1'));
  assert.ok(!log.includes('finish'));
});

test('progress is forwarded for every frame, with the plan frame count', async () => {
  const log = [];
  const seen = [];
  await runVideoExport(strip(hostArgs(log, { extra: { onProgress: (p) => seen.push(p) } })));
  // The default is FHD at 60 fps: 2 s of replay is 120 frames.
  assert.equal(seen.length, 120);
  assert.equal(seen[0].frame, 1);
  assert.equal(seen.at(-1).frame, 120);
  assert.equal(seen.at(-1).frameCount, 120);
});

test('the export scene is destroyed on success, cancel and error', async () => {
  for (const scene of [{}, { throwAtFrame: 2 }]) {
    const log = [];
    const args = strip(hostArgs(log, { scene }));
    await runVideoExport(args).catch(() => {});
    assert.ok(log.includes('scene.destroy'));
  }
});

test('the scene takes the export settings, not the live view, and the export viewport and clock', async () => {
  const log = [];
  const s = settings({
    skipFreeze: true,
    overlays: { score: false, feed: true, chat: true, trails: true, drops: { guns: false, util: false, kits: false } },
  });
  const h = hostArgs(log, { settings: s });
  const args = strip(h);
  args.makeScene = (opts) => {
    assert.equal(typeof opts.rendererOptions.viewport, 'function');
    assert.deepEqual(opts.rendererOptions.viewport(), { width: 1920, height: 1080, dpr: 1 });
    assert.equal(typeof opts.rendererOptions.clock, 'function');
    assert.equal(opts.rendererOptions.clock(), 0);
    return h._scene;
  };
  await runVideoExport(args);
  const inp = h._scene.startInputs;
  assert.equal(inp.skipFreeze, true);
  assert.equal(inp.cameraMode, 'smart', 'the export always renders the smart camera');
  assert.deepEqual(inp.overlayLayers, { hud: false, feed: true, chat: true });
  assert.equal(inp.trails, true);
  // playerCards is on by default: the export reserves the card columns' band per side.
  assert.deepEqual(inp.sideInsets(), [EXPORT_CARD_COLUMN_INSET, EXPORT_CARD_COLUMN_INSET]);
});

test('exportSceneInputs keeps view inputs and overrides only export choices', () => {
  const s = settings();
  const out = exportSceneInputs(s, { rounds: [1], pack: 'p', decoyPlan: () => 'd' });
  assert.equal(out.pack, 'p');
  assert.equal(out.cameraMode, 'smart');
  assert.equal(out.overlaysVisible, true);
});

test('a hidden team is drawn on the map only while an enemy can see it (the live radar rule)', () => {
  const s = settings();
  s.visibility.teams.t = false;
  const vi = {
    cardGroups: { left: [0, 1], right: [2, 3] },
    playerConnected: (slot) => slot !== 3,
    enemyRanges: (slot, tick) => (slot === 2 && tick >= 100 && tick < 200 ? [{ start_tick: 100, end_tick: 200 }] : []),
  };
  const gate = exportSceneInputs(s, vi).radarPresence;
  assert.equal(gate(0, 50), true, 'shown team (ct) is drawn');
  assert.equal(gate(2, 50), false, 'hidden team with no enemy sight is not drawn');
  assert.equal(gate(2, 150), true, 'hidden team inside an enemy sight range is drawn');
  assert.equal(gate(3, 150), false, 'the card presence rule still applies');
  s.visibility.teams.t = true;
  assert.equal(exportSceneInputs(s, vi).radarPresence(2, 50), true, 'both shown: the card rule alone');
});

test('a hidden team player is drawn with no enemy sight once no opposing player is alive (opponent-dead override)', () => {
  const s = settings();
  s.visibility.teams.t = false;
  let dead = false;
  const vi = {
    cardGroups: { left: [0, 1], right: [2, 3] },
    playerConnected: () => true,
    enemyRanges: () => [],
    opponentDead: (slot) => slot === 2 && dead,
  };
  const gate = exportSceneInputs(s, vi).radarPresence;
  assert.equal(gate(2, 50), false, 'hidden, no sight, opponent alive: not drawn');
  dead = true;
  assert.equal(gate(2, 50), true, 'hidden, no sight, all opponents dead: drawn');
  assert.equal(gate(0, 50), true, 'shown team is unaffected');
});

test('per-team and per-player voice map onto the mixer: default is the bucket, a team mute mutes its players', () => {
  const s = settings({ players: undefined });
  s.voice.players = { 765: { level: 0.8, muted: false }, 7: { level: 0.8, muted: false } };
  const teamOf = new Map([['765', 'ct'], ['7', 't']]);
  const a = exportAudioSettings(s, { rounds: [], players: ['765', '7'], teamOf });
  assert.equal(a.voice.levels.get('765'), 1, 'default levels are unity');
  assert.equal(a.voice.muted.size, 0);
  s.voice.teams.t = { level: 0.4, muted: true };
  s.voice.players['765'] = { level: 0.4, muted: false };
  const b = exportAudioSettings(s, { rounds: [], players: ['765', '7'], teamOf });
  assert.equal(b.voice.levels.get('765'), 0.5, 'player 0.4 over the 0.8 default');
  assert.equal(b.voice.levels.get('7'), 0.5, 'team 0.4 over the 0.8 default');
  assert.deepEqual([...b.voice.muted], ['7'], 'the muted team mutes its player');
});

test('a muted team silences every member; an unmuted team with one muted member silences only that member', () => {
  const s = settings({ players: undefined });
  s.voice.players = { 765: { level: 0.8, muted: false }, 7: { level: 0.8, muted: false }, 9: { level: 0.8, muted: false } };
  const teamOf = new Map([['765', 'ct'], ['7', 'ct'], ['9', 't']]);
  const players = ['765', '7', '9'];
  s.voice.teams.ct.muted = true;
  const a = exportAudioSettings(s, { rounds: [], players, teamOf });
  assert.deepEqual([...a.voice.muted].sort(), ['7', '765'], 'the muted ct team silences both ct members');
  s.voice.teams.ct.muted = false;
  s.voice.players['7'].muted = true;
  const b = exportAudioSettings(s, { rounds: [], players, teamOf });
  assert.deepEqual([...b.voice.muted], ['7'], 'an unmuted team: only the member with its own mute is silenced');
  s.voice.teams.t.muted = true;
  const c = exportAudioSettings(s, { rounds: [], players, teamOf });
  assert.deepEqual([...c.voice.muted].sort(), ['7', '9'], 'the t team mute silences its own member too');
});

test('exportAudioSettings maps volumes, mutes and the skip-freeze windows', () => {
  const s = settings({ skipFreeze: true, spatialAudio: 'off' });
  const a = exportAudioSettings(s, { rounds: [], players: [{ steamId: '765' }, '7'] });
  assert.equal(a.spatial, 'off');
  assert.deepEqual(a.players, ['765', '7']);
  assert.equal(a.levels.guns, s.volume.guns);
  assert.equal(a.mutes.footsteps, true);
  assert.equal(a.voice.level, s.volume.voice);
  assert.deepEqual(a.skipWindows, []);
});

test('bankFromManifest returns the decoded buffers of one group, in order', () => {
  const bank = bankFromManifest({ sounds: { 'AK-47': ['a', 'b', 'c'] } }, (u) => (u === 'b' ? undefined : { u }));
  assert.deepEqual(bank.variants('AK-47'), [{ u: 'a' }, { u: 'c' }]);
  assert.equal(bank.variants('none'), null);
});

test('projectionFor projects through the renderer and reports the export size', () => {
  const p = projectionFor({ worldToScreen: (x, y) => ({ x, y }), playerPosAt: () => 'pos' }, { width: 1280, height: 720 });
  assert.deepEqual(p.project({ x: 1, y: 2, z: 0 }), { x: 1, y: 2 });
  assert.deepEqual(p.size(), { w: 1280, h: 720 });
  assert.equal(p.playerPos(0, 0), 'pos');
});

test('exportLayout keeps SD and HD at dpr 1 with today\'s layout', () => {
  assert.deepEqual(exportLayout(EXPORT_RESOLUTIONS.sd), { width: 720, height: 480, dpr: 1 });
  assert.deepEqual(exportLayout(EXPORT_RESOLUTIONS.hd), { width: 1280, height: 720, dpr: 1 });
});

test('exportLayout lays 1080p and larger out as a 1920x1080 CSS frame at a higher density', () => {
  assert.deepEqual(exportLayout(EXPORT_RESOLUTIONS.fhd), { width: 1920, height: 1080, dpr: 1 });
  assert.deepEqual(exportLayout(EXPORT_RESOLUTIONS.qhd), { width: 1920, height: 1080, dpr: 2560 / 1920 });
  assert.deepEqual(exportLayout(EXPORT_RESOLUTIONS.uhd4k), { width: 1920, height: 1080, dpr: 2 });
  assert.deepEqual(exportLayout(EXPORT_RESOLUTIONS.uhd8k), { width: 1920, height: 1080, dpr: 4 });
});

test('every export size is backed by exactly its own pixels: round(css * dpr) is the export size', () => {
  for (const size of Object.values(EXPORT_RESOLUTIONS)) {
    const { width, height, dpr } = exportLayout(size);
    assert.equal(Math.round(width * dpr), size.width);
    assert.equal(Math.round(height * dpr), size.height);
  }
});

test('the same scene frames identically at 1080p, 1440p, 4K and 8K (same cx, cy and CSS scale)', () => {
  const box = { minX: 300, minY: 200, maxX: 700, maxY: 480 };
  const worldPerPx = 4.4; // a radar transform scale, world units per image px
  const fit = 0.5; // the whole-map view's screen scale for this frame
  const framed = DENSE_SIZES.map((size) => {
    const layout = exportLayout(size);
    const maxZoom = smartZoomCap(layout.height, worldPerPx, fit);
    const t = smartCamTarget(box, layout.width, layout.height, { maxZoom });
    return { cx: t.cx, cy: t.cy, cssScale: t.s };
  });
  for (const f of framed) assert.deepEqual(f, framed[0]);
});

test('the spatial-audio projection gives the same rho at 1080p and 4K (CSS size, not the backing store)', () => {
  const pos = { x: 1500, y: 900, z: 0 };
  const rhoAt = (size) => {
    const layout = exportLayout(size);
    // A camera framing the CSS frame: the same world point lands on the same CSS pixel at any density.
    const renderer = {
      worldToScreen: (x, y) => ({ x: layout.width / 2 + (x - 1000) * 0.5, y: layout.height / 2 + (y - 500) * 0.5 }),
    };
    const p = projectionFor(renderer, { width: layout.width, height: layout.height });
    const { w, h } = p.size();
    return rhoFor(p.project(pos), w, h);
  };
  assert.equal(rhoAt(EXPORT_RESOLUTIONS.fhd), rhoAt(EXPORT_RESOLUTIONS.uhd4k));
  assert.equal(rhoAt(EXPORT_RESOLUTIONS.fhd), rhoAt(EXPORT_RESOLUTIONS.uhd8k));
});

test('exportRendererOptions pins the size, the virtual clock and the theme', () => {
  const clock = { now: () => 42 };
  const o = exportRendererOptions({ width: 10, height: 20, clock, theme: { dataTheme: 'dark' } });
  assert.deepEqual(o.viewport(), { width: 10, height: 20, dpr: 1 });
  const dense = exportRendererOptions({ ...EXPORT_RESOLUTIONS.uhd4k, clock, theme: null });
  assert.deepEqual(dense.viewport(), { width: 1920, height: 1080, dpr: 2 });
  assert.equal(o.clock(), 42);
  assert.deepEqual(o.theme, { dataTheme: 'dark' });
});

test('the job store reports done, and a cancelled job resolves cancelled', async () => {
  const log = [];
  const h = hostArgs(log);
  const job = startVideoExportJob({
    settings: h.settings,
    replay: h.replay,
    chooseDest: async () => '/tmp/job.mp4',
    transport: h.transport,
    makeScene: h.makeScene,
    createCanvas: h.createCanvas,
    sinkFactory: h.sinkFactory,
  });
  const out = await job.promise;
  assert.equal(out.state, 'done');
  let st;
  const off = exportJob.subscribe((s) => (st = s));
  assert.equal(st.status, 'done');
  off();

  const log2 = [];
  const h2 = hostArgs(log2);
  const inner = h2.transport;
  const job2 = startVideoExportJob({
    settings: h2.settings,
    replay: h2.replay,
    chooseDest: async () => '/tmp/job2.mp4',
    transport: {
      ...inner,
      chunk: async (id, index, bytes) => {
        if (index === 2) cancelVideoExport();
        return inner.chunk(id, index, bytes);
      },
    },
    makeScene: h2.makeScene,
    createCanvas: h2.createCanvas,
    sinkFactory: h2.sinkFactory,
  });
  const out2 = await job2.promise;
  assert.equal(out2.state, 'cancelled');
  assert.ok(log2.includes('cancel:sess-1'));
});

// --- Round 2: on-screen layers, the card icons, the radar edge trim ----------

test('the drop layers follow settings.overlays.drops; absent means all on, an explicit false is off', () => {
  assert.deepEqual(exportDropLayers(settings()), { guns: false, util: false, kits: false }, 'the default is all off, as in the live view');
  const base = settings().overlays;
  const off = exportDropLayers(settings({ overlays: { ...base, drops: { guns: false, util: true, kits: false } } }));
  assert.deepEqual(off, { guns: false, util: true, kits: false });
  const partial = exportDropLayers(settings({ overlays: { ...base, drops: { kits: false } } }));
  assert.deepEqual(partial, { guns: true, util: true, kits: false }, 'a missing kind stays on');
  const inputs = exportSceneInputs(settings({ overlays: { ...base, drops: { guns: false, util: false, kits: false } } }), {});
  assert.deepEqual(inputs.dropLayers, { guns: false, util: false, kits: false }, 'the scene gets the drop layers from the settings');
});

test('the export layers come from the settings: a switched-off overlay stays off', () => {
  const inputs = exportSceneInputs(settings({ overlays: { score: false, feed: false, chat: false, trails: false } }), {});
  assert.deepEqual(inputs.overlayLayers, { hud: false, feed: false, chat: false });
  assert.equal(inputs.trails, false);
  assert.equal(inputs.overlaysVisible, true, 'the master gate is on; the per-layer flags decide');
});

// A scene whose renderer records the HUD payload each frame was painted with.
function hudScene(huds) {
  const renderer = {
    prepareFrame() {
      return { tilesReady: Promise.resolve() };
    },
    renderFrame(tick, hud) {
      huds.push({ tick, hud });
    },
    worldToScreen: (x, y) => ({ x, y }),
    playerPosAt: () => null,
    setPostPaint() {},
    setFeedFloor() {},
    setChatFloor() {},
  };
  return {
    engine: { setFollow() {} },
    start: () => ({ renderer, bullets: [] }),
    destroy() {},
  };
}

test('the view HUD payload is pushed with every frame, at that frame tick', async () => {
  const log = [];
  const huds = [];
  const scene = hudScene(huds);
  const args = strip(hostArgs(log, { settings: settings({ playerCards: false }) }));
  args.makeScene = () => scene;
  args.replay = replayFixture({ viewInputs: { rounds: [], world: null, pack: null, hudFor: (tick) => ({ score: tick }) } });
  const out = await runVideoExport(args);
  assert.equal(out.state, 'done');
  assert.ok(huds.length > 0, 'frames were painted');
  for (const f of huds) assert.deepEqual(f.hud, { score: f.tick }, 'the payload is the view hudFor at the frame tick');
});

test('the card icons are loaded before the scene and the first frame; fallbacks are reported', async () => {
  const log = [];
  const h = hostArgs(log, { settings: settings({ playerCards: true }) });
  const args = strip(h);
  args.loadCardIcons = async () => {
    log.push('icons:start');
    await new Promise((resolve) => setTimeout(resolve, 5));
    log.push('icons:done');
    return { icons: new Map(), fallbacks: ['Bogus Gun'] };
  };
  const out = await runVideoExport(args);
  assert.equal(out.state, 'done');
  assert.deepEqual(out.iconFallbacks, ['Bogus Gun'], 'a genuinely missing icon is named, not hidden');
  const iconsDone = log.indexOf('icons:done');
  assert.ok(iconsDone >= 0 && iconsDone < log.indexOf('scene.start'), 'the icons are awaited before the scene is built');
  assert.ok(iconsDone < log.indexOf('start'), 'and before the export session opens');
  assert.ok(iconsDone < log.indexOf('frame:0'), 'and before the first frame');
});

test('a card icon load that rejects fails the export: nothing is swallowed', async () => {
  const log = [];
  const args = strip(hostArgs(log, { settings: settings({ playerCards: true }) }));
  args.loadCardIcons = async () => {
    throw new Error('manifest gone');
  };
  await assert.rejects(runVideoExport(args), /manifest gone/);
  assert.ok(!log.includes('start'), 'no session is opened');
  assert.ok(!log.includes('scene.start'), 'no scene is built');
});

test('the icon loader is not run when the player cards are off', async () => {
  const log = [];
  const args = strip(hostArgs(log, { settings: settings({ playerCards: false }) }));
  let ran = false;
  args.loadCardIcons = async () => {
    ran = true;
    return { icons: new Map(), fallbacks: [] };
  };
  await runVideoExport(args);
  assert.equal(ran, false);
});

test('the export renderer trims the radar edge band; the live renderer options are unchanged', () => {
  const o = exportRendererOptions({ width: 10, height: 20, clock: { now: () => 0 }, theme: null });
  assert.equal(o.radarEdgeInset, EXPORT_RADAR_EDGE_INSET);
  assert.ok(EXPORT_RADAR_EDGE_INSET > 0);
});

test('drawRadarImage with no inset draws the whole image into the rect, as before', () => {
  const calls = [];
  const target = { drawImage: (...a) => calls.push(a) };
  const img = { naturalWidth: 2048, naturalHeight: 2048 };
  drawRadarImage(target, img, 0, 10, 20, 512, 512);
  assert.deepEqual(calls, [[img, 10, 20, 512, 512]]);
});

test('drawRadarImage with an inset samples the inner source and keeps the content in place', () => {
  const calls = [];
  const target = { drawImage: (...a) => calls.push(a) };
  const img = { naturalWidth: 2048, naturalHeight: 2048 };
  drawRadarImage(target, img, EXPORT_RADAR_EDGE_INSET, 10, 20, 512, 512);
  const [[src, sx, sy, sw, sh, dx, dy, dw, dh]] = calls;
  assert.equal(src, img);
  // 0.3% of 2048 = 6.14, rounded up to 7 source px.
  assert.deepEqual([sx, sy, sw, sh], [7, 7, 2034, 2034], 'the outer 7 source px are not sampled');
  const k = 512 / 2048;
  assert.equal(dx, 10 + 7 * k, 'the inner image lands where the same source pixel lands without the trim');
  assert.equal(dy, 20 + 7 * k);
  assert.equal(dw, 2034 * k);
  assert.equal(dh, 2034 * k);
});

test('the radar edge trim covers the measured 6 px de_nuke band at the 2x asset, at any size', () => {
  for (const side of [1024, 2048, 3072, 4096]) {
    const calls = [];
    const target = { drawImage: (...a) => calls.push(a) };
    drawRadarImage(target, { naturalWidth: side, naturalHeight: side }, EXPORT_RADAR_EDGE_INSET, 0, 0, 100, 100);
    const [[, sx]] = calls;
    assert.ok(sx / side >= EXPORT_RADAR_EDGE_INSET, `trim ${sx}px of ${side}px`);
  }
  // The 2x asset's band is 6 px deep: the trim is deeper at 2048.
  const calls = [];
  drawRadarImage({ drawImage: (...a) => calls.push(a) }, { naturalWidth: 2048, naturalHeight: 2048 }, EXPORT_RADAR_EDGE_INSET, 0, 0, 100, 100);
  assert.ok(calls[0][1] > 6);
});

test('drawRadarImage ignores an inset that would leave no image', () => {
  const calls = [];
  const target = { drawImage: (...a) => calls.push(a) };
  drawRadarImage(target, { width: 6, height: 6 }, 0.5, 0, 0, 60, 60);
  assert.deepEqual(calls, [[{ width: 6, height: 6 }, 0, 0, 60, 60]]);
});

// The export's radar options are fixed (no setting): the backdrop is always drawn
// and the edge trim is the single EXPORT_RADAR_EDGE_INSET. Nothing else is sent.
test('the export renderer options are the fixed radar options: edge trim 0.003 and the backdrop', () => {
  const clock = { now: () => 0 };
  const opts = exportRendererOptions({ width: 10, height: 20, clock, theme: null });
  assert.deepEqual(Object.keys(opts).sort(), ['clock', 'radarBackdrop', 'radarEdgeInset', 'radarTilesExact', 'theme', 'viewport']);
  assert.equal(EXPORT_RADAR_EDGE_INSET, 0.003);
  assert.equal(opts.radarEdgeInset, 0.003);
  assert.equal(opts.radarBackdrop, '#0a0d12');
  assert.equal(EXPORT_BACKDROP_COLOR, '#0a0d12');
  assert.deepEqual(exportRadarOptions(), { radarEdgeInset: 0.003, radarBackdrop: '#0a0d12', radarTilesExact: true });
});

test('the sink receives latencyMode quality by default and realtime for Faster', async () => {
  const seen = [];
  const sinkFactory = async (opts) => {
    seen.push(opts.latencyMode);
    return fakeSinkFactory()(opts);
  };
  await runVideoExport(strip(hostArgs([], { extra: { sinkFactory } })));
  assert.equal(seen[0], 'quality', 'Best (the default) is the encoder quality mode');
  await runVideoExport(strip(hostArgs([], { settings: settings({ encoderQuality: 'faster' }), extra: { sinkFactory } })));
  assert.equal(seen[1], 'realtime', 'Faster is the encoder realtime mode');
});

test('the sink receives the bitrate resolved from the settings: standard is the sink default, high doubles it', async () => {
  const { defaultVideoBitrate } = await import('./exportSink.mp4.js');
  const seen = [];
  const sinkFactory = async (opts) => {
    seen.push(opts.videoBitrate);
    return fakeSinkFactory()(opts);
  };
  const log = [];
  await runVideoExport(strip(hostArgs(log, { extra: { sinkFactory } })));
  assert.equal(seen[0], defaultVideoBitrate(1920, 1080, 60), 'standard passes the default formula value');
  const log2 = [];
  await runVideoExport(strip(hostArgs(log2, { settings: settings({ bitrate: 'high' }), extra: { sinkFactory } })));
  assert.equal(seen[1], defaultVideoBitrate(1920, 1080, 60) * 2);
});

test('the host canvas and the sink take the chosen resolution and fps: 8K at 90 fps is 7680x4320 with the 90 fps bitrate', async () => {
  const { bitrateFor } = await import('./exportSettings.js');
  const made = [];
  const seen = [];
  const sinkFactory = async (opts) => {
    seen.push(opts);
    return fakeSinkFactory()(opts);
  };
  const createCanvas = () => {
    const c = { width: 0, height: 0 };
    made.push(c);
    return c;
  };
  await runVideoExport(strip(hostArgs([], { settings: settings({ resolution: 'uhd8k', fps: 90 }), extra: { sinkFactory, createCanvas } })));
  assert.equal(made[0].width, 7680, 'the host canvas width is the 8K width');
  assert.equal(made[0].height, 4320, 'the host canvas height is the 8K height');
  assert.equal(seen[0].width, 7680);
  assert.equal(seen[0].height, 4320);
  assert.equal(seen[0].videoBitrate, bitrateFor(settings(), 7680, 4320, 90), 'standard bitrate at 8K90');
  assert.equal(seen[0].videoBitrate, 298598400);
});
