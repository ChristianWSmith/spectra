// zonefloors.js — the zone editor's floor-picker read. GET /api/elevation/<map>
// is the floors players have stood on (see replay/elevation.js). It lives here,
// not in services.js: Replay imports services.js, and a fetch in that module
// would put a non-Replay read inside Replay's import closure. The zone editor
// is its only caller.
// fetchFloorPayload is GET /api/elevation/<map> (the floors players have stood on,
// see replay/elevation.js), for the zone editor's floor picker. Fail-soft: null when
// the map has no floors yet or the request fails.
export async function fetchFloorPayload(mapName) {
  try {
    const res = await fetch(`/api/elevation/${encodeURIComponent(mapName)}`);
    if (!res.ok) return null;
    return await res.json();
  } catch {
    return null;
  }
}
