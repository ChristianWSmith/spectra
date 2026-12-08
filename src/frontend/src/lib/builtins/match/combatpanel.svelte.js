// combatpanel.svelte.js — the data layer the two Combat panels share (Kill tags and
// Clutches): the match's list read with its side data (players, rounds, side
// switches, tick rate), the error line, the loop length read once at mount, the
// team colour of a name, and the replay a row opens. A panel passes the list
// read and what to do with the list; the rest is here. Call it once at the top
// level of the component.
//
//   const combat = combatPanel(() => spectra, () => id, {
//     read: (matchId) => spectra.getClutches(matchId),
//     apply: (list) => (clutches = list),
//   });

import { onMount } from 'svelte';
import { playerTeamClass, openReplay, matchTab, errText, loadLoopSecs, LOOP_SECS_DEFAULT, whileCurrent, progressive } from '../../helperdefs.js';
import { combatSideReads } from './combatdata.js';

export function combatPanel(getSpectra, getMatchId, { read, apply }) {
  let error = $state('');
  let players = $state([]);
  let sideSwitches = $state(0);
  let rounds = $state([]);
  let tickRate = $state(64);
  // The list is pending until its read settles (the panel draws its frame and a pending marker at once).
  let listPending = $state(true);
  let loopSecs = LOOP_SECS_DEFAULT;
  onMount(() => {
    loadLoopSecs().then((v) => (loopSecs = v));
  });
  // A name's colour is its team's (fixed all match), never the side of the round.
  // The name colour class of a player (the team colour, never the side): by steam id, else by name.
  const nameCls = (steamId, name) => playerTeamClass(players, steamId, name);

  // The list and the side inputs are progressive slots: each draws as its read settles (lib/progressive.js).
  // A read failure is the error line of the panel (no retry here), and it is reported to the frame.
  $effect(() =>
    whileCurrent((isCurrent) => {
      const matchId = getMatchId();
      const spectra = getSpectra();
      error = '';
      listPending = true;
      players = [];
      sideSwitches = 0;
      rounds = [];
      tickRate = 64;
      // One failure is the panel's error and one report to the frame, however many of its reads fail.
      let reported = false;
      const fail = (msg, slot) => {
        if (!isCurrent()) return;
        if (!reported) {
          reported = true;
          error = msg;
          getSpectra().report(slot.cause);
        }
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
    get tickRate() {
      return tickRate;
    },
    get loopSecs() {
      return loopSecs;
    },
    nameCls,
    replay,
  };
}
