// progressive.js — the one way a view draws data that arrives in pieces.
//
// A slot is one named read (a spectra.metric call, a service getter, a query). Every view draws at once and
// each slot fills in as it settles:
//   'pending'  the read is in flight (or waiting on its parent)
//   'value'    the read resolved with a value
//   'nodata'   the read resolved, and the value is the honest "nothing here" (nodata(value) is true)
//   'failed'   the read rejected; the error is a value, never a throw
//
// Dependencies are declared: a slot given `after: parent` starts its fetch only when the parent is 'value',
// and passes the parent's value to fetch. When the parent fails, the child fails with the same error and its
// fetch never runs; when the parent has no data, the child has none. Unrelated slots are never blocked.
//
// Currency: every apply, fail and nodata callback is gated by the set's isCurrent (lib/current.js). A result
// that arrives after the view's inputs changed is dropped, so a stale read never writes over a newer one.
//
//   const reads = progressive({ isCurrent, errText });
//   const match = reads.add('match', () => getMatch(id), { apply: (m) => (matchRow = m) });
//   reads.add('summary', () => getMatchSummary(id), { after: match, apply: (s) => (summary = s) });
//   reads.each(names, (n) => n, (n) => spectra.metric(n), { apply: (read, slot) => ... });
//
// Callers keep their own $state: apply writes it (assign a new Map or value so Svelte sees the change).
//
// onSettle(slot) is the one hook that sees EVERY terminal transition, whatever the path: a value, a nodata
// value, a failure, and a child that settles without a fetch (its parent had no value or failed). apply and
// fail are per-slot and not called on every path (a failed slot with no fail handler, or a child settled
// by its parent's failure, never reaches apply), so a gate that must re-check after any settle (Replay's
// engine start) hangs off onSettle, not off apply. It runs after the slot's own callbacks and its children
// have been launched or settled, and only while isCurrent() holds.

import { isOwnerGone } from './componentruntime/owner.js';

// The message of a rejected read: the same text the services show (errText), or the error's message.
const defaultErrText = (e) => (e && e.message) || String(e);

// progressive(options) makes a slot set. isCurrent says whether a result still matters (default: always);
// errText turns a rejection into the failed slot's error string.
export function progressive({ isCurrent = () => true, errText = defaultErrText, onSettle = null } = {}) {
  const slots = new Map();

  // start runs a slot's fetch with the parent's value (when it has one) and settles the slot. Failure is a
  // value: a throw from fetch, or a rejection, becomes the failed state.
  function start(slot, fetch, args) {
    let promise;
    try {
      promise = Promise.resolve(fetch(...args));
    } catch (e) {
      promise = Promise.reject(e);
    }
    promise.then(
      (value) => settle(slot, value),
      (e) => fail(slot, e),
    );
  }

  function settle(slot, value) {
    if (!isCurrent()) return;
    slot.value = value;
    slot.error = '';
    slot.cause = null;
    slot.state = slot.nodata(value) ? 'nodata' : 'value';
    slot.apply?.(value, slot);
    launchChildren(slot);
    onSettle?.(slot);
  }

  function fail(slot, e) {
    // The owner-gone refusal is a quiet cancel: the slot keeps its state (the component is gone).
    if (!isCurrent() || isOwnerGone(e)) return;
    slot.value = null;
    slot.cause = e;
    slot.error = errText(e);
    slot.state = 'failed';
    slot.onFail?.(slot.error, slot);
    failChildren(slot);
    onSettle?.(slot);
  }

  // Children of a slot that has settled: a value starts them, a failure or a no-data value settles them.
  function launchChildren(parent) {
    for (const child of parent.children) {
      if (parent.state === 'value') startChild(child, parent);
      else settleChildWithoutFetch(child, parent);
    }
  }

  function failChildren(parent) {
    for (const child of parent.children) settleChildWithoutFetch(child, parent);
  }

  function startChild(child, parent) {
    if (child.state !== 'pending' || child.started) return;
    child.started = true;
    start(child, child.fetch, [parent.value, ...child.extra]);
  }

  // A child whose parent did not yield a value: failed with the parent's error, or nodata (no value to read from).
  function settleChildWithoutFetch(child, parent) {
    if (!isCurrent() || child.state !== 'pending') return;
    child.started = true;
    if (parent.state === 'failed') {
      child.error = parent.error;
      child.value = null;
      child.cause = parent.cause;
      child.state = 'failed';
      child.onFail?.(child.error, child);
      failChildren(child);
    } else {
      child.value = null;
      child.state = 'nodata';
      child.apply?.(null, child);
      launchChildren(child);
    }
    onSettle?.(child);
  }

  // makeSlot builds one slot and attaches it to its parent: a settled parent starts or settles it at once.
  function makeSlot(name, fetch, opts, extra) {
    if (slots.has(name)) throw new Error(`progressive: slot "${name}" is already defined`);
    const parent = opts.after || null;
    const slot = {
      name,
      state: 'pending',
      value: null,
      error: '',
      cause: null,
      fetch,
      extra,
      started: false,
      children: [],
      apply: opts.apply || null,
      onFail: opts.fail || null,
      nodata: opts.nodata || ((v) => v == null),
    };
    slots.set(name, slot);
    if (parent) {
      parent.children.push(slot);
      if (parent.state === 'value') startChild(slot, parent);
      else if (parent.state === 'failed' || parent.state === 'nodata') settleChildWithoutFetch(slot, parent);
    } else {
      start(slot, fetch, extra);
      slot.started = true;
    }
    return slot;
  }

  return {
    // add(name, fetch, opts) defines one slot and returns it. opts: after (a parent slot), apply(value, slot),
    // fail(error, slot), nodata(value) (default: null or undefined). With `after`, fetch receives the parent's value.
    // A failed slot carries its error string (slot.error) and the rejection itself (slot.cause).
    add(name, fetch, opts = {}) {
      return makeSlot(name, fetch, opts, []);
    },
    // each(list, keyOf, fetch, opts) defines one slot per item, keyed by keyOf(item). Each item reads on its own:
    // it settles when its read does, not when the whole list does. Returns the slots in list order.
    each(list, keyOf, fetch, opts = {}) {
      return list.map((item) => {
        const key = keyOf(item);
        return makeSlot(key, (...args) => fetch(item, ...args), opts, []);
      });
    },
    // get(name) is the slot of that name, or undefined.
    get(name) {
      return slots.get(name);
    },
    // slots: every slot of the set, in definition order.
    get all() {
      return [...slots.values()];
    },
  };
}

// onceReporter is a failure reporter that reports only the first failure while isCurrent() holds, however
// many of a panel's reads fail: the frame's one banner. Use it as a slot's fail handler.
export function onceReporter(spectra, isCurrent) {
  let reported = false;
  return (_, slot) => {
    if (!isCurrent() || reported) return;
    reported = true;
    spectra.report(slot.cause);
  };
}
