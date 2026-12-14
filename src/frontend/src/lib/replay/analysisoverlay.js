// The replay's ANALYSIS overlay: the analysis results Replay shows, read from the
// replay analysis stream (analysisstream.js, SIDECAR-PLAN S5) and never from the
// database. rows.json carries the import facts; this overlay carries:
//   · the kill-credit flags of each kill row (countsAsKill, teamKill,
//     countsAsDeath, isLeaverSelfKill, assistKind) and the kill-row flags the
//     analysis joins in (throughSmoke, attackerBlind, assistedFlash), keyed by
//     the events.seq;
//   · the death-drop rows (weapon_drop), each with its payload (dropCat, dropAmmo).
//
// loadAnalysisOverlay returns { kills, drops, kits, smokes, doorSpans, bomb,
// alive, pending }.
// A pending match (the stream is not current) has no kills, no drops, no kits
// and no smoke cells, no door state, and pending true: its kill rows keep null
// flags, which Replay reads as "not analysed", never as a false answer. kits is
// the producer's defuse-kit block (kits.js), or null when the stream has none
// (an older stream). smokes is the smoke cell map (smokevoxels.js), or null when
// there is none; doorSpans is the door destroyed and damaged state
// (doors.js parseDoorSpans). bomb is the producer's attempt pairing (the
// renderer's progress rings read the stored intervals and pair nothing), alive
// the AliveCounts rows (the HUD flank; empty while pending — the renderer then
// keeps its frame-state read). Fail-soft: a failed read is pending, never a load
// error.
import { loadAnalysisStream, CURRENT } from './analysisstream.js';
import { parseSmokeVoxRows } from './smokevoxels.js';
import { parseDoorSpans } from './doors.js';

// KILL_OVERLAY_FIELDS are the fields copied onto a kill row. A null flag is
// kept as null: "not analyzed" stays distinct from a false answer.
export const KILL_OVERLAY_FIELDS = [
  'countsAsKill',
  'teamKill',
  'countsAsDeath',
  'isLeaverSelfKill',
  'assistKind',
  'throughSmoke',
  'attackerBlind',
  'assistedFlash',
];

const KILL_COLUMNS = ['seq', ...KILL_OVERLAY_FIELDS];

// dropRow expands one drops row into the weapon_drop shape the replay reads: the
// same fields the store's death-drop read carried (a drop has no victim, assist,
// flags or distance of its own, and no kill credit: its seq is its kill's).
function dropRow(d) {
  const [seq, , id, tick, round, attacker, attackerName, weapon, postMatch, posX, posY, posZ, cat, mag, reserve, winFrom, winTo] = d;
  const row = {
    id,
    seq,
    tick,
    round,
    kind: 'weapon_drop',
    attacker,
    attackerName,
    victim: '',
    victimName: '',
    assister: '',
    assisterName: '',
    weapon,
    headshot: false,
    wallbang: false,
    noscope: false,
    throughSmoke: false,
    attackerBlind: false,
    assistedFlash: false,
    attackerInAir: null,
    postMatch: !!postMatch,
    distance: 0,
    hitgroup: '',
    dmg: 0,
    site: '',
    countsAsKill: null,
    teamKill: null,
    countsAsDeath: null,
    isLeaverSelfKill: null,
    assistKind: null,
    dropCat: typeof cat === 'string' ? cat : '',
    dropAmmo: { mag: Number.isInteger(mag) ? mag : null, reserve: Number.isInteger(reserve) ? reserve : null },
    // The stored ground-visibility window (the producer's rule,
    // analytics.DropWindows): null = no window (a position-less drop is
    // never drawn), to null = unbounded (JS Infinity). The renderer reads
    // this and applies no window rule of its own.
    win: winFrom != null ? { from: winFrom, to: winTo ?? Infinity } : null,
  };
  if (posX != null) row.posX = posX;
  if (posY != null) row.posY = posY;
  if (posZ != null) row.posZ = posZ;
  return row;
}

// unanalysedFields is a kill row's analysis fields before any analysis: null.
function unanalysedFields() {
  const fields = {};
  for (const k of KILL_OVERLAY_FIELDS) fields[k] = null;
  return fields;
}

// emptyOverlay is what a pending or failed read gives: no analysis at all.
function emptyOverlay(pending) {
  return { kills: new Map(), drops: [], kits: null, smokes: null, doorSpans: [], bomb: [], alive: [], pending };
}

// loadAnalysisOverlay reads one match's analysis stream and returns
// { kills: Map<seq, fields>, drops: rows, kits, smokes, doorSpans, pending }.
export async function loadAnalysisOverlay(matchId) {
  const stream = await loadAnalysisStream(matchId).catch(() => null);
  if (!stream || stream.state !== CURRENT) return emptyOverlay(true);
  const kills = new Map();
  for (const k of stream.doc.kills || []) {
    const fields = {};
    KILL_OVERLAY_FIELDS.forEach((name, i) => {
      const v = k[KILL_COLUMNS.indexOf(name)];
      fields[name] = v === undefined ? null : v;
    });
    kills.set(k[0], fields);
  }
  const drops = (stream.doc.drops || []).map(dropRow);
  const kits = stream.doc.kits && typeof stream.doc.kits === 'object' ? stream.doc.kits : null;
  const smokes = parseSmokeVoxRows(stream.doc.smokes);
  const doorSpans = parseDoorSpans(stream.doc.doors);
  // The producer's plant/defuse attempt pairing (the ring intervals) and the
  // AliveCounts rows (the HUD flank), as the stream stores them. An older
  // stream without the blocks reads [] (no rings, the HUD's frame-state
  // fallback) — never a guess, never a parse failure.
  const bomb = (stream.doc.bomb || []).map((a) => ({
    action: a[0],
    start: a[1],
    end: a[2],
    closedBy: a[3],
    steamId: a[4],
    round: a[5],
  }));
  const alive = (stream.doc.alive || []).map((a) => ({
    round: a[0],
    tick: a[1],
    seq: a[2],
    side: a[3],
    alive: a[4],
  }));
  return { kills, drops, kits, smokes, doorSpans, bomb, alive, pending: false };
}

// mergeAnalysis joins the overlay onto the import rows: each kill row takes its
// seq's analysis fields, and the death-drop rows follow the rows that share
// their seq (a drop's seq is its kill's, so the drop sorts after the kill).
// The result is ordered by seq, as the store read was.
export function mergeAnalysis(streamRows, overlay) {
  const merged = streamRows.map((r) => {
    if (r.kind !== 'kill') return r;
    // A kill with no stream entry (or a pending stream) is not analysed: its
    // flags are null, as the store's read gave them.
    const fields = overlay.kills.get(r.seq) || unanalysedFields();
    return { ...r, ...fields };
  });
  return merged.concat(overlay.drops).sort((a, b) => a.seq - b.seq);
}
