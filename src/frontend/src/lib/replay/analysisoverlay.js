// The replay's ANALYSIS overlay: the one place Replay reads analysis output
// from SQLite, until the replay analysis stream (SIDECAR-PLAN S5) carries it.
//
// Two things are analysis, not import facts, so they are not in rows.json:
//   · the kill-credit flags of each kill row (countsAsKill, teamKill,
//     countsAsDeath, isLeaverSelfKill, assistKind) and the kill-row flags the
//     analysis joins in (throughSmoke, attackerBlind, assistedFlash);
//   · the death-drop rows (weapon_drop: death_drops), with their negative ids.
//
// loadAnalysisOverlay is the single seam S5 swaps for a replay-owned analysis
// stream keyed by the same events.seq. Its callers (world.js loadWorldBody) see
// only the overlay shape: kills (Map seq → the analysis fields) and drops (the
// weapon_drop rows as the store returns them).
//
// Fail-soft: a rejected read leaves no overlay (no kill credit, no drop
// markers), never a load error. The kill rows keep the flags they would have
// had as the store returned them, and an unanalyzed match reads nil flags.
import { getEvents } from '../services.js';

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

// loadAnalysisOverlay reads the kill rows and the death-drop rows of one match
// (one store read) and returns { kills: Map<seq, fields>, drops: rows }.
export async function loadAnalysisOverlay(matchId) {
  const rows = await getEvents({ matchId, kinds: ['kill', 'weapon_drop'], offset: 0, limit: 0 }).catch(() => []);
  const kills = new Map();
  const drops = [];
  for (const r of rows || []) {
    if (!r) continue;
    if (r.kind === 'weapon_drop') {
      drops.push(r);
      continue;
    }
    if (r.kind !== 'kill') continue;
    const fields = {};
    for (const k of KILL_OVERLAY_FIELDS) fields[k] = r[k] === undefined ? null : r[k];
    kills.set(r.seq, fields);
  }
  return { kills, drops };
}

// mergeAnalysis joins the overlay onto the import rows: each kill row takes its
// seq's analysis fields, and the death-drop rows follow the rows that share
// their seq (a drop's seq is its kill's seq, so the drop sorts after the kill).
// The result is ordered by seq, as the store read was.
export function mergeAnalysis(streamRows, overlay) {
  const merged = streamRows.map((r) => {
    if (r.kind !== 'kill') return r;
    const fields = overlay.kills.get(r.seq);
    return fields ? { ...r, ...fields } : r;
  });
  return merged.concat(overlay.drops).sort((a, b) => a.seq - b.seq);
}
