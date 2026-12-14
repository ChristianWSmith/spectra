// State-machine unit tests for the metric value slots (stored-metrics
// design §5): pure `state + row + unit coverage → presentation`,
// pinned to the design's precedence (processing → failed → fresh row →
// no-data → behind), to the presentation's EXACT key set (a stamp
// field cannot sneak into a render — the no-version pin at the shape
// level), and to the state/progress helpers every view shares.
// Run: node --test src/lib/metricstate.test.js   (from frontend/)
import test from 'node:test';
import assert from 'node:assert/strict';

import {
  METRIC_STATES,
  metricPresentation,
  metricStateWord,
  metricStateTitle,
  liveMetricState,
  metricProgressFrac,
  metricProgressStage,
} from './metricstate.js';

const ROW = { steamId: '76561198000000001', value: 4.25 };

test('the vocabulary is exactly the five design states', () => {
  assert.deepEqual(METRIC_STATES, ['processing', 'failed', 'fresh', 'no-data', 'behind']);
});

// --- Precedence (design §5's table, in order) -------------------------------

test('processing draws no chip: a row shows its value, no row shows the grey pending dot', () => {
  // Owner ruling (lazy metrics): most metrics are partly recomputed most of
  // the time, so the processing chip was noise. A row present shows its
  // value; without one, the GREY pending dot (a compute is running), never
  // the yellow no-data dot.
  assert.deepEqual(metricPresentation('processing', ROW, true), {
    kind: 'value',
    value: 4.25,
  });
  assert.deepEqual(metricPresentation('processing', null, false), { kind: 'pending' });
  assert.deepEqual(metricPresentation('processing', null, true), { kind: 'pending' });
});

test('the calculating-state presentation: processing + no row is pending, behind + no row is pending, fresh + value is value, failed is failed', () => {
  assert.deepEqual(metricPresentation('processing', null, false), { kind: 'pending' });
  assert.deepEqual(metricPresentation('behind', null, false), { kind: 'pending' });
  assert.deepEqual(metricPresentation('fresh', ROW, true), { kind: 'value', value: 4.25 });
  assert.deepEqual(metricPresentation('failed', null, false), { kind: 'chip', state: 'failed' });
});

test('failed wins over a row (no fresh row exists on a failure, but never a number)', () => {
  assert.deepEqual(metricPresentation('failed', null, true), { kind: 'chip', state: 'failed' });
  // A row can coexist only via a stale generation the read would never
  // serve; the state still takes precedence.
  assert.deepEqual(metricPresentation('failed', ROW, true), { kind: 'chip', state: 'failed' });
});

// The failed-match refusal (owner ruling): a match-bound unit of a match whose analysis failed
// reports `failed` with the reprocess reason instead of the pending word every other refusal
// keeps (metriccompute.go AnalysisFailedReason). The reason rides the state entry's error, so it
// renders wherever a failure's text already renders — the tooltip — and never a new UI.
const FAILED_MATCH_REASON = 'analysis failed — reprocess this match';

test('a failed-analysis unit renders the failed chip with the reprocess reason', () => {
  assert.deepEqual(metricPresentation('failed', null, false), { kind: 'chip', state: 'failed' });
  assert.equal(metricStateWord('failed', null, false), 'failed');
  assert.equal(metricStateTitle('failed', FAILED_MATCH_REASON), FAILED_MATCH_REASON);
  // Tier-1 copy: short, domain wording, and digit-free like every state title
  // (no version can reach a tooltip).
  assert.ok(FAILED_MATCH_REASON.length <= 70, 'tier-1 length');
  assert.ok(!/\d/.test(FAILED_MATCH_REASON), `state title carries a digit: ${FAILED_MATCH_REASON}`);
  // The refusals it replaces keep their words: behind is the grey pending
  // dot, no-data the yellow dot.
  assert.deepEqual(metricPresentation('behind', null, false), { kind: 'pending' });
  assert.deepEqual(metricPresentation('no-data', null, false), { kind: 'nodata' });
});

test('fresh renders the VALUE and nothing else (no sample size)', () => {
  assert.deepEqual(metricPresentation('fresh', ROW, true), {
    kind: 'value',
    value: 4.25,
  });
  // A value-kind presentation never carries a state word or a stamp.
  assert.deepEqual(Object.keys(metricPresentation('fresh', ROW, true)).sort(), [
    'kind',
    'value',
  ]);
});

test('no-data renders the dash — never a fabricated 0', () => {
  // Metric fresh for the unit, no row for THIS player → '—'.
  assert.deepEqual(metricPresentation('fresh', null, true), { kind: 'nodata' });
  // The empty-library state is also a dash (nothing to compute over).
  assert.deepEqual(metricPresentation('no-data', null, false), { kind: 'nodata' });
  // Behind with no rows is NOT no-data in the read API's word, but the UI
  // shows the grey pending dot for it (no behind chip).
  assert.deepEqual(metricPresentation('behind', null, false), { kind: 'pending' });
});

test('behind draws no chip: a row shows its value, no row shows the grey pending dot', () => {
  // Owner ruling: the behind chip was noise, and behind with no row is the grey pending dot.
  assert.deepEqual(metricPresentation('behind', null, false), { kind: 'pending' });
  assert.deepEqual(metricPresentation('behind', null, true), { kind: 'pending' });
  assert.deepEqual(metricPresentation('behind', ROW, true), { kind: 'value', value: 4.25 });
});

test('metricStateWord keeps the five-word read path (processing and behind are still words)', () => {
  // The component read API's state word is unchanged by the UI rule above.
  assert.equal(metricStateWord('processing', null, false), 'processing');
  assert.equal(metricStateWord('processing', ROW, true), 'processing');
  assert.equal(metricStateWord('behind', null, false), 'behind');
  assert.equal(metricStateWord('behind', null, true), 'no-data');
  assert.equal(metricStateWord('behind', ROW, true), 'fresh');
  assert.equal(metricStateWord('failed', null, true), 'failed');
  assert.equal(metricStateWord('fresh', ROW, true), 'fresh');
  assert.equal(metricStateWord('fresh', null, true), 'no-data');
});

test('an unknown/absent state renders the neutral dash — never a guessed chip', () => {
  assert.deepEqual(metricPresentation('', null, false), { kind: 'nodata' });
  assert.deepEqual(metricPresentation('wat', null, false), { kind: 'nodata' });
});

// --- Shape: no stamp can reach a render ------------------------------------

test('every presentation carries EXACTLY its documented keys (no stamp field)', () => {
  const shapes = [
    metricPresentation('processing', null, false),
    metricPresentation('failed', null, false),
    metricPresentation('fresh', ROW, true),
    metricPresentation('fresh', null, true),
    metricPresentation('behind', null, false),
    metricPresentation('behind', ROW, true),
    metricPresentation('', null, false),
  ];
  for (const pres of shapes) {
    const keys = Object.keys(pres).sort();
    const allowed =
      pres.kind === 'value'
        ? pres.valueKey
          ? ['kind', 'value', 'valueKey']
          : ['kind', 'value']
        : pres.kind === 'chip'
          ? ['kind', 'state']
          : ['kind'];
    assert.deepEqual(keys, allowed, `unexpected keys on ${JSON.stringify(pres)}`);
    for (const k of keys) {
      assert.ok(
        !/version|stamp|computed/i.test(k),
        `presentation key ${k} looks like an internal stamp`,
      );
    }
  }
});

// --- Identity rows (metrics expansion §3.3) --------------------------------

test('fresh renders an IDENTITY row with its value_key — fresh = identity present', () => {
  const ident = { valueKey: '76561198000000008', value: 16 };
  assert.deepEqual(metricPresentation('fresh', ident, true), {
    kind: 'value',
    value: 16,
    valueKey: '76561198000000008',
  });
  // A numeric row never grows the key slot (the shape pin above stays
  // exact for it).
  assert.deepEqual(Object.keys(metricPresentation('fresh', ROW, true)).sort(), ['kind', 'value']);
});

test('the EMPTY POOL is the dash — fresh with no identity row → nodata, never a fabricated winner', () => {
  // An argmax pool with no rows stores no row (the engine's side is
  // pinned in internal/metrics' empty-pool test); the slot's side of
  // the contract is this: fresh + no row renders the dash.
  assert.deepEqual(metricPresentation('fresh', null, false), { kind: 'nodata' });
  assert.deepEqual(metricPresentation('fresh', null, true), { kind: 'nodata' });
});

test('state titles never carry a digit — no version number is expressible', () => {
  // Design §5: no chip, tooltip, header or title ever contains a
  // version number or a computed-at timestamp. The fixed copy is
  // digit-free by construction; 'fresh' has NO fixed title (the caller
  // builds the formula title itself), and the failed title is
  // the engine's error text (checked separately at the DOM level for
  // version-shaped leaks).
  for (const state of ['failed', 'no-data']) {
    const title = metricStateTitle(state, state === 'failed' ? 'boom: reference missing' : '');
    assert.ok(title.length > 0, `${state} has a title`);
    assert.ok(!/\d/.test(title), `${state} title carries a digit: ${JSON.stringify(title)}`);
  }
  assert.equal(metricStateTitle('fresh', ''), '', 'fresh titles are the caller’s formula');
  // failed → the error text verbatim (its tooltip IS the failure).
  assert.equal(metricStateTitle('failed', 'upstream vanished'), 'upstream vanished');
  // An absent error still yields honest copy, never 'undefined'.
  assert.equal(metricStateTitle('failed', ''), 'compute failed');
  // Unknown state → no title (the caller renders the plain dash).
  assert.equal(metricStateTitle('', ''), '');
});

test('the no-data title is subject-neutral — it renders in match and team cells too', () => {
  // Lead ruling 2026-11-18: the no-data copy is not player-specific.
  // The Reports appendix and the Builder render this title for
  // match-subject and team-subject metrics as well, so the wording
  // names no player (and stays tier-1 common-location copy).
  const title = metricStateTitle('no-data', '');
  assert.equal(title, 'no data for this subject');
  assert.ok(!/player/i.test(title), `subject-specific wording: ${JSON.stringify(title)}`);
});

// --- The two state sources (live feed vs refetched word) --------------------

test('liveMetricState: the progress feed wins over the refetched word', () => {
  const progress = new Map([[7, { metricId: 7, stage: 'compute', done: 2, total: 5 }]]);
  const states = new Map([[7, { metricId: 7, state: 'behind' }]]);
  assert.equal(liveMetricState(progress, states, 7), 'processing');
  assert.equal(liveMetricState(progress, states, 8), '', 'a metric with no state is unknown');
  assert.equal(liveMetricState(new Map(), states, 7), 'behind');
  assert.equal(liveMetricState(null, null, 7), '', 'no sources → unknown, never a guess');
});

test('metricProgressFrac is honest k/N (null without a denominator)', () => {
  const progress = new Map([
    [7, { metricId: 7, stage: 'compute', done: 3, total: 7 }],
    [8, { metricId: 8, stage: 'remove', done: 0, total: 0 }],
  ]);
  assert.equal(metricProgressFrac(progress, 7), 3 / 7);
  assert.equal(metricProgressFrac(progress, 8), null, '0/0 has no denominator — never NaN');
  assert.equal(metricProgressFrac(progress, 9), null, 'absent feed entry → null');
  assert.equal(metricProgressFrac(null, 7), null);
  assert.equal(metricProgressStage(progress, 7), 'compute');
  assert.equal(metricProgressStage(progress, 9), '');
});
