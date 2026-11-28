// Display states for a value cell (DESIGN.md 7.3; rulings Q1, Q15, B13, A2).
//
// The three marks a value cell can show:
//   no data            → "—" (DASH)   the input has no rows for this scope
//   insufficient data  → "~"          a minimum-sample gate in the metric's SQL
//                                     returned NULL (Q1)
//   a value            → the formatted value
//
// The metric returns NULL for both "no data" and "insufficient data" (A2 forbids
// companion count metrics), so the engine must say which one it was. That input
// is `insufficient`, supplied by the caller. Until the engine supplies it (open
// item Q20 in IMPLEMENTATION.md), callers pass insufficient: false and a NULL
// shows the dash.

import { DASH } from './fmt.js';

export const INSUFFICIENT = '~';

/**
 * cellState classifies one value. Finite numbers are values, including zero
 * (zero is a real result here; B13 applies to fmtZeroDash only). Anything else
 * is either insufficient data (when the engine says so) or no data.
 */
export function cellState({ value, insufficient = false } = {}) {
  if (typeof value === 'number' && Number.isFinite(value)) return 'value';
  return insufficient ? 'insufficient' : 'no-data';
}

/**
 * cellText renders the mark for a state, or the formatted value. format is
 * applied only to a value state.
 */
export function cellText({ value, insufficient = false, format = String } = {}) {
  switch (cellState({ value, insufficient })) {
    case 'value':
      return format(value);
    case 'insufficient':
      return INSUFFICIENT;
    default:
      return DASH;
  }
}

/**
 * smallSample is the 7.3 "small sample" badge range: a denominator from 3 to 9.
 * Below 3 the value is hidden (insufficient, Q1); from 10 it is a full sample.
 */
export function smallSample(denominator) {
  return Number.isFinite(denominator) && denominator >= 3 && denominator < 10;
}

/**
 * hatchedZone is the 7.3 zone state: fewer than five events, drawn hatched with
 * no colour and the count shown.
 */
export function hatchedZone(eventCount) {
  return Number.isFinite(eventCount) && eventCount < 5;
}
