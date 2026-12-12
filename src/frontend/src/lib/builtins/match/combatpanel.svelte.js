// combatpanel.svelte.js — the data layer the two Combat panels share (Kill tags and
// Clutches): the match's list read with its side data (players, rounds, side
// switches, tick rate), the error line, the
// team colour of a name, and the replay a row opens. A panel passes the list
// read and what to do with the list; the rest is here. Call it once at the top
// level of the component.
//
//   const combat = combatPanel(() => spectra, () => id, {
//     read: (matchId) => spectra.getClutches(matchId),
//     apply: (list) => (clutches = list),
//   });

import { playerTeamClass, openReplay, matchTab, errText, whileCurrent, progressive, onceReporter, DEFAULT_TICK_RATE } from '../../helperdefs.js';
import { combatSideReads } from './combatdata.js';

export function combatPanel(getSpectra, getMatchId, { read, apply, reloadOn = null }) {
  let error = $state('');
  let players = $state([]);
  let sideSwitches = $state(0);
  let rounds = $state([]);
  let matchWinner = $state('');
  let roundScores = $state([]);
  let tickRate = $state(DEFAULT_TICK_RATE);
  // The list is pending until its read settles (the panel draws its frame and a pending marker at once).
  let listPending = $state(true);
  // The name colour class of a player (the team colour, never the side): by steam id, else by name.
  const nameCls = (steamId, name) => playerTeamClass(players, steamId, name);

  // The list and the side inputs are progressive slots: each draws as its read settles (lib/progressive.js).
  // A read failure is the error line of the panel (no retry here), and it is reported to the frame.
  $effect(() =>
    whileCurrent((isCurrent) => {
      // An optional tracked dependency (Kill tags passes zoneEpoch): a change re-runs
      // every read here. This panel stays mounted across navigation, so being shown
      // again re-runs nothing — a zone-set write must re-run the load itself for the
      // held rows to carry the ACTIVE set's labels (Utility.svelte's zoneEpoch rule).
      reloadOn?.();
      const matchId = getMatchId();
      const spectra = getSpectra();
      error = '';
      listPending = true;
      players = [];
      sideSwitches = 0;
      rounds = [];
      matchWinner = '';
      roundScores = [];
      tickRate = DEFAULT_TICK_RATE;
      // One failure is the panel's error and one report to the frame, however many of its reads fail.
      const report = onceReporter(getSpectra(), isCurrent);
      const fail = (msg, slot) => {
        if (!isCurrent()) return;
        if (error === '') error = msg;
        report(msg, slot);
      };
      const reads = progressive({ isCurrent, errText });
      reads.add('list', () => read(matchId), {
        apply: (list) => {
          apply(list || []);
          listPending = false;
        },
        fail: (msg, slot) => {
          listPending = false;
          fail(msg, slot);
        },
      });
      combatSideReads(
        spectra,
        reads,
        matchId,
        (field, value) => {
          if (field === 'players') players = value;
          else if (field === 'sideSwitches') sideSwitches = value;
          else if (field === 'rounds') rounds = value;
          else if (field === 'matchWinner') matchWinner = value;
          else if (field === 'roundScores') roundScores = value;
          else if (field === 'tickRate') tickRate = value;
        },
        fail,
      );
    }),
  );

  // Deep link into the replay at a tick, back to this panel's tab.
  function replay(tick, loop, follow) {
    const matchId = getMatchId();
    openReplay(getSpectra(), matchId, { tick, loop, follow, back: matchTab(matchId, 'combat') });
  }

  return {
    get error() {
      return error;
    },
    get listPending() {
      return listPending;
    },
    get players() {
      return players;
    },
    get sideSwitches() {
      return sideSwitches;
    },
    get rounds() {
      return rounds;
    },
    get matchWinner() {
      return matchWinner;
    },
    get roundScores() {
      return roundScores;
    },
    get tickRate() {
      return tickRate;
    },
    nameCls,
    replay,
  };
}
