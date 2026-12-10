// maps.js — the Maps pillar's shared map helpers: the id an official map name
// stands for and the path a map links to. Only official defuse maps are maps
// (the same gate as the Go mappack.IsMapName): a workshop copy, a hostage map or
// any other name has no map id. The map list read is services.js loadMapNames.
import { MAP_RE } from './profilescope.js';

const DEFUSE_ID_RE = /^de_[a-z0-9_]+$/;

// mapIdFromName returns the raw name iff it is a valid official map id
// ("de_mirage"), else null. Names with a workshop prefix or any non-defuse
// prefix are not maps.
export function mapIdFromName(raw) {
  const s = String(raw ?? '');
  return MAP_RE.test(s) && DEFUSE_ID_RE.test(s) ? s : null;
}

// mapPath is the nav path of one map's page (#/map/:name), or null for a name with no valid id.
export function mapPath(raw) {
  const id = mapIdFromName(raw);
  return id ? `/map/${id}` : null;
}
