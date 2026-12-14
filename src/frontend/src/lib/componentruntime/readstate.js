// readstate.js — THE state-carrying return shape of the drainer-backed reads.
//
// Every read that goes through the drainer (match record reads, SQL, metric values) answers in one
// shape, the progressive vocabulary of lib/progressive.js:
//
//   { name, state, value, error, cause, done }
//   state  'pending'        in flight (or a metric read still processing; done waits for a later read)
//          'value'          resolved with a value
//          'nodata'         resolved with nothing: null, undefined or an empty list (SQL: no rows)
//          'failed'         rejected or reported failed; error is the message, cause the rejection
//          'not-applicable'  the read does not apply to this metric's key scope (notApplicableFor)
//   value  the resolved value (null unless 'value', or as it came for 'nodata')
//   error  the failure message ('' unless 'failed')
//   cause  the rejection itself ('failed' from a rejection) or null
//   done   a promise of this same slot, resolved once it settles to value, nodata, failed or
//          notapplicable. It never settles for an owner-gone refusal, which leaves the slot pending and quiet.
//
// The slot is updated in place. A slot settles once; a later word is ignored.
//
// Metric reads (metric()) return MetricRead, not raw values. wordOfMetricRead maps the state
// words: the five Go compute states (fresh, no-data, behind, failed, disabled — metriccompute.go),
// plus `processing`, which the progress feed supplies (never a Go word), plus `not-applicable`,
// which metric() decides for a cross-scope read:
//   fresh      -> value (the bound player's value, else the unit's rows; an empty payload is nodata)
//   no-data    -> nodata
//   behind     -> pending  (owner ruling: a behind metric with no stored row shows the grey pending dot, as processing does)
//   processing -> pending  (the slot waits; done does not settle)
//   failed     -> failed   (error = read.error: a cancelled run's reason, or — for a match-bound
//                          unit of a match whose analysis failed — the reprocess reason the Go state
//                          read reports, metriccompute.go AnalysisFailedReason)
//   disabled   -> failed   (error = the metric-disabled copy: stored, never computed)
//   not-applicable -> not-applicable (a cross-scope read; metric() decides it by notApplicableFor, no error)
// Raw resolved values (the record reads, the SQL reads) map by the nodata rule: null, undefined or [] is
// nodata, anything else is value. A SQL read's value is the QueryRead; its nodata rule is "no rows".
// A read whose value is not the rows themselves carries its own rule in stateOf's opts: getKillTags
// answers the [rows, behind] tuple and is judged on its rows (readapi.js tupleNodata).
//
// The edge adapter that answers in this shape is spectra.stateful (readapi.js); the raw reads beside it
// keep their own return values.

import { isOwnerGone } from './owner.js';
import * as S from '../strings/index.js';

export const SLOT_STATES = Object.freeze(['pending', 'value', 'nodata', 'failed', 'not-applicable']);

// The nodata rule of a raw read: no value at all, or an empty list.
export const hasNoRecord = (v) => v == null || (Array.isArray(v) && v.length === 0);

// A SQL read has no data when it has no rows.
export const noRows = (q) => q == null || q.rows == null || q.rows.length === 0;

const defaultErrText = (e) => (e && e.message) || String(e);

// valueWord is the word of a resolved raw value.
export function valueWord(v, isNoData = hasNoRecord) {
  return { state: isNoData(v) ? 'nodata' : 'value', value: v, error: '', cause: null };
}

// failedWord is the word of a rejection. An owner-gone refusal is a quiet cancel: null, no word (the slot stays pending).
export function failedWord(e, errText = defaultErrText) {
  if (isOwnerGone(e)) return null;
  return { state: 'failed', value: null, error: errText(e), cause: e };
}

// wordOfMetricRead maps one MetricRead to its word (the table in the header comment). An unknown state
// word is a failure, so a new Go-side word is never drawn as data.
export function wordOfMetricRead(read) {
  const state = read ? read.state : undefined;
  switch (state) {
    case 'fresh': {
      const payload = read.value != null ? read.value : read.rows;
      return valueWord(payload);
    }
    case 'no-data':
      return { state: 'nodata', value: null, error: '', cause: null };
    case 'behind':
    case 'processing':
      return { state: 'pending', value: null, error: '', cause: null };
    case 'not-applicable':
      return { state: 'not-applicable', value: null, error: '', cause: null };
    case 'failed':
      return { state: 'failed', value: null, error: (read && read.error) || '', cause: null };
    case 'disabled':
      // Not computed because the metric is off: it reads as a failure (the red
      // dot), and the error text says why.
      return { state: 'failed', value: null, error: S.common.metricDisabled, cause: null };
    default:
      return { state: 'failed', value: null, error: `unknown metric state: ${String(state)}`, cause: null };
  }
}

// open makes one pending slot and the put that settles it once.
function open(name) {
  let resolveDone;
  const slot = { name, state: 'pending', value: null, error: '', cause: null, done: null };
  slot.done = new Promise((resolve) => (resolveDone = resolve));
  const put = (word) => {
    if (!word || word.state === 'pending' || slot.state !== 'pending') return;
    slot.state = word.state;
    slot.value = word.value === undefined ? null : word.value;
    slot.error = word.error || '';
    slot.cause = word.cause ?? null;
    resolveDone(slot);
  };
  return { slot, put };
}

const isThenable = (x) => x != null && typeof x.then === 'function';

/**
 * stateOf(source, opts) is the slot of one read. source is a promise (the slot is pending until it
 * settles) or a resolved value (the slot settles at once).
 *
 * opts: name (the read's name); nodata(value) (default hasNoRecord); word(value) (overrides the
 * raw mapping, e.g. wordOfMetricRead for a MetricRead source). A rejection maps through failedWord.
 *
 * @param {any} source
 * @param {{name?: string, nodata?: (v: any) => boolean, word?: (v: any) => object}} [opts]
 * @returns {{name: string, state: string, value: any, error: string, cause: any, done: Promise<any>}}
 */
export function stateOf(source, { name = '', nodata = hasNoRecord, word } = {}) {
  const { slot, put } = open(name);
  const toWord = word || ((v) => valueWord(v, nodata));
  if (isThenable(source)) {
    source.then((v) => put(toWord(v)), (e) => put(failedWord(e)));
  } else {
    put(toWord(source));
  }
  return slot;
}

/**
 * notApplicableFor(readScope, metricScope, name?) is a notapplicable slot when a read's scope does not
 * match the metric's key scope (a player read of a match-keyed metric, or a match read of a player-keyed
 * metric). It returns null when the scopes match or either scope is not 'match' or 'player': the read
 * may then go ahead. Pure: no backend call. The Go call is not changed; a caller opts in.
 *
 * @param {'match'|'player'} readScope
 * @param {'match'|'player'} metricScope
 * @param {string} [name]
 * @returns {{name: string, state: 'not-applicable', value: null, error: string, cause: null, done: Promise<any>} | null}
 */
export function notApplicableFor(readScope, metricScope, name = '') {
  const known = (s) => s === 'match' || s === 'player' || s === 'map';
  if (!known(readScope) || !known(metricScope) || readScope === metricScope) return null;
  const slot = { name, state: 'not-applicable', value: null, error: '', cause: null, done: null };
  slot.done = Promise.resolve(slot);
  return slot;
}
