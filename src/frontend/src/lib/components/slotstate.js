// slotstate.js — the one place a Slot's read becomes what it shows. A read is either a MetricRead
// (componentruntime/readapi.js, from spectra.metric) or a progressive slot (lib/progressive.js); both
// are normalized here, so Slot.svelte only draws the result.
//
//   {kind: 'pending'}          a read still in flight (or not arrived), or behind with nothing stored:
//                              the blue PendingDot
//   {kind: 'value', text}      the stored value, formatted: no dot
//   {kind: 'fallback', text}   no data: a yellow no-data dot.
//                              text is null unless the caller asked for text (the fallback option);
//                              then the text is drawn instead of the dot
//   {kind: 'error', text}      the read failed: a red failed dot (text is the read's error, or the
//                              failed override; Slot does not draw it)
//   {kind: 'na'}               not applicable: a read across scopes (a player read of a match metric,
//                              or the reverse). Not an error: a red dot with the not-applicable label
//   {kind: 'empty'}            the read's owner has gone: nothing is drawn
import { OWNER_GONE_MESSAGE, isOwnerGone } from '../componentruntime/owner.js';

// ownerGone: a MetricRead's error is the text of the owner-gone refusal (metricreads.js readEach turns
// every rejection into a failed read carrying errText(e), which is that refusal's message), so the
// exact message is the signal. A progressive slot keeps the typed refusal as its cause.
function ownerGone(read) {
  if (read.state === 'failed' && read.error === OWNER_GONE_MESSAGE) return true;
  return read.cause != null && isOwnerGone(read.cause);
}

export function slotState(read, { format = String, fallback = null, failed = null } = {}) {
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
    case 'not-applicable':
      return { kind: 'na' };
    case 'behind':
      // behind with nothing stored is pending, not no data (owner ruling; readstate.js maps it the same way).
      return { kind: 'pending' };
    default:
      // no-data, nodata, and any state word the read does not name: no data, never a value.
      return { kind: 'fallback', text: fallback };
  }
}
