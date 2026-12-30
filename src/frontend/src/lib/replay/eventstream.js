// The replay's import-time event documents, served by GET
// /api/sidecar/<matchId>/<name> (main.go handleSidecar):
//
//   events   chat lines and blind flash durations (plain JSON)
//   sounds   player sound rows (columnar, string columns dictionary-coded)
//   generic  the generic rows Replay reads: buy-time boundaries, the lingering
//            smoke/fire start and end records, and the feed's buys (tick, round,
//            name, entity id, x/y, row id; the buys also carry the payload JSON
//            and the who/label the producer's labeler built)
//   rows     the draw, connection and blind event rows, keyed by the match's
//            events.seq (never a global id); analysis fields are not here
//            (see analysisoverlay.js)
//
// Replay reads these and never SQLite. Each document is fetched ONCE per Replay
// session: the first call for a match memoizes the promise, and every later read
// (the preload prime, the world load, the sound gate) shares it.
// forgetEventStreams drops the WHOLE memo — every document and the absence
// record — and it runs at two points: when a Replay opens (so a reprocessed
// match is never served from an earlier parse), and from Replay's
// spectra:analysis-done refresh, when a published analysis for THIS match
// rewrites the documents mid-session (the open view must read the rewrite, not
// the parse it opened on).
//
// A document that answers 404 (a match imported before the streams existed)
// resolves null, and missingEventStreams reports it, so the view can say the
// data is unavailable instead of showing an empty default. A document whose
// body cannot be read (torn or invalid JSON) is reported the same way — the
// memo would keep its null for the whole session otherwise.

// GENERIC_DEFAULT_LIMIT and GENERIC_MAX_LIMIT mirror the store read's paging:
// limit <= 0 is the default page, and limits above the cap are clamped.
const GENERIC_DEFAULT_LIMIT = 500;
const GENERIC_MAX_LIMIT = 5000;

const memo = new Map(); // "<matchId>/<name>" → Promise<doc | null>
const missing = new Set(); // names that answered absent this session

// forgetEventStreams drops every memoized document and the absence record.
import { labelGenericEvent } from './eventlabels.js';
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
    if (!doc || typeof doc !== 'object') {
      missing.add(name); // a body that is not a document reads as absent
      return null;
    }
    return doc;
  } catch {
    // An unreadable body (a torn or invalid JSON) or a failed fetch resolves
    // null AND counts as missing: the memo keeps the null for the session, so
    // without this the view would show an empty default instead of saying the
    // data is unavailable. The writes are temp+rename now (internal/sidecar),
    // which shrinks the window; the report stays honest either way.
    missing.add(name);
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

// loadRowsStream resolves the expanded event rows of a match (rows.json), or
// null when absent. Each row is an EventRow-shaped object keyed by seq; the
// optional fields (positions, entity) exist only when the document carries them.
export function loadRowsStream(matchId) {
  return document(matchId, 'rows').then((doc) => (doc ? expandRows(doc) : null));
}

// loadDetailsStream resolves the event detail payloads of a match (details.json)
// as a Map seq → { detailJson, rawJson }, or null when the document is absent. An
// event the document does not list has both payloads "" (see detailOf).
export function loadDetailsStream(matchId) {
  return document(matchId, 'details').then((doc) => (doc ? expandDetails(doc) : null));
}

// expandDetails turns the sparse details document into the seq-keyed map.
function expandDetails(doc) {
  const rows = Array.isArray(doc.rows) ? doc.rows : [];
  const out = new Map();
  for (const r of rows) out.set(r[0], { detailJson: r[1] || '', rawJson: r[2] || '' });
  return out;
}

// detailOf answers the detail payloads of one event by seq: an event the stream
// does not list carries none ("" and ""). A null map (no stream) is the caller's
// unavailable state, never answered here.
export function detailOf(map, seq) {
  return map.get(seq) || { detailJson: '', rawJson: '' };
}

// loadMetaDocument resolves the sidecar's meta.json (the match facts the side clause
// reads: roundSides; the team clause reads the analysis stream's teams rows, see feed.js), or null when absent.
export function loadMetaDocument(matchId) {
  return document(matchId, 'meta');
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

// expandRows turns the columnar rows document into row objects. Column order
// is rows.json's (internal/sidecar/rows.go): seq, tick, round, kind, attacker,
// attackerName, victim, victimName, assister, assisterName, weapon, flags,
// distance, hitgroup, dmg, site, posX, posY, posZ, attackerPosX/Y/Z, entity,
// cat. Flag bits: 1 headshot, 2 wallbang, 4 noscope, 8 attackerInAir, 16
// postMatch, 32 attackerInAir known. attackerInAir is null (unknown) unless bit
// 32 is set, so an unknown flag is never read as false. cat is the stored
// weapon_pickup classification (null on every other kind → the field is absent):
// the drop layer and the drops feed filter a pickup row by it.
const ROW_FLAG = { headshot: 1, wallbang: 2, noscope: 4, postMatch: 16 };
const ROW_POS = [
  ['posX', 16],
  ['posY', 17],
  ['posZ', 18],
  ['attackerPosX', 19],
  ['attackerPosY', 20],
  ['attackerPosZ', 21],
];
export function expandRows(doc) {
  const s = Array.isArray(doc.s) ? doc.s : [];
  const str = (i) => (typeof i === 'number' && s[i] != null ? s[i] : '');
  const rows = Array.isArray(doc.rows) ? doc.rows : [];
  return rows.map((r) => {
    const flags = r[11] | 0;
    const row = {
      seq: r[0],
      tick: r[1],
      round: r[2],
      kind: str(r[3]),
      attacker: str(r[4]),
      attackerName: str(r[5]),
      victim: str(r[6]),
      victimName: str(r[7]),
      assister: str(r[8]),
      assisterName: str(r[9]),
      weapon: str(r[10]),
      distance: r[12],
      hitgroup: str(r[13]),
      dmg: r[14],
      site: str(r[15]),
    };
    for (const [key, idx] of Object.entries(ROW_FLAG)) row[key] = (flags & idx) !== 0;
    row.attackerInAir = (flags & 32) !== 0 ? (flags & 8) !== 0 : null;
    for (const [key, idx] of ROW_POS) if (r[idx] != null) row[key] = r[idx];
    if (r[22] != null) row.entity = r[22];
    if (r[23] != null) row.cat = str(r[23]);
    if (r[24] != null) row.c4TimerS = r[24];
    if (r[25] != null) row.defuseS = r[25];
    return row;
  });
}

// expandGeneric turns the generic document into row objects.
function expandGeneric(doc) {
  const names = Array.isArray(doc.names) ? doc.names : [];
  const rows = Array.isArray(doc.rows) ? doc.rows : [];
  return rows.map((r) => {
    const name = names[r[2]];
    const payloadJson = r[7] || '';
    // The display who and label are Replay's, derived from the stored payload
    // (eventlabels.js); a row with no stored payload has neither.
    const { who, label } = payloadJson ? labelGenericEvent(name, payloadJson) : { who: '', label: '' };
    return {
      tick: r[0],
      round: r[1],
      name,
      entityId: r[3],
      x: r[4],
      y: r[5],
      rowId: r[6],
      payloadJson,
      who,
      label,
    };
  });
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
