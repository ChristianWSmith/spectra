// The replay's import-time event documents, served by GET
// /api/sidecar/<matchId>/<name> (main.go handleSidecar):
//
//   events   chat lines and blind flash durations (plain JSON)
//   sounds   player sound rows (columnar, string columns dictionary-coded)
//   generic  the generic rows Replay reads: buy-time boundaries and the
//            lingering smoke/fire start and end records (tick, round, name,
//            entity id, x/y — nothing else)
//
// Replay reads these and never SQLite. Each document is fetched ONCE per Replay
// session: the first call for a match memoizes the promise, and every later read
// (the preload prime, the world load, the sound gate) shares it. forgetEventStreams
// clears the memo when a Replay opens, so a reprocessed match is never served from
// an earlier parse.
//
// A document that answers 404 (a match imported before the streams existed)
// resolves null, and missingEventStreams reports it, so the view can say the
// data is unavailable instead of showing an empty default.

// GENERIC_DEFAULT_LIMIT and GENERIC_MAX_LIMIT mirror the store read's paging:
// limit <= 0 is the default page, and limits above the cap are clamped.
const GENERIC_DEFAULT_LIMIT = 500;
const GENERIC_MAX_LIMIT = 5000;

const memo = new Map(); // "<matchId>/<name>" → Promise<doc | null>
const missing = new Set(); // names that answered absent this session

// forgetEventStreams drops every memoized document and the absence record.
export function forgetEventStreams() {
  memo.clear();
  missing.clear();
}

// missingEventStreams lists the documents that answered absent in this session.
export function missingEventStreams() {
  return [...missing];
}

async function fetchDocument(matchId, name) {
  try {
    const res = await fetch(`/api/sidecar/${matchId}/${name}`);
    if (!res.ok) {
      missing.add(name);
      return null;
    }
    const doc = await res.json();
    if (!doc || typeof doc !== 'object') return null;
    return doc;
  } catch {
    return null;
  }
}

function document(matchId, name) {
  const key = `${matchId}/${name}`;
  if (!memo.has(key)) memo.set(key, fetchDocument(matchId, name));
  return memo.get(key);
}

// loadEventStream resolves events.json (chat and blinds) or null.
export function loadEventStream(matchId) {
  return document(matchId, 'events');
}

// loadSoundStream resolves the expanded sound rows of a match, or null when the
// document is absent. Rows are objects (tick, round, steamId, kind, material,
// teamPrefix) in tick order.
export function loadSoundStream(matchId) {
  return document(matchId, 'sounds').then((doc) => (doc ? expandSounds(doc) : null));
}

// loadGenericStream resolves the expanded generic rows of a match, or null.
export function loadGenericStream(matchId) {
  return document(matchId, 'generic').then((doc) => (doc ? expandGeneric(doc) : null));
}

// expandSounds turns the columnar sounds document into row objects.
function expandSounds(doc) {
  const steam = Array.isArray(doc.steamIds) ? doc.steamIds : [];
  const kinds = Array.isArray(doc.kinds) ? doc.kinds : [];
  const mats = Array.isArray(doc.materials) ? doc.materials : [];
  const teams = Array.isArray(doc.teams) ? doc.teams : [];
  const rows = Array.isArray(doc.rows) ? doc.rows : [];
  return rows.map((r) => ({
    tick: r[0],
    round: r[1],
    steamId: steam[r[2]],
    kind: kinds[r[3]],
    material: mats[r[4]],
    teamPrefix: teams[r[5]],
  }));
}

// expandGeneric turns the generic document into row objects.
function expandGeneric(doc) {
  const names = Array.isArray(doc.names) ? doc.names : [];
  const rows = Array.isArray(doc.rows) ? doc.rows : [];
  return rows.map((r) => ({
    tick: r[0],
    round: r[1],
    name: names[r[2]],
    entityId: r[3],
    x: r[4],
    y: r[5],
  }));
}

// genericRowsOf answers the generic read by name and round in stored order
// (round < 0 = all rounds; name "" = all names), paged like the store: offset
// skips the first rows of the filtered set and limit caps the page. rows is the
// expanded generic list (loadGenericStream), or null when absent (→ no rows).
export function genericRowsOf(rows, matchId, name, round, limit, offset) {
  let n = limit > 0 ? limit : GENERIC_DEFAULT_LIMIT;
  if (n > GENERIC_MAX_LIMIT) n = GENERIC_MAX_LIMIT;
  const skip = offset > 0 ? offset : 0;
  const out = [];
  let seen = 0;
  for (const g of rows || []) {
    if (name && g.name !== name) continue;
    if (round >= 0 && g.round !== round) continue;
    if (seen++ < skip) continue;
    out.push({ matchId, ...g });
    if (out.length >= n) break;
  }
  return out;
}

function rowsOf(doc, key) {
  return doc && Array.isArray(doc[key]) ? doc[key] : [];
}

// chatRowsOf answers the whole-match chat read (tick order).
export function chatRowsOf(doc) {
  return rowsOf(doc, 'chat');
}

// soundPresenceOf summarizes the expanded sound rows: total and per-kind counts.
export function soundPresenceOf(rows, matchId) {
  const byKind = {};
  let total = 0;
  for (const s of rows || []) {
    byKind[s.kind] = (byKind[s.kind] || 0) + 1;
    total++;
  }
  return { matchId, total, byKind };
}

// blindDurationsOf answers the flash-duration side channel: [{seq, ms}] by seq.
export function blindDurationsOf(doc) {
  return rowsOf(doc, 'blinds');
}
