// Parity for the full renderer input set. The live view and the export are built
// from the same view bag (Replay.svelte rendererView): the live push composes it
// with no overrides (composeRendererInputs), the export composes it with the
// declared override set (exportHost.js exportSceneOverrides). This test fails on
// any difference between the two that is not a declared override key, and it
// asserts that each override value is the export's current value.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';

const stub = (name) => new URL(`../../../test/stubs/${name}`, import.meta.url).href;
registerHooks({
  resolve(specifier, context, nextResolve) {
    if (specifier === '@wailsio/runtime') return { url: stub('wails-runtime.mjs'), shortCircuit: true };
    if (specifier.includes('bindings/github.com')) return { url: stub('bindings.mjs'), shortCircuit: true };
    return nextResolve(specifier, context);
  },
});

const { exportSceneInputs, exportSceneOverrides, EXPORT_OVERRIDE_KEYS } = await import('./exportHost.js');
const { composeRendererInputs } = await import('./composer.js');
const { defaultExportSettings } = await import('./exportSettings.js');
const { EXPORT_CARD_COLUMN_INSET } = await import('./exportCards.js');
const { rangesForPlayer } = await import('./encounterwindows.js');
const { radarShowsSlot } = await import('./teamhide.js');

// The declared override set. The test asserts it is exactly EXPORT_OVERRIDE_KEYS.
const DECLARED = [
  'skipFreeze',
  'sideInsets',
  'teamHiddenOf',
  'cameraMode',
  'dropLayers',
  'overlayLayers',
  'trails',
  'overlaysVisible',
  'cardState',
];
// Which override produces each composed key (radarPresence is built from the
// hide source teamHiddenOf).
const SOURCE = { radarPresence: 'teamHiddenOf', teamTintOf: 'teamHiddenOf' };
const sourceOf = (key) => SOURCE[key] ?? key;

// One live-like view bag. Live values are chosen to differ from the export's on
// every override, so each override is exercised.
const rounds = [{ number: 1, start_tick: 0, end_tick: 1000 }];
const players = [0, 1, 2, 3, 4, 5].map((i) => ({ steamId: 200 + i, name: `p${i}` }));
const cardGroups = { left: [0, 1, 2], right: [3, 4, 5] };
const enemyVis = [{ steam_id: '200', round: 1, start_tick: 100, end_tick: 300 }];
const connected = (slot, tick) => !(slot === 4 && tick >= 500);
const enemyRanges = (slot) => {
  const sid = players[slot] ? String(players[slot].steamId) : '';
  return sid ? rangesForPlayer(enemyVis, sid, 1) : [];
};
const liveHidden = { left: true, right: false };
const view = {
  rounds,
  skipFreeze: true,
  pack: 'pack',
  radarImg: 'radar',
  packTf: 'tf',
  layerImgs: 'layers',
  doorGeom: 'doors',
  elevation: 'elev',
  world: 'world',
  decoyPlan: () => 'decoy',
  blindRows: 'blinds',
  chatLines: 'chat',
  iconObj: 'icons',
  playerColors: 'colors',
  speakIdx: { idx: 1 },
  speakingFor: (slot, tick) => slot === 0 && tick >= 50,
  sideInsets: () => [7, 9],
  teamHiddenOf: (slot) => !!(cardGroups.left.includes(slot) && liveHidden.left),
  playerConnected: connected,
  enemyRanges,
  opponentDead: () => false,
  stateIndex: 'state',
  sideIndex: 'side',
  bullets: () => ['bullet'],
  cameraMode: 'free',
  dropLayers: { guns: true, util: true, kits: true },
  overlayLayers: { hud: true, feed: true, chat: true },
  trails: true,
  overlaysVisible: false,
  cardState: {
    voiceMutedAll: true,
    teamMuted: { left: true, right: false },
    voiceMute: { 200: true },
    volumes: { 200: 50 },
    followSlot: 2,
  },
  cardGroups,
  cardTeamNames: { left: 'A', right: 'B' },
  analysisStats: null,
  hudFor: () => null,
  cardIcons: null,
};

// The export's settings differ from the live view on every override.
function exportSettings() {
  const s = defaultExportSettings({ rounds, players });
  return {
    ...s,
    skipFreeze: false,
    playerCards: true,
    camera: { mode: 'follow', followSlot: 1 },
    muted: { ...s.muted, voice: false },
    overlays: { ...s.overlays, score: false, feed: false, chat: false, trails: false, drops: { guns: false, util: false, kits: false } },
    visibility: { teams: { ct: true, t: false } },
  };
}

const SLOTS = [0, 1, 2, 3, 4, 5, 6];
const TICKS = Array.from({ length: 41 }, (_, i) => i * 25);

// Values compare by sampling: a function is compared by its outputs over the
// slot/tick grid (or once, for a thunk with no arguments).
function sampleOf(v) {
  if (typeof v !== 'function') return v;
  if (v.length === 0) return v();
  const out = [];
  for (const slot of SLOTS) for (const tick of TICKS) out.push(v(slot, tick));
  return out;
}

test('the declared override set is exactly the export override keys', () => {
  assert.deepEqual([...EXPORT_OVERRIDE_KEYS].sort(), [...DECLARED].sort());
  assert.deepEqual(Object.keys(exportSceneOverrides(exportSettings(), view)).sort(), [...DECLARED].sort());
});

test('live and export inputs differ only in declared override keys', () => {
  const live = composeRendererInputs(view, {});
  const exp = exportSceneInputs(exportSettings(), view);
  const keys = [...new Set([...Object.keys(live), ...Object.keys(exp)])].sort();
  const differing = [];
  for (const k of keys) {
    const a = sampleOf(live[k]);
    const b = sampleOf(exp[k]);
    if (JSON.stringify(a) !== JSON.stringify(b)) differing.push(k);
  }
  const undeclared = differing.filter((k) => !DECLARED.includes(sourceOf(k)));
  assert.deepEqual(undeclared, [], `undeclared live/export differences: ${undeclared.join(', ')}`);
  // With every override exercised, each declared override shows up as a
  // difference (none is dead), and nothing else does.
  assert.deepEqual(
    [...new Set(differing.map(sourceOf))].sort(),
    [...DECLARED].sort(),
    'every declared override must produce a difference here, and only those',
  );
});

test('the override values are the export values (today\'s behaviour)', () => {
  const s = exportSettings();
  const exp = exportSceneInputs(s, view);
  assert.equal(exp.skipFreeze, false, 'skipFreeze from settings');
  assert.equal(exp.speaking(0, 60), true, 'export speaking glow reads the same speakingFor as live');
  assert.equal(exp.speaking(1, 60), false, 'export speaking: a silent slot is not talking');
  assert.deepEqual(exp.sideInsets(), [EXPORT_CARD_COLUMN_INSET, EXPORT_CARD_COLUMN_INSET], 'card band when playerCards is on');
  assert.equal(exp.cameraMode, 'smart', 'the export always renders the smart camera');
  assert.equal(exp.overlaysVisible, true, 'the export overlays are always visible (per-layer flags decide)');
  assert.equal(exp.trails, false, 'trails from settings');
  assert.deepEqual(exp.overlayLayers, { hud: false, feed: false, chat: false });
  assert.deepEqual(exp.dropLayers, { guns: false, util: false, kits: false }, 'drop layers from settings (default off)');
  assert.deepEqual(exp.cardState, {
    voiceMutedAll: false,
    teamMuted: {},
    voiceMute: {},
    volumes: {},
    followSlot: 1,
  }, 'card state: no team or player mutes or volumes; voice mute and follow from settings');
  // The export's radar gate: a settings-hidden team (t) follows the rule, the
  // live hide (left) is not inherited.
  for (const slot of SLOTS) {
    for (const tick of TICKS) {
      const hidden = slot >= 3 && slot <= 5;
      const want = connected(slot, tick) && (!hidden || radarShowsSlot(true, enemyRanges(slot, tick), tick, false));
      assert.equal(exp.radarPresence(slot, tick), want, `export radar gate, slot ${slot} tick ${tick}`);
    }
  }
});

test('the team tint: hidden team red, shown team player colour, only while a team is hidden', () => {
  const live = composeRendererInputs(view, {});
  const exp = exportSceneInputs(exportSettings(), view);
  // live hides the left column (slots 0-2); the export hides the t column (slots 3-5).
  assert.equal(live.teamTintOf(0, 60), 'hidden');
  assert.equal(live.teamTintOf(3, 60), 'shown');
  assert.equal(live.teamTintOf(6, 60), null, 'a slot in neither column has no tint');
  assert.equal(exp.teamTintOf(3, 60), 'hidden');
  assert.equal(exp.teamTintOf(0, 60), 'shown');
  const none = composeRendererInputs({ ...view, teamHiddenOf: () => false }, {});
  for (const slot of SLOTS) assert.equal(none.teamTintOf(slot, 60), null, `no hidden team: slot ${slot} keeps its side colour`);
});

test('the live composition uses the view values with no overrides', () => {
  const live = composeRendererInputs(view, {});
  assert.equal(live.skipFreeze, true);
  assert.equal(live.cameraMode, 'free');
  assert.equal(live.speaking(0, 60), true, 'live speaking glow reads speakingFor');
  assert.deepEqual(live.sideInsets(), [7, 9]);
  assert.deepEqual(live.cardState, view.cardState);
  assert.equal(live.radarPresence(0, 150), true, 'live: left hidden, slot 0 in sight at tick 150');
  assert.equal(live.radarPresence(0, 50), false, 'live: left hidden, slot 0 out of sight at tick 50');
  assert.equal(live.radarPresence(1, 50), false, 'live: left hidden, slot 1 has no sight');
});

test('the question-mark ranges input reads the view’s enemy ranges, live and export alike', () => {
  // enemyRangesOf is not an override: the live view and the export both read the same
  // view.enemyRanges, so the marks are the same in the live replay and the render export.
  const live = composeRendererInputs(view, {});
  const exp = exportSceneInputs(exportSettings(), view);
  for (const slot of SLOTS) {
    for (const tick of TICKS) {
      assert.deepEqual(live.enemyRangesOf(slot, tick), enemyRanges(slot, tick), `live slot ${slot} tick ${tick}`);
      assert.deepEqual(exp.enemyRangesOf(slot, tick), enemyRanges(slot, tick), `export slot ${slot} tick ${tick}`);
    }
  }
});

test('the reveal input is the view’s opponent-dead thunk, live and export alike (not an override)', () => {
  // opponentDeadOf gates the question marks during a reveal. It is the same view thunk the radar gate
  // reads (radarShowsSlot's opponentDead), so the mark and the radar dot reveal on the same ticks.
  const revealView = { ...view, opponentDead: (slot, tick) => slot === 0 && tick >= 150 };
  const live = composeRendererInputs(revealView, {});
  const exp = exportSceneInputs(exportSettings(), revealView);
  for (const slot of SLOTS) {
    for (const tick of TICKS) {
      const want = revealView.opponentDead(slot, tick);
      assert.equal(live.opponentDeadOf(slot, tick), want, `live reveal slot ${slot} tick ${tick}`);
      assert.equal(exp.opponentDeadOf(slot, tick), want, `export reveal slot ${slot} tick ${tick}`);
    }
  }
});
