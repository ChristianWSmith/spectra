// slotstate.js — the one place a Slot's read becomes what it shows. A read is either a MetricRead
// (componentruntime/readapi.js, from spectra.metric) or a progressive slot (lib/progressive.js); both
// are normalized here, so Slot.svelte only draws the result.
//
//   {kind: 'pending'}          a read still in flight (or not arrived): the PendingDot
//   {kind: 'value', text}      the stored value, formatted
//   {kind: 'fallback', text}   no data, or behind with nothing stored: the dash
//   {kind: 'error', text}      the read failed: its error text (or the failed override)
//   {kind: 'empty'}            the read's owner has gone: nothing is drawn
import { DASH } from '../fmt.js';
import { OWNER_GONE_MESSAGE, isOwnerGone } from '../componentruntime/owner.js';

// ownerGone: a MetricRead's error is the text of the owner-gone refusal (metricreads.js readEach turns
// every rejection into a failed read carrying errText(e), which is that refusal's message), so the
// exact message is the signal. A progressive slot keeps the typed refusal as its cause.
function ownerGone(read) {
  if (read.state === 'failed' && read.error === OWNER_GONE_MESSAGE) return true;
  return read.cause != null && isOwnerGone(read.cause);
}

export function slotState(read, { format = String, fallback = DASH, failed = null } = {}) {
  if (read === undefined || read === null) return { kind: 'pending' };
  if (ownerGone(read)) return { kind: 'empty' };
  switch (read.state) {
    case 'pending':
    case 'processing':
      return { kind: 'pending' };
    case 'fresh':
    case 'value':
      // A fresh row with no value (a whole-unit read, not bound to one subject) has no value to show.
      return read.value == null ? { kind: 'fallback', text: fallback } : { kind: 'value', text: format(read.value) };
    case 'failed':
      return { kind: 'error', text: failed != null ? failed : read.error };
    default:
      // no-data, nodata, behind, and any state word the read does not name: the dash, never a value.
      return { kind: 'fallback', text: fallback };
  }
}
