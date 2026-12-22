// areastart.js — the pure pairing of a typed smoke/fire row with its generic START row
// (the recorded lingering-area start). Split out of world.js so the pairing is unit-tested
// without the Wails bindings; world.js imports both functions.

// pickAreaStart — the ONE generic START a typed smoke/fire row pairs with,
// shared by the entity and the end stamps (so they can never disagree).
// One start in the (bucket, round, tick) slot → that start, whatever its
// position. Several → the start nearest the typed row's detonation x/y;
// unknown (null) when the row or any candidate lacks a finite position,
// or when the nearest is tied (an exact distance tie is never a coin
// flip). No start → null.
export function pickAreaStart(areaStarts, row) {
  const list = areaStarts && areaStarts.get(`${row.bucket}:${row.round}:${row.tick}`);
  if (!list || list.length === 0) return null;
  if (list.length === 1) return list[0];
  if (!Number.isFinite(row.x) || !Number.isFinite(row.y)) return null;
  let best = null;
  let bestD = Infinity;
  let tie = false;
  for (const rec of list) {
    if (!Number.isFinite(rec.x) || !Number.isFinite(rec.y)) return null;
    const d = (rec.x - row.x) ** 2 + (rec.y - row.y) ** 2;
    if (d < bestD) {
      best = rec;
      bestD = d;
      tie = false;
    } else if (d === bestD) {
      tie = true;
    }
  }
  return tie ? null : best;
}

// stampAreaEntity — the START row's entity id on the typed smoke/fire
// row: BOTH sidecar cell streams (fires.json's inferno cells,
// analysis.json's smoke cells) are keyed (round, entity), and the
// id lives only on the generic START row (payload `entityid`; extract
// stamps the TYPED blast row with the PROJECTILE id instead — handlers.go,
// why the two differ for startburn). The world reads it from the same
// start rows loadAreaEnds already fetched, so no extra read. Several
// starts on one round+tick (two fires or two smokes) are told apart by
// position through pickAreaStart. The stamp's FIELD is the bucket's own
// (`fireEntity`, `smokeEntity` — the criterion is the sidecar key, not
// the stream). A row with no chosen start keeps NO field → the renderer
// draws the fixed-radius circle (unknown, never a guessed id). Pure —
// only smoke and fire rows are candidates, like stampAreaEnd. Runs BEFORE
// stampFireOut, which reads `fireEntity`.
export function stampAreaEntity(row, areaStarts) {
  if (row.bucket !== 'fire' && row.bucket !== 'smoke') return row;
  const start = pickAreaStart(areaStarts, row);
  const id = start && start.entity;
  if (!Number.isFinite(id) || id <= 0) return row;
  return row.bucket === 'fire'
    ? { ...row, fireEntity: id }
    : { ...row, smokeEntity: id };
}


