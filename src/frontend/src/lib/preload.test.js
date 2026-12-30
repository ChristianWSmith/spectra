// Pre-emptive bundle tests (lib/replay/preload.js) — the two revised
// contracts of the loading-ladder follow-up:
//
//   1. PREFS NEVER RIDE THE MEMO. kvstore writes emit NO flush event, so
//      a pref read at preload time would be stale by the time Replay
//      serves it — Replay reads the eight load-time prefs FRESH at load
//      time (as a Promise.all alongside the bundle await). Proven
//      behaviorally: a FULL happy-path bundle (hasSidecar, every group
//      resolved) completes with ZERO KVStoreService.Get calls and
//      carries no `prefs` field to serve stale.
//   2. A SURFACED rejection is DROPPED, not sticky. Within one visit the
//      memo keeps the rejection (the SAME promise — no refetch loop — and
//      no unhandled rejection even when nobody awaits it); Replay's
//      surfacing call drops it, so the NEXT visit retries fresh. A
//      healthy memo is never dropped by that call.
//
// services.js loads against the test stubs (test/stubs/) — the real
// module, scripted bindings; the service objects are shared mutable
// exports of the SAME stub instance, so the reads the bundle needs that
// services-cache does not drive are added here.
// Run: node --test src/lib/preload.test.js   (from frontend/)
import test from 'node:test';
import assert from 'node:assert/strict';

import { registerHooks } from 'node:module';
import { installEsmDirHook } from '../../test/esm-dir-hook.mjs';

installEsmDirHook();

// Redirect '@wailsio/runtime' and the generated bindings directory to the
// stubs before preload.js/services.js are imported (hooks are
// per-process; this file runs in its own process under node --test).
const stub = (name) => new URL(`../../test/stubs/${name}`, import.meta.url).href;
registerHooks({
  resolve(specifier, context, nextResolve) {
    if (specifier === '@wailsio/runtime') return { url: stub('wails-runtime.mjs'), shortCircuit: true };
    if (specifier.includes('bindings/github.com')) return { url: stub('bindings.mjs'), shortCircuit: true };
    return nextResolve(specifier, context);
  },
});

const bindings = await import('../../test/stubs/bindings.mjs');
const { calls, handlers, callCount, resetCalls, MatchService, LibraryService } = bindings;
const { preloadReplay, replayStages, resetReplayPreload, dropRejectedReplayPreload, onReplayPreloadProgress } =
  await import('./replay/preload.js');
const { getReplayMeta, invalidate } = await import('./services.js');
const { loadAnalysisStream, floorDocument } = await import('./replay/analysisstream.js');

// The shared stub only implements what services-cache drives; these are
// the bundle's reads. Same recording shape as the stub's own `rec`
// (record + consult handlers[method] + resolve null when unscripted).
const rec = (method) => (...args) => {
  calls.push({ method, args });
  const h = handlers[method];
  return h ? Promise.resolve(h(...args)) : Promise.resolve(null);
};
// getReplayMeta is composed from the match row and roster (bindings) and the
// sidecar's meta.json (HTTP). The fixtures below still script the sidecar side
// in handlers.GetReplayMeta (the meta.json shape, or a ReplayMeta-shaped object
// with players), and the composition test at the end scripts all three reads.
MatchService.GetMatch = rec('GetMatch');
MatchService.GetPlayerRefs = rec('GetPlayerRefs');
MatchService.GetTeamNames = rec('GetTeamNames');
MatchService.GetEvents = rec('GetEvents');
MatchService.GetChat = rec('GetChat');
MatchService.GetBlindDurations = rec('GetBlindDurations');
LibraryService.GetGenericEvents = rec('GetGenericEvents');

// The sidecar/asset HTTP routes the bundle fetches: positions (empty
// stream — parsePositions yields frames:0 without throwing), the state
// stream (absent-parse is fail-soft either way), sidecar meta.json, and
// map-pack meta.json MISSING on both sources (loadMapPack → null → the
// empty pack, so no Image decode runs in node).
// metaFetches counts the sidecar meta.json reads (the one meta read per visit).
let metaFetches = 0;
// packMetaFetches counts the MAP-pack meta.json rounds (the pack work that
// must stay memoized: one round on the first open, none on a repeat open).
let packMetaFetches = 0;
// elevScript — the scripted answer for GET /api/elevation/<map> (null = 404).
let elevScript = null;
// analysisScript — the scripted answer for GET /api/sidecar/<id>/analysis
// (the analysis stream the floors ride; null = 404). analysisFetches counts it.
let analysisScript = null;
let analysisFetches = 0;
// rowsDoc — the scripted rows.json (null = 404: no stream).
let rowsDoc = null;
globalThis.fetch = async (url) => {
  const u = String(url);
  if (u.endsWith('/rows')) {
    return rowsDoc ? { ok: true, status: 200, json: async () => rowsDoc } : { ok: false, status: 404 };
  }
  if (u.includes('/api/elevation/')) {
    if (elevScript) return elevScript();
    return { ok: false, status: 404 };
  }
  if (u.endsWith('/analysis')) {
    analysisFetches++;
    if (analysisScript) return analysisScript();
    return { ok: false, status: 404 };
  }
  if (u.includes('/positions')) {
    return {
      ok: true,
      status: 200,
      headers: { get: () => null }, // no Content-Length → indeterminate stage
      arrayBuffer: async () => new ArrayBuffer(0),
    };
  }
  if (u.includes('/state')) return { ok: true, status: 200, arrayBuffer: async () => new ArrayBuffer(0) };
  if (u.includes('meta.json')) packMetaFetches++;
  if (u.endsWith('/meta')) {
    metaFetches++;
    const scripted = handlers.GetReplayMeta ? await handlers.GetReplayMeta() : null;
    if (!scripted || !scripted.hasSidecar) return { ok: false, status: 404 };
    const meta = {
      tickRate: scripted.tickRate,
      sampleRate: scripted.sampleRate,
      frames: scripted.frames,
      players: (scripted.players || []).map((p) => Number(p.steamId)),
      weaponNames: [],
      // The match facts the sidecar carries (handlers.MatchFacts: map, side
      // switches, team names, the map-content notice) and the roster.
      roster: (scripted.players || []).map((p) => ({ steamId: p.steamId, name: p.name || '', side: p.side || '', isBot: !!p.isBot })),
      map: '',
      sideSwitches: 0,
      teamNames: { ct: '', t: '' },
      rounds: [],
      // The analysis block the stream is keyed by (state + fingerprint).
      analysis: scripted.analysis || { state: '', fingerprint: '' },
      ...(handlers.MatchFacts || {}),
    };
    const text = JSON.stringify(meta);
    return { ok: true, status: 200, json: async () => meta, text: async () => text };
  }
  return { ok: false, status: 404 };
};

// One fresh fixture per test: no memo, no scripted handlers, no recorded
// calls (the read-cache inside services is per-process and only serves
// MORE cache hits — it can never invent a GetPref call).
function fresh() {
  metaFetches = 0;
  packMetaFetches = 0;
  analysisFetches = 0;
  analysisScript = null;
  resetReplayPreload();
  for (const k of Object.keys(handlers)) delete handlers[k];
  resetCalls();
}

test('the elevation fetch is fail-soft: a 404, a throw or a malformed body is null and never fails the load', async () => {
  fresh();
  handlers.GetReplayMeta = () => ({ hasSidecar: true, tickRate: 64, frames: 0, players: [] });
  handlers.MatchFacts = { map: 'de_nuke', sideSwitches: 1, teamNames: { ct: 'Alpha', t: 'Bravo' } };
  handlers.GetEvents = () => [];
  handlers.GetGenericEvents = () => [];
  handlers.GetChat = () => [];
  handlers.GetBlindDurations = () => [];
  const cases = [
    () => ({ ok: false, status: 404 }),
    () => {
      throw new Error('network down');
    },
    () => ({ ok: true, status: 200, json: async () => ({ columns: 'nope' }) }),
  ];
  for (const script of cases) {
    elevScript = script;
    resetReplayPreload();
    const st = replayStages(98, { force: true });
    const bundle = await preloadReplay(98, { force: true });
    assert.ok(bundle.meta && bundle.meta.hasSidecar, 'the bundle still resolves');
    assert.equal(await st.elevation, null, 'no elevation index: no marks, no error');
  }
  elevScript = null;
});

// The elevation document is read FRESH ON EVERY OPEN while the memoized
// pack/meta work happens once (the replay bundle's under-invalidation
// fix — zones invalidation audit, 2026-12-11): the background floor scan's
// floor_spots commits announce NOTHING (no library/job/extraction event),
// so a document held by the memo would serve a pre-scan floor index across
// replay opens until one of the flush events or a restart. The pack half
// stays memoized — its writer (the extractor) announces onAssetsChanged,
// which the flush list already covers.
test('the floors are read fresh on every open while the pack/meta work happens once', async () => {
  fresh();
  handlers.GetReplayMeta = () => ({
    hasSidecar: true,
    tickRate: 64,
    frames: 0,
    players: [],
    analysis: { state: 'current', fingerprint: 'fp1' },
  });
  handlers.MatchFacts = { map: 'de_nuke', sideSwitches: 1, teamNames: { ct: 'Alpha', t: 'Bravo' } };
  handlers.GetEvents = () => [];
  handlers.GetGenericEvents = () => [];
  handlers.GetChat = () => [];
  handlers.GetBlindDurations = () => [];
  // The floors ride the analysis stream (lib/replay/analysisstream.js). The
  // floor scan's republish is not announced to the memo, so the test changes
  // the scripted document between the two opens, as the scan would.
  let floors = { cell: 16, offX: 0, offY: 0, columns: [[0, 0, [100]]] };
  analysisScript = () => ({
    ok: true,
    status: 200,
    json: async () => ({ floors }),
  });
  try {
    // Open 1: a cold start — the whole bundle assembles, floors included.
    const open = (st) =>
      Promise.all([st.meta, st.pack, st.positions, st.state, st.world, st.events, st.elevation]);
    const first = replayStages(61, { force: true });
    await open(first);
    const packReads = packMetaFetches;
    const analysisReadsAfterFirst = analysisFetches;
    assert.equal(analysisReadsAfterFirst, 1, 'the first open reads the analysis stream once');
    // Open 2: the SAME match, after the floor scan republished. The pack/meta
    // work is memoized; the analysis stream is re-read, so the floors are current.
    floors = { cell: 32, offX: 0, offY: 0, columns: [[0, 0, [100]]] };
    const second = replayStages(61, { force: true });
    await open(second);
    assert.equal(analysisFetches, 2, 'each open re-reads the analysis stream (the floors)');
    assert.equal(
      floorDocument(await loadAnalysisStream(61)).cell,
      32,
      'the second open serves the republished floors, never the first open\'s',
    );
    assert.notEqual(first.elevation, second.elevation, 'the elevation stage is a fresh promise per open');
    assert.equal(packMetaFetches, packReads, 'the pack meta round does not repeat');
  } finally {
    analysisScript = null;
  }
});

test('a FULL bundle resolves with ZERO pref reads — prefs are never memoized', async () => {
  fresh();
  // hasSidecar TRUE, so every group runs (this is NOT the early
  // noSidecar shortcut — the deep path is the one that used to bundle
  // the prefs).
  handlers.GetReplayMeta = () => ({
    hasSidecar: true,
    tickRate: 64,
    frames: 0,
    players: [{ steamId: '1', name: 'x', side: 'ct' }],
  });
  handlers.MatchFacts = { map: 'de_dust2', sideSwitches: 1, teamNames: { ct: 'Alpha', t: 'Bravo' } };
  handlers.GetEvents = () => [];
  handlers.GetGenericEvents = () => [];
  handlers.GetChat = () => [];
  handlers.GetBlindDurations = () => [];

  const bundle = await preloadReplay(99, { force: true });
  // The deep path really ran: positions were fetched + parsed and the
  // world was built — not an early return.
  assert.ok(bundle.meta && bundle.meta.hasSidecar, 'the hasSidecar path');
  assert.ok(bundle.data && bundle.data.frames === 0, 'the positions group ran');
  assert.ok(bundle.world && Array.isArray(bundle.world.rows), 'loadWorld ran');
  assert.ok(Array.isArray(bundle.connRows) && Array.isArray(bundle.chatLines), 'the row reads ran');
  // THE contract: not one kvstore read, and no prefs field to serve.
  assert.equal(callCount('GetPref'), 0, 'the preload must not read a single pref');
  assert.equal('prefs' in bundle, false, 'the bundle carries no prefs to go stale');
});

test('a surfaced rejection is dropped — within the visit: same promise, later visit: fresh retry', async () => {
  fresh();
  handlers.GetReplayMeta = () => {
    throw new Error('sidecar unreadable');
  };

  const p1 = preloadReplay(7, { force: true });
  await assert.rejects(p1, /sidecar unreadable/);

  // ONE visit: the memo keeps the rejection — the SAME promise (no
  // refetch loop; load() runs once per mount) and exactly one backend
  // call for the whole visit.
  assert.equal(preloadReplay(7, { force: true }), p1, 'same promise within the visit');
  assert.equal(metaFetches, 1, 'no refetch while the failure is un-surfaced');

  // Replay sets loadError from that rejection and calls the drop.
  dropRejectedReplayPreload(7);

  // LATER visit: a fresh start, not a replayed failure.
  const p2 = preloadReplay(7, { force: true });
  assert.notEqual(p2, p1, 'the surfaced failure no longer pins the memo');
  await assert.rejects(p2, /sidecar unreadable/);
  assert.equal(metaFetches, 2, 'the next visit retried the backend');
});

test('the surfacing drop never touches a healthy memo', async () => {
  fresh();
  handlers.GetReplayMeta = () => ({ hasSidecar: false }); // the noSidecar bundle

  const p = preloadReplay(8, { force: true });
  await p;
  // An unrelated load() failure (e.g. startEngine) surfacing through the
  // same catch must not evict a good bundle: the guard is entry.rejected.
  dropRejectedReplayPreload(8);
  assert.equal(preloadReplay(8, { force: true }), p, 'a resolved memo survives the drop');
  assert.equal(metaFetches, 1, 'and nothing refetched');
});

test('a rejected preload nobody awaits never surfaces as an unhandled rejection', async () => {
  fresh();
  handlers.GetReplayMeta = () => {
    throw new Error('quiet failure');
  };
  // A listener both RECORDS an unhandled rejection and stops Node from
  // crashing on it — without preload's no-op handler this window would
  // see one.
  const seen = [];
  const onUr = (e) => seen.push(e);
  process.on('unhandledRejection', onUr);
  try {
    preloadReplay(9, { force: true }); // deliberately never awaited here
    await new Promise((r) => setImmediate(r));
    await new Promise((r) => setTimeout(r, 10)); // let Node's bookkeeping fire
    assert.deepEqual(seen, [], 'no unhandled rejection while the memo holds the failure');
    await assert.rejects(preloadReplay(9, { force: true }), /quiet failure/);
  } finally {
    process.removeListener('unhandledRejection', onUr);
  }
  resetReplayPreload();
});

// The world-stage wiring pin (the loading-ladder audit's Q4): loadWorld's
// onProgress feeds the EXISTING updateStage ledger helper, so while the
// bundle hydrates grenade entities the head stage 'world' carries a real
// denominator (total = the unique grenade ids, unit 'grenade reads') and
// reaches done === total — instead of staying indeterminate. The other
// loadWorld phases (anchor/drop/buytime reads) report nothing, so the
// stage's denominator is exactly the hydration work.
// The grenade-hydrating bundle script shared by the world-stage and the
// overall-figure tests: a sidecar match whose anchor read carries three grenades.
function scriptGrenadeBundle() {
  handlers.GetReplayMeta = () => ({
    hasSidecar: true,
    tickRate: 64,
    frames: 0,
    players: [{ steamId: '1', name: 'x', side: 'ct' }],
  });
  handlers.MatchFacts = { map: 'de_dust2', sideSwitches: 1, teamNames: { ct: 'Alpha', t: 'Bravo' } };
  // The anchor is the rows stream: a bounce and two grenades, the first two
  // carrying the projectile entity 4242 (rows.json column 22). The overlay
  // read (kill and death-drop rows) gets nothing.
  rowsDoc = {
    s: ['grenade_bounce', '100', 'hegrenade', '', 'grenade', 'smokegrenade', 'flashbang'],
    rows: [
      [0, 100, 1, 0, 1, 3, 3, 3, 3, 3, 2, 0, 0, 3, 0, 3, null, null, null, null, null, null, 4242],
      [1, 110, 1, 4, 1, 3, 3, 3, 3, 3, 5, 0, 0, 3, 0, 3, null, null, null, null, null, null, 4242],
      [2, 120, 1, 4, 1, 3, 3, 3, 3, 3, 6, 0, 0, 3, 0, 3, null, null, null, null, null, null, null],
    ],
  };
  handlers.GetEvents = () => [];
  handlers.GetEventDetails = () => [];
  handlers.GetGenericEvents = () => [];
  handlers.GetChat = () => [];
  handlers.GetBlindDurations = () => [];
}

test('the world stage carries no denominator: the grenade entities ride the rows stream', async () => {
  fresh();
  scriptGrenadeBundle();

  const seen = [];
  const p = preloadReplay(55, { force: true });
  const off = onReplayPreloadProgress(55, (snap) => seen.push({ ...snap }));
  try {
    const bundle = await p;
    assert.ok(bundle.world && bundle.world.rows.length === 3, 'loadWorld ran');
    assert.equal(bindings.callCount('GetEventDetails'), 0, 'no grenade detail read runs');
    assert.equal(bundle.world.rows[0].entity, 4242, 'the entity rides the stream row');

    const world = seen.filter((s) => s.stage === 'loading world events');
    assert.ok(world.length > 0, 'the world stage surfaced to the subscriber');
    assert.ok(
      world.every((s) => !(s.total > 0)),
      `the world stage has no hydration reads to count (saw: ${JSON.stringify(world)})`,
    );
  } finally {
    off();
  }
});

// The overall bar figure (pct) is one ledger-wide fraction: it grows across
// stage boundaries instead of restarting at each head stage's own 0. Stages
// never reopen, so every snapshot's pct is >= the one before it, and the
// figure ends at the last determinate reading instead of resetting.
test('the overall preload figure only grows across stage boundaries', async () => {
  fresh();
  scriptGrenadeBundle();
  const seen = [];
  const p = preloadReplay(56, { force: true });
  const off = onReplayPreloadProgress(56, (snap) => seen.push({ ...snap }));
  try {
    await p;
  } finally {
    off();
  }
  assert.ok(seen.length > 1, 'the ledger published more than once');
  let last = 0;
  for (const snap of seen) {
    assert.ok(snap.pct >= last, `overall pct went backward: ${snap.pct} after ${last} (${JSON.stringify(snap)})`);
    last = snap.pct;
  }
  assert.ok(last > 0, 'the overall figure moved');
});

// The overall figure is held, not reset, through the indeterminate stages:
// once a stage has completed, the bar stays determinate (pct > 0) for the
// rest of the load, including parse / voice / events where the head has no
// denominator. Before anything completes it is 0 (the spinner). While any
// stage is pending it stays below 1, and it reads 1 only once settled.
test('the overall preload figure holds through indeterminate stages and stays below 1 until settled', async () => {
  fresh();
  scriptGrenadeBundle();
  const seen = [];
  const p = preloadReplay(57, { force: true });
  const off = onReplayPreloadProgress(57, (snap) => seen.push({ ...snap }));
  try {
    await p;
  } finally {
    off();
  }
  const pending = seen.filter((snap) => snap.stage !== '');
  assert.ok(pending.length > 0, 'the load surfaced pending stages');
  let determinate = false;
  for (const snap of pending) {
    if (snap.pct > 0) determinate = true;
    if (determinate) {
      assert.ok(snap.pct > 0, `figure dropped to 0 mid-load (${JSON.stringify(snap)})`);
    }
    assert.ok(snap.pct < 1, `figure reads 100 before the load settled (${JSON.stringify(snap)})`);
  }
  assert.ok(determinate, 'the figure became determinate once a stage completed');
  assert.equal(seen[seen.length - 1].pct, 1, 'the figure reads 1 once every stage settled');
});

// --- The per-stage form (replayStages): the progressive slots' promises. ---
// Every gated stage waits on the replay meta (the gate); nothing positions-,
// state- or event-shaped is read before meta lands. Controllable deferreds:
// meta is held by hand and released by the test.
function recordFetch() {
  const seen = [];
  const real = globalThis.fetch;
  globalThis.fetch = async (url, ...rest) => {
    seen.push(String(url));
    return real(url, ...rest);
  };
  return { seen, restore: () => (globalThis.fetch = real) };
}

test('the gated stages wait on the meta gate: no positions or event read before meta lands', async () => {
  fresh();
  let releaseMeta;
  handlers.GetReplayMeta = () => new Promise((r) => (releaseMeta = r));
  const rf = recordFetch();
  try {
    const st = replayStages(11, { force: true });
    let metaDone = false;
    st.meta.then(() => (metaDone = true));
    await new Promise((r) => setTimeout(r, 5));
    assert.equal(metaDone, false, 'meta is still held');
    assert.equal(rf.seen.filter((u) => u.includes('/positions')).length, 0, 'positions wait for meta');
    assert.equal(callCount('GetEvents'), 0, 'events wait for meta');

    releaseMeta({ hasSidecar: true, players: [], tickRate: 64, frames: 0 });
    await st.meta;
    const data = await st.positions; // the dependent stage settles after its parent
    assert.ok(metaDone, 'the parent (meta) settled before its dependent');
    assert.ok(rf.seen.some((u) => u.includes('/positions')), 'positions fetched once meta landed');
    assert.ok(data && 'ticks' in data && 'frames' in data, 'the positions stage resolves to the parsed store');
    assert.ok((await st.events) != null, 'events resolve once meta landed');
  } finally {
    rf.restore();
  }
});

test('a match with no sidecar: every gated stage is null and no positions read fires', async () => {
  fresh();
  handlers.GetReplayMeta = () => ({ hasSidecar: false });
  const rf = recordFetch();
  try {
    const st = replayStages(12, { force: true });
    const meta = await st.meta;
    assert.equal(meta.hasSidecar, false, 'the composed meta reports no sidecar');
    assert.deepEqual(meta.players, [], 'and no players');
    assert.equal(await st.positions, null);
    assert.equal(await st.events, null);
    assert.equal(await st.state, null);
    assert.equal(await st.world, null);
    assert.equal(rf.seen.filter((u) => u.includes('/positions')).length, 0, 'no positions read');
  } finally {
    rf.restore();
  }
});

test('the per-stage and whole-bundle forms share ONE memo entry', async () => {
  fresh();
  handlers.GetReplayMeta = () => ({ hasSidecar: false });
  const st = replayStages(13, { force: true });
  const p = preloadReplay(13, { force: true });
  assert.equal(replayStages(13, { force: true }).meta, st.meta, 'the same stage promise');
  await p;
  assert.equal(metaFetches, 1, 'one read for the whole visit');
});

test('a failing stage surfaces its rejection through the memo, and the surfacing drop retries', async () => {
  fresh();
  handlers.GetReplayMeta = () => ({ hasSidecar: true, players: [], tickRate: 64, frames: 0 });
  const realFetch = globalThis.fetch;
  globalThis.fetch = async (url, ...rest) =>
    String(url).includes('/positions') ? { ok: false, status: 503 } : realFetch(url, ...rest);
  try {
    const st = replayStages(14, { force: true });
    await assert.rejects(st.positions, /position data unavailable/);
    dropRejectedReplayPreload(14);
    assert.notEqual(replayStages(14, { force: true }).positions, st.positions, 'a later visit retries');
  } finally {
    globalThis.fetch = realFetch;
  }
});

// getReplayMeta reads meta.json alone: the roster, map, side switches, team
// names and map-content notice are its facts, and the result has the Go shape.
// The steam ids are written out in full: they exceed 2^53 and must stay exact strings.
test('getReplayMeta composes meta.json alone into the Go shape', async () => {
  fresh();
  invalidate();
  const realFetch = globalThis.fetch;
  const sidecarMeta =
    '{"tickRate":128,"sampleRate":64,"frames":50,"encoding":"q16",' +
    '"players":[76561198000000002,76561198000000005],"playerColors":[3,-1],"createdAt":"2026-01-01T00:00:00Z",' +
    '"map":"de_dust2","sideSwitches":1,"mpMaxRounds":24,"teamNames":{"ct":"Alpha","t":"Bravo"},"rounds":[{"number":1,"winner":"ct","reason":"CTWin","startTick":0,"endTick":900,"freezeEndTick":128}],' +
    '"roster":[' +
    '{"steamId":"76561198000000002","name":"Bee","side":"t","isBot":false},' +
    '{"steamId":"76561198000000009","name":"Alpha","side":"ct","isBot":true},' +
    '{"steamId":"76561198000000007","name":"Zed","side":"ct","isBot":false}]}';
  let respond = { ok: true, status: 200, text: async () => sidecarMeta };
  globalThis.fetch = async (url, ...rest) =>
    String(url).endsWith('/meta') ? respond : realFetch(url, ...rest);
  try {
    const withSidecar = await getReplayMeta(77);
    assert.deepEqual(withSidecar, {
      matchId: 77,
      tickRate: 128,
      sampleRate: 64,
      frames: 50,
      hasSidecar: true,
      map: 'de_dust2',
      sideSwitches: 1,
      mpMaxRounds: 24,
      teamNames: { ct: 'Alpha', t: 'Bravo' },
      rounds: [{ number: 1, winner: 'ct', reason: 'CTWin', startTick: 0, endTick: 900, freezeEndTick: 128 }],
      players: [
        { steamId: '76561198000000002', name: 'Bee', side: 't', isBot: false, color: 3 },
        { steamId: '76561198000000005', name: '', side: '', isBot: false, color: -1 },
        { steamId: '76561198000000009', name: 'Alpha', side: 'ct', isBot: true },
        { steamId: '76561198000000007', name: 'Zed', side: 'ct', isBot: false },
      ],
    }, 'slot table first (colour when recorded), then the roster by name');

    respond = { ok: false, status: 404 };
    const noSidecar = await getReplayMeta(78);
    assert.deepEqual(noSidecar, {
      matchId: 78,
      tickRate: 0,
      sampleRate: 0,
      frames: 0,
      hasSidecar: false,
      players: [],
      map: '',
      sideSwitches: 0,
      mpMaxRounds: null,
      teamNames: null,
      rounds: [],
    }, 'no sidecar: the honest empty shape, never a database fallback');

    respond = { ok: true, status: 200, text: async () => '{"tickRate":64,"sampleRate":64,"frames":5,"players":[]}' };
    assert.equal((await getReplayMeta(79)).hasSidecar, false, 'a sidecar written before the match facts is no replay sidecar');
    respond = { ok: true, status: 200, text: async () => '{"tickRate":64,"sampleRate":64,"frames":5,"players":[],"roster":[]}' };
    assert.equal((await getReplayMeta(80)).hasSidecar, false, 'a sidecar without rounds is no replay sidecar');
    assert.equal(calls.filter((c) => /^(GetMatch|GetPlayerRefs|GetTeamNames)$/.test(c.method)).length, 0, 'no database read');
  } finally {
    globalThis.fetch = realFetch;
  }
});
