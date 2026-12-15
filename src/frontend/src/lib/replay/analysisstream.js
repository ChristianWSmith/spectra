// The replay's ANALYSIS stream (SIDECAR-PLAN S5), served by GET
// /api/sidecar/<matchId>/analysis (main.go handleSidecar). The producer writes it
// after each analysis commit (internal/library/replayanalysis.go); Replay reads
// it and never the database.
//
// The stream is current only when meta.json says so (`analysis.state` is
// "current"). Any other answer (pending, no block yet, a missing or failed
// stream) resolves state "pending": Replay then hides every analysis-dependent
// overlay and says the analysis is pending. Nothing here is a guess: a pending
// match shows no kill credit and no drops, and no encounter windows.
//
// Columnar layout (internal/sidecar/analysis.go):
//   kills    [seq, countsAsKill, teamKill, countsAsDeath, isLeaverSelfKill,
//             assistKind, throughSmoke, attackerBlind, assistedFlash]
//   drops    [seq, sub, id, tick, round, attacker, attackerName, weapon,
//             postMatch, posX, posY, posZ, cat, mag, reserve, winFrom, winTo]
//            (winFrom null = no window, winTo null = unbounded — the
//            producer's drop-layer window rule, analytics.DropWindows)
//   windows  [steamId, round, startTick, endTick]
//   smokes   [round, entity, detTick, expTick|null, x, y, z, cells] (smokevoxels.js)
//   doors    [class, x, y, z, gone, damaged] (doors.js parseDoorSpans)
//   floors   the elevation document (null when the map has no floor file)
//   teams    [round, teamOnCT, teamOnT, winner, scoreBefore|null, matchPointCT,
//             matchPointT] per counted round (the TeamSides rows, team keys 'ct' | 't')
//   bomb     [action, startTick, endTick, closedBy, steamId, round] — the
//            producer's plant/defuse attempt pairing (analytics.ActionIntervals)
//   alive    [round, tick, seq, side, alive] — the AliveCounts derivation's
//            stored rows (the HUD's per-side alive flank)
//
// The stream is memoized per match: the first read caches its promise, and
// forgetAnalysisStream clears it when a Replay opens. Between those points it is
// not read once and never again — the live check Replay runs when the library
// changes (refreshAnalysisStream below) re-reads meta.json on every such event
// and refetches analysis.json only when the state or fingerprint moved, so a
// republished stream is never served from an earlier read either.

export const PENDING = 'pending';
export const CURRENT = 'current';

const memo = new Map(); // matchId → Promise<{state, doc}>
const seen = new Map(); // matchId → the meta key (state|fingerprint) the memo was read under

// forgetAnalysisStream drops every memoized analysis read.
export function forgetAnalysisStream() {
  memo.clear();
  seen.clear();
}

// sidecarDoc reads one replay sidecar document (GET /api/sidecar/<id>/<name>),
// or null when it is absent or fails.
async function sidecarDoc(matchId, name) {
  try {
    const res = await fetch(`/api/sidecar/${matchId}/${name}`);
    if (!res.ok) return null;
    const doc = await res.json();
    return doc && typeof doc === 'object' ? doc : null;
  } catch {
    return null;
  }
}

// metaKey is the part of meta.json the analysis stream is keyed by: the state
// and the fingerprint it was built under. A change to either is a new stream.
function metaKey(meta) {
  const a = meta && meta.analysis ? meta.analysis : {};
  return `${a.state || ''}|${a.fingerprint || ''}`;
}

async function readAnalysis(matchId, meta) {
  const state = meta && meta.analysis ? meta.analysis.state : '';
  if (state !== CURRENT) return { state: PENDING, doc: null };
  const doc = await sidecarDoc(matchId, 'analysis');
  if (!doc) return { state: PENDING, doc: null };
  return { state: CURRENT, doc };
}

// loadAnalysisStream resolves { state: 'current' | 'pending', doc } for a match.
// doc is the parsed analysis.json only when state is current.
export function loadAnalysisStream(matchId) {
  if (!memo.has(matchId)) {
    const read = sidecarDoc(matchId, 'meta').then((meta) => {
      seen.set(matchId, metaKey(meta));
      return readAnalysis(matchId, meta);
    });
    memo.set(matchId, read);
  }
  return memo.get(matchId);
}

// refreshAnalysisStream is the live check Replay runs when the library changes
// while a replay is open. It re-reads meta.json only; analysis.json is fetched
// only when the stream's state or fingerprint moved, so an unchanged stream
// costs one small read and no re-application. Resolves { changed, stream }
// (stream is the fresh read when changed). A failed meta read is not a change.
export async function refreshAnalysisStream(matchId) {
  const meta = await sidecarDoc(matchId, 'meta');
  if (!meta) return { changed: false, stream: null };
  const key = metaKey(meta);
  if (memo.has(matchId) && seen.get(matchId) === key) return { changed: false, stream: null };
  seen.set(matchId, key);
  const read = readAnalysis(matchId, meta);
  memo.set(matchId, read);
  return { changed: true, stream: await read };
}

// windowRows expands the merged encounter windows into the objects the
// encounter-visibility flag reads (lib/replay/encounterwindows.js). Pending
// answers no windows.
export function windowRows(stream) {
  if (!stream || stream.state !== CURRENT) return [];
  const rows = Array.isArray(stream.doc.windows) ? stream.doc.windows : [];
  return rows.map((w) => ({
    steam_id: w[0],
    round: w[1],
    start_tick: w[2],
    end_tick: w[3],
  }));
}

// floorDocument is the map's elevation document, or null (pending, or no floors).
export function floorDocument(stream) {
  if (!stream || stream.state !== CURRENT) return null;
  return stream.doc.floors || null;
}

// teamRows is the teams block as one object per counted round, in round order:
// { round, teamOnCT, teamOnT, winner, scoreBefore, matchPointCT, matchPointT }.
// teamOnCT / teamOnT are the team keys holding the CT and T sides that round
// ('' = unknown); winner is the winning team key ('' = a draw or unknown);
// scoreBefore is [wins of the team keyed 'ct', wins of the team keyed 't'] before
// the round, or null when unresolvable; matchPointCT / matchPointT say that team is
// one round win from the match. Pending answers no rows: nothing here is a guess.
export function teamRows(stream) {
  if (!stream || stream.state !== CURRENT) return [];
  const rows = Array.isArray(stream.doc.teams) ? stream.doc.teams : [];
  return rows.map((t) => ({
    round: t[0],
    teamOnCT: t[1] || '',
    teamOnT: t[2] || '',
    winner: t[3] || '',
    scoreBefore: Array.isArray(t[4]) ? [t[4][0], t[4][1]] : null,
    matchPointCT: t[5] === true,
    matchPointT: t[6] === true,
  }));
}
