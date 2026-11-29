// Display states for a value cell (DESIGN.md 7.3; rulings Q1, Q15, B13, A2).
//
// A value cell shows one of two things:
//   no data → "—" (DASH)   the input has no rows for this scope, or a zero
//                          denominator left the value NULL
//   a value → the formatted value, shown as computed
//
// Data-confidence marks (insufficient data, small-sample badges, hatched
// low-event zones) are not shown: the owner ruled them out of the frontend.

import { DASH } from './fmt.js';

/**
 * cellState classifies one value. Finite numbers are values, including zero
 * (zero is a real result here; B13 applies to fmtZeroDash only). Anything else
 * is no data.
 */
export function cellState({ value } = {}) {
  if (typeof value === 'number' && Number.isFinite(value)) return 'value';
  return 'no-data';
}

/**
 * cellText renders the mark for a state, or the formatted value. format is
 * applied only to a value state.
 */
export function cellText({ value, format = String } = {}) {
  return cellState({ value }) === 'value' ? format(value) : DASH;
}
