// The map's ACTIVE zone set, for every zone consumer (throw log, heatmap outlines,
// user-component helpers). The set comes from the database (services.getActiveZoneSet); the
// extracted map pack's meta.places are never read for zones.
//
// Reads are cached per map until the zone sets change. A change reaches this module two ways,
// both running notifyZoneSetsChanged(): the zone-set editor calls it after a successful write,
// and every write that reaches Go is announced as spectra:zone-sets-changed (see below) — either
// way, every subscribed view re-reads.
//
// Writers the editor never sees — a re-extraction's rewritten extracted sets, a plugin's sets on
// install/enable/remove, and the editor's own saves — announce themselves from Go as
// spectra:zone-sets-changed (zoneservice.go, mappackservice.go, platformservice.go), and the
// subscription below turns that into the same work. The event, not a direct call, is the route:
// services.js (which this module imports for the reads) must be able to drop its own read cache
// on the same announcement, and it must never import this module back — so the subscription goes
// through services.js's own onEvent, never a second import of the runtime.
import { getActiveZoneSet, invalidate, onEvent } from './services.js';
import { withActiveZones } from './components/zoneset.js';

const metaCache = new Map(); // map name -> Promise<meta>
const listeners = new Set();

// loadActiveZoneMeta resolves the map's active zone set as a zone meta ({ places }, see
// components/zoneset.js). A map with no active set resolves to an empty meta (no zones).
export function loadActiveZoneMeta(map) {
  if (!map) return Promise.resolve(withActiveZones(null, null));
  let p = metaCache.get(map);
  if (!p) {
    p = getActiveZoneSet(map).then((set) => withActiveZones(null, set));
    metaCache.set(map, p);
    p.catch(() => {
      if (metaCache.get(map) === p) metaCache.delete(map);
    });
  }
  return p;
}

// subscribeActiveZones calls fn with the map's active zone meta now, and again after every zone-set
// change, until the returned unsubscribe runs. On a failed read fn gets null (no zones). Stale
// reads (a superseded request) are dropped.
export function subscribeActiveZones(map, fn) {
  let live = true;
  let latest = 0;
  const load = () => {
    const seq = ++latest;
    loadActiveZoneMeta(map).then(
      (meta) => {
        if (live && seq === latest) fn(meta);
      },
      () => {
        if (live && seq === latest) fn(null);
      },
    );
  };
  load();
  listeners.add(load);
  return () => {
    live = false;
    listeners.delete(load);
  };
}

// notifyZoneSetsChanged: call after any zone-set write or active-choice change. Drops the cached
// reads (including the drainer's read cache) and re-reads every subscribed map.
export function notifyZoneSetsChanged() {
  metaCache.clear();
  invalidate();
  for (const fn of [...listeners]) fn();
}

// The same work for every write that reaches Go: spectra:zone-sets-changed is emitted once the
// write's transaction has committed (see eventZoneSetsChanged), so a listener re-reads the new
// set, never the old one. Subscribed once per process, like services.js's flush listeners — this
// module is a singleton and keeps the unsubscribe for the app's lifetime.
//
// ORDERING: this subscription must run AFTER services.js's own flush listener for the same
// event — a re-read served from a cache the flush has not dropped yet would re-cache the old
// set and hand it to every subscriber. The order is structural and fragile: services.js
// registers its listeners at module load, and this file imports it (line above), so its
// listener is always registered first. A future editor breaks this by making that import
// dynamic or lazy, or by subscribing here before services.js has loaded — keep the static
// import at the top, and keep this subscription in this module (services.js must never import
// this module back: that would be the cycle this indirection exists to avoid).
onEvent('spectra:zone-sets-changed', () => notifyZoneSetsChanged());
