// maps.js — the Maps pillar's shared map helpers: the id a library map name
// stands for (the same "workshop/<id>/" stripping the Go normalizer does) and the
// path a map links to. The map list read is services.js loadMapNames.
import { MAP_RE } from './profilescope.js';

const WORKSHOP_PREFIX_RE = /^workshop\/\d+\//;

// mapIdFromName turns a raw library map name ("de_mirage", "workshop/3240880604/de_x")
// into its map id, or null when the result is not a valid map id (MAP_RE).
export function mapIdFromName(raw) {
  const s = String(raw ?? '')
    .trim()
    .replace(WORKSHOP_PREFIX_RE, '');
  return MAP_RE.test(s) ? s : null;
}

// mapPath is the nav path of one map's page (#/map/:name), or null for a name with no valid id.
export function mapPath(raw) {
  const id = mapIdFromName(raw);
  return id ? `/map/${id}` : null;
}
