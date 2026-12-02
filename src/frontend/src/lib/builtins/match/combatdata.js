// The Combat tab's shared reads (builtins/match: the Kill tags and Clutches
// panels both use them). The reads are the ones the Combat view always made:
// a roster from the scoreboard, the match's side switches and tick rate, and
// the round list. Nothing here reads a stored metric or a preference. The pure
// model (kinds, grouping, kill ticks) is combatmodel.js.
//
// The side inputs are progressive slots (lib/progressive.js): each lands as its read settles, and a panel
// draws at once. A failed read is a failed slot: the panel shows it through its error line.
import { progressive, errText, getScoreboard, getMatch, getRounds, listedPlayers } from '../../helperdefs.js';
import { DEFAULT_TICK_RATE } from './combatmodel.js';

// combatSideReads adds the side inputs to a progressive set (reads): players (the scoreboard's roster), rounds,
// and the match's side switches and tick rate. Each lands through apply(field, value); a failure goes to fail.
export function combatSideReads(reads, matchId, apply, fail) {
  reads.add('players', () => getScoreboard(matchId, 'match_kills', true), {
    apply: (sb) => apply('players', listedPlayers(sb) || []),
    fail,
  });
  reads.add('match', () => getMatch(matchId).then((m) => m || Promise.reject(new Error('Match not found.'))), {
    apply: (m) => {
      apply('sideSwitches', m.sideSwitches || 0);
      apply('tickRate', m.tickRate > 0 ? m.tickRate : DEFAULT_TICK_RATE);
    },
    fail,
  });
  reads.add('rounds', () => getRounds(matchId), { apply: (rd) => apply('rounds', rd || []), fail });
}

// loadCombatSide reads the side inputs both panels need as one promise (the batch form of combatSideReads):
// it resolves once every piece has settled, and rejects with the first failed read's message. A silent empty
// roster or side-switch count would colour teams wrongly, so nothing here defaults a failure.
export function loadCombatSide(matchId) {
  return new Promise((resolve, reject) => {
    const out = { players: [], rounds: [], sideSwitches: 0, tickRate: DEFAULT_TICK_RATE };
    const reads = progressive();
    const check = () => {
      if (reads.all.every((s) => s.state !== 'pending')) resolve(out);
    };
    combatSideReads(
      reads,
      matchId,
      (field, value) => {
        out[field] = value;
        check();
      },
      (msg) => reject(new Error(msg)),
    );
    check();
  });
}
