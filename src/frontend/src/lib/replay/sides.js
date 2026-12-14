// lib/replay/sides.js — the one reader of a match's STORED round sides, for Replay's
// presentation. Two stored facts answer every "which side" question the replay asks:
//   - the player's side in a round: meta.roundSides (round_player_sides, the import's
//     per-side sample, the same rows the team filter's side clause reads);
//   - the team on each side of a round: the analysis stream's teams block (TeamSides'
//     rows, analysisstream.js teamRows). A team key is the team's FINAL side ('ct' | 't').
// Nothing here derives a side or a team: a missing fact is '' ("unknown"), never a guess.
// The per-frame side bits (renderer sideFromFlags) stay the first answer for a frame that
// carries them; these lookups answer the frames that carry none (a dead player) and the
// team columns, which take the side the team held in the round at the playhead.

import { roundAtTick } from '../rounds.js';

// sideIndex builds the lookups over one match's rounds, roundSides and teams rows
// (teams: [] or null while the analysis is pending: the team lookup then answers '').
export function sideIndex({ rounds, roundSides, teams }) {
  const playerAt = new Map();
  for (const rs of Array.isArray(roundSides) ? roundSides : []) {
    if (rs && (rs.side === 'ct' || rs.side === 't')) playerAt.set(`${rs.round}\u0001${rs.steamId}`, rs.side);
  }
  const teamAt = new Map();
  for (const t of Array.isArray(teams) ? teams : []) if (t && Number.isFinite(t.round)) teamAt.set(t.round, t);
  return {
    // roundOfTick is the number of the counted round a tick falls in, or null.
    roundOfTick(tick) {
      const r = roundAtTick(rounds, tick);
      return r && Number.isFinite(r.number) ? r.number : null;
    },
    // playerSide is the side a player held in a round ('ct' | 't' | '').
    playerSide(steamId, round) {
      if (round == null || !steamId) return '';
      return playerAt.get(`${round}\u0001${steamId}`) || '';
    },
    // teamSide is the side a team (its final-side key) held in a round ('ct' | 't' | '').
    teamSide(teamKey, round) {
      if (round == null || (teamKey !== 'ct' && teamKey !== 't')) return '';
      const t = teamAt.get(round);
      if (!t) return '';
      if (t.teamOnCT === teamKey) return 'ct';
      if (t.teamOnT === teamKey) return 't';
      return '';
    },
  };
}
