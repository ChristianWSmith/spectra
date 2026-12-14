// The ONE metric value-slot state machine (stored-metrics design §5).
// Pure: rows from the canonical read + the metric's compute state + the
// unit's sibling coverage → exactly what a value slot renders. Every
// surface (Match scoreboard cells, Reports appendix, PlayerProfile's
// career panel, Builder's preview) runs THIS function, so the
// precedence can never drift between views — and because the input is
// only {state, row, unitHasRows}, the presentation carries no stamp
// field of any kind: no version number can reach a render by
// construction (design §5's no-version pin).
//
// Precedence (design §5's five states, in order):
//   processing  the transient in-flight set covers (metric, unit) — in
//               lieu of EVERYTHING (never a stale number, never bare
//               no-data mid-flight)
//   failed      the last attempt failed and no fresh row exists (the
//               error text rides the state entry, never a stamp). Two
//               reasons arrive: a cancelled run, and — for a match-bound
//               unit of a match whose ANALYSIS FAILED — the reprocess
//               reason the Go state read reports (metriccompute.go
//               AnalysisFailedReason), which the read gate refuses for
//               good. Both render the same red dot; only the tooltip
//               names which.
//   fresh       a fresh row came back from the canonical read → the
//               value (title = formula + n)
//   no-data     the metric is fresh for this unit but has no row for
//               this subject — or nothing at all to compute over → the
//               yellow no-data dot
//   behind      no fresh rows for the unit and no failure recorded →
//               the chip in the read API's word; the UI shows the grey
//               pending dot when there is no row
//               (never computed, outdated-and-deleted and rules-behind
//               are deliberately indistinguishable)
//
// UI rule (owner ruling): no state draws a chip. A row present shows its value
// in any state; `processing` and `behind` without a row both show the GREY
// pending dot (a compute is running or owed); the yellow no-data dot is only
// for `no-data` (nothing to compute, e.g. an empty library); `failed` shows the
// RED dot. The read path (metricStateWord) keeps all five words.
//
// `unitHasRows` is the SIBLING coverage the design derives from the
// one read: for the match grain, rows the read returned for this match;
// for the career grain, rows in the bucket (the reads are per-unit, so
// both grains spell it as "rows for this metric > 0").

// The state vocabulary. These five are the DESIGN's display states
// (processing, failed, fresh, no-data, behind); the reads may also carry
// `disabled` (stored, never computed), which has its copy in STATE_TITLES
// below and, with no row, reads as no-data here. GetMetricComputeState on
// the Go side answers five words — failed, fresh, no-data, behind and
// disabled (metriccompute.go) — so `processing` is NOT one of them: it
// comes from the progress feed (spectra:metric-progress through
// liveMetricState), never from Go. This module is the display twin.
import * as S from './strings/index.js';

export const METRIC_STATES = ['processing', 'failed', 'fresh', 'no-data', 'behind'];

// Titles for the states whose copy the design fixes. 'failed' takes the
// engine's error text instead (metricStateTitle), 'fresh' takes the
// caller's formula + n. None of them ever carries a version number or
// a timestamp. Subject-neutral wording (lead ruling 2026-11-18): the
// no-data title renders in match- and team-subject cells too (the
// Reports appendix), so it names the metric's subject, never a player.
// The copy lives in the strings catalog (S.common.metricNoDataTitle, S.common.metricDisabled);
// the component read path (componentruntime/readstate.js) reads the disabled copy from there too.
const STATE_TITLES = {
  'no-data': S.common.metricNoDataTitle,
  disabled: S.common.metricDisabled,
};

// chipPrecedence is the five-state precedence as the component read API
// words it, chips included: processing and behind keep their chip here. It
// is the single source for metricStateWord (the read path's state word,
// which stays as it was) and for metricPresentation below (the UI's view,
// which drops those two chips).
function chipPrecedence(state, row, unitHasRows) {
  if (state === 'processing') return { kind: 'chip', state: 'processing' };
  if (state === 'failed') return { kind: 'chip', state: 'failed' };
  if (row) return valueOfRow(row);
  if (state === 'no-data' || unitHasRows) return { kind: 'nodata' };
  if (state === 'behind') return { kind: 'chip', state: 'behind' };
  return { kind: 'nodata' };
}

function valueOfRow(row) {
  const out = { kind: 'value', value: row.value };
  if (row.valueKey) out.valueKey = row.valueKey;
  return out;
}

// metricPresentation maps (state, the player's row, the unit's sibling
// coverage) onto what the slot renders:
//   {kind: 'value', value, n[, valueKey]}  the stored number; an
//                                        IDENTITY row also carries its
//                                        value_key (the winner's key —
//                                        §3.3, so the surface can
//                                        resolve it to a name)
//   {kind: 'nodata'}            the yellow no-data dot (no fabricated 0)
//   {kind: 'pending'}           processing or behind with no stored row: the
//                               grey dot (a compute is running or owed; never
//                               the yellow dot)
//   {kind: 'chip', state}       failed only: the red dot (the kind keeps its
//                               name from the read API's word)
// A value is shown whenever a row is present, whatever the state. Without a
// row, processing and behind both show the grey pending dot, never a chip
// (owner ruling: most metrics are partly recomputed most of the time, so those
// chips were noise). An unknown/absent state renders the yellow no-data dot —
// never a guessed chip and never a number.
export function metricPresentation(state, row, unitHasRows) {
  // behind without a row is the grey dot even when sibling rows exist (the
  // yellow dot is only for no-data).
  if (state === 'behind' && !row) return { kind: 'pending' };
  const p = chipPrecedence(state, row, unitHasRows);
  if (p.kind !== 'chip' || p.state === 'failed') return p;
  if (row) return valueOfRow(row);
  return { kind: 'pending' };
}

// metricStateWord is the five-state word the component read API serves
// (ComponentFrame's readapi): a chip's state, 'fresh' for a value, 'no-data'
// for the yellow no-data dot. It keeps processing and behind, so the read path is unchanged.
export function metricStateWord(state, row, unitHasRows) {
  const p = chipPrecedence(state, row, unitHasRows);
  if (p.kind === 'chip') return p.state;
  return p.kind === 'value' ? 'fresh' : 'no-data';
}

// metricStateTitle is the tooltip for a non-value presentation:
// failed → the compute error text (must never look like a value),
// otherwise the fixed copy above (empty for an unknown state).
export function metricStateTitle(state, error) {
  if (state === 'failed') return error || 'compute failed';
  return STATE_TITLES[state] || '';
}

// liveMetricState merges the two state SOURCES a view holds: the LIVE
// progress feed (spectra:metric-progress, emitted while a read computes
// the metric's units) wins over the GetMetricComputeState word when it
// does carry a run for this metric (design §5: processing in lieu of
// everything). stateMap is metricId → {state, error}.
export function liveMetricState(progressMap, stateMap, metricId) {
  if (progressMap && progressMap.has(metricId)) return 'processing';
  const entry = stateMap && stateMap.get(metricId);
  return (entry && entry.state) || '';
}

// metricProgressFrac is the honest units-settled/units-planned behind a
// processing chip's quantified bar (done/total from spectra:metric-progress);
// null when the feed carries no denominator for this metric yet — StatusChip
// then draws the indeterminate bar, never a fabricated percentage.
export function metricProgressFrac(progressMap, metricId) {
  const p = progressMap && progressMap.get(metricId);
  if (!p || !(p.total > 0)) return null;
  return p.done / p.total;
}

// metricProgressStage is the payload's phase (metrics.StageCompute, the
// only stage the read gate reports) for the chip's tooltip/pct suffix — the
// display layer translates it (StatusChip STAGE_LABELS), never this module.
export function metricProgressStage(progressMap, metricId) {
  const p = progressMap && progressMap.get(metricId);
  return (p && p.stage) || '';
}

// cellValue is one subject's stored value in a unit, or null unless the unit is fresh and holds it.
export function cellValue(u, key) {
  return u && u.state === 'fresh' && u.map.has(key) ? u.map.get(key) : null;
}
