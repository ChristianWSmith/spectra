// reuse.js — identity-preserving helpers for derived replay values.
//
// A $derived that rebuilds its output every playhead frame hands Svelte
// fresh objects, so every child that receives them re-renders even when
// nothing it shows changed. These helpers let a rebuilt value keep the
// PREVIOUS object's identity when every field is the same, so the child
// sees the same reference and skips its update. Values are never changed:
// a reused object is field-for-field equal to the freshly built one.

// Plain record: a non-null object that is not an array, Map or Set.
function isRecord(v) {
  if (v === null || typeof v !== 'object') return false;
  if (Array.isArray(v) || v instanceof Map || v instanceof Set) return false;
  return true;
}

// shallowEqualRecord — same own-key set, and every value Object.is-equal.
export function shallowEqualRecord(a, b) {
  if (a === b) return true;
  if (!isRecord(a) || !isRecord(b)) return false;
  const ka = Object.keys(a);
  if (ka.length !== Object.keys(b).length) return false;
  for (const k of ka) {
    if (!Object.prototype.hasOwnProperty.call(b, k)) return false;
    if (!Object.is(a[k], b[k])) return false;
  }
  return true;
}

// reuseIfEqual(prev, next) — prev when next carries the same content,
// otherwise next. One nesting level is compared too: a record-valued field
// whose own fields are shallow-equal is replaced by prev's field object in
// next (so an inner object rebuilt every frame does not defeat the reuse).
// Mutates next's nested-field references only, never prev.
export function reuseIfEqual(prev, next) {
  if (prev === next) return prev;
  if (!isRecord(prev) || !isRecord(next)) return next;
  const kp = Object.keys(prev);
  const kn = Object.keys(next);
  if (kp.length !== kn.length) return next;
  for (const k of kn) {
    if (!Object.prototype.hasOwnProperty.call(prev, k)) return next;
    const a = prev[k];
    const b = next[k];
    if (Object.is(a, b)) continue;
    if (isRecord(a) && isRecord(b) && shallowEqualRecord(a, b)) {
      next[k] = a;
      continue;
    }
    return next;
  }
  return prev;
}

// mapsShallowEqual(a, b) — same size, same keys, and every value
// shallow-equal (records compared field by field, anything else Object.is).
export function mapsShallowEqual(a, b) {
  if (a === b) return true;
  if (!(a instanceof Map) || !(b instanceof Map)) return false;
  if (a.size !== b.size) return false;
  for (const [k, v] of a) {
    if (!b.has(k)) return false;
    const w = b.get(k);
    if (!Object.is(v, w) && !shallowEqualRecord(v, w)) return false;
  }
  return true;
}
