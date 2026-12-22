// The pinned-throw state the throw log rows and the heatmap popup read: which throws the owner
// has pinned, keyed by the triple a pin is named with (match, throw tick, thrower, kind). One
// read loads every pin; a toggle writes through UtilityService and re-reads, so every row of
// every surface agrees with the stored pins. A row with no throw tick (an unpaired throw) has no
// key and cannot be pinned.
import { loadUtilityPins, pinUtility, unpinUtility } from './services.js';

const state = $state({ keys: {}, loaded: false });

export function utilPinKey(matchId, throwTick, thrower, kind) {
  return `${matchId}|${throwTick}|${thrower}|${kind}`;
}

// isUtilPinned reads the loaded pin set (false until the first load lands).
export function isUtilPinned(matchId, throwTick, thrower, kind) {
  return !!state.keys[utilPinKey(matchId, throwTick, thrower, kind)];
}

// utilPinSet is the live pin set (the keys utilPinKey names). It is replaced on every refresh, so a
// reader that tracks it re-runs when any pin is added or removed, whichever surface wrote it.
export function utilPinSet() {
  return state.keys;
}

// utilPinsLoaded reports whether the pin set has been read at least once.
export function utilPinsLoaded() {
  return state.loaded;
}

// refreshUtilPins re-reads every pin into the set. A failed read leaves the set as it was.
export function refreshUtilPins() {
  return loadUtilityPins('').then(
    (rows) => {
      const keys = {};
      for (const r of rows) keys[utilPinKey(r.matchId, r.throwTick, r.thrower, r.kind)] = true;
      state.keys = keys;
      state.loaded = true;
    },
    () => {},
  );
}

// toggleUtilPin pins or unpins one throw and re-reads the set. A refusal (a stale triple, a
// duplicate) rejects with the store's message, so the caller can show it.
export function toggleUtilPin(matchId, throwTick, thrower, kind) {
  const on = isUtilPinned(matchId, throwTick, thrower, kind);
  const write = on ? unpinUtility : pinUtility;
  return write(matchId, throwTick, thrower, kind).then(() => refreshUtilPins());
}
