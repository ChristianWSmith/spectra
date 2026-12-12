// The Combat tab's shared reads (builtins/match: the Kill tags and Clutches
// panels both use them). The reads are the ones the Combat view always made:
// a roster from the scoreboard, the match's side switches and tick rate, and
// the round list. Nothing here reads a stored metric or a preference. The pure
// model (kinds, grouping, kill ticks) is combatmodel.js.
//
// The side inputs are progressive slots (lib/progressive.js): each lands as its read settles, and a panel
// draws at once. A failed read is a failed slot: the panel shows it through its error line.
import { progressive, listedPlayers } from '../../helperdefs.js';
import { tickRateOf } from '../../helperdefs.js';
import { readDimUnitAsReady } from './panelhelpers.js';

// settled is the promise of a stateful read's settled value: a failed slot rejects with its cause, as the raw read did.
const settled = (slot) => slot.done.then((s) => (s.state === 'failed' ? Promise.reject(s.cause ?? new Error(s.error)) : s.value));

// combatSideReads adds the side inputs to a progressive set (reads): players (the scoreboard's roster), rounds,
// the match's side switches, winner team and tick rate, and the stored running round scores. The reads are the frame's owned ones (spectra.stateful.getScoreboard,
// spectra.stateful.getMatch, spectra.stateful.getRounds). Each lands through apply(field, value); a failure goes to fail.
export function combatSideReads(spectra, reads, matchId, apply, fail) {
  reads.add('players', () => settled(spectra.stateful.getScoreboard(matchId, 'match_kills', true)), {
    apply: (sb) => apply('players', listedPlayers(sb) || []),
    fail,
  });
  reads.add('match', () => settled(spectra.stateful.getMatch(matchId)).then((m) => m || Promise.reject(new Error('Match not found.'))), {
    apply: (m) => {
      apply('sideSwitches', m.sideSwitches || 0);
      apply('tickRate', tickRateOf(m.tickRate));
      apply('matchWinner', m.winnerTeam || '');
    },
    fail,
  });
  reads.add('rounds', () => settled(spectra.stateful.getRounds(matchId)), { apply: (rd) => apply('rounds', rd || []), fail });
  // The stored running round score (match_round_score): the round pickers' scorelines, one match-scope read.
  reads.add('scores', () => readDimUnitAsReady(spectra, 'match_round_score'), { apply: (u) => apply('roundScores', u.rows || []), fail });
}

