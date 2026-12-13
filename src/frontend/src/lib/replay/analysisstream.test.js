// Pins the replay analysis stream reader (analysisstream.js) and the overlay that
// reads it (analysisoverlay.js). Run from src/frontend:
//   node --test src/lib/replay/analysisstream.test.js
import test from 'node:test';
import assert from 'node:assert/strict';
import { CURRENT, PENDING, windowRows, floorDocument, loadAnalysisStream } from './analysisstream.js';
import { loadAnalysisOverlay, mergeAnalysis } from './analysisoverlay.js';

// fakeFetch answers the two sidecar documents a match reads.
function fakeFetch(meta, analysis) {
  globalThis.fetch = async (url) => {
    if (String(url).endsWith('/meta')) return { ok: true, json: async () => meta };
    if (String(url).endsWith('/analysis')) {
      if (analysis == null) return { ok: false, json: async () => ({}) };
      return { ok: true, json: async () => analysis };
    }
    return { ok: false, json: async () => ({}) };
  };
}

const DOC = {
  fingerprint: 'fp',
  kills: [[7, true, false, true, false, 'plain', true, false, false]],
  drops: [[7, 1, -4, 300, 2, '765', 'ana', 'ak47', false, 1, 2, 3, 'gun', 30, 90]],
  windows: [['765', 1, 100, 150]],
  floors: { cell: 16, offX: 0, offY: 0, columns: [] },
};

test('a current stream: kill credit, drops and windows are read', async () => {
  fakeFetch({ analysis: { state: CURRENT, fingerprint: 'fp' } }, DOC);
  const o = await loadAnalysisOverlay(101);
  assert.equal(o.pending, false);
  assert.deepEqual(o.kills.get(7), {
    countsAsKill: true,
    teamKill: false,
    countsAsDeath: true,
    isLeaverSelfKill: false,
    assistKind: 'plain',
    throughSmoke: true,
    attackerBlind: false,
    assistedFlash: false,
  });
  assert.equal(o.drops.length, 1);
  assert.equal(o.drops[0].kind, 'weapon_drop');
  assert.equal(o.drops[0].id, -4);
  assert.equal(o.drops[0].dropCat, 'gun');
  assert.deepEqual(o.drops[0].dropAmmo, { mag: 30, reserve: 90 });
  assert.deepEqual(windowRows(await loadAnalysisStream(101)), [
    { steam_id: '765', round: 1, start_tick: 100, end_tick: 150 },
  ]);
});

test('a pending stream answers no analysis at all, and says so', async () => {
  fakeFetch({ analysis: { state: PENDING } }, DOC);
  const o = await loadAnalysisOverlay(102);
  assert.equal(o.pending, true);
  assert.equal(o.kills.size, 0);
  assert.deepEqual(o.drops, []);
});

test('a missing analysis block is pending, even with a stream on disk', async () => {
  fakeFetch({}, DOC);
  const o = await loadAnalysisOverlay(103);
  assert.equal(o.pending, true);
});

test('an absent stream is pending', async () => {
  fakeFetch({ analysis: { state: CURRENT } }, null);
  const o = await loadAnalysisOverlay(104);
  assert.equal(o.pending, true);
});

test('pending floors and windows are empty, never a guess', () => {
  assert.deepEqual(windowRows({ state: PENDING, doc: null }), []);
  assert.equal(floorDocument({ state: PENDING, doc: null }), null);
  assert.deepEqual(floorDocument({ state: CURRENT, doc: { floors: null } }), null);
});

test('mergeAnalysis puts a drop after the kill that shares its seq', async () => {
  fakeFetch({ analysis: { state: CURRENT } }, DOC);
  const o = await loadAnalysisOverlay(105);
  const merged = mergeAnalysis([{ kind: 'kill', seq: 7, id: 1 }], o);
  assert.deepEqual(
    merged.map((r) => r.kind),
    ['kill', 'weapon_drop'],
  );
  assert.equal(merged[0].countsAsKill, true);
});
