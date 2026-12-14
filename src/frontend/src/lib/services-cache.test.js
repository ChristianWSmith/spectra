// Read-through cache tests for services.js (A1): same-args returns the
// same promise instance, different args miss, every data-carrying
// spectra:* event (and the explicit invalidate()/mutating wrappers)
// flush so the next call refetches — spectra:asset-progress,
// spectra:heatmap-progress, spectra:analysis-progress and
// spectra:metric-progress being the progress-only events that do NOT
// (they change no row), and spectra:analysis-done /
// spectra:metric-done being the recompute completions' flush (the
// wrappers themselves submit and return, so completion — not
// submission — is where the cache is invalidated; metric-done joins
// the SAME listener set — one cache, one flush path).
//
// services.js is loaded against TEST STUBS for its two runtime
// dependencies (test/stubs/) — the real bindings talk to a live Wails
// backend and the real event bus only fires over webview IPC. services.js
// itself is the real module. The GetMatchSummary/GetTeamNames wrappers
// are deliberately NOT exercised here (their bindings do not exist yet);
// the cache is shared cachedRead() code, covered through the wrappers
// that do exist.
// Run: node --test src/lib/services-cache.test.js   (from frontend/)
import test from 'node:test';
import assert from 'node:assert/strict';

import { registerHooks } from 'node:module';
import { installEsmDirHook } from '../../test/esm-dir-hook.mjs';
import { installRuneModuleHook } from '../../test/rune-module-hook.mjs';

installEsmDirHook();
// activezones.svelte.js holds the $state zoneEpoch (imported below): compile it for node.
installRuneModuleHook();

// Redirect '@wailsio/runtime' and the generated bindings directory to the
// stubs before services.js is imported (hooks are per-process; this file
// runs in its own process under node --test).
const stub = (name) => new URL(`../../test/stubs/${name}`, import.meta.url).href;
registerHooks({
  resolve(specifier, context, nextResolve) {
    if (specifier === '@wailsio/runtime') return { url: stub('wails-runtime.mjs'), shortCircuit: true };
    if (specifier.includes('bindings/github.com')) return { url: stub('bindings.mjs'), shortCircuit: true };
    return nextResolve(specifier, context);
  },
});

import { createOwner, OwnerGoneError } from './componentruntime/owner.js';
const services = await import('./services.js');
const { fire, listenerCount } = await import('../../test/stubs/wails-runtime.mjs');
const bindings = await import('../../test/stubs/bindings.mjs');

const SPECTRA_EVENTS = [
  'spectra:library-changed',
  'spectra:job-done',
  'spectra:job-progress',
  'spectra:files-dropped',
  // The metric sweep's DATA change (stored metric_values rows replaced)
  // — design §5 joins it to the SAME flush listener set: one cache,
  // one flush path, no second invalidation mechanism.
  'spectra:metric-done',
  // A zone-set write committed (the editor's saves, a re-extraction's
  // rewritten sets, a plugin's sets): the zone sets are read here
  // (GetActiveZoneSet) and activezones.svelte.js listens to the SAME event to
  // drop its active-zone meta cache.
  'spectra:zone-sets-changed',
];

test('the six spectra:* events each register an invalidation listener', () => {
  for (const name of SPECTRA_EVENTS) {
    assert.ok(listenerCount(name) >= 1, `${name} has a listener`);
  }
});

test('same args -> the same promise instance (cache hit)', async () => {
  services.invalidate();
  bindings.resetCalls();
  const a = services.getMatch(7);
  const b = services.getMatch(7);
  assert.equal(a, b, 'identical args must return the identical promise');
  await a;
  assert.equal(bindings.callCount('GetMatch'), 1, 'backend called once');
});

test('getMatches: the id list is the key (same list shares, another list or order misses)', async () => {
  services.invalidate();
  bindings.resetCalls();
  const first = services.getMatches([7, 8]);
  assert.equal(services.getMatches([7, 8]), first, 'the same id list is one cached read');
  const other = services.getMatches([8, 7]);
  const subset = services.getMatches([7]);
  assert.notEqual(other, first, 'a reordered id list is its own entry');
  assert.notEqual(subset, first, 'a shorter id list is its own entry');
  await Promise.all([first, other, subset]);
  assert.equal(bindings.callCount('GetMatches'), 3, 'one backend call per distinct id list');
});

test('different args miss (separate entries, one call each)', async () => {
  services.invalidate();
  bindings.resetCalls();
  const [a, b] = [services.getMatch(7), services.getMatch(8)];
  assert.notEqual(a, b);
  await Promise.all([a, b]);
  assert.equal(bindings.callCount('GetMatch'), 2);

  // per-argument freshness: sort args are part of the key
  const [s1, s2] = [services.getScoreboard(7, 'match_kills', true), services.getScoreboard(7, 'match_adr', false)];
  assert.notEqual(s1, s2);
  await Promise.all([s1, s2]);
  assert.equal(bindings.callCount('GetScoreboard'), 2);

  // ...and so are listMatches' query/sort arguments
  const [l1, l2] = [services.listMatches('', 'extracted_at', true), services.listMatches('mirage', 'extracted_at', true)];
  assert.notEqual(l1, l2);
  await Promise.all([l1, l2]);
  assert.equal(bindings.callCount('ListMatches'), 2);
});

test('methods do not share entries across their keys', async () => {
  services.invalidate();
  bindings.resetCalls();
  const m = services.getMatch(7);
  const r = services.getRounds(7);
  assert.notEqual(m, r);
  await Promise.all([m, r]);
  assert.equal(bindings.callCount('GetMatch'), 1);
  assert.equal(bindings.callCount('GetRounds'), 1);
});

for (const name of SPECTRA_EVENTS) {
  test(`${name} invalidates -> the next call refetches`, async () => {
    services.invalidate();
    bindings.resetCalls();
    const first = services.getMatch(7);
    await first;
    fire(name, { jobId: 1 });
    const second = services.getMatch(7);
    assert.notEqual(second, first, 'event must flush the entry');
    await second;
    assert.equal(bindings.callCount('GetMatch'), 2);
  });
}

// spectra:asset-progress (Settings' CS2-asset extraction) is the one
// spectra:* event that carries no data change: it must reach its own
// subscriber and must NOT sit in the flush list at the top of services.js.
test('onAssetProgress delivers the payload and flushes nothing', async () => {
  assert.equal(
    listenerCount('spectra:asset-progress'),
    0,
    'no cache-flush listener for a progress-only event',
  );
  services.invalidate();
  bindings.resetCalls();
  const first = services.getMatch(7);
  await first;

  const seen = [];
  const off = services.onAssetProgress((p) => seen.push(p));
  const payload = { family: 'map-packs', stage: 'extract', done: 4, total: 18 };
  fire('spectra:asset-progress', payload);
  assert.deepEqual(seen, [payload], 'the subscriber gets the Go payload');

  const second = services.getMatch(7);
  assert.equal(second, first, 'progress must not evict the cached read');
  await second;
  assert.equal(bindings.callCount('GetMatch'), 1, 'no refetch on progress');
  off();
});

// spectra:heatmap-progress (Heatmaps' generate) and
// spectra:analysis-progress (a background re-run's start note) are
// progress-only like asset-progress: they reach their own subscribers
// through the generic onEvent and must NOT sit in the flush list.
test('heatmap-progress and analysis-progress deliver payloads and flush nothing', async () => {
  assert.equal(listenerCount('spectra:heatmap-progress'), 0, 'no cache-flush listener for heatmap progress');
  assert.equal(listenerCount('spectra:analysis-progress'), 0, 'no cache-flush listener for analysis progress');
  services.invalidate();
  bindings.resetCalls();
  const first = services.getMatch(7);
  await first;

  const heat = [];
  const analysis = [];
  const offHeat = services.onEvent('spectra:heatmap-progress', (p) => heat.push(p));
  const offAn = services.onEvent('spectra:analysis-progress', (p) => analysis.push(p));
  const heatPayload = { stage: 'load', done: 512, total: 2048 };
  const anPayload = { matchId: 7, stage: 'analyze', done: 0, total: 0 };
  fire('spectra:heatmap-progress', heatPayload);
  fire('spectra:analysis-progress', anPayload);
  assert.deepEqual(heat, [heatPayload], 'the heatmap subscriber gets the Go payload');
  assert.deepEqual(analysis, [anPayload], 'the analysis subscriber gets the Go payload');

  const second = services.getMatch(7);
  assert.equal(second, first, 'progress must not evict the cached read');
  await second;
  assert.equal(bindings.callCount('GetMatch'), 1, 'no refetch on progress');
  offHeat();
  offAn();
});

// spectra:analysis-done is the recompute's DATA change (the derived rows
// were replaced): it flushes the read cache exactly like the wrapper's
// old post-return invalidate() did.
test('spectra:analysis-done invalidates -> the next call refetches', async () => {
  assert.ok(listenerCount('spectra:analysis-done') >= 1, 'the completion listener is registered');
  services.invalidate();
  bindings.resetCalls();
  const first = services.getMatch(7);
  await first;
  fire('spectra:analysis-done', { matchId: 7, error: '' });
  const second = services.getMatch(7);
  assert.notEqual(second, first, 'completion must flush the entry');
  await second;
  assert.equal(bindings.callCount('GetMatch'), 2);
});

// onAnalysisDone — the per-match completion subscription a surface holding
// per-match derived data rides (Replay's live refresh). library-changed never
// fires for a SUCCESSFUL recompute, so this is the only signal that carries the
// outcome for one match: the callback gets the payload ({matchId, error}) and
// the returned unsubscribe detaches it.
test('onAnalysisDone delivers the {matchId, error} payload and unsubscribes', () => {
  const seen = [];
  const off = services.onAnalysisDone((p) => seen.push(p));
  fire('spectra:analysis-done', { matchId: 42, error: 'boom' });
  assert.deepEqual(seen, [{ matchId: 42, error: 'boom' }], 'the payload reaches the callback');
  off();
  fire('spectra:analysis-done', { matchId: 42, error: '' });
  assert.equal(seen.length, 1, 'the unsubscribe detaches the callback');
});

// The invalidation-ORDERING rule: the wrapper submits a background
// compute and resolves at submission, so it must NOT flush then (a read
// issued during the compute would re-cache pre-compute rows) — the
// completion event is the flush point.
test('recomputeAnalysis invalidates at completion, not submission', async () => {
  services.invalidate();
  bindings.resetCalls();
  const first = services.getMatch(7);
  await first;

  await services.recomputeAnalysis(7); // submission only (Go returns at queue time)
  const during = services.getMatch(7);
  assert.equal(during, first, 'submission alone must not flush');
  await during;
  assert.equal(bindings.callCount('GetMatch'), 1, 'still one call before completion');

  fire('spectra:analysis-done', { matchId: 7, error: '' });
  const after = services.getMatch(7);
  assert.notEqual(after, first, 'completion must flush');
  await after;
  assert.equal(bindings.callCount('GetMatch'), 2);
});

test('invalidate() flushes explicitly (recompute/reprocess call sites)', async () => {
  services.invalidate();
  bindings.resetCalls();
  const first = services.getRounds(7);
  await first;
  services.invalidate();
  const second = services.getRounds(7);
  assert.notEqual(second, first);
  await second;
  assert.equal(bindings.callCount('GetRounds'), 2);
});

test('a mutating wrapper invalidates on success (no event needed)', async () => {
  services.invalidate();
  bindings.resetCalls();
  await services.getMatch(7);
  await services.deleteMatch(3, false); // DeleteMatch emits nothing in Go
  const after = services.getMatch(7);
  await after;
  assert.equal(bindings.callCount('GetMatch'), 2, 'delete flushed the cache');
});

// setAnalysisConfig is a mutating wrapper TOO (item 4): the save moves the
// published analysis fingerprints, which are an input to the cached
// stored-metric value
// reads (fresh rows only) and the behind facet, SetAnalysisConfig emits no
// event, and without the flush a rules edit served stale Combat/profile
// numbers until an unrelated spectra:* event. The
// full flush is the same rule every other mutating wrapper follows —
// cachedRead keys carry no config dependency, so a targeted flush is
// not expressible.
test('setAnalysisConfig invalidates on success (mutating wrapper)', async () => {
  services.invalidate();
  bindings.resetCalls();
  bindings.handlers.SetAnalysisConfig = (c) => ({ ...c, changed: true });
  try {
    const first = services.getEconomy(7);
    await first;
    assert.equal(bindings.callCount('GetEconomy'), 1);

    const saved = await services.setAnalysisConfig({
      tradeWindowS: 6,
      ecoFullBuy: 20000,
      ecoForce: 10000,
      tradeOppDistance: 1500,
    });
    assert.equal(saved.changed, true, 'the wrapper returns the server row untouched');

    const after = services.getEconomy(7);
    assert.notEqual(after, first, 'a rules save must flush the read cache');
    await after;
    assert.equal(bindings.callCount('GetEconomy'), 2, 'refetch after the save');
  } finally {
    delete bindings.handlers.SetAnalysisConfig;
  }
});

// The behind facet rides the ONE filter normalization (normFilter) into
// list, page window AND count — the Settings re-run list's fetch shape:
// ListMatchesPage({behind:true}) + CountMatches({behind:true}), never an
// unbounded whole-library read.
test('the behind facet flows through list/page/count filter normalization', async () => {
  services.invalidate();
  bindings.resetCalls();

  const page = services.listMatchesPage('', 'extracted_at', true, 0, 50, { behind: true });
  const n = services.countMatches('', { behind: true });
  const all = services.countMatches('', {});
  await Promise.all([page, n, all]);

  const pageCall = bindings.calls.find((c) => c.method === 'ListMatchesPage');
  assert.ok(pageCall, 'ListMatchesPage called');
  assert.deepEqual(
    pageCall.args[5],
    { map: '', player: '', behind: true },
    'page window carries the behind facet through the shared normalization',
  );
  assert.equal(pageCall.args[4], 50, 'page window is bounded by its limit');

  const countCalls = bindings.calls.filter((c) => c.method === 'CountMatches');
  assert.equal(countCalls.length, 2, 'behind count + total count');
  // The drainer serves the newest scope first, so the two counts may go out in
  // either order; each must be issued once, with its own facet.
  const behindCount = countCalls.filter((c) => c.args[1].behind === true);
  const totalCount = countCalls.filter((c) => c.args[1].behind === false);
  assert.equal(behindCount.length, 1, 'behind count');
  assert.equal(totalCount.length, 1, 'total count');
  assert.deepEqual(behindCount[0].args[1], { map: '', player: '', behind: true }, 'behind count');
  assert.deepEqual(totalCount[0].args[1], { map: '', player: '', behind: false }, 'total count');

  // Equivalent filters share one cache entry (normalization is the key);
  // the behind facet is part of the key (a different result set).
  const page2 = services.listMatchesPage('', 'extracted_at', true, 0, 50, { behind: true });
  assert.equal(page2, page, 'same facet -> same promise (cache hit)');
  const n2 = services.countMatches('', { behind: true });
  assert.equal(n2, n, 'same count -> same promise (cache hit)');

  // Flush semantics come free: analysis-done (a row stamped out of the
  // behind set) and a SetAnalysisConfig save both invalidate.
  fire('spectra:analysis-done', { matchId: 7, error: '' });
  const nAfter = services.countMatches('', { behind: true });
  assert.notEqual(nAfter, n, 'analysis-done flushes the count');
  await nAfter;
  assert.equal(bindings.callCount('CountMatches'), 3);

  await services.setAnalysisConfig({
    tradeWindowS: 5,
    ecoFullBuy: 20000,
    ecoForce: 10000,
    tradeOppDistance: 1000,
  });
  const pageAfter = services.listMatchesPage('', 'extracted_at', true, 0, 50, { behind: true });
  assert.notEqual(pageAfter, page, 'a rules save flushes the behind page');
  await pageAfter;
  assert.equal(bindings.callCount('ListMatchesPage'), 2);
});

// recomputeAll is submission-only like recomputeAnalysis: it resolves at
// queue time and must NOT flush (the completion flush rides each member's
// spectra:analysis-done — invalidating at submission would let a read
// re-cache pre-compute rows).
test('recomputeAll invalidates at completion, not submission', async () => {
  services.invalidate();
  bindings.resetCalls();
  bindings.handlers.RecomputeAll = () => ({ submitted: 3, skipped: 1, total: 4 });
  try {
    const first = services.getMatch(7);
    await first;

    const r = await services.recomputeAll();
    assert.deepEqual(
      { submitted: r.submitted, skipped: r.skipped, total: r.total },
      { submitted: 3, skipped: 1, total: 4 },
      'the honest {submitted, skipped, total} passes through',
    );
    const during = services.getMatch(7);
    assert.equal(during, first, 'submission alone must not flush');
    await during;
    assert.equal(bindings.callCount('GetMatch'), 1, 'still one call before completion');

    fire('spectra:analysis-done', { matchId: 7, error: '' });
    const after = services.getMatch(7);
    assert.notEqual(after, first, 'completion must flush');
    await after;
    assert.equal(bindings.callCount('GetMatch'), 2);
  } finally {
    delete bindings.handlers.RecomputeAll;
  }
});

test('voice reads are cachedRead like every other read (item: voice index)', async () => {
  services.invalidate();
  bindings.resetCalls();
  // Same args → the identical promise; one backend call per method.
  const p1 = services.getVoicePresence(7);
  const p2 = services.getVoicePresence(7);
  assert.equal(p1, p2, 'presence is a cache hit');
  const pl1 = services.getVoicePlayers(7);
  const pl2 = services.getVoicePlayers(7);
  assert.equal(pl1, pl2, 'players is a cache hit');
  const l1 = services.getVoiceLanes(7, 100);
  const l2 = services.getVoiceLanes(7, 100);
  assert.equal(l1, l2, 'lanes is a cache hit (normalized bucket arg)');
  const i1 = services.getVoiceIndex(7, 100, 64);
  const i2 = services.getVoiceIndex(7, 100, 64);
  assert.equal(i1, i2, 'the combined index read is a cache hit');
  await Promise.all([p1, pl1, l1, i1]);
  assert.equal(bindings.callCount('GetVoicePresence'), 1);
  assert.equal(bindings.callCount('GetVoicePlayers'), 1);
  assert.equal(bindings.callCount('GetVoiceLanes'), 1);
  assert.equal(bindings.callCount('GetVoiceIndex'), 1);

  // Different args miss: buckets/windowTicks are part of the key.
  await services.getVoiceLanes(7, 200);
  await services.getVoiceIndex(7, 100, 128);
  assert.equal(bindings.callCount('GetVoiceLanes'), 2);
  assert.equal(bindings.callCount('GetVoiceIndex'), 2);

  // A spectra:* data event (import/reprocess) flushes them like the rest.
  fire('spectra:job-done', { jobId: 1 });
  const again = services.getVoicePlayers(7);
  assert.notEqual(again, pl1, 'event must flush the voice entry');
  await again;
  assert.equal(bindings.callCount('GetVoicePlayers'), 2);
});

test('failed reads are not cached — the next call retries', async () => {
  services.invalidate();
  bindings.resetCalls();
  bindings.handlers.GetMatch = (id) => {
    if (id === 666) throw new Error('boom');
    return { id };
  };
  try {
    await assert.rejects(() => services.getMatch(666), /boom/);
    await assert.rejects(() => services.getMatch(666), /boom/);
    assert.equal(bindings.callCount('GetMatch'), 2, 'the rejection was not cached');
    // a successful sibling entry is unaffected
    const ok = await services.getMatch(7);
    assert.equal(ok.id, 7);
  } finally {
    delete bindings.handlers.GetMatch;
  }
});

test('analytics family is read-cached (item: warm per-match analytics)', async () => {
  services.invalidate();
  bindings.resetCalls();

  // Same args → the identical promise for every wrapped analytics read
  // (in-flight sharing: Match's warm and the tab reads join one entry).
  const pairs = [
    ['GetEconomy', services.getEconomy(7), services.getEconomy(7)],
    ['GetRoundClasses', services.getRoundClasses(7), services.getRoundClasses(7)],
    ['GetClutches', services.getClutches(7), services.getClutches(7)],
    ['GetKillTags', services.getKillTags(7, ''), services.getKillTags(7)],
    ['GetUtility', services.getUtility(7), services.getUtility(7)],
  ];
  for (const [method, a, b] of pairs) {
    assert.equal(a, b, `${method} is a cache hit`);
  }
  await Promise.all(pairs.map(([, a]) => a));
  for (const [method] of pairs) {
    assert.equal(bindings.callCount(method), 1, `${method} called once`);
  }

  // Per-match keying: another match id is a separate entry.
  await services.getEconomy(8);
  assert.equal(bindings.callCount('GetEconomy'), 2);

  // A spectra:* data event flushes them like every other cached read.
  fire('spectra:job-done', { jobId: 1 });
  const again = services.getClutches(7);
  assert.notEqual(again, pairs[2][1], 'event must flush the analytics entry');
  await again;
  assert.equal(bindings.callCount('GetClutches'), 2);
});

// The four analytics reads whose Go side carries a staleness flag resolve the TUPLE
// [rows, behind] (the binding's own shape, passed through the cache untouched) — the
// shape CombatKillTags and the component read API destructure. getClutches, which
// carries no flag, keeps plain rows.
test('the four flagged analytics reads resolve the [rows, behind] tuple', async () => {
  services.invalidate();
  bindings.resetCalls();
  bindings.handlers.GetEconomy = () => [[{ round: 1 }], true];
  bindings.handlers.GetRoundClasses = () => [[], false];
  bindings.handlers.GetKillTags = () => [[{ seq: 3 }], true];
  bindings.handlers.GetUtility = () => [[], false];
  bindings.handlers.GetClutches = () => [{ id: 1 }];
  try {
    const [econ, econBehind] = await services.getEconomy(7);
    assert.equal(econBehind, true, 'the flag rides beside the rows');
    assert.equal(econ.length, 1);
    const [classes, classesBehind] = await services.getRoundClasses(7);
    assert.deepEqual(classes, []);
    assert.equal(classesBehind, false);
    const [tags, tagsBehind] = await services.getKillTags(7, '');
    assert.equal(tagsBehind, true);
    assert.equal(tags[0].seq, 3);
    const [utils, utilsBehind] = await services.getUtility(7);
    assert.deepEqual(utils, []);
    assert.equal(utilsBehind, false);
    const clutches = await services.getClutches(7);
    assert.equal(clutches.length, 1, 'an unflagged read keeps its rows');
  } finally {
    for (const m of ['GetEconomy', 'GetRoundClasses', 'GetKillTags', 'GetUtility', 'GetClutches']) {
      delete bindings.handlers[m];
    }
  }
});

test('listPlayers/listMetrics are library-wide reads behind cachedRead (item 3)', async () => {
  services.invalidate();
  bindings.resetCalls();

  // listPlayers(undefined) and listPlayers('') normalize to ONE entry.
  const p1 = services.listPlayers('');
  const p2 = services.listPlayers();
  assert.equal(p1, p2, 'the unfiltered player list is a cache hit');
  const m1 = services.listMetrics();
  const m2 = services.listMetrics();
  assert.equal(m1, m2, 'the metric list is a cache hit');
  await Promise.all([p1, m1]);
  assert.equal(bindings.callCount('ListPlayers'), 1);
  assert.equal(bindings.callCount('ListMetrics'), 1);

  // Typed queries get their own entries, bounded by the
  // shared FIFO — same shape as the existing library-search entries.
  const q = services.listPlayers('donk');
  assert.notEqual(q, p1, 'a per-query entry must miss the unfiltered one');
  await q;
  assert.equal(bindings.callCount('ListPlayers'), 2);

  // Flush semantics come free from the shared listener list.
  fire('spectra:library-changed', {});
  const afterMetrics = services.listMetrics();
  const afterPlayers = services.listPlayers('');
  assert.notEqual(afterMetrics, m1, 'library-changed flushes listMetrics');
  assert.notEqual(afterPlayers, p1, 'library-changed flushes listPlayers');
  await Promise.all([afterMetrics, afterPlayers]);
  assert.equal(bindings.callCount('ListMetrics'), 2);
  assert.equal(bindings.callCount('ListPlayers'), 3);
});

// saveMetric/deleteMetric are mutating wrappers like deleteMatch: Go
// emits no spectra:* event for either, so the wrapper itself must flush
// the read cache on SUCCESS — otherwise the Builder's refresh after a
// save/delete hits the cached pre-mutation listMetrics promise and a new
// metric never appears (nor a deleted one leave). The flush is the FULL
// invalidate(), so the paged window (listMetricsPage) refetches too.
test('saveMetric invalidates on success (metric mutator)', async () => {
  services.invalidate();
  bindings.resetCalls();
  bindings.handlers.SaveMetric = (m) => ({ ...m, id: 42 });
  try {
    const first = services.listMetrics();
    await first;
    assert.equal(bindings.callCount('ListMetrics'), 1);

    const saved = await services.saveMetric({ id: 0, name: 'kd_per_round' });
    assert.equal(saved.id, 42, 'the wrapper returns the server row untouched');

    const after = services.listMetrics();
    assert.notEqual(after, first, 'a save must flush the cached list');
    await after;
    assert.equal(bindings.callCount('ListMetrics'), 2, 'refetch after the save');
  } finally {
    delete bindings.handlers.SaveMetric;
  }
});

test('deleteMetric invalidates on success (metric mutator)', async () => {
  services.invalidate();
  bindings.resetCalls();
  const first = services.listMetrics();
  await first;
  assert.equal(bindings.callCount('ListMetrics'), 1);

  await services.deleteMetric(42); // DeleteMetric emits nothing in Go
  const after = services.listMetrics();
  assert.notEqual(after, first, 'a delete must flush the cached list');
  await after;
  assert.equal(bindings.callCount('ListMetrics'), 2, 'refetch after the delete');
});

// installPlugin/setPluginEnabled/removePlugin are mutating wrappers like
// saveMetric/deleteMetric: Go emits no spectra:* event for a plugin op,
// so the wrapper itself must flush the read cache on SUCCESS — otherwise
// listMetrics/listMetricsPage serve the pre-mutation promise and a
// re-enabled plugin's metrics appear as ghosts (or new ones never show)
// until an unrelated flush. The flush is the FULL invalidate(), so the
// paged window refetches too; an ERROR does not flush (the mutation did
// not land). The Go side also schedules the metrics sweep for these ops
// (platformservice.go's afterPluginOp) — its spectra:metric-done
// lands later and flushes again when the values land; this wrapper's
// flush covers the definition-list change at op time.
test('installPlugin invalidates on success (plugin mutator)', async () => {
  services.invalidate();
  bindings.resetCalls();
  bindings.handlers.InstallPlugin = (p) => ({ manifest: { id: 'p1' }, path: p, enabled: true });
  try {
    const firstList = services.listMetrics();
    const firstPage = services.listMetricsPage('', '', '', 0, 100);
    await Promise.all([firstList, firstPage]);
    assert.equal(bindings.callCount('ListMetrics'), 1);
    assert.equal(bindings.callCount('ListMetricsPage'), 1);

    const st = await services.installPlugin('/tmp/p1');
    assert.equal(st.enabled, true, 'the wrapper returns the server result untouched');

    const afterList = services.listMetrics();
    const afterPage = services.listMetricsPage('', '', '', 0, 100);
    assert.notEqual(afterList, firstList, 'an install must flush the cached list');
    assert.notEqual(afterPage, firstPage, 'an install must flush the paged window');
    await Promise.all([afterList, afterPage]);
    assert.equal(bindings.callCount('ListMetrics'), 2, 'refetch after the install');
    assert.equal(bindings.callCount('ListMetricsPage'), 2, 'paged refetch after the install');
  } finally {
    delete bindings.handlers.InstallPlugin;
  }
});

test('setPluginEnabled invalidates on success (plugin mutator)', async () => {
  services.invalidate();
  bindings.resetCalls();
  bindings.handlers.SetPluginEnabled = (id, enabled) => ({ manifest: { id }, enabled });
  try {
    const firstList = services.listMetrics();
    const firstPage = services.listMetricsPage('', '', '', 0, 100);
    await Promise.all([firstList, firstPage]);
    assert.equal(bindings.callCount('ListMetrics'), 1);
    assert.equal(bindings.callCount('ListMetricsPage'), 1);

    const st = await services.setPluginEnabled('p1', false);
    assert.equal(st.enabled, false, 'the wrapper returns the server result untouched');

    const afterList = services.listMetrics();
    const afterPage = services.listMetricsPage('', '', '', 0, 100);
    assert.notEqual(afterList, firstList, 'a toggle must flush the cached list');
    assert.notEqual(afterPage, firstPage, 'a toggle must flush the paged window');
    await Promise.all([afterList, afterPage]);
    assert.equal(bindings.callCount('ListMetrics'), 2, 'refetch after the toggle');
    assert.equal(bindings.callCount('ListMetricsPage'), 2, 'paged refetch after the toggle');
  } finally {
    delete bindings.handlers.SetPluginEnabled;
  }
});

test('removePlugin invalidates on success (plugin mutator)', async () => {
  services.invalidate();
  bindings.resetCalls();
  bindings.handlers.RemovePlugin = () => undefined;
  try {
    const firstList = services.listMetrics();
    const firstPage = services.listMetricsPage('', '', '', 0, 100);
    await Promise.all([firstList, firstPage]);
    assert.equal(bindings.callCount('ListMetrics'), 1);
    assert.equal(bindings.callCount('ListMetricsPage'), 1);

    await services.removePlugin('p1'); // RemovePlugin emits nothing in Go

    const afterList = services.listMetrics();
    const afterPage = services.listMetricsPage('', '', '', 0, 100);
    assert.notEqual(afterList, firstList, 'a remove must flush the cached list');
    assert.notEqual(afterPage, firstPage, 'a remove must flush the paged window');
    await Promise.all([afterList, afterPage]);
    assert.equal(bindings.callCount('ListMetrics'), 2, 'refetch after the remove');
    assert.equal(bindings.callCount('ListMetricsPage'), 2, 'paged refetch after the remove');
  } finally {
    delete bindings.handlers.RemovePlugin;
  }
});

// The error path of a plugin op must NOT flush: the mutation did not
// land, so the pre-op cached reads are still the right answers (the
// rejection propagates untouched).
test('a failed plugin op does not flush (error path)', async () => {
  services.invalidate();
  bindings.resetCalls();
  bindings.handlers.InstallPlugin = () => Promise.reject(new Error('hash mismatch'));
  try {
    const first = services.listMetrics();
    await first;
    assert.equal(bindings.callCount('ListMetrics'), 1);

    await assert.rejects(() => services.installPlugin('/tmp/bad'), /hash mismatch/);

    const after = services.listMetrics();
    assert.equal(after, first, 'a failed install must not flush');
    await after;
    assert.equal(bindings.callCount('ListMetrics'), 1, 'still one call');
  } finally {
    delete bindings.handlers.InstallPlugin;
  }
});

// The six zone-set write wrappers (save, copy, delete, restore, set active, clear active) are
// mutating wrappers like deleteMatch: they flush the read cache on SUCCESS, so the next read
// refetches. Nothing pinned this before — the editor re-read itself through
// notifyZoneSetsChanged(), and every other reader of getActiveZoneSet went through the cache.
test('every zone-set write wrapper flushes the read cache on success', async () => {
  services.invalidate();
  bindings.resetCalls();
  bindings.handlers.GetActiveZoneSet = () => [null, false];
  try {
    const seed = services.getActiveZoneSet('de_mirage');
    await seed;
    const again = services.getActiveZoneSet('de_mirage');
    await again;
    assert.equal(bindings.callCount('GetActiveZoneSet'), 1, 'the active zone set read is cached');

    const writes = [
      ['saveZoneSet', () => services.saveZoneSet({ id: 0, name: 'a', map: 'de_mirage', zones: [] })],
      ['copyZoneSet', () => services.copyZoneSet(1, 'b')],
      ['restoreZoneSet', () => services.restoreZoneSet(1)],
      ['deleteZoneSet', () => services.deleteZoneSet(1)],
      ['setActiveZoneSet', () => services.setActiveZoneSet('de_mirage', 1)],
      ['clearActiveZoneSet', () => services.clearActiveZoneSet('de_mirage')],
    ];
    let want = 1;
    for (const [name, run] of writes) {
      await run();
      await services.getActiveZoneSet('de_mirage');
      want += 1;
      assert.equal(bindings.callCount('GetActiveZoneSet'), want, `${name} flushed the read cache`);
    }
  } finally {
    delete bindings.handlers.GetActiveZoneSet;
  }
});

// A zone-set write that never touches the editor: a plugin's sets (install, enable, remove) and a
// re-extraction's rewritten extracted sets. Go announces each committed write as
// spectra:zone-sets-changed (platformservice.go, mappackservice.go, zoneservice.go); the binding
// stub stands in for that backend announcement. Two halves, each pinned where it lives: the
// wrapper's own invalidate() must flush the GetActiveZoneSet read (the event can land after the
// call site's own refetch), and the announcement must drop activezones.svelte.js's meta cache — which
// services.js cannot do for it, because the two modules must not import each other.
test('installPlugin and extractAll flush the active zone set read, and the announcement drops the meta', async () => {
  const az = await import('./activezones.svelte.js');
  const MAP = 'de_mirage';
  const set = {
    id: 1,
    name: 'set',
    map: MAP,
    origin: 'user',
    zones: [{ name: 'z', label: 'Room', polygon: [[0, 0], [10, 0], [10, 10], [0, 10]] }],
  };
  bindings.handlers.GetActiveZoneSet = () => [set, true];
  bindings.handlers.InstallPlugin = () => ({ manifest: { id: 'p1' }, path: '/tmp/p1', enabled: true });
  bindings.handlers.ExtractAll = () => ({ cs2Dir: '/cs2', steps: [] });
  try {
    for (const [op, run] of [
      ['installPlugin', () => services.installPlugin('/tmp/p1')],
      ['extractAll', () => services.extractAll('/cs2')],
    ]) {
      services.invalidate();
      bindings.resetCalls();
      const read1 = services.getActiveZoneSet(MAP);
      await read1;
      const meta1 = await az.loadActiveZoneMeta(MAP);
      assert.equal(bindings.callCount('GetActiveZoneSet'), 1, `${op}: one read before the write`);

      await run();

      // The wrapper's own flush — asserted before any announcement is fired.
      const read2 = services.getActiveZoneSet(MAP);
      await read2;
      assert.equal(bindings.callCount('GetActiveZoneSet'), 2, `${op}: the wrapper flushed the read`);

      // The post-commit announcement drops the meta cache and re-reads it.
      fire('spectra:zone-sets-changed', {});
      const meta2 = await az.loadActiveZoneMeta(MAP);
      assert.notEqual(meta2, meta1, `${op}: the announcement dropped the active-zone meta`);
      await meta2;
      assert.equal(bindings.callCount('GetActiveZoneSet'), 3, `${op}: the meta re-read`);
    }
  } finally {
    delete bindings.handlers.GetActiveZoneSet;
    delete bindings.handlers.InstallPlugin;
    delete bindings.handlers.ExtractAll;
  }
});

// listMetricsPage is the Builder list's keyset window behind the SAME
// cachedRead: identical (query, originFilter, formatFilter, afterID,
// limit) shares one promise, any arg change misses — the Origin and Type
// toggles join the key with NO second cache — and every flush that
// reaches listMetrics reaches it too: the save/delete wrappers call
// invalidate(), which clears the WHOLE readCache (all keys), and the
// spectra:* listeners do the same.
test('listMetricsPage is read-cached (origin and format in the key) and flushes with the rest', async () => {
  services.invalidate();
  bindings.resetCalls();

  const p1 = services.listMetricsPage('', '', '', 0, 100);
  const p2 = services.listMetricsPage('', '', '', 0, 100);
  assert.equal(p1, p2, 'same (query, origin, format, after, limit) -> the same promise');
  await p1;
  assert.equal(bindings.callCount('ListMetricsPage'), 1, 'backend called once');

  const nonBuiltin = services.listMetricsPage('', 'user,plugin', '', 0, 100);
  const none = services.listMetricsPage('', '', 'none', 0, 100);
  const fmt = services.listMetricsPage('', '', 'auto,int', 0, 100);
  const next = services.listMetricsPage('', '', '', 42, 100);
  const q = services.listMetricsPage('adr', '', '', 0, 100);
  assert.notEqual(nonBuiltin, p1, 'originFilter is part of the key');
  assert.notEqual(fmt, p1, 'formatFilter is part of the key');
  assert.notEqual(fmt, none, 'every format word is its own key entry');
  assert.notEqual(next, p1, 'afterID is part of the key');
  assert.notEqual(q, p1, 'query is part of the key');
  await Promise.all([nonBuiltin, none, fmt, next, q]);
  assert.equal(bindings.callCount('ListMetricsPage'), 6);

  // A spectra:* data event flushes it like every other cached read.
  fire('spectra:job-done', { jobId: 1 });
  const afterEvent = services.listMetricsPage('', '', '', 0, 100);
  assert.notEqual(afterEvent, p1, 'event must flush the paged window');
  await afterEvent;
  assert.equal(bindings.callCount('ListMetricsPage'), 7);

  // ...and so does a metric save (the wrapper's full invalidate()).
  bindings.handlers.SaveMetric = (m) => ({ ...m, id: 7 });
  try {
    await services.saveMetric({ id: 0, name: 'x' });
  } finally {
    delete bindings.handlers.SaveMetric;
  }
  const afterSave = services.listMetricsPage('', '', '', 0, 100);
  assert.notEqual(afterSave, afterEvent, 'a save must flush the paged window');
  await afterSave;
  assert.equal(bindings.callCount('ListMetricsPage'), 8);
});

test('getProfile/getCareerTrend are read-cached (item 6: profile cache)', async () => {
  services.invalidate();
  bindings.resetCalls();
  const SID = '76561198000000042';

  const pr1 = services.getProfile(SID);
  const pr2 = services.getProfile(SID);
  assert.equal(pr1, pr2, 'getProfile is a cache hit');
  const t1 = services.getCareerTrend(SID, 'rating');
  const t2 = services.getCareerTrend(SID, 'rating');
  assert.equal(t1, t2, 'getCareerTrend is a cache hit for the same metric');
  await Promise.all([pr1, t1]);
  assert.equal(bindings.callCount('GetProfile'), 1);
  assert.equal(bindings.callCount('GetCareerTrend'), 1);

  // The metric arg is part of the key (the trend stays click-driven, but
  // each metric still reads fresh).
  await services.getCareerTrend(SID, 'match_adr');
  assert.equal(bindings.callCount('GetCareerTrend'), 2);

  fire('spectra:job-done', { jobId: 1 });
  const again = services.getProfile(SID);
  assert.notEqual(again, pr1, 'event must flush the profile entry');
  await again;
  assert.equal(bindings.callCount('GetProfile'), 2);
});

// --- Stored metric values + compute state (design §5) -----------------------

// spectra:metric-progress is PROGRESS-ONLY (design §4): it must reach
// its own subscribers (the progress store below) and must NOT sit in
// the flush list — the rows land at metric-done, which does flush (its
// loop test above). This mirrors the asset/heatmap/analysis-progress
// pins; asserted BEFORE any subscribeMetricProgress in this process, so
// the zero listener count means "no module-load flush listener".
test('spectra:metric-progress delivers payloads and flushes nothing', async () => {
  assert.equal(
    listenerCount('spectra:metric-progress'),
    0,
    'no cache-flush listener for a progress-only event',
  );
  services.invalidate();
  bindings.resetCalls();
  const first = services.getMatch(7);
  await first;

  const seen = [];
  const off = services.onEvent('spectra:metric-progress', (p) => seen.push(p));
  const payload = { metricId: 7, stage: 'compute', done: 2, total: 5 };
  fire('spectra:metric-progress', payload);
  assert.deepEqual(seen, [payload], 'the subscriber gets the Go payload');

  const second = services.getMatch(7);
  assert.equal(second, first, 'progress must not evict the cached read');
  await second;
  assert.equal(bindings.callCount('GetMatch'), 1, 'no refetch on metric progress');
  off();
});

// The progress STORE every value slot subscribes to: metric-progress
// updates the snapshot (k/N per metric), metric-done clears it (the
// sweep is over — the refetch carries the outcome), and unsubscribing
// stops the feed. It shares the event, never a second bus.
test('subscribeMetricProgress: the live k/N feed updates on progress and clears on metric-done', async () => {
  const seen = [];
  const off = services.subscribeMetricProgress((snap) => seen.push(snap));
  assert.equal(seen.length, 1, 'the current snapshot is handed over synchronously');

  fire('spectra:metric-progress', { metricId: 7, stage: 'remove', done: 1, total: 3 });
  fire('spectra:metric-progress', { metricId: 7, stage: 'compute', done: 2, total: 3 });
  let snap = seen[seen.length - 1];
  assert.equal(snap.size, 1, 'one metric in flight');
  assert.equal(snap.get(7).done, 2, 'the latest k/N wins');
  assert.equal(snap.get(7).stage, 'compute');

  fire('spectra:metric-done', { ok: true, error: '', metricIds: [7] });
  snap = seen[seen.length - 1];
  assert.equal(snap.size, 0, 'metric-done clears the feed (nothing is in flight)');

  off();
  const before = seen.length;
  fire('spectra:metric-progress', { metricId: 7, stage: 'compute', done: 1, total: 3 });
  assert.equal(seen.length, before, 'an unsubscribed store gets no more snapshots');
});

// metric-done names the metrics whose progress the read reported. The store
// clears ONLY those entries, so a concurrent read's bar for another metric
// stays up; a done that names none clears nothing.
test('metric-done clears only the named metrics’ progress entries', () => {
  // The progress store is process-scoped: clear what an earlier test left.
  fire('spectra:metric-done', { metricIds: [7] });
  const seen = [];
  const off = services.subscribeMetricProgress((snap) => seen.push(snap));
  fire('spectra:metric-progress', { metricId: 21, stage: 'compute', done: 1, total: 2 });
  fire('spectra:metric-progress', { metricId: 22, stage: 'compute', done: 0, total: 3 });
  assert.equal(seen[seen.length - 1].size, 2, 'two reads in flight');

  fire('spectra:metric-done', { metricIds: [21] });
  let snap = seen[seen.length - 1];
  assert.equal(snap.has(21), false, 'the named metric’s entry is cleared');
  assert.equal(snap.get(22).total, 3, 'the other read’s metric keeps its bar');

  const before = seen.length;
  fire('spectra:metric-done', { metricIds: [] });
  assert.equal(seen.length, before, 'a done that names nothing changes nothing');
  assert.equal(seen[seen.length - 1].size, 1);

  fire('spectra:metric-done', { metricIds: [22] });
  assert.equal(seen[seen.length - 1].size, 0, 'the last named metric clears the feed');
  off();
});

// The canonical value reads join the ONE cachedRead (keyed (method,
// args), flushed by the listener set above — metric-done included);
// GetMetricComputeState is DELIBERATELY UNCACHED (design §5: the
// transient processing/failed words change without a data event, so a
// cache would serve them stale).
test('value reads are cachedRead; GetMetricComputeState is deliberately not cached', async () => {
  services.invalidate();
  bindings.resetCalls();
  // Named-set match reads go through the drainer's batch call: one entry
  // per requested id (the stub's default null would fail the batch).
  bindings.handlers.GetMetricValuesForMatchBatch = (matchID, ids) =>
    ids.map((metricId) => ({ metricId, values: [], error: '' }));
  const ids = [7, 8];

  const m1 = services.getMetricValuesForMatch(3, ids);
  const m2 = services.getMetricValuesForMatch(3, ids);
  assert.equal(m1, m2, 'same (match, ids) -> the same promise');
  await m1;
  assert.equal(bindings.callCount('GetMetricValuesForMatchBatch'), 1, 'one backend call');

  // Every arg is part of the key (match id, the pin/checkbox set).
  await services.getMetricValuesForMatch(4, ids);
  await services.getMetricValuesForMatch(3, [7]);
  assert.equal(bindings.callCount('GetMetricValuesForMatchBatch'), 3);

  const p1 = services.getMetricValuesForPlayer('', ids);
  const p2 = services.getMetricValuesForPlayer('', ids);
  assert.equal(p1, p2, 'the career-bucket read is a cache hit');
  await p1;
  assert.equal(bindings.callCount('GetMetricValuesForPlayer'), 1);
  bindings.handlers.GetMetricValuesForPlayerBatch = (steamIDs, ids) =>
    steamIDs.flatMap((steamId) => ids.map((metricId) => ({ steamId, metricId, values: [], error: '' })));
  await services.getMetricValuesForPlayer('76561198000000001', ids);
  assert.equal(bindings.callCount('GetMetricValuesForPlayer'), 1, 'the career read is not batched');
  assert.equal(bindings.callCount('GetMetricValuesForPlayerBatch'), 1, 'a named steam id reads through the batch');
  delete bindings.handlers.GetMetricValuesForPlayerBatch;

  // The roster label read is cachedRead like every other single-match read.
  const r1 = services.getPlayerRefs(3);
  const r2 = services.getPlayerRefs(3);
  assert.equal(r1, r2, 'GetPlayerRefs is a cache hit');
  await r1;
  assert.equal(bindings.callCount('GetPlayerRefs'), 1);

  // metric-done — the DATA change — flushes them with the rest (the
  // loop test above pins the listener; this pins the effect).
  fire('spectra:metric-done', { ok: true, error: '', metricIds: [7] });
  const after = services.getMetricValuesForMatch(3, ids);
  assert.notEqual(after, m1, 'metric-done must flush the value read');
  await after;
  assert.equal(bindings.callCount('GetMetricValuesForMatchBatch'), 4, 'refetch after the sweep');

  // The compute state keeps nothing across passes — each settled read is a
  // fresh backend read. Reads in the SAME pass coalesce on the drainer.
  const s1 = services.getMetricComputeState();
  await s1;
  const s2 = services.getMetricComputeState();
  await s2;
  assert.notEqual(s1, s2, 'compute state is deliberately uncached');
  assert.equal(bindings.callCount('GetMetricComputeState'), 2);
});

test('stale-while-revalidate: invalidate marks an entry stale, and its next read refetches the fresh value', async () => {
  services.invalidate();
  bindings.resetCalls();
  bindings.handlers.GetMatch = (id) => ({ id, version: 1 });
  try {
    assert.equal((await services.getMatch(55)).version, 1);
    services.invalidate();
    bindings.handlers.GetMatch = (id) => ({ id, version: 2 });
    assert.equal((await services.getMatch(55)).version, 2, 'the stale entry is replaced by the fresh read');
    assert.equal(bindings.callCount('GetMatch'), 2);
  } finally {
    delete bindings.handlers.GetMatch;
  }
});

test('stale-while-revalidate: a failed refetch keeps the entry, and the next read tries again', async () => {
  services.invalidate();
  bindings.resetCalls();
  bindings.handlers.GetMatch = (id) => ({ id, version: 1 });
  try {
    await services.getMatch(56);
    services.invalidate();
    bindings.handlers.GetMatch = () => {
      throw new Error('backend down');
    };
    await assert.rejects(() => services.getMatch(56), /backend down/);
    bindings.handlers.GetMatch = (id) => ({ id, version: 3 });
    assert.equal((await services.getMatch(56)).version, 3, 'the next read retries and gets the fresh value');
    assert.equal(bindings.callCount('GetMatch'), 3);
  } finally {
    delete bindings.handlers.GetMatch;
  }
});

// Profile (player) reads with a steam id and a metric set go through the
// drainer: same-tick reads share one backend call per steam id. The career
// bucket ('' steam id) and an empty metric set keep their direct single call,
// so two same-tick career reads with different ids are two backend calls.
test('player reads batch per steam id through the drainer; career and empty-set reads stay direct', async () => {
  services.invalidate();
  bindings.resetCalls();
  bindings.handlers.GetMetricValuesForPlayer = (steamID, ids) =>
    ids.map((metricId) => ({ metricId, subjectKey: steamID, dim: '', value: metricId, valueKey: '' }));
  bindings.handlers.GetMetricValuesForPlayerBatch = (steamIDs, ids) =>
    steamIDs.flatMap((steamId) =>
      ids.map((metricId) => ({
        steamId,
        metricId,
        values: [{ metricId, subjectKey: steamId, dim: '', value: metricId, valueKey: '' }],
        error: '',
      })),
    );
  try {
    const a = services.getMetricValuesForPlayer('76561198000000001', [1]);
    const b = services.getMetricValuesForPlayer('76561198000000001', [2]);
    const c = services.getMetricValuesForPlayer('76561198000000002', [1]);
    const [ra, rb] = await Promise.all([a, b, c]);
    assert.deepEqual(
      bindings.calls.filter((x) => x.method === 'GetMetricValuesForPlayerBatch').map((x) => [x.args[0], x.args[1]]),
      [[['76561198000000001', '76561198000000002'], [1, 2]]],
      'ONE batch call for the pass: every steam id, with the union of the metric ids',
    );
    assert.deepEqual(ra.map((r) => r.metricId), [1], 'each caller gets its own metric ids');
    assert.deepEqual(rb.map((r) => r.metricId), [2]);

    bindings.resetCalls();
    const d1 = services.getMetricValuesForPlayer('', [1]);
    const d2 = services.getMetricValuesForPlayer('', [2]);
    await Promise.all([d1, d2]);
    assert.deepEqual(
      bindings.calls
        .filter((x) => x.method === 'GetMetricValuesForPlayer')
        .map((x) => [x.args[0], x.args[1]])
        .sort((p, q) => (p[1][0] ?? 0) - (q[1][0] ?? 0)),
      [
        ['', [1]],
        ['', [2]],
      ],
      'career reads are not batched: each keeps its own call with its own ids',
    );

    bindings.resetCalls();
    await services.getMetricValuesForPlayer('76561198000000003', []);
    assert.deepEqual(
      bindings.calls.filter((x) => x.method === 'GetMetricValuesForPlayer').map((x) => x.args),
      [['76561198000000003', []]],
      'an empty metric set (every metric) is a direct call, not a drainer read',
    );
  } finally {
    delete bindings.handlers.GetMetricValuesForPlayer;
    delete bindings.handlers.GetMetricValuesForPlayerBatch;
  }
});

// Owner lifetimes through the real drainer: a shared request keeps running for
// its live waiter; a request whose only owner ends is dropped with no backend call.
test('a drainer read shared by a live owner survives its dead owner; an owner-only read is dropped', async () => {
  services.invalidate();
  bindings.resetCalls();
  let release;
  const gate = new Promise((r) => (release = r));
  bindings.handlers.GetMetricValuesForMatchBatch = (matchID, ids) =>
    gate.then(() => ids.map((metricId) => ({ metricId, values: [], error: '' })));
  try {
    const dead = createOwner();
    const live = createOwner();
    const p1 = services.getMetricValuesForMatch(21, [5], dead);
    const p2 = services.getMetricValuesForMatch(21, [5], live); // a cache hit: the same request
    assert.equal(p1, p2);
    await new Promise((r) => setImmediate(r)); // the pass is in flight
    dead.end();
    release();
    assert.deepEqual(await p2, [], 'the live waiter still resolves');
    assert.equal(bindings.calls.filter((c) => c.method === 'GetMetricValuesForMatchBatch' && c.args[0] === 21).length, 1);

    bindings.resetCalls();
    const only = createOwner();
    const q = services.getMetricValuesForMatch(22, [5], only);
    only.end();
    await assert.rejects(q, (e) => e instanceof OwnerGoneError);
    await new Promise((r) => setImmediate(r));
    assert.equal(bindings.callCount('GetMetricValuesForMatchBatch'), 0, 'a dropped request makes no backend call');
    assert.deepEqual(await services.getMetricValuesForMatch(22, [5], createOwner()), [], 'a later live read runs afresh');
    assert.equal(bindings.callCount('GetMetricValuesForMatchBatch'), 1);
  } finally {
    delete bindings.handlers.GetMetricValuesForMatchBatch;
  }
});

// Shutdown: closing the window stops the match value drainer, so reads after
// close fail fast instead of waiting on a backend that is going away. Last in
// the file: the stop is permanent for this process.
// Round, series and state reads go through the drainer: the reads of one pass
// share one backend call each, and a round read of a dead owner makes no call.
test('round, series and state reads route through the drainer: one call per pass, owner-dropped', async () => {
  services.invalidate();
  bindings.resetCalls();
  bindings.handlers.GetMetricStatesBatch = (units) =>
    units.map((u) => ({ scope: u.scope, id: u.id, states: [{ metricId: 1, state: 'fresh' }] }));
  try {
    const r1 = services.getMetricValuesForRound(3, 1, [7]);
    const r2 = services.getMetricValuesForRound(3, 1, [8]);
    const s1 = services.getMetricStates('match', 3);
    const s2 = services.getMetricStates('match', 3);
    const sr = services.getMetricSeries('76561198000000001', [7]);
    await Promise.all([r1, r2, s1, s2, sr]);
    assert.equal(bindings.callCount('GetMetricValuesForRound'), 1, 'one round call for the pass, with the union of the ids');
    assert.deepEqual(
      bindings.calls.find((x) => x.method === 'GetMetricValuesForRound').args.slice(0, 2),
      [3, 1],
    );
    assert.deepEqual(
      bindings.calls.find((x) => x.method === 'GetMetricStatesBatch').args[0],
      [{ scope: 'match', id: '3' }],
      'one state unit for the pass, named once',
    );
    assert.equal(bindings.callCount('GetMetricStatesBatch'), 1);
    assert.equal(bindings.callCount('GetMetricSeries'), 1);
    assert.deepEqual(await s1, [{ metricId: 1, state: 'fresh' }]);

    bindings.resetCalls();
    const owner = createOwner();
    const dead = services.getMetricValuesForRound(3, 2, [7], owner);
    owner.end();
    await assert.rejects(dead, (e) => e instanceof OwnerGoneError);
    await Promise.resolve();
    assert.equal(bindings.callCount('GetMetricValuesForRound'), 0, 'a dropped round read makes no backend call');
  } finally {
    delete bindings.handlers.GetMetricStatesBatch;
  }
});

// The library reads moved onto the drainer keep cachedRead as the outer layer:
// the same call across passes is a cache hit (same promise, one backend call),
// and a flush makes the next call fetch again.
test('a library list wrapper on the drainer still hits the read cache across passes', async () => {
  services.invalidate();
  bindings.resetCalls();

  const first = services.listMatchesPage('', 'extracted_at', true, 0, 50, {});
  await first;
  const second = services.listMatchesPage('', 'extracted_at', true, 0, 50, {});
  assert.equal(second, first, 'a later pass returns the cached promise');
  await second;
  assert.equal(bindings.callCount('ListMatchesPage'), 1, 'backend called once across passes');

  fire('spectra:library-changed', null);
  const third = services.listMatchesPage('', 'extracted_at', true, 0, 50, {});
  assert.notEqual(third, first, 'a data event flushes the entry');
  await third;
  assert.equal(bindings.callCount('ListMatchesPage'), 2, 'the flush refetches');
});

// The equipment catalog behind Settings' four loadout threshold cards is
// a routed read (recordIn): one backend call across passes, a data event
// flushes it — and so does a completed extraction, because the prices
// are read off the extracted game files (the wrapper invalidates beside
// its own manifest resets, the same "close the refetch race inside the
// wrapper" rule as every mutating wrapper here). It sits ABOVE the
// WindowClosing test: that test stops the value drainer for good, and a
// drainer-backed read must run while it is alive.
test('getEquipmentCatalog caches, and an extraction flushes it', async () => {
  services.invalidate();
  bindings.resetCalls();
  bindings.handlers.GetEquipmentCatalog = () => [{ id: 'AK-47', category: 'primary', price: 2700 }];
  bindings.handlers.ExtractAll = () => Promise.resolve({ cs2Dir: '/cs2', steps: [] });
  try {
    const first = services.getEquipmentCatalog();
    await first;
    const second = services.getEquipmentCatalog();
    assert.equal(second, first, 'the same call is a cache hit');
    await second;
    assert.equal(bindings.callCount('GetEquipmentCatalog'), 1, 'backend called once');

    await services.extractAll('/cs2');
    const third = services.getEquipmentCatalog();
    assert.notEqual(third, first, 'a completed extraction flushes the catalog');
    await third;
    assert.equal(bindings.callCount('GetEquipmentCatalog'), 2, 'the flush refetches');
  } finally {
    delete bindings.handlers.GetEquipmentCatalog;
    delete bindings.handlers.ExtractAll;
  }
});

// onAssetsChanged is the extracted-data signal the views re-read on. It
// fires when a run ENDS (success or failure), after the resets, so a
// listener's read is fresh; an unsubscribed listener is not called.
test('onAssetsChanged fires after each extraction run ends, and unsubscribes', async () => {
  services.invalidate();
  bindings.resetCalls();
  bindings.handlers.GetEquipmentCatalog = () => [];
  const seen = [];
  const off = services.onAssetsChanged(() => seen.push(services.getEquipmentCatalog()));
  try {
    const before = services.getEquipmentCatalog();
    await before;
    bindings.handlers.ExtractAll = () => Promise.resolve({ cs2Dir: '/cs2', steps: [] });
    await services.extractAll('/cs2');
    assert.equal(seen.length, 1, 'a successful run fires once');
    assert.notEqual(seen[0], before, 'the listener reads after the flush, not from the stale cache');
    await seen[0];

    bindings.handlers.ExtractAll = () => Promise.reject(new Error('promote failed'));
    await assert.rejects(services.extractAll('/cs2'), /promote failed/);
    assert.equal(seen.length, 2, 'a failed run fires too (a partial promote may have landed)');

    off();
    bindings.handlers.ExtractAll = () => Promise.resolve({ cs2Dir: '/cs2', steps: [] });
    await services.extractAll('/cs2');
    assert.equal(seen.length, 2, 'an unsubscribed listener is not called');
  } finally {
    off();
    delete bindings.handlers.GetEquipmentCatalog;
    delete bindings.handlers.ExtractAll;
  }
});

// extractAll kicks exactly ONE background recompute when the run moved
// something a match's analysis reads: the analysis rules (rulesChanged) or
// a map's render and door geometry (geometryChanged — the export republishes
// that map's geometry hash, so its matches read behind). The two flags share
// the SAME kick; a run that moved neither (icons/sounds/weapons only, or a
// geometry step that wrote nothing) kicks none.
test('extractAll kicks one recompute when the rules or a map moved, none otherwise', async () => {
  const kicksFor = async (outcome) => {
    bindings.resetCalls();
    bindings.handlers.ExtractAll = () => outcome;
    try {
      await services.extractAll('/cs2');
      return bindings.callCount('RecomputeAll');
    } finally {
      delete bindings.handlers.ExtractAll;
    }
  };
  assert.equal(await kicksFor({ cs2Dir: '/cs2', steps: [] }), 0, 'nothing moved → no kick');
  assert.equal(await kicksFor({ cs2Dir: '/cs2', steps: [], rulesChanged: true }), 1, 'rulesChanged → one kick');
  assert.equal(await kicksFor({ cs2Dir: '/cs2', steps: [], geometryChanged: true }), 1, 'geometryChanged → one kick');
  assert.equal(
    await kicksFor({ cs2Dir: '/cs2', steps: [], rulesChanged: true, geometryChanged: true }),
    1,
    'both flags → still ONE kick',
  );
});

test('closing the window (common:WindowClosing) stops the value drainer', async () => {
  assert.ok(listenerCount('common:WindowClosing') >= 1, 'the close event has a listener');
  fire('common:WindowClosing', null);
  await assert.rejects(services.getMetricValuesForMatch(9, [1]), /stopped/);
});
